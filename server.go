package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"grokbot/internal/i18n"
)

const (
	transcriptBlobGetConcurrency = 8
	transcriptOmittedConcurrency = 8
)

func isServerHosted(agent map[string]any) bool {
	return agent != nil && normalizeHarness(agent["harness"]) == "temporal"
}

func isRoomKind(v any) bool {
	if n, ok := parseInt64(v); ok {
		return n == 2
	}
	return strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(strVal(v))), "GROK_BOT_AGENT_KIND_") == "ROOM"
}

func normalizeHarness(v any) string {
	if n, ok := parseInt64(v); ok {
		switch n {
		case 1:
			return "box"
		case 2:
			return "temporal"
		default:
			return ""
		}
	}
	switch strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(strVal(v))), "GROK_BOT_AGENT_HARNESS_KIND_") {
	case "", "UNSPECIFIED":
		return ""
	case "BOX":
		return "box"
	case "TEMPORAL":
		return "temporal"
	default:
		return strings.ToLower(strings.TrimSpace(strVal(v)))
	}
}

// normalizeBackendAgent converts a raw GrokBotAgent record into the CLI agent map, skipping deprecated room entries.
func normalizeBackendAgent(raw map[string]any) map[string]any {
	if raw == nil || isRoomKind(raw["kind"]) {
		return nil
	}
	agentID := strings.TrimSpace(strVal(raw["agentId"]))
	if agentID == "" {
		return nil
	}
	serverID := strings.TrimSpace(strVal(raw["id"]))
	role := strings.TrimSpace(strVal(raw["role"]))

	out := map[string]any{
		"id":                 agentID,
		"name":               strVal(raw["name"]),
		"description":        strVal(raw["description"]),
		"title":              strVal(raw["title"]),
		"isRunning":          false,
		"isRunningTurn":      false,
		"isComposingMessage": false,
		"hasUnread":          false,
		"unreadCount":        int64(0),
	}
	if serverID != "" {
		out["serverId"] = serverID
	}
	if h := normalizeHarness(raw["harness"]); h != "" {
		out["harness"] = h
	}
	if role == "messaging_group_bot" {
		out["isMessagingGroupBot"] = true
	}
	if role != "" {
		out["role"] = role
	}
	if createdMs := int64Val(raw["createdAtMs"]); createdMs > 0 {
		out["createdAt"] = createdMs
	}
	if updatedMs := int64Val(raw["updatedAtMs"]); updatedMs > 0 {
		out["updatedAt"] = updatedMs
	}
	if owner := strings.TrimSpace(strVal(raw["ownerDisplayName"])); owner != "" {
		out["ownerDisplayName"] = owner
	}
	if raw["viewerIsOwner"] != nil {
		out["viewerIsOwner"] = boolVal(raw["viewerIsOwner"])
	}
	if raw["viewerCanManage"] != nil {
		out["viewerCanManage"] = boolVal(raw["viewerCanManage"])
	}
	if raw["sharedWithOthers"] != nil {
		out["sharedWithOthers"] = boolVal(raw["sharedWithOthers"])
	}
	if boolVal(raw["teamDefaultForViewer"]) && !boolVal(raw["viewerIsOwner"]) {
		out["isTeamDefault"] = true
		out["viewerIsOwner"] = false
	}
	return out
}

type sessionLiveState struct {
	updatedAtMs        int64
	isRunning          bool
	isRunningTurn      bool
	isComposingMessage bool
	awaiting           map[string]any
	settlement         map[string]any
	settledAtMs        int64
}

func parseSessionLiveState(live map[string]any) sessionLiveState {
	isRunningTurn := boolVal(live["isRunning"])
	hasBoxHandoff := strings.TrimSpace(strVal(live["boxHandoffRequestId"])) != ""
	running := isRunningTurn || boolVal(live["hasRunningSubagents"]) || hasBoxHandoff
	entry := sessionLiveState{
		updatedAtMs:        max(int64(0), int64Val(live["updatedAtMs"])),
		isRunning:          running,
		isRunningTurn:      isRunningTurn,
		isComposingMessage: isRunningTurn && boolVal(live["isComposingMessage"]),
	}
	if awaiting, ok := live["awaiting"].(map[string]any); ok && len(awaiting) > 0 {
		tabID := strings.TrimSpace(strVal(awaiting["tabId"]))
		reason := strings.TrimSpace(strVal(awaiting["reason"]))
		if tabID != "" || reason != "" {
			entry.awaiting = map[string]any{
				"tabId":  tabID,
				"reason": reason,
				"since":  int64Val(awaiting["sinceMs"]),
			}
		}
	}
	if !running {
		if settlement, ok := live["lastTurnSettlement"].(map[string]any); ok && len(settlement) > 0 {
			entry.settlement = settlement
			entry.settledAtMs = max(int64(0), int64Val(settlement["settledAtMs"]))
		}
	}
	return entry
}

func applyLiveStateToAgent(agent map[string]any, live map[string]any) {
	if agent == nil || live == nil {
		return
	}
	parsed := parseSessionLiveState(live)
	agent["isRunning"] = parsed.isRunning
	agent["isRunningTurn"] = parsed.isRunningTurn
	agent["isComposingMessage"] = parsed.isComposingMessage
	if parsed.awaiting != nil {
		agent["awaitingUserResponse"] = parsed.awaiting
	} else {
		agent["awaitingUserResponse"] = nil
	}
	if parsed.settlement != nil {
		agent["lastTurnSettlement"] = parsed.settlement
	} else {
		delete(agent, "lastTurnSettlement")
	}
}

func applyClientStateToAgent(agent map[string]any, client map[string]any) {
	if agent == nil || client == nil {
		return
	}
	unread := int64Val(client["unreadCount"])
	agent["unreadCount"] = unread
	agent["hasUnread"] = unread > 0
	if actMs := int64Val(client["lastActivityAtMs"]); actMs > 0 {
		agent["lastActivityAt"] = actMs
		if actMs > int64Val(agent["updatedAt"]) {
			agent["updatedAt"] = actMs
		}
	}
	if lastEntryID := strings.TrimSpace(strVal(client["lastEntryId"])); lastEntryID != "" {
		agent["newestEntryId"] = lastEntryID
	}
	if lastMsgID := strings.TrimSpace(strVal(client["lastMessageId"])); lastMsgID != "" {
		agent["lastMessageId"] = lastMsgID
	}
	if preview := strings.TrimSpace(strVal(client["lastMessagePreview"])); preview != "" {
		agent["lastMessagePreview"] = preview
	}
	if client["hiddenFromSidebar"] != nil {
		agent["isHiddenFromSidebar"] = boolVal(client["hiddenFromSidebar"])
	}
	if client["removedFromSidebar"] != nil {
		agent["isRemovedFromSidebar"] = boolVal(client["removedFromSidebar"])
	}
	enforceTeamDefaultVisibility(agent)
}

func enforceTeamDefaultVisibility(agent map[string]any) {
	if boolVal(agent["isTeamDefault"]) && !boolVal(agent["viewerIsOwner"]) {
		agent["isHiddenFromSidebar"] = false
		agent["isRemovedFromSidebar"] = false
	}
}

func applyBackendStatusToAgent(agent map[string]any, status map[string]any) {
	if agent == nil || status == nil {
		return
	}
	// Connect JSON (proto3) omits isRunning when false and omits live when idle, so reset them explicitly.
	running := boolVal(status["isRunning"])
	agent["isRunning"] = running
	agent["isRunningTurn"] = running
	if !running {
		agent["isComposingMessage"] = false
		agent["awaitingUserResponse"] = nil
	}
	if live, ok := status["live"].(map[string]any); ok && live != nil {
		applyLiveStateToAgent(agent, live)
	}
	if client, ok := status["client"].(map[string]any); ok && client != nil {
		applyClientStateToAgent(agent, client)
	}
}

func mergeAgentRecord(dst, src map[string]any) map[string]any {
	if dst == nil {
		return src
	}
	if src == nil {
		return dst
	}
	for _, k := range []string{
		"serverId",
		"ownerDisplayName",
		"viewerIsOwner",
		"viewerCanManage",
		"sharedWithOthers",
		"isTeamDefault",
		"role",
		"isMessagingGroupBot",
	} {
		if v, ok := src[k]; ok && v != nil && v != "" {
			dst[k] = v
		}
	}
	if strVal(dst["name"]) == "" && strVal(src["name"]) != "" {
		dst["name"] = src["name"]
	}
	if strVal(dst["description"]) == "" && strVal(src["description"]) != "" {
		dst["description"] = src["description"]
	}
	if strVal(dst["harness"]) == "" && strVal(src["harness"]) != "" {
		dst["harness"] = src["harness"]
	}
	enforceTeamDefaultVisibility(dst)
	return dst
}

// loadServerAgentsMap fetches ListGrokBotAgents and indexes the results by agentId.
func loadServerAgentsMap(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session) ([]map[string]any, map[string]map[string]any, error) {
	if backendClient == nil || sess == nil || strings.TrimSpace(cfg.BackendURL) == "" {
		return nil, nil, i18n.Err("err_missing_backend_params")
	}
	resp, err := backendCall(ctx, cfg, backendClient, sess, "ListGrokBotAgents", map[string]any{})
	if err != nil {
		return nil, nil, err
	}
	rawList := toMapSlice(resp["agents"])
	ordered := make([]map[string]any, 0, len(rawList))
	byID := make(map[string]map[string]any, len(rawList))
	for _, item := range rawList {
		norm := normalizeBackendAgent(item)
		if norm == nil {
			continue
		}
		id := strVal(norm["id"])
		ordered = append(ordered, norm)
		byID[id] = norm
	}
	return ordered, byID, nil
}

// enrichAgentsWithBackendStatuses refreshes live running state and unread counts via ListGrokBotAgentStatuses and reports whether the call succeeded.
func enrichAgentsWithBackendStatuses(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, agentsByID map[string]map[string]any, targetIDs []string) bool {
	if backendClient == nil || sess == nil || len(targetIDs) == 0 {
		return false
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(targetIDs))
	for _, id := range targetIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return false
	}
	resp, err := backendCall(ctx, cfg, backendClient, sess, "ListGrokBotAgentStatuses", map[string]any{
		"agentIds": ids,
	})
	if err != nil {
		obsDebugErr("backend", "failed to refresh bot live statuses", err, slog.Int("count", len(ids)))
		return false
	}
	for _, st := range toMapSlice(resp["statuses"]) {
		id := strings.TrimSpace(strVal(st["agentId"]))
		if target := agentsByID[id]; target != nil {
			applyBackendStatusToAgent(target, st)
		}
	}
	return true
}

func filterNonRoomAgents(list []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if item == nil || boolVal(item["isGroup"]) || isRoomKind(item["kind"]) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func mergeLoadedAgents(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, gwList []map[string]any, gwErr error, srvOrdered []map[string]any, srvByID map[string]map[string]any, srvErr error) ([]map[string]any, error) {
	if srvErr != nil {
		if gwErr == nil && gwList != nil {
			obsDebugErr("roster", "failed to load backend session list, falling back to gateway roster", srvErr, slog.Int("gatewayCount", len(gwList)))
			return gwList, nil
		}
		if gwErr != nil {
			return nil, gwErr
		}
		return nil, srvErr
	}

	var gwOnlyIDs []string
	for _, g := range gwList {
		id := strings.TrimSpace(strVal(g["id"]))
		if id == "" || srvByID[id] != nil || isServerHosted(g) {
			continue
		}
		gwOnlyIDs = append(gwOnlyIDs, id)
	}

	deletedOnServer := map[string]bool{}
	if len(gwOnlyIDs) > 0 && backendClient != nil && sess != nil && strings.TrimSpace(cfg.BackendURL) != "" {
		if delResp, dErr := backendCall(ctx, cfg, backendClient, sess, "ListDeletedGrokBotAgentIds", map[string]any{
			"agentIds": gwOnlyIDs,
		}); dErr == nil {
			for _, did := range stringSliceVal(delResp["agentIds"]) {
				if trimmed := strings.TrimSpace(did); trimmed != "" {
					deletedOnServer[trimmed] = true
				}
			}
		} else {
			obsDebugErr("roster", "failed to query deleted backend session IDs", dErr)
		}
	}

	byID := make(map[string]map[string]any, len(gwList)+len(srvOrdered))
	out := make([]map[string]any, 0, len(gwList)+len(srvOrdered))

	for _, g := range gwList {
		id := strings.TrimSpace(strVal(g["id"]))
		if id == "" {
			continue
		}
		if srvByID[id] == nil && (isServerHosted(g) || deletedOnServer[id]) {
			continue
		}
		byID[id] = g
		out = append(out, g)
	}

	var statusTargets []string
	for _, s := range srvOrdered {
		id := strVal(s["id"])
		if existing, ok := byID[id]; ok {
			mergeAgentRecord(existing, s)
			if isServerHosted(existing) {
				statusTargets = append(statusTargets, id)
			}
		} else {
			byID[id] = s
			out = append(out, s)
			statusTargets = append(statusTargets, id)
		}
	}

	if len(statusTargets) > 0 {
		// Live state for Temporal sessions is owned by the backend, so refresh it from there.
		enrichAgentsWithBackendStatuses(ctx, cfg, backendClient, sess, byID, statusTargets)
	}
	out = dropRemovedSidebarAgents(out)
	obsDebug("roster", "merged session lists",
		slog.Int("gatewayCount", len(gwList)),
		slog.Int("serverCount", len(srvOrdered)),
		slog.Int("mergedCount", len(out)),
	)

	return out, nil
}

// loadMergedAgents merges gateway listAgents with backend ListGrokBotAgents.
func loadMergedAgents(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, gwClient *http.Client, box *BoxInfo) ([]map[string]any, error) {
	var (
		gwList     []map[string]any
		gwErr      error
		srvOrdered []map[string]any
		srvByID    map[string]map[string]any
		srvErr     error
	)
	appDataDir := ""
	if sess != nil {
		appDataDir = sess.AppDataDir
	}
	if gwClient != nil && box != nil && strings.TrimSpace(box.GatewayURL) != "" {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			var list []map[string]any
			list, gwErr = loadAgents(ctx, appDataDir, gwClient, box)
			if gwErr == nil {
				gwList = filterNonRoomAgents(list)
			}
		}()
		go func() {
			defer wg.Done()
			srvOrdered, srvByID, srvErr = loadServerAgentsMap(ctx, cfg, backendClient, sess)
		}()
		wg.Wait()
	} else {
		srvOrdered, srvByID, srvErr = loadServerAgentsMap(ctx, cfg, backendClient, sess)
	}
	return mergeLoadedAgents(ctx, cfg, backendClient, sess, gwList, gwErr, srvOrdered, srvByID, srvErr)
}

func collectAgentIDs(groups ...[]map[string]any) []string {
	var ids []string
	for _, g := range groups {
		for _, item := range g {
			if id := strVal(item["id"]); id != "" {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func dropRemovedSidebarAgents(list []map[string]any) []map[string]any {
	return slices.DeleteFunc(list, func(item map[string]any) bool {
		return boolVal(item["isRemovedFromSidebar"])
	})
}

type targetQuery struct {
	query    string
	hasQuery bool
}

func exactServerMatches(agents []map[string]any, query string) []map[string]any {
	for _, a := range agents {
		if strVal(a["id"]) == query {
			return []map[string]any{a}
		}
	}
	var exact []map[string]any
	for _, a := range agents {
		if strings.EqualFold(strVal(a["name"]), query) {
			exact = append(exact, a)
		}
	}
	return exact
}

func resolveServerCandidates(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, srvOrdered []map[string]any, srvByID map[string]map[string]any, specs []targetQuery, requireTemporal bool) ([]map[string]any, bool, bool, error) {
	if sess == nil || len(srvOrdered) == 0 || len(specs) == 0 {
		return nil, false, false, nil
	}
	groups := make([][]map[string]any, len(specs))
	for i, spec := range specs {
		if !spec.hasQuery || strings.TrimSpace(spec.query) == "" {
			selected := lastAgentID(sess.AppDataDir)
			if selected == "" {
				return nil, false, false, nil
			}
			cand := srvByID[selected]
			if cand == nil || (requireTemporal && !isServerHosted(cand)) {
				return nil, false, false, nil
			}
			groups[i] = []map[string]any{cand}
			continue
		}
		exact := exactServerMatches(srvOrdered, spec.query)
		if len(exact) == 0 {
			return nil, false, false, nil
		}
		if requireTemporal && !slices.ContainsFunc(exact, isServerHosted) {
			return nil, false, false, nil
		}
		groups[i] = exact
	}

	statusOK := enrichAgentsWithBackendStatuses(ctx, cfg, backendClient, sess, srvByID, collectAgentIDs(groups...))
	resolved := make([]map[string]any, len(specs))
	for i, group := range groups {
		filtered := dropRemovedSidebarAgents(group)
		if len(filtered) > 1 {
			return nil, false, false, &ambiguousAgentError{msg: i18n.Tf("err_ambiguous_agent_id", i18n.Vars{"Query": strconv.Quote(strings.TrimSpace(specs[i].query))})}
		}
		if len(filtered) == 0 || (requireTemporal && !isServerHosted(filtered[0])) {
			return nil, false, false, nil
		}
		resolved[i] = filtered[0]
	}
	return resolved, true, statusOK, nil
}

func decodeBase64Bytes(encoded string) ([]byte, error) {
	trimmed := strings.TrimSpace(encoded)
	if trimmed == "" {
		return nil, i18n.Err("err_base64_empty")
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if b, err := enc.DecodeString(trimmed); err == nil {
			return b, nil
		}
	}
	return nil, i18n.Err("err_base64_decode")
}

func decodeTranscriptEntryBody(rawBody []byte, row map[string]any) (map[string]any, bool) {
	if len(rawBody) == 0 {
		return nil, false
	}
	var entry map[string]any
	if err := json.Unmarshal(rawBody, &entry); err != nil || entry == nil {
		return nil, false
	}
	if rawSeq, hasSeq := row["seq"]; hasSeq && rawSeq != nil {
		if seq, ok := parseInt64(rawSeq); ok && seq >= 0 {
			entry["seq"] = seq
		}
	}
	if strVal(entry["id"]) == "" {
		if eid := strings.TrimSpace(strVal(row["entryId"])); eid != "" {
			entry["id"] = eid
		}
	}
	if strVal(entry["kind"]) == "" {
		if ek := strings.TrimSpace(strVal(row["entryKind"])); ek != "" {
			entry["kind"] = ek
		}
	}
	return entry, true
}

func fetchPresignedTranscriptBlobs(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, hashes []string) map[string][]byte {
	out := map[string][]byte{}
	if len(hashes) == 0 || backendClient == nil || sess == nil {
		return out
	}
	seen := map[string]bool{}
	relPaths := make([]string, 0, len(hashes))
	for _, h := range hashes {
		h = strings.TrimSpace(h)
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		relPaths = append(relPaths, "blobs/"+h)
	}
	if len(relPaths) == 0 {
		return out
	}
	resp, err := backendCall(ctx, cfg, backendClient, sess, "PresignSandBoxStoreReads", map[string]any{
		"relPaths": relPaths,
	})
	if err != nil {
		if ctx.Err() == nil {
			obsWarn("transcript", "failed to presign transcript blob URLs, some messages may be missing",
				slog.Int("count", len(relPaths)),
				obsErr(err),
			)
		}
		return out
	}
	type blobFetchJob struct {
		hash string
		url  string
	}
	var jobs []blobFetchJob
	for _, inst := range toMapSlice(resp["instructions"]) {
		relPath := strVal(inst["relPath"])
		blobURL := strings.TrimSpace(strVal(inst["url"]))
		if !strings.HasPrefix(relPath, "blobs/") || blobURL == "" {
			continue
		}
		jobs = append(jobs, blobFetchJob{
			hash: strings.TrimPrefix(relPath, "blobs/"),
			url:  blobURL,
		})
	}
	if len(jobs) == 0 {
		return out
	}

	results := make([][]byte, len(jobs))
	var failedCount atomic.Int64
	var nextIdx atomic.Int64
	workers := min(transcriptBlobGetConcurrency, len(jobs))
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				idx := int(nextIdx.Add(1) - 1)
				if idx >= len(jobs) {
					return
				}
				if ctx.Err() != nil {
					failedCount.Add(1)
					continue
				}
				job := jobs[idx]
				started := time.Now()
				reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
				req, rErr := http.NewRequestWithContext(reqCtx, http.MethodGet, job.url, nil)
				if rErr != nil {
					failedCount.Add(1)
					cancel()
					continue
				}
				httpResp, dErr := backendClient.Do(req)
				if dErr != nil {
					failedCount.Add(1)
					if obsDebugEnabled() {
						obsDebugErr("transcript", "failed to download transcript blob", dErr,
							slog.String("url", sanitizeURLForLog(job.url)),
							slog.Int64("durationMs", time.Since(started).Milliseconds()),
						)
					}
					cancel()
					continue
				}
				if httpResp.StatusCode >= 200 && httpResp.StatusCode < 300 {
					if data, readErr := readBoundedBody(httpResp.Body, maxHTTPBodyBytes); readErr == nil && len(data) > 0 {
						results[idx] = data
						if obsDebugEnabled() {
							obsDebug("transcript", "downloaded transcript blob",
								slog.String("url", sanitizeURLForLog(job.url)),
								slog.Int("bytes", len(data)),
								slog.Int64("durationMs", time.Since(started).Milliseconds()),
							)
						}
					} else {
						failedCount.Add(1)
					}
				} else {
					failedCount.Add(1)
					if obsDebugEnabled() {
						obsDebug("transcript", "unexpected HTTP status downloading transcript blob",
							slog.String("url", sanitizeURLForLog(job.url)),
							slog.Int("status", httpResp.StatusCode),
							slog.Int64("durationMs", time.Since(started).Milliseconds()),
						)
					}
				}
				httpResp.Body.Close()
				cancel()
			}
		}()
	}
	wg.Wait()
	for i, job := range jobs {
		if len(results[i]) > 0 {
			out[job.hash] = results[i]
		}
	}
	if fc := int(failedCount.Load()); fc > 0 && ctx.Err() == nil {
		obsWarn("transcript", "failed to download transcript blobs, some messages may be missing",
			slog.Int("failed", fc),
			slog.Int("total", len(relPaths)),
		)
	}
	return out
}

func decodeServerTranscriptRows(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, agentID string, generation int, rows []map[string]any) []map[string]any {
	if len(rows) == 0 {
		return []map[string]any{}
	}
	type omittedTarget struct {
		idx int
		seq int64
	}
	bodies := make([][]byte, len(rows))
	blobHashes := make([]string, len(rows))
	var omitted []omittedTarget

	for i, r := range rows {
		if bodyStr := strVal(r["body"]); bodyStr != "" {
			if raw, err := decodeBase64Bytes(bodyStr); err == nil {
				bodies[i] = raw
				continue
			}
		}
		if bh := strings.TrimSpace(strVal(r["blobHash"])); bh != "" {
			blobHashes[i] = bh
			continue
		}
		seq := int64Val(r["seq"])
		if boolVal(r["bodyOmitted"]) && seq > 0 && backendClient != nil && sess != nil {
			omitted = append(omitted, omittedTarget{idx: i, seq: seq})
		}
	}

	if len(omitted) > 0 {
		var omittedFailed atomic.Int64
		var nextIdx atomic.Int64
		workers := min(transcriptOmittedConcurrency, len(omitted))
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for {
					k := int(nextIdx.Add(1) - 1)
					if k >= len(omitted) {
						return
					}
					if ctx.Err() != nil {
						omittedFailed.Add(1)
						continue
					}
					target := omitted[k]
					req := map[string]any{
						"agentId":   agentID,
						"beforeSeq": strconv.FormatUint(uint64(target.seq)+1, 10),
						"limit":     1,
						"sessionId": "",
					}
					if generation > 0 {
						req["generation"] = generation
					}
					single, err := backendCall(ctx, cfg, backendClient, sess, "ListGrokBotTranscriptEntries", req)
					if err != nil {
						omittedFailed.Add(1)
						continue
					}
					rowID := strings.TrimSpace(strVal(rows[target.idx]["entryId"]))
					matched := false
					for _, item := range toMapSlice(single["entries"]) {
						if int64Val(item["seq"]) != target.seq {
							continue
						}
						if rowID != "" {
							if gotID := strings.TrimSpace(strVal(item["entryId"])); gotID != "" && gotID != rowID {
								continue
							}
						}
						if bodyStr := strVal(item["body"]); bodyStr != "" {
							if raw, dErr := decodeBase64Bytes(bodyStr); dErr == nil {
								bodies[target.idx] = raw
								matched = true
								break
							}
						} else if bh := strings.TrimSpace(strVal(item["blobHash"])); bh != "" {
							blobHashes[target.idx] = bh
							matched = true
							break
						}
					}
					if !matched {
						omittedFailed.Add(1)
					}
				}
			}()
		}
		wg.Wait()
		if fc := int(omittedFailed.Load()); fc > 0 && ctx.Err() == nil {
			obsWarn("transcript", "failed to fetch omitted transcript entries, some messages may be missing",
				slog.String("agentId", agentID),
				slog.Int("failed", fc),
			)
		}
	}

	var hashesToFetch []string
	for _, h := range blobHashes {
		if h != "" {
			hashesToFetch = append(hashesToFetch, h)
		}
	}
	if len(hashesToFetch) > 0 {
		blobs := fetchPresignedTranscriptBlobs(ctx, cfg, backendClient, sess, hashesToFetch)
		for i, h := range blobHashes {
			if h != "" {
				if raw, ok := blobs[h]; ok {
					bodies[i] = raw
				}
			}
		}
	}

	decoded := make([]map[string]any, 0, len(rows))
	for i, r := range rows {
		if entry, ok := decodeTranscriptEntryBody(bodies[i], r); ok {
			decoded = append(decoded, entry)
		}
	}
	sortEntriesBySeq(decoded)
	return decoded
}

// loadServerTranscriptEntries loads transcript entries for a server-hosted session via ListGrokBotTranscriptEntries.
func loadServerTranscriptEntries(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, agentID string, limit int) ([]map[string]any, error) {
	if backendClient == nil || sess == nil || strings.TrimSpace(cfg.BackendURL) == "" {
		return nil, i18n.Err("err_missing_backend_params")
	}
	if limit <= 0 {
		limit = 20
	}
	resp, err := backendCall(ctx, cfg, backendClient, sess, "ListGrokBotTranscriptEntries", map[string]any{
		"agentId":   agentID,
		"limit":     limit,
		"sessionId": "",
	})
	if err != nil {
		return nil, err
	}
	gen := intVal(resp["generation"])
	rows := toMapSlice(resp["entries"])
	entries := decodeServerTranscriptRows(ctx, cfg, backendClient, sess, agentID, gen, rows)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}
	return entries, nil
}

// latestEntriesForTarget reads recent transcript entries: Temporal sessions read from the backend directly; gateway sessions try the gateway first and fall back to the backend.
func latestEntriesForTarget(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, gwClient *http.Client, box *BoxInfo, agent map[string]any, limit int) ([]map[string]any, error) {
	agentID := strVal(agent["id"])
	serverHosted := isServerHosted(agent)
	hasGateway := gwClient != nil && box != nil && strings.TrimSpace(box.GatewayURL) != ""
	hasBackend := backendClient != nil && sess != nil && strings.TrimSpace(cfg.BackendURL) != ""

	if serverHosted && hasBackend {
		srvEntries, srvErr := loadServerTranscriptEntries(ctx, cfg, backendClient, sess, agentID, limit)
		if srvErr != nil {
			return nil, srvErr
		}
		return nonNilEntries(srvEntries), nil
	}

	if hasGateway {
		gwEntries, gwErr := latestEntries(ctx, gwClient, box, agentID, limit)
		if gwErr == nil && (len(gwEntries) > 0 || !hasBackend) {
			return nonNilEntries(gwEntries), nil
		}
		if gwErr != nil && ctx.Err() != nil {
			return nil, gwErr
		}
		if hasBackend {
			if gwErr != nil {
				obsDebugErr("transcript", "failed to read transcript from gateway, falling back to backend", gwErr, slog.String("agentId", agentID))
			}
			srvEntries, srvErr := loadServerTranscriptEntries(ctx, cfg, backendClient, sess, agentID, limit)
			if srvErr == nil {
				return nonNilEntries(srvEntries), nil
			}
			if ctx.Err() != nil || isAuthError(srvErr) {
				return nil, srvErr
			}
		}
		if gwErr != nil {
			return nil, gwErr
		}
		return []map[string]any{}, nil
	}

	if hasBackend {
		return loadServerTranscriptEntries(ctx, cfg, backendClient, sess, agentID, limit)
	}
	return nil, i18n.Err("err_no_gateway_or_backend")
}

func deleteAgentEverywhere(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, gwClient *http.Client, box *BoxInfo, target map[string]any) error {
	agentID := strVal(target["id"])
	serverID := firstNonEmpty(strVal(target["serverId"]), agentID)
	name := firstNonEmpty(strVal(target["name"]), agentID)
	hasGateway := gwClient != nil && box != nil && strings.TrimSpace(box.GatewayURL) != ""
	if !isServerHosted(target) && !hasGateway {
		return i18n.Errf("err_delete_no_gateway", i18n.Vars{"Name": name})
	}

	isRefused := func(body any) bool {
		m, ok := body.(map[string]any)
		if !ok {
			return false
		}
		for _, key := range []string{"refusedAgentIds", "failedAgentIds"} {
			if arr, ok := m[key].([]any); ok {
				for _, item := range arr {
					if strVal(item) == agentID {
						return true
					}
				}
			}
		}
		return false
	}

	deleteOnBackend := func() error {
		if backendClient == nil || sess == nil {
			return nil
		}
		_, bErr := backendCall(ctx, cfg, backendClient, sess, "DeleteGrokBotAgent", map[string]any{"id": serverID})
		if bErr != nil && serverID != agentID && strings.Contains(strings.ToLower(bErr.Error()), "not_found") {
			_, bErr = backendCall(ctx, cfg, backendClient, sess, "DeleteGrokBotAgent", map[string]any{"id": agentID})
		}
		if bErr != nil && !strings.Contains(strings.ToLower(bErr.Error()), "not_found") {
			return bErr
		}
		return nil
	}

	if err := deleteOnBackend(); err != nil {
		return err
	}
	var gwDeleteErr error
	if hasGateway {
		removed, err := gatewayCall(ctx, gwClient, box, "deleteAgents", map[string]any{"ids": []string{agentID}}, true)
		if err != nil {
			gwDeleteErr = err
		} else if isRefused(removed) {
			return i18n.Errf("err_delete_gateway_refused", i18n.Vars{"Name": name})
		}
	}

	var left []map[string]any
	var err error
	if isServerHosted(target) && !hasGateway {
		left, _, err = loadServerAgentsMap(ctx, cfg, backendClient, sess)
	} else {
		left, err = loadMergedAgents(ctx, cfg, backendClient, sess, gwClient, box)
	}
	if err != nil {
		return err
	}
	for _, item := range left {
		if strVal(item["id"]) == agentID {
			if gwDeleteErr != nil {
				return i18n.Wrapf("err_delete_failed_err", i18n.Vars{"Name": name, "Err": gwDeleteErr}, gwDeleteErr)
			}
			return i18n.Errf("err_delete_still_present", i18n.Vars{"Name": name})
		}
	}
	return nil
}

// stopTargetAgent interrupts the target agent's active turn.
func stopTargetAgent(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, agent map[string]any) (result map[string]any, hadActive bool, err error) {
	agentID := strVal(agent["id"])
	result, err = backendCall(ctx, cfg, backendClient, sess, "InterruptGrokBotAgentRun", map[string]any{
		"agentId": agentID,
		"reason":  "user_interrupt",
	})
	if err != nil {
		return nil, false, err
	}
	return result, boolVal(result["hadActiveRun"]), nil
}
