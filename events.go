package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"grokbot/internal/i18n"
)

// Gateway SSE stream connect, echo probe, and reconnect backoff parameters.
const (
	sseConnectTimeout   = 15 * time.Second        // Initial connect timeout
	sseStallTimeout     = 35 * time.Second        // Idle interval before sending an echo probe
	sseEchoProbeTimeout = 1500 * time.Millisecond // Echo probe timeout
	sseReconnectInitial = 1 * time.Second         // Initial reconnect backoff
	sseReconnectMax     = 10 * time.Second        // Max reconnect backoff (factor 2)
	streamHealthyMinAge = 5 * time.Second         // Reset reconnect backoff after 5s connected with valid data
	idleSettleWindow    = 4 * time.Second         // Poll latest transcript every 4s while idle instead of completing immediately
	sseEchoPrefix       = ":echo "
	maxSSEEventBytes    = 32 * 1024 * 1024 // Per-event size cap for gateway SSE (32 MiB)
)

type GatewayEvent struct {
	Channel string         `json:"channel"`
	Payload map[string]any `json:"payload"`
}

type sseFrame struct {
	event *GatewayEvent
	echo  string
}

func newSSEHTTPClient(cfg ProxyConfig) *http.Client {
	return newPlaneHTTPClient(cfg, PlaneGateway, sseConnectTimeout)
}

type gatewayEventStream struct {
	events   <-chan GatewayEvent
	cancel   context.CancelFunc
	closeErr error
	// openedAt is set on connect; closedAt is written by the reader goroutine before closing events; sawProgress is only accessed by the wait loop.
	openedAt    time.Time
	closedAt    time.Time
	sawProgress bool
}

func isHealthyStream(sawProgress bool, openedAt, closedAt time.Time) bool {
	return sawProgress && !openedAt.IsZero() && !closedAt.IsZero() && closedAt.Sub(openedAt) >= streamHealthyMinAge
}

func (s *gatewayEventStream) Close() {
	if s != nil && s.cancel != nil {
		s.cancel()
	}
}

func openGatewayEventStream(parentCtx context.Context, sseClient *http.Client, gwClient *http.Client, box *BoxInfo) (*gatewayEventStream, error) {
	targetURL, err := joinGatewayURL(box.GatewayURL, "/events")
	if err != nil {
		return nil, err
	}

	started := time.Now()
	streamCtx, cancel := context.WithCancel(parentCtx)
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		cancel()
		return nil, wrapSanitizedErr("", err)
	}
	applyGatewayAuthHeaders(req.Header, box, true)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-store")

	resp, err := sseClient.Do(req)
	if err != nil {
		cancel()
		if obsDebugEnabled() {
			obsDebugErr("sse", "failed to connect to gateway event stream", err,
				slog.String("url", sanitizeURLForLog(targetURL)),
				slog.Int64("durationMs", time.Since(started).Milliseconds()),
			)
		}
		return nil, wrapSanitizedErr(i18n.Tf("err_connect_prefix", i18n.Vars{"Target": "/events"}), err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		resp.Body.Close()
		cancel()
		connErr := i18n.Errf("err_sse_connect_http", i18n.Vars{
			"Status": resp.StatusCode,
			"Detail": sanitizeTextURLs(strings.TrimSpace(string(bodyBytes))),
		})
		if obsDebugEnabled() {
			obsDebug("sse", "gateway event stream connection rejected",
				slog.String("url", sanitizeURLForLog(targetURL)),
				slog.Int("status", resp.StatusCode),
				slog.Int64("durationMs", time.Since(started).Milliseconds()),
			)
		}
		return nil, connErr
	}
	if obsDebugEnabled() {
		obsDebug("sse", "gateway event stream connected",
			slog.String("url", sanitizeURLForLog(targetURL)),
			slog.Int64("connectMs", time.Since(started).Milliseconds()),
		)
	}

	eventsCh := make(chan GatewayEvent, 64)
	activityCh := make(chan struct{}, 1)
	echoWaiters := &echoRegistry{waiters: map[string]chan struct{}{}}
	stream := &gatewayEventStream{
		events:   eventsCh,
		cancel:   cancel,
		openedAt: time.Now(),
	}

	// Gateway SSE heartbeat: matches desktop app by sending POST /events/echo?nonce=<uuid> after 35s without events.
	go func() {
		timer := time.NewTimer(sseStallTimeout)
		defer timer.Stop()
		for {
			select {
			case <-streamCtx.Done():
				return
			case <-activityCh:
				timer.Reset(sseStallTimeout)
			case <-timer.C:
				if !probeGatewayStreamEcho(streamCtx, gwClient, box, echoWaiters) {
					obsDebug("sse", "gateway event stream echo probe timed out, closing to reconnect")
					cancel()
					return
				}
				obsDebug("sse", "gateway event stream echo probe succeeded")
				timer.Reset(sseStallTimeout)
			}
		}
	}()

	go func() {
		defer close(eventsCh)
		defer resp.Body.Close()
		defer cancel()

		var eventCount int64
		err := consumeSSEStream(resp.Body, func() {
			select {
			case activityCh <- struct{}{}:
			default:
			}
		}, func(frame sseFrame) {
			if frame.echo != "" {
				echoWaiters.notify(frame.echo)
				return
			}
			if frame.event != nil {
				eventCount++
				select {
				case eventsCh <- *frame.event:
				case <-streamCtx.Done():
				}
			}
		})
		var closeErr error
		if err != nil && streamCtx.Err() == nil {
			closeErr = err
		}
		obsDebugErr("sse", "gateway event stream closed", closeErr, slog.Int64("events", eventCount))
		stream.closeErr = closeErr
		stream.closedAt = time.Now()
	}()

	return stream, nil
}

type echoRegistry struct {
	mu      sync.Mutex
	waiters map[string]chan struct{}
}

func (r *echoRegistry) register(nonce string) chan struct{} {
	ch := make(chan struct{}, 1)
	r.mu.Lock()
	r.waiters[nonce] = ch
	r.mu.Unlock()
	return ch
}

func (r *echoRegistry) unregister(nonce string) {
	r.mu.Lock()
	delete(r.waiters, nonce)
	r.mu.Unlock()
}

func (r *echoRegistry) notify(nonce string) {
	r.mu.Lock()
	ch := r.waiters[nonce]
	r.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func probeGatewayStreamEcho(parentCtx context.Context, gwClient *http.Client, box *BoxInfo, reg *echoRegistry) bool {
	nonce, err := randomUUID()
	if err != nil {
		return false
	}
	waitCh := reg.register(nonce)
	defer reg.unregister(nonce)

	probeCtx, cancel := context.WithTimeout(parentCtx, sseEchoProbeTimeout)
	defer cancel()

	baseURL, err := joinGatewayURL(box.GatewayURL, "/events/echo")
	if err != nil {
		return false
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	q := u.Query()
	q.Set("nonce", nonce)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodPost, u.String(), nil)
	if err != nil {
		return false
	}
	applyGatewayAuthHeaders(req.Header, box, true)

	resp, err := gwClient.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false
	}

	select {
	case <-waitCh:
		return true
	case <-probeCtx.Done():
		return false
	}
}

type sseEventTooLargeError struct{}

func (sseEventTooLargeError) Error() string {
	return i18n.Tn("err_sse_event_too_large", maxSSEEventBytes, i18n.Vars{"Limit": maxSSEEventBytes})
}

var errSSEEventTooLarge error = sseEventTooLargeError{}

func readBoundedSSELine(br *bufio.Reader, maxAllowed int) (string, int, error) {
	slice, err := br.ReadSlice('\n')
	if err != bufio.ErrBufferFull {
		if len(slice) > maxAllowed {
			return "", len(slice), errSSEEventTooLarge
		}
		return string(slice), len(slice), err
	}
	var buf []byte
	buf = append(buf, slice...)
	if len(buf) > maxAllowed {
		return "", len(buf), errSSEEventTooLarge
	}
	for err == bufio.ErrBufferFull {
		slice, err = br.ReadSlice('\n')
		buf = append(buf, slice...)
		if len(buf) > maxAllowed {
			return "", len(buf), errSSEEventTooLarge
		}
	}
	return string(buf), len(buf), err
}

// consumeSSEStream splits SSE blocks on blank lines, handles single JSON lines larger than 64 KiB, and caps each event at 32 MiB.
func consumeSSEStream(r io.Reader, onActivity func(), onFrame func(sseFrame)) error {
	br := bufio.NewReaderSize(r, 32*1024)
	var blockLines []string
	blockBytes := 0

	flushBlock := func() {
		blockBytes = 0
		if len(blockLines) == 0 {
			return
		}
		lines := blockLines
		blockLines = blockLines[:0]

		if len(lines) == 1 && strings.HasPrefix(lines[0], sseEchoPrefix) {
			onFrame(sseFrame{echo: strings.TrimSpace(lines[0][len(sseEchoPrefix):])})
			return
		}
		var dataParts []string
		for _, line := range lines {
			if strings.HasPrefix(line, sseEchoPrefix) {
				onFrame(sseFrame{echo: strings.TrimSpace(line[len(sseEchoPrefix):])})
				continue
			}
			if strings.HasPrefix(line, "data:") {
				dataParts = append(dataParts, strings.TrimSpace(line[5:]))
			}
		}
		if len(dataParts) == 0 {
			return
		}
		joined := strings.Join(dataParts, "\n")
		var evt GatewayEvent
		if err := json.Unmarshal([]byte(joined), &evt); err != nil || strings.TrimSpace(evt.Channel) == "" {
			obsDebug("sse", "ignoring unparseable gateway event frame", slog.Int("bytes", len(joined)))
			return
		}
		onFrame(sseFrame{event: &evt})
	}

	for {
		remaining := maxSSEEventBytes - blockBytes
		if remaining < 0 {
			return errSSEEventTooLarge
		}
		// Allow 2 extra bytes so an event at the exact 32 MiB limit can still read its terminating blank line (\n or \r\n); non-empty lines remain capped at maxSSEEventBytes.
		line, n, err := readBoundedSSELine(br, remaining+2)
		if n > 0 && onActivity != nil {
			onActivity()
		}
		if errors.Is(err, errSSEEventTooLarge) {
			return err
		}
		if len(line) > 0 {
			trimmed := strings.TrimRight(line, "\r\n")
			if trimmed == "" {
				flushBlock()
			} else {
				blockBytes += n
				if blockBytes > maxSSEEventBytes {
					return errSSEEventTooLarge
				}
				blockLines = append(blockLines, trimmed)
			}
		}
		if err != nil {
			flushBlock()
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

type transcriptBuffer struct {
	entries []map[string]any
}

func (tb *transcriptBuffer) mergeSnapshot(entries []map[string]any) {
	if len(tb.entries) == 0 {
		cp := make([]map[string]any, 0, len(entries))
		for _, e := range entries {
			if e != nil {
				cp = append(cp, e)
			}
		}
		sortEntriesBySeq(cp)
		tb.entries = cp
		return
	}
	for _, e := range entries {
		tb.upsert(e)
	}
}

func (tb *transcriptBuffer) upsert(entry map[string]any) {
	if entry == nil {
		return
	}
	id := strVal(entry["id"])
	if id != "" {
		for i, existing := range tb.entries {
			if strVal(existing["id"]) == id {
				tb.entries[i] = entry
				sortEntriesBySeq(tb.entries)
				return
			}
		}
	}
	nonce := strVal(entry["clientNonce"])
	if nonce != "" && strVal(entry["kind"]) == "message" {
		for i, existing := range tb.entries {
			if strVal(existing["kind"]) == "message" && strVal(existing["clientNonce"]) == nonce {
				tb.entries[i] = entry
				sortEntriesBySeq(tb.entries)
				return
			}
		}
	}
	tb.entries = append(tb.entries, entry)
	sortEntriesBySeq(tb.entries)
}

func (tb *transcriptBuffer) clear() {
	tb.entries = nil
}

func (tb *transcriptBuffer) remove(id string, seq int64) {
	if len(tb.entries) == 0 {
		return
	}
	out := tb.entries[:0]
	for _, existing := range tb.entries {
		if id != "" && strVal(existing["id"]) == id {
			continue
		}
		if id == "" && seq > 0 && int64Val(existing["seq"]) == seq {
			continue
		}
		out = append(out, existing)
	}
	tb.entries = out
}

func isEntriesSortedBySeq(entries []map[string]any) bool {
	if len(entries) <= 1 {
		return true
	}
	seenNonPositive := false
	var prevPos int64
	hasPrevPos := false
	for _, e := range entries {
		s := int64Val(e["seq"])
		if s <= 0 {
			seenNonPositive = true
			continue
		}
		if seenNonPositive {
			return false
		}
		if hasPrevPos && s < prevPos {
			return false
		}
		prevPos = s
		hasPrevPos = true
	}
	return true
}

func sortEntriesBySeq(entries []map[string]any) {
	if isEntriesSortedBySeq(entries) {
		return
	}
	sort.SliceStable(entries, func(i, j int) bool {
		si := int64Val(entries[i]["seq"])
		sj := int64Val(entries[j]["seq"])
		if si <= 0 && sj <= 0 {
			return false
		}
		if si <= 0 {
			return false
		}
		if sj <= 0 {
			return true
		}
		return si < sj
	})
}

func resolveTranscriptEventAgentID(payload map[string]any, streamActiveAgentID string) string {
	if ordered, ok := payload["ordered"].(map[string]any); ok {
		rk := strVal(ordered["replicaKey"])
		for _, prefix := range []string{"transcript:", "agent-transcript:"} {
			if strings.HasPrefix(rk, prefix) {
				if id := strings.TrimSpace(rk[len(prefix):]); id != "" {
					return id
				}
			}
		}
	}
	if strVal(payload["type"]) == "snapshot" {
		if id := strVal(payload["activeAgentId"]); id != "" {
			return id
		}
	}
	if id := strVal(payload["agentId"]); id != "" {
		return id
	}
	if id := strVal(payload["activeAgentId"]); id != "" {
		return id
	}
	return streamActiveAgentID
}

// TurnAnchor defines the starting transcript position when waiting for a turn:
// 1. ClientNonce set: start from that user message's seq (send --wait, wait --nonce).
// 2. HasAfterSeq true: start after AfterSeq (reply/allow/deny --wait, collecting only post-card entries).
// 3. Neither set (plain grokbot wait): infer the latest user message or handled card seq from the initial transcript.
type TurnAnchor struct {
	ClientNonce         string
	HasAfterSeq         bool
	AfterSeq            int64
	IgnoreCardEntryID   string
	BaselineSnapshotSeq int64
	RequireContinuation bool
}

type TurnBackendObserver struct {
	Cfg          Config
	Client       *http.Client
	StreamClient *http.Client
	Sess         *Session
	PreOpened    *backendWatchStream
}

func (o *TurnBackendObserver) backendArgs() (Config, *http.Client, *Session) {
	if o == nil {
		return Config{}, nil, nil
	}
	return o.Cfg, o.Client, o.Sess
}

func (o *TurnBackendObserver) latestEntries(ctx context.Context, gwClient *http.Client, box *BoxInfo, agent map[string]any, limit int) ([]map[string]any, error) {
	bCfg, bClient, bSess := o.backendArgs()
	return latestEntriesForTarget(ctx, bCfg, bClient, bSess, gwClient, box, agent, limit)
}

func isMainSessionID(sessionID string) bool {
	return sessionID == ""
}

func isGroupSessionID(sessionID string) bool {
	const groupPrefix = "group:"
	return len(sessionID) > len(groupPrefix) && strings.HasPrefix(sessionID, groupPrefix)
}

type turnWatchState struct {
	agentID             string
	anchor              TurnAnchor
	current             map[string]any
	buf                 transcriptBuffer
	streamActiveAgentID string
	sawAnchor           bool
	sawRun              bool
	sawTranscriptStream bool
	hasCursorGap        bool
	inferredAnchor      bool
	anchorCleared       bool
	turnFailed          bool
	turnFailureSummary  string
	cursors             map[string]watchCursor
	liveSessions        map[string]sessionLiveState

	startedAt         time.Time
	watchMode         string
	gwEventCount      int
	backendFrameCount int
	syncPollCount     int
	statusSyncCount   int
	reconnectCount    int
}

func (st *turnWatchState) hasNonGroupLiveSessions() bool {
	for sid := range st.liveSessions {
		if !isGroupSessionID(sid) {
			return true
		}
	}
	return false
}

func (st *turnWatchState) upsertLiveSession(live map[string]any) bool {
	if live == nil {
		return false
	}
	sid := strVal(live["sessionId"])
	entry := parseSessionLiveState(live)
	if prev, ok := st.liveSessions[sid]; ok {
		if entry.updatedAtMs > 0 && prev.updatedAtMs > 0 && entry.updatedAtMs < prev.updatedAtMs {
			return false
		}
		if entry.updatedAtMs == 0 {
			entry.updatedAtMs = prev.updatedAtMs
		}
	}
	if st.liveSessions == nil {
		st.liveSessions = map[string]sessionLiveState{}
	}
	st.liveSessions[sid] = entry
	return true
}

func (st *turnWatchState) applyAggregatedLiveSessions() {
	if st.current == nil {
		return
	}
	if len(st.liveSessions) == 0 {
		st.current["isRunning"] = false
		st.current["isRunningTurn"] = false
		st.current["isComposingMessage"] = false
		st.current["awaitingUserResponse"] = nil
		delete(st.current, "lastTurnSettlement")
		return
	}
	keys := make([]string, 0, len(st.liveSessions))
	for sid := range st.liveSessions {
		keys = append(keys, sid)
	}
	slices.Sort(keys)

	var (
		hasFirstRunning bool
		anyRunning      bool
		anyRunningTurn  bool
		composing       bool
		aggAwaiting     map[string]any
		bestSettlement  map[string]any
		bestSettledAtMs int64
	)
	for _, sid := range keys {
		if isGroupSessionID(sid) {
			continue
		}
		s := st.liveSessions[sid]
		if s.isRunning {
			if !hasFirstRunning {
				hasFirstRunning = true
				composing = s.isComposingMessage
			}
			anyRunning = true
			anyRunningTurn = anyRunningTurn || s.isRunningTurn
		}
		if aggAwaiting == nil && s.awaiting != nil {
			aggAwaiting = s.awaiting
		}
		if s.settlement != nil && (bestSettlement == nil || s.settledAtMs > bestSettledAtMs) {
			bestSettlement = s.settlement
			bestSettledAtMs = s.settledAtMs
		}
	}

	st.current["isRunning"] = anyRunning
	st.current["isRunningTurn"] = anyRunningTurn
	st.current["isComposingMessage"] = composing
	if aggAwaiting != nil {
		st.current["awaitingUserResponse"] = aggAwaiting
	} else {
		st.current["awaitingUserResponse"] = nil
	}
	if !anyRunning && bestSettlement != nil {
		st.current["lastTurnSettlement"] = bestSettlement
	} else {
		delete(st.current, "lastTurnSettlement")
	}
}

func (st *turnWatchState) snapshotStats() TurnWatchStats {
	var waitMs int64
	if !st.startedAt.IsZero() {
		waitMs = max(0, time.Since(st.startedAt).Milliseconds())
	}
	mode := st.watchMode
	if mode == "" {
		mode = "poll-only"
	}
	return TurnWatchStats{
		WatchMode:       mode,
		SawAnchor:       st.sawAnchor,
		SawRun:          st.sawRun,
		IsBusy:          st.isBusy(),
		AwaitingUser:    st.isAwaitingUser(),
		HasCursorGap:    st.hasCursorGap,
		BufferedEntries: len(st.buf.entries),
		GatewayEvents:   st.gwEventCount,
		BackendFrames:   st.backendFrameCount,
		SyncPolls:       st.syncPollCount,
		StatusSyncs:     st.statusSyncCount,
		Reconnects:      st.reconnectCount,
		WaitMs:          waitMs,
	}
}

func (st *turnWatchState) recordCursor(agentID string, gen int, updatedSeq uint64) {
	if agentID == "" {
		return
	}
	if st.cursors == nil {
		st.cursors = map[string]watchCursor{}
	}
	cur := st.cursors[agentID]
	if gen > 0 && gen != cur.Generation {
		cur.Generation = gen
		cur.AfterUpdatedSeq = 0
	}
	if updatedSeq > cur.AfterUpdatedSeq {
		cur.AfterUpdatedSeq = updatedSeq
	}
	st.cursors[agentID] = cur
}

func (st *turnWatchState) inferDefaultAnchorIfNeeded() {
	if st.anchor.ClientNonce != "" || st.anchor.HasAfterSeq {
		return
	}
	var baselineSeq int64
	found := false
	for _, entry := range st.buf.entries {
		seq := int64Val(entry["seq"])
		kind := strVal(entry["kind"])
		if (kind == "message" || kind == "user-attachment") && entry["toAgent"] == nil && (kind == "user-attachment" || strVal(entry["role"]) == "user" || strVal(entry["clientNonce"]) != "" || entry["fromAgent"] != nil) {
			if !found || seq >= baselineSeq {
				baselineSeq = seq
				found = true
			}
			continue
		}
		if kind == "send-message" && isResolvedCardEntry(entry) {
			if !found || seq >= baselineSeq {
				baselineSeq = seq
				found = true
			}
		}
	}
	st.anchor.HasAfterSeq = true
	st.inferredAnchor = true
	st.anchorCleared = false
	if found {
		st.anchor.AfterSeq = baselineSeq
	} else {
		st.anchor.AfterSeq = 0
	}
}

func (st *turnWatchState) clearAnchorForReset() {
	if st.inferredAnchor {
		st.anchor.HasAfterSeq = false
		st.anchor.AfterSeq = 0
		st.inferredAnchor = false
		return
	}
	if st.anchor.HasAfterSeq {
		st.anchorCleared = true
	}
}

func (st *turnWatchState) resetOnConversationCleared() {
	st.buf.clear()
	st.sawAnchor = false
	st.sawRun = false
	st.turnFailed = false
	st.turnFailureSummary = ""
	st.sawTranscriptStream = false
	st.hasCursorGap = false
	st.clearAnchorForReset()
}

func (st *turnWatchState) resetOnCursorTooOld() {
	st.buf.clear()
	st.sawAnchor = false
	st.sawTranscriptStream = false
	st.hasCursorGap = true
	if st.inferredAnchor {
		st.anchor.HasAfterSeq = false
		st.anchor.AfterSeq = 0
		st.inferredAnchor = false
	}
}

func isResolvedCardEntry(entry map[string]any) bool {
	_, _, state := classifyCardEntry(entry)
	return state == cardStateResolved
}

func (st *turnWatchState) applyAgent(agent map[string]any) bool {
	if agent == nil {
		return false
	}
	id := strVal(agent["id"])
	if id != st.agentID {
		return false
	}
	wasServerHosted := isServerHosted(st.current)
	prevHarness := strVal(st.current["harness"])
	prevServerID := strVal(st.current["serverId"])
	prevRunning := boolVal(st.current["isRunning"])
	prevRunningTurn := boolVal(st.current["isRunningTurn"])
	prevComposing := boolVal(st.current["isComposingMessage"])
	prevAwaiting := st.current["awaitingUserResponse"]
	prevSettlement := st.current["lastTurnSettlement"]

	st.current = agent
	if prevHarness != "" && strVal(st.current["harness"]) == "" {
		st.current["harness"] = prevHarness
	}
	if prevServerID != "" && strVal(st.current["serverId"]) == "" {
		st.current["serverId"] = prevServerID
	}
	// Backend streams own running and settlement state for server-hosted Temporal sessions; do not let gateway snapshots overwrite them.
	if wasServerHosted {
		if (prevRunning || prevRunningTurn || prevComposing) && !boolVal(st.current["isRunning"]) && !boolVal(st.current["isRunningTurn"]) {
			st.current["isRunning"] = prevRunning
			st.current["isRunningTurn"] = prevRunningTurn
			st.current["isComposingMessage"] = prevComposing
		}
		if prevAwaiting != nil && prevAwaiting != false && (st.current["awaitingUserResponse"] == nil || st.current["awaitingUserResponse"] == false) {
			st.current["awaitingUserResponse"] = prevAwaiting
		}
		if prevSettlement != nil && st.current["lastTurnSettlement"] == nil {
			st.current["lastTurnSettlement"] = prevSettlement
		}
	}
	if st.isBusy() {
		st.sawRun = true
	}
	return true
}

func (st *turnWatchState) applyEvent(evt GatewayEvent) (relevant bool, needsTailSync bool) {
	payload := evt.Payload
	if payload == nil {
		return false, false
	}
	switch evt.Channel {
	case "agents":
		if active := strVal(payload["activeAgentId"]); active != "" {
			st.streamActiveAgentID = active
		}
		for _, a := range asAgents(payload) {
			if st.applyAgent(a) {
				relevant = true
			}
		}
		if relevant && !st.isBusy() && (st.sawRun || st.isAwaitingUser()) && !st.sawTranscriptStream {
			needsTailSync = true
		}
		return relevant, needsTailSync

	case "agent-upserted":
		if active := strVal(payload["activeAgentId"]); active != "" {
			st.streamActiveAgentID = active
		}
		agent, _ := payload["agent"].(map[string]any)
		if st.applyAgent(agent) {
			relevant = true
			if !st.isBusy() && (st.sawRun || st.isAwaitingUser()) && !st.sawTranscriptStream {
				needsTailSync = true
			}
		}
		return relevant, needsTailSync

	case "agent-activity":
		id := strings.TrimSpace(strVal(payload["agentId"]))
		if id != st.agentID || st.current == nil {
			return false, false
		}
		target := st.current
		if live, ok := payload["live"].(map[string]any); ok && live != nil {
			applyLiveStateToAgent(target, live)
		} else if payload["live"] == nil {
			target["isRunning"] = false
			target["isRunningTurn"] = false
			target["isComposingMessage"] = false
		}
		if client, ok := payload["client"].(map[string]any); ok && client != nil {
			applyClientStateToAgent(target, client)
		}
		if st.isBusy() {
			st.sawRun = true
		} else if (st.sawRun || st.isAwaitingUser()) && !st.sawTranscriptStream {
			needsTailSync = true
		}
		return true, needsTailSync

	case "transcript":
		targetID := resolveTranscriptEventAgentID(payload, st.streamActiveAgentID)
		if targetID != st.agentID {
			return false, false
		}
		evtType := strVal(payload["type"])
		switch evtType {
		case "snapshot":
			st.sawTranscriptStream = true
			st.buf.mergeSnapshot(transcriptEntries(payload))
		case "appended":
			st.sawTranscriptStream = true
			if entry, ok := payload["entry"].(map[string]any); ok {
				st.buf.upsert(entry)
			}
		case "updated":
			st.sawTranscriptStream = true
			if entry, ok := payload["entry"].(map[string]any); ok {
				st.buf.upsert(entry)
			} else if after, ok := payload["after"].(map[string]any); ok {
				st.buf.upsert(after)
			}
		case "removed":
			st.sawTranscriptStream = true
			st.buf.remove(strVal(payload["id"]), int64Val(payload["seq"]))
		case "cleared":
			st.resetOnConversationCleared()
		default:
			obsDebug("turn", "ignoring unknown gateway message event type", slog.String("agentId", st.agentID), slog.String("type", evtType))
			return false, false
		}
		return true, false
	}
	return false, false
}

func (st *turnWatchState) applyBackendFrame(ctx context.Context, bObs *TurnBackendObserver, frame map[string]any) (relevant bool, needsStatusSync bool) {
	if frame == nil {
		return false, false
	}
	if rows, ok := frame["rows"].(map[string]any); ok && rows != nil {
		rowAgentID := strings.TrimSpace(strVal(rows["agentId"]))
		if rowAgentID != st.agentID || !isMainSessionID(strVal(rows["sessionId"])) {
			return false, false
		}
		gen := intVal(rows["generation"])
		rawEntries := toMapSlice(rows["entries"])
		deletes := toMapSlice(rows["deletes"])
		var maxUpdatedSeq uint64
		for _, r := range rawEntries {
			if u := uint64Val(r["updatedSeq"]); u > maxUpdatedSeq {
				maxUpdatedSeq = u
			}
		}
		for _, d := range deletes {
			if u := uint64Val(d["updatedSeq"]); u > maxUpdatedSeq {
				maxUpdatedSeq = u
			}
		}
		st.recordCursor(rowAgentID, gen, maxUpdatedSeq)
		st.sawTranscriptStream = true
		if len(rawEntries) > 0 {
			bCfg, bClient, bSess := bObs.backendArgs()
			decoded := decodeServerTranscriptRows(ctx, bCfg, bClient, bSess, st.agentID, gen, rawEntries)
			if len(decoded) < len(rawEntries) {
				st.hasCursorGap = true
				obsDebug("turn", "some backend stream entries failed to decode, will resync transcript on reconnect",
					slog.String("agentId", st.agentID),
					slog.Int("raw", len(rawEntries)),
					slog.Int("decoded", len(decoded)),
				)
			}
			for _, e := range decoded {
				st.buf.upsert(e)
			}
		}
		for _, del := range deletes {
			st.buf.remove(strVal(del["entryId"]), int64Val(del["seq"]))
		}
		return true, false
	}

	if cleared, ok := frame["cleared"].(map[string]any); ok && cleared != nil {
		clearedID := strings.TrimSpace(strVal(cleared["agentId"]))
		if clearedID != st.agentID || !isMainSessionID(strVal(cleared["sessionId"])) {
			return false, false
		}
		newGen := intVal(cleared["newGeneration"])
		if st.cursors == nil {
			st.cursors = map[string]watchCursor{}
		}
		st.cursors[clearedID] = watchCursor{Generation: newGen, AfterUpdatedSeq: 0}
		st.resetOnConversationCleared()
		obsDebug("turn", "conversation cleared, reset local transcript buffer", slog.String("agentId", clearedID), slog.Int("newGeneration", newGen))
		return true, false
	}

	if tooOld, ok := frame["cursorTooOld"].(map[string]any); ok && tooOld != nil {
		id := strings.TrimSpace(strVal(tooOld["agentId"]))
		if id != st.agentID || !isMainSessionID(strVal(tooOld["sessionId"])) {
			return false, false
		}
		gen := intVal(tooOld["generation"])
		if st.cursors == nil {
			st.cursors = map[string]watchCursor{}
		}
		st.cursors[id] = watchCursor{Generation: gen, AfterUpdatedSeq: 0}
		st.resetOnCursorTooOld()
		obsDebug("turn", "backend stream cursor expired, preparing resync", slog.String("agentId", id), slog.Int("generation", gen))
		return true, true
	}

	if agState, ok := frame["agentState"].(map[string]any); ok && agState != nil {
		isSnapshot := boolVal(agState["snapshot"])
		liveItems := toMapSlice(agState["live"])
		var seenSessions map[string]bool
		if isSnapshot {
			seenSessions = map[string]bool{}
			for _, live := range liveItems {
				if strings.TrimSpace(strVal(live["agentId"])) == st.agentID {
					seenSessions[strVal(live["sessionId"])] = true
				}
			}
			for sid := range st.liveSessions {
				if !seenSessions[sid] {
					delete(st.liveSessions, sid)
					relevant = true
				}
			}
			if len(seenSessions) == 0 {
				relevant = true
			}
		}
		liveChanged := relevant
		for _, live := range liveItems {
			id := strings.TrimSpace(strVal(live["agentId"]))
			if id == st.agentID && st.upsertLiveSession(live) {
				liveChanged = true
				relevant = true
			}
		}
		if liveChanged {
			st.applyAggregatedLiveSessions()
		}
		for _, client := range toMapSlice(agState["client"]) {
			if strings.TrimSpace(strVal(client["agentId"])) == st.agentID {
				applyClientStateToAgent(st.current, client)
				relevant = true
			}
		}
		if relevant && st.isBusy() {
			st.sawRun = true
		}
		return relevant, false
	}

	if changed, ok := frame["agentStateChanged"].(map[string]any); ok && changed != nil {
		if strings.TrimSpace(strVal(changed["agentId"])) == st.agentID {
			return true, true
		}
		return false, false
	}

	if failed, ok := frame["turnFailed"].(map[string]any); ok && failed != nil {
		id := strings.TrimSpace(strVal(failed["agentId"]))
		if id == st.agentID && isMainSessionID(strVal(failed["sessionId"])) {
			summary := firstNonEmpty(strings.TrimSpace(strVal(failed["summary"])), strings.TrimSpace(strVal(failed["code"])))
			delete(st.liveSessions, "")
			if st.hasNonGroupLiveSessions() {
				st.applyAggregatedLiveSessions()
			} else {
				st.current["isRunning"] = false
				st.current["isRunningTurn"] = false
				st.current["isComposingMessage"] = false
			}
			if summary != "" {
				st.turnFailureSummary = summary
			}
			st.turnFailed = true
			st.sawRun = true
			obsDebug("turn", "backend reported turn failure", slog.String("agentId", id), slog.String("summary", summary))
			return true, false
		}
	}

	if rosterChanged, ok := frame["rosterChanged"].(map[string]any); ok && rosterChanged != nil {
		if rawAg, ok2 := rosterChanged["agent"].(map[string]any); ok2 && rawAg != nil {
			if norm := normalizeBackendAgent(rawAg); norm != nil && strVal(norm["id"]) == st.agentID {
				mergeAgentRecord(st.current, norm)
				return true, false
			}
		}
	}

	return false, false
}

func (st *turnWatchState) isBusy() bool {
	return boolVal(st.current["isRunning"]) || boolVal(st.current["isRunningTurn"]) || boolVal(st.current["isComposingMessage"])
}

func (st *turnWatchState) isAwaitingUser() bool {
	return st.current["awaitingUserResponse"] != nil && st.current["awaitingUserResponse"] != false
}

func (st *turnWatchState) entriesAfterAnchor() (anchored bool, after []map[string]any) {
	if st.anchor.ClientNonce != "" {
		var userEntry map[string]any
		for _, entry := range st.buf.entries {
			kind := strVal(entry["kind"])
			if (kind == "message" || kind == "user-attachment") && strVal(entry["clientNonce"]) == st.anchor.ClientNonce {
				if userEntry == nil || int64Val(entry["seq"]) >= int64Val(userEntry["seq"]) {
					userEntry = entry
				}
			}
		}
		if userEntry == nil {
			return st.sawAnchor, nil
		}
		userSeq := int64Val(userEntry["seq"])
		if userSeq <= 0 {
			return st.sawAnchor, nil
		}
		st.sawAnchor = true
		for _, entry := range st.buf.entries {
			if int64Val(entry["seq"]) > userSeq {
				after = append(after, entry)
			}
		}
		return true, after
	}

	if st.anchor.HasAfterSeq {
		if st.anchorCleared || (st.hasCursorGap && len(st.buf.entries) == 0) {
			return false, nil
		}
		st.sawAnchor = true
		for _, entry := range st.buf.entries {
			if int64Val(entry["seq"]) > st.anchor.AfterSeq {
				after = append(after, entry)
			}
		}
		return true, after
	}
	return false, nil
}

func isBotReplyEntry(entry map[string]any) bool {
	if strVal(entry["kind"]) == "message" && entry["toAgent"] != nil && strings.TrimSpace(strVal(entry["content"])) != "" {
		return true
	}
	if strVal(entry["kind"]) != "send-message" {
		return false
	}
	msg, _ := entry["message"].(map[string]any)
	switch strVal(msg["type"]) {
	case "text":
		return strings.TrimSpace(strVal(msg["content"])) != ""
	case "attachment", "visualization":
		return true
	default:
		return false
	}
}

func hasAnyBotReply(entries []map[string]any) bool {
	return slices.ContainsFunc(entries, isBotReplyEntry)
}

func (st *turnWatchState) filterPendingBlocks(entries []map[string]any) []PendingCard {
	raw := pendingCards(entries, st.agentID)
	if st.anchor.IgnoreCardEntryID == "" {
		return raw
	}
	filtered := make([]PendingCard, 0, len(raw))
	for _, card := range raw {
		if card.EntryID != st.anchor.IgnoreCardEntryID {
			filtered = append(filtered, card)
		}
	}
	return filtered
}

func desktopFallbackBlock(agent map[string]any, agentID string) (PendingCard, bool) {
	waiting := agent["awaitingUserResponse"]
	if waiting == nil || waiting == false {
		return PendingCard{}, false
	}
	action := ""
	detail := i18n.T("card_desktop_fallback_detail")
	if wm, ok := waiting.(map[string]any); ok {
		action = strings.TrimSpace(strVal(wm["tabId"]))
		if reason := formatAwaitingReason(wm); reason != "" {
			detail = reason
		}
	}
	return PendingCard{
		Kind:    "desktop",
		EntryID: strVal(agent["newestEntryId"]),
		AgentID: agentID,
		Action:  action,
		Detail:  detail,
	}, true
}

func (st *turnWatchState) hasServerAdvanced(afterCount int) bool {
	if !st.anchor.RequireContinuation || st.sawRun || afterCount > 0 {
		return true
	}
	if st.anchor.BaselineSnapshotSeq > 0 && int64Val(st.current["snapshotSeq"]) > st.anchor.BaselineSnapshotSeq {
		return true
	}
	return false
}

func (st *turnWatchState) hasSettledAnchorNonce() (settled bool, isErr bool) {
	if st.anchor.ClientNonce == "" {
		return false, false
	}
	settlement, ok := st.current["lastTurnSettlement"].(map[string]any)
	if !ok || len(settlement) == 0 {
		return false, false
	}
	nonce := firstNonEmpty(strings.TrimSpace(strVal(settlement["clientNonce"])), strings.TrimSpace(strVal(settlement["turnId"])))
	if nonce != st.anchor.ClientNonce {
		return false, false
	}
	outcome := strings.ToLower(strings.TrimSpace(strVal(settlement["outcome"])))
	if outcome == "" {
		return false, false
	}
	if outcome == "error" {
		if st.turnFailureSummary == "" {
			st.turnFailureSummary = i18n.T("turn_failure_default")
		}
		return true, true
	}
	return true, false
}

func (st *turnWatchState) hasMissingNewestEntry() bool {
	newestID := strings.TrimSpace(strVal(st.current["newestEntryId"]))
	if newestID == "" {
		return false
	}
	for _, e := range st.buf.entries {
		if strVal(e["id"]) == newestID {
			return false
		}
	}
	return true
}

func (st *turnWatchState) evaluate() (done bool, res TurnResult) {
	wasAnchored := st.sawAnchor
	anchored, after := st.entriesAfterAnchor()
	if !anchored {
		return false, TurnResult{}
	}
	if !wasAnchored {
		obsDebug("turn", "located turn start anchor",
			slog.String("agentId", st.agentID),
			slog.Int("afterEntries", len(after)),
		)
	}

	blocks := st.filterPendingBlocks(after)
	if len(blocks) > 0 {
		return true, TurnResult{
			State:          "needs-you",
			Entries:        nonNilEntries(after),
			Blocks:         blocks,
			Agent:          st.current,
			FailureSummary: st.turnFailureSummary,
			Stats:          st.snapshotStats(),
		}
	}

	if st.isAwaitingUser() && st.hasServerAdvanced(len(after)) {
		if fb, ok := desktopFallbackBlock(st.current, st.agentID); ok {
			return true, TurnResult{
				State:          "needs-you",
				Entries:        nonNilEntries(after),
				Blocks:         []PendingCard{fb},
				Agent:          st.current,
				FailureSummary: st.turnFailureSummary,
				Stats:          st.snapshotStats(),
			}
		}
	}

	hasReply := hasAnyBotReply(after)
	settledNonce, settledErr := st.hasSettledAnchorNonce()

	if !st.isBusy() && (st.sawRun || hasReply || st.turnFailed || settledNonce) {
		state := "done"
		if st.turnFailed || settledErr {
			state = "error"
		}
		return true, TurnResult{
			State:          state,
			Entries:        nonNilEntries(after),
			Blocks:         []PendingCard{},
			Agent:          st.current,
			FailureSummary: st.turnFailureSummary,
			Stats:          st.snapshotStats(),
		}
	}
	return false, TurnResult{}
}

func (st *turnWatchState) timeoutResult() TurnResult {
	anchored, after := st.entriesAfterAnchor()
	if !anchored {
		after = st.buf.entries
	}
	blocks := st.filterPendingBlocks(after)
	if len(blocks) == 0 && st.isAwaitingUser() {
		if fb, ok := desktopFallbackBlock(st.current, st.agentID); ok {
			blocks = []PendingCard{fb}
		}
	}
	return TurnResult{
		State:          "timeout",
		Entries:        nonNilEntries(after),
		Blocks:         blocks,
		Agent:          st.current,
		FailureSummary: st.turnFailureSummary,
		Stats:          st.snapshotStats(),
	}
}

func fetchBackendStatusesForWatch(ctx context.Context, bObs *TurnBackendObserver, agentID string) (map[string]any, error) {
	if bObs == nil || bObs.Client == nil || bObs.Sess == nil {
		return nil, nil
	}
	return backendCall(ctx, bObs.Cfg, bObs.Client, bObs.Sess, "ListGrokBotAgentStatuses", map[string]any{
		"agentIds": []string{agentID},
	})
}

func applyBackendStatusesForWatch(st *turnWatchState, resp map[string]any) {
	if resp == nil {
		return
	}
	for _, item := range toMapSlice(resp["statuses"]) {
		if strings.TrimSpace(strVal(item["agentId"])) != st.agentID {
			continue
		}
		if live, ok := item["live"].(map[string]any); ok && live != nil {
			st.upsertLiveSession(live)
			st.applyAggregatedLiveSessions()
			if boolVal(item["isRunning"]) && !isGroupSessionID(strVal(live["sessionId"])) && !boolVal(st.current["isRunning"]) {
				st.current["isRunning"] = true
				st.current["isRunningTurn"] = true
			}
			if client, ok := item["client"].(map[string]any); ok && client != nil {
				applyClientStateToAgent(st.current, client)
			}
		} else if !boolVal(item["isRunning"]) {
			clear(st.liveSessions)
			applyBackendStatusToAgent(st.current, item)
		} else if st.hasNonGroupLiveSessions() {
			st.applyAggregatedLiveSessions()
			if !boolVal(st.current["isRunning"]) {
				st.current["isRunning"] = true
				st.current["isRunningTurn"] = true
			}
			if client, ok := item["client"].(map[string]any); ok && client != nil {
				applyClientStateToAgent(st.current, client)
			}
		} else {
			applyBackendStatusToAgent(st.current, item)
		}
	}
	if st.isBusy() {
		st.sawRun = true
	}
}

func syncBackendStatusesForWatch(ctx context.Context, bObs *TurnBackendObserver, st *turnWatchState) error {
	st.statusSyncCount++
	resp, err := fetchBackendStatusesForWatch(ctx, bObs, st.agentID)
	if err != nil {
		return err
	}
	applyBackendStatusesForWatch(st, resp)
	return nil
}

func (st *turnWatchState) syncLimit() int {
	return max(100, len(st.buf.entries)+30)
}

func syncSnapshotOnce(ctx context.Context, gwClient *http.Client, box *BoxInfo, st *turnWatchState, bObs *TurnBackendObserver) error {
	st.syncPollCount++
	hasGateway := gwClient != nil && box != nil && strings.TrimSpace(box.GatewayURL) != ""
	serverHosted := isServerHosted(st.current)
	hasBackend := bObs != nil && bObs.Client != nil && bObs.Sess != nil && strings.TrimSpace(bObs.Cfg.BackendURL) != ""

	if serverHosted && !hasGateway && hasBackend {
		agentID := st.agentID
		agentSnap := maps.Clone(st.current)
		limit := st.syncLimit()
		var (
			statusResp map[string]any
			sErr       error
			entries    []map[string]any
			eErr       error
			wg         sync.WaitGroup
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			statusResp, sErr = fetchBackendStatusesForWatch(ctx, bObs, agentID)
		}()
		go func() {
			defer wg.Done()
			entries, eErr = bObs.latestEntries(ctx, gwClient, box, agentSnap, limit)
		}()
		wg.Wait()
		if sErr == nil {
			applyBackendStatusesForWatch(st, statusResp)
		}
		if isAuthError(sErr) {
			return sErr
		}
		if eErr != nil {
			if isAuthError(eErr) {
				return eErr
			}
			if sErr != nil {
				return sErr
			}
			return eErr
		}
		st.buf.mergeSnapshot(entries)
		st.hasCursorGap = false
		st.inferDefaultAnchorIfNeeded()
		return nil
	}

	var firstErr error

	if hasGateway && (!serverHosted || bObs == nil || bObs.Client == nil || bObs.Sess == nil) {
		rawRoster, err := gatewayCall(ctx, gwClient, box, "listAgents", map[string]any{}, false)
		if err == nil {
			for _, item := range asAgents(rawRoster) {
				st.applyAgent(item)
			}
		} else {
			firstErr = err
		}
	}

	if bObs != nil && bObs.Client != nil && bObs.Sess != nil && (serverHosted || !hasGateway || firstErr != nil) {
		if statusResp, sErr := fetchBackendStatusesForWatch(ctx, bObs, st.agentID); sErr != nil {
			if isAuthError(sErr) {
				return sErr
			}
			if firstErr == nil {
				firstErr = sErr
			}
		} else {
			applyBackendStatusesForWatch(st, statusResp)
		}
	}

	entries, err := bObs.latestEntries(ctx, gwClient, box, st.current, st.syncLimit())
	if err != nil {
		if isAuthError(err) {
			return err
		}
		if firstErr != nil {
			return firstErr
		}
		return err
	}
	st.buf.mergeSnapshot(entries)
	st.hasCursorGap = false
	st.inferDefaultAnchorIfNeeded()
	return nil
}

type turnWatcher struct {
	waitCtx         context.Context
	sseClient       *http.Client
	gwClient        *http.Client
	box             *BoxInfo
	syncBox         *BoxInfo
	bObs            *TurnBackendObserver
	st              *turnWatchState
	useBackendWatch bool
	hasGateway      bool
	stream          *gatewayEventStream
	bStream         *backendWatchStream
	backoff         time.Duration
}

func newTurnWatcher(
	waitCtx context.Context,
	sseClient *http.Client,
	gwClient *http.Client,
	box *BoxInfo,
	agent map[string]any,
	anchor TurnAnchor,
	preOpened *gatewayEventStream,
	bObs *TurnBackendObserver,
) *turnWatcher {
	st := &turnWatchState{
		agentID:   strVal(agent["id"]),
		anchor:    anchor,
		current:   agent,
		startedAt: time.Now(),
	}
	if !anchor.RequireContinuation {
		st.applyAgent(agent)
	}

	if preOpened != nil {
	drainGatewayLoop:
		for {
			select {
			case evt, ok := <-preOpened.events:
				if !ok {
					preOpened.Close()
					preOpened = nil
					break drainGatewayLoop
				}
				st.gwEventCount++
				if relevant, _ := st.applyEvent(evt); relevant {
					preOpened.sawProgress = true
				}
			default:
				break drainGatewayLoop
			}
		}
	}

	var bStream *backendWatchStream
	if bObs != nil && bObs.PreOpened != nil {
		bStream = bObs.PreOpened
		bObs.PreOpened = nil
	drainBackendLoop:
		for {
			select {
			case frame, ok := <-bStream.frames:
				if !ok {
					bStream.Close()
					bStream = nil
					break drainBackendLoop
				}
				st.backendFrameCount++
				if relevant, _ := st.applyBackendFrame(waitCtx, bObs, frame); relevant || (frame != nil && frame["heartbeat"] != nil) {
					bStream.sawProgress = true
				}
			default:
				break drainBackendLoop
			}
		}
	}

	rawHasGateway := sseClient != nil && gwClient != nil && box != nil && strings.TrimSpace(box.GatewayURL) != ""
	canBackendWatch := bObs != nil && bObs.StreamClient != nil && bObs.Sess != nil
	var useBackendWatch, hasGateway bool
	if isServerHosted(st.current) {
		if canBackendWatch {
			useBackendWatch = true
		} else if rawHasGateway {
			hasGateway = true
		}
	} else {
		if rawHasGateway {
			hasGateway = true
		} else if canBackendWatch {
			useBackendWatch = true
		}
	}
	switch {
	case useBackendWatch:
		st.watchMode = "backend-stream"
	case hasGateway:
		st.watchMode = "gateway-sse"
	default:
		st.watchMode = "poll-only"
	}
	if !hasGateway && preOpened != nil {
		preOpened.Close()
		preOpened = nil
	}
	if !useBackendWatch && bStream != nil {
		bStream.Close()
		bStream = nil
	}
	syncBox := box
	if !hasGateway {
		syncBox = nil
	}
	return &turnWatcher{
		waitCtx:         waitCtx,
		sseClient:       sseClient,
		gwClient:        gwClient,
		box:             box,
		syncBox:         syncBox,
		bObs:            bObs,
		st:              st,
		useBackendWatch: useBackendWatch,
		hasGateway:      hasGateway,
		stream:          preOpened,
		bStream:         bStream,
		backoff:         sseReconnectInitial,
	}
}

func (w *turnWatcher) closeStreams() {
	if w.stream != nil {
		w.stream.Close()
		w.stream = nil
	}
	if w.bStream != nil {
		w.bStream.Close()
		w.bStream = nil
	}
}

func (w *turnWatcher) canceledOutcome() (TurnResult, error) {
	if errors.Is(w.waitCtx.Err(), context.DeadlineExceeded) {
		return w.st.timeoutResult(), nil
	}
	return TurnResult{}, w.waitCtx.Err()
}

// confirmDone verifies that a turn is complete before the wait loop returns.
// For Temporal sessions, an idle agentState frame can arrive before the final rows frame while an earlier preamble already set hasAnyBotReply;
// re-syncing state and transcript here prevents returning an incomplete reply when newestEntryId is still missing.
func (w *turnWatcher) confirmDone(candidate TurnResult, alreadySynced, needsTailSync bool) (bool, TurnResult, error) {
	if candidate.State == "needs-you" {
		return true, candidate, nil
	}
	st := w.st
	settledNonce, _ := st.hasSettledAnchorNonce()
	if !alreadySynced && ((!st.sawRun && !st.turnFailed && !settledNonce) || isServerHosted(st.current) || needsTailSync || !hasAnyBotReply(candidate.Entries) || st.hasMissingNewestEntry()) {
		if syncErr := syncSnapshotOnce(w.waitCtx, w.gwClient, w.syncBox, st, w.bObs); syncErr != nil {
			if isAuthError(syncErr) {
				return false, TurnResult{}, syncErr
			}
			if !st.sawRun && !st.turnFailed && !settledNonce {
				return true, candidate, nil
			}
		} else {
			done, res := st.evaluate()
			if !done {
				return false, TurnResult{}, nil
			}
			candidate = res
			if candidate.State == "needs-you" {
				return true, candidate, nil
			}
		}
	}
	if st.hasMissingNewestEntry() && !st.turnFailed && (w.hasGateway || w.useBackendWatch) {
		settlement, _ := st.current["lastTurnSettlement"].(map[string]any)
		if strings.ToLower(strings.TrimSpace(strVal(settlement["outcome"]))) != "cancelled" {
			return false, TurnResult{}, nil
		}
	}
	return true, candidate, nil
}

func (w *turnWatcher) syncAndConfirm(failOnCtxDone bool) (bool, TurnResult, error) {
	if err := syncSnapshotOnce(w.waitCtx, w.gwClient, w.syncBox, w.st, w.bObs); err != nil {
		if isAuthError(err) {
			return false, TurnResult{}, err
		}
		if failOnCtxDone && w.waitCtx.Err() != nil {
			res, cErr := w.canceledOutcome()
			return true, res, cErr
		}
		return false, TurnResult{}, nil
	}
	done, res := w.st.evaluate()
	if !done {
		return false, TurnResult{}, nil
	}
	return w.confirmDone(res, true, false)
}

func (w *turnWatcher) sleepBackoff() (bool, TurnResult, error) {
	w.st.reconnectCount++
	obsDebug("turn", "event stream not ready, sleeping before reconnect",
		slog.String("agentId", w.st.agentID),
		slog.Int("attempt", w.st.reconnectCount),
		slog.Int64("backoffMs", w.backoff.Milliseconds()),
	)
	timer := time.NewTimer(w.backoff)
	defer timer.Stop()
	select {
	case <-w.waitCtx.Done():
		res, err := w.canceledOutcome()
		return true, res, err
	case <-timer.C:
	}
	w.backoff = min(w.backoff*2, sseReconnectMax)
	return false, TurnResult{}, nil
}

func (w *turnWatcher) reconcileBackendReconnect() (bool, TurnResult, error) {
	if !w.st.sawTranscriptStream || w.st.hasCursorGap {
		obsDebug("turn", "backend stream reconnected, fetching full transcript and status",
			slog.String("agentId", w.st.agentID),
			slog.Bool("sawTranscriptStream", w.st.sawTranscriptStream),
			slog.Bool("hasCursorGap", w.st.hasCursorGap),
		)
		return w.syncAndConfirm(false)
	}
	if err := syncBackendStatusesForWatch(w.waitCtx, w.bObs, w.st); err != nil {
		if isAuthError(err) {
			return false, TurnResult{}, err
		}
		obsDebugErr("turn", "failed to refresh status after backend stream reconnect", err, slog.String("agentId", w.st.agentID))
		return false, TurnResult{}, nil
	}
	if done, _ := w.st.evaluate(); done {
		return w.syncAndConfirm(false)
	}
	if !w.st.sawAnchor && !w.st.isBusy() {
		return w.syncAndConfirm(false)
	}
	obsDebug("turn", "refreshed status after backend stream reconnect",
		slog.String("agentId", w.st.agentID),
		slog.Bool("isRunning", w.st.isBusy()),
	)
	return false, TurnResult{}, nil
}

func (w *turnWatcher) ensureConnectedStreams() (bool, TurnResult, error) {
	if w.useBackendWatch && w.bStream == nil {
		openedB, bErr := openBackendWatchStreamWithCursors(w.waitCtx, w.bObs.Cfg, w.bObs.StreamClient, w.bObs.Sess, []string{w.st.agentID}, w.st.cursors)
		if bErr != nil {
			if isAuthError(bErr) {
				return false, TurnResult{}, bErr
			}
			if w.waitCtx.Err() != nil {
				res, cErr := w.canceledOutcome()
				return true, res, cErr
			}
		} else {
			w.bStream = openedB
			if w.st.reconnectCount > 0 {
				if done, res, sErr := w.reconcileBackendReconnect(); done || sErr != nil {
					return done, res, sErr
				}
			}
		}
	}

	if w.hasGateway && w.stream == nil {
		opened, err := openGatewayEventStream(w.waitCtx, w.sseClient, w.gwClient, w.box)
		if err != nil {
			if w.waitCtx.Err() != nil {
				res, cErr := w.canceledOutcome()
				return true, res, cErr
			}
		} else {
			w.stream = opened
			if done, res, sErr := w.syncAndConfirm(false); done || sErr != nil {
				return done, res, sErr
			}
		}
	}
	return false, TurnResult{}, nil
}

func (w *turnWatcher) onGatewayEvent(evt GatewayEvent) (bool, TurnResult, error) {
	w.st.gwEventCount++
	relevant, needsTailSync := w.st.applyEvent(evt)
	if !relevant {
		return false, TurnResult{}, nil
	}
	if w.stream != nil {
		w.stream.sawProgress = true
	}
	if done, res := w.st.evaluate(); done {
		return w.confirmDone(res, false, needsTailSync)
	}
	if needsTailSync {
		entries, tErr := w.bObs.latestEntries(w.waitCtx, w.gwClient, w.syncBox, w.st.current, w.st.syncLimit())
		if tErr != nil {
			if isAuthError(tErr) {
				return false, TurnResult{}, tErr
			}
			return false, TurnResult{}, nil
		}
		w.st.buf.mergeSnapshot(entries)
		if done, res := w.st.evaluate(); done {
			return w.confirmDone(res, !isServerHosted(w.st.current), false)
		}
	}
	return false, TurnResult{}, nil
}

func (w *turnWatcher) onBackendFrame(frame map[string]any) (bool, TurnResult, error) {
	w.st.backendFrameCount++
	relevant, needsStatusSync := w.st.applyBackendFrame(w.waitCtx, w.bObs, frame)
	if !relevant {
		if frame != nil && frame["heartbeat"] != nil && w.bStream != nil {
			w.bStream.sawProgress = true
		}
		return false, TurnResult{}, nil
	}
	if w.bStream != nil {
		w.bStream.sawProgress = true
	}
	if needsStatusSync {
		if sErr := syncBackendStatusesForWatch(w.waitCtx, w.bObs, w.st); sErr != nil {
			if isAuthError(sErr) {
				return false, TurnResult{}, sErr
			}
			if w.waitCtx.Err() == nil {
				obsDebugErr("turn", "failed to refresh backend live status, will retry", sErr, slog.String("agentId", w.st.agentID))
			}
		}
		if (len(w.st.buf.entries) == 0 || w.st.hasCursorGap) && w.bObs != nil {
			if entries, tErr := w.bObs.latestEntries(w.waitCtx, w.gwClient, w.syncBox, w.st.current, w.st.syncLimit()); tErr != nil {
				if isAuthError(tErr) {
					return false, TurnResult{}, tErr
				}
				if w.waitCtx.Err() == nil {
					obsWarn("turn", "failed to fetch transcript snapshot on stream resync, will retry", slog.String("agentId", w.st.agentID), obsErr(tErr))
				}
			} else {
				w.st.buf.mergeSnapshot(entries)
				w.st.hasCursorGap = false
				w.st.inferDefaultAnchorIfNeeded()
			}
		}
	}
	if done, res := w.st.evaluate(); done {
		return w.confirmDone(res, false, false)
	}
	return false, TurnResult{}, nil
}

func (w *turnWatcher) watchActiveStreams() (done bool, streamHealthy bool, res TurnResult, err error) {
	var idleTimer *time.Timer
	var idleC <-chan time.Time
	stopIdleTimer := func() {
		if idleTimer != nil {
			idleTimer.Stop()
			idleTimer = nil
			idleC = nil
		}
	}
	defer stopIdleTimer()

	refreshIdleWatch := func() {
		anchored, _ := w.st.entriesAfterAnchor()
		if (!anchored && !w.st.hasCursorGap) || w.st.isBusy() || w.st.isAwaitingUser() {
			stopIdleTimer()
			return
		}
		if idleTimer == nil {
			idleTimer = time.NewTimer(idleSettleWindow)
			idleC = idleTimer.C
		}
	}
	refreshIdleWatch()

	var gwEvents <-chan GatewayEvent
	if w.stream != nil {
		gwEvents = w.stream.events
	}
	var bFrames <-chan map[string]any
	if w.bStream != nil {
		bFrames = w.bStream.frames
	}

	for {
		select {
		case <-w.waitCtx.Done():
			res, err = w.canceledOutcome()
			return true, false, res, err

		case <-idleC:
			idleTimer = nil
			idleC = nil
			if confirmed, finalRes, sErr := w.syncAndConfirm(false); confirmed || sErr != nil {
				return confirmed, false, finalRes, sErr
			}
			refreshIdleWatch()

		case evt, ok := <-gwEvents:
			if !ok {
				healthy := false
				if w.stream != nil {
					healthy = isHealthyStream(w.stream.sawProgress, w.stream.openedAt, w.stream.closedAt)
					if healthy {
						w.backoff = sseReconnectInitial
					}
					if w.stream.closeErr != nil {
						obsDebugErr("turn", "gateway SSE stream disconnected, reconnecting", w.stream.closeErr, slog.String("agentId", w.st.agentID))
					}
					w.stream.Close()
					w.stream = nil
				}
				return false, healthy, TurnResult{}, nil
			}
			if confirmed, finalRes, eErr := w.onGatewayEvent(evt); confirmed || eErr != nil {
				return confirmed, false, finalRes, eErr
			}
			refreshIdleWatch()

		case frame, ok := <-bFrames:
			if !ok {
				healthy := false
				if w.bStream != nil {
					healthy = isHealthyStream(w.bStream.sawProgress, w.bStream.openedAt, w.bStream.closedAt)
					if healthy {
						w.backoff = sseReconnectInitial
					}
					if w.bStream.closeErr != nil {
						obsDebugErr("turn", "backend event stream disconnected, reconnecting", w.bStream.closeErr, slog.String("agentId", w.st.agentID))
					}
					w.bStream.Close()
					w.bStream = nil
				}
				return false, healthy, TurnResult{}, nil
			}
			if confirmed, finalRes, fErr := w.onBackendFrame(frame); confirmed || fErr != nil {
				return confirmed, false, finalRes, fErr
			}
			refreshIdleWatch()
		}
	}
}

// waitForTurnObserved watches a turn over gateway GET /events SSE and/or backend WatchGrokBotTranscripts Connect streams.
// Deadlines come from waitCtx; once expired, it returns without starting new network requests.
func waitForTurnObserved(
	waitCtx context.Context,
	sseClient *http.Client,
	gwClient *http.Client,
	box *BoxInfo,
	agent map[string]any,
	anchor TurnAnchor,
	preOpened *gatewayEventStream,
	bObs *TurnBackendObserver,
) (turnRes TurnResult, turnErr error) {
	w := newTurnWatcher(waitCtx, sseClient, gwClient, box, agent, anchor, preOpened, bObs)
	defer w.closeStreams()

	st := w.st
	obsDebug("turn", "started watching turn",
		slog.String("agentId", st.agentID),
		slog.String("watchMode", st.watchMode),
		slog.String("nonce", st.anchor.ClientNonce),
	)
	defer func() {
		obsDebugErr("turn", "finished watching turn", turnErr,
			slog.String("agentId", st.agentID),
			slog.String("state", turnRes.State),
			slog.String("watchMode", st.watchMode),
			slog.Bool("sawAnchor", st.sawAnchor),
			slog.Bool("isRunning", st.isBusy()),
			slog.Bool("hasCursorGap", st.hasCursorGap),
			slog.Int("gwEvents", st.gwEventCount),
			slog.Int("backendFrames", st.backendFrameCount),
			slog.Int("syncPolls", st.syncPollCount),
			slog.Int("statusSyncs", st.statusSyncCount),
			slog.Int("reconnects", st.reconnectCount),
			slog.Int64("waitMs", time.Since(st.startedAt).Milliseconds()),
		)
	}()

	if done, res, err := w.syncAndConfirm(true); done || err != nil {
		return res, err
	}

	for {
		if waitCtx.Err() != nil {
			return w.canceledOutcome()
		}
		if done, res, err := w.ensureConnectedStreams(); done || err != nil {
			return res, err
		}
		if w.stream == nil && w.bStream == nil {
			if w.st.reconnectCount > 0 {
				if done, res, err := w.syncAndConfirm(false); done || err != nil {
					return res, err
				}
			}
			if exited, res, err := w.sleepBackoff(); exited || err != nil {
				return res, err
			}
			continue
		}

		done, streamHealthy, res, err := w.watchActiveStreams()
		if done || err != nil {
			return res, err
		}
		if w.stream == nil && w.bStream == nil {
			if streamHealthy {
				w.st.reconnectCount++
				obsDebug("turn", "stream stayed healthy long enough, reconnecting without backoff",
					slog.String("agentId", w.st.agentID),
					slog.String("watchMode", w.st.watchMode),
					slog.Int("attempt", w.st.reconnectCount),
				)
				continue
			}
			if w.st.reconnectCount > 0 {
				if deadline, ok := w.waitCtx.Deadline(); ok && time.Until(deadline) < w.backoff {
					if done, res, err := w.syncAndConfirm(false); done || err != nil {
						return res, err
					}
				}
			}
			if exited, res, err := w.sleepBackoff(); exited || err != nil {
				return res, err
			}
		}
	}
}
