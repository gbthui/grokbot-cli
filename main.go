package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"grokbot/internal/i18n"
	"grokbot/internal/platform"
)

var (
	positiveIntPattern = regexp.MustCompile(`^[1-9]\d*$`)
	gatewayCmdPattern  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
)

const maxTimeoutSeconds = 86400 * 30

// defaultRenderedCardKinds lists the card kinds the desktop app advertises when sending messages.
var defaultRenderedCardKinds = []string{
	"shopping",
	"weather",
	"flights",
	"flight_detail",
	"hotels",
	"hotel_detail",
	"hotel_detail_without_rooms",
	"hotel_price_estimates",
	"hotel_book",
	"hotel_results_book",
	"hotel_photo_credit",
	"places",
	"dining",
	"reservation",
	"reservation_review",
	"reservation_review_guest",
	"reservation_brief",
	"event_ticket",
	"event_listings",
	"x",
	"finance",
	"finance_spending",
	"finance_balances",
	"portfolio",
	"portfolio_position_accounts",
	"car_rental_rates",
	"car_rental_rate_detail",
	"car_rental_locations",
	"car_rental_location",
	"car_rental_book",
	"car_rental_results_book",
	"auto_approve_ask",
}

func usage() {
	fmt.Print(i18n.T("help_usage"))
}

func preScanLangFlag(argv []string) string {
	var val string
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			break
		}
		if arg == "--lang" {
			if i+1 < len(argv) && argv[i+1] != "--" && !isRecognizedFlagToken(argv[i+1]) {
				val = argv[i+1]
				i++
			}
			continue
		}
		if after, ok := strings.CutPrefix(arg, "--lang="); ok {
			val = after
		}
	}
	return val
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

type turnWaitSession struct {
	rt        *cliRuntime
	target    map[string]any
	sseClient *http.Client
	preStream *gatewayEventStream
	bObs      *TurnBackendObserver
	cleanup   func()
}

func (rt *cliRuntime) openWaitSession(target map[string]any, enabled, preOpen bool) *turnWaitSession {
	if !enabled {
		return nil
	}
	var sseClient *http.Client
	var preStream *gatewayEventStream
	hasGateway := rt.box != nil && strings.TrimSpace(rt.box.GatewayURL) != ""
	serverHosted := isServerHosted(target)
	if !serverHosted && hasGateway {
		sseClient = newSSEHTTPClient(rt.cfg.Proxy)
		if preOpen {
			var gErr error
			preStream, gErr = openGatewayEventStream(rt.ctx, sseClient, rt.gatewayClient, rt.box)
			if gErr != nil {
				obsDebugErr("turn", "failed to pre-open gateway SSE stream, will retry during wait", gErr)
			}
		}
	}
	var bStreamClient *http.Client
	if serverHosted || !hasGateway {
		bStreamClient = newBackendStreamHTTPClient(rt.cfg.Proxy)
	}
	bObs := &TurnBackendObserver{
		Cfg:          rt.cfg,
		Client:       rt.backendClient,
		StreamClient: bStreamClient,
		Sess:         rt.sess,
	}
	if preOpen && bStreamClient != nil {
		watchIDs := []string{strVal(target["id"])}
		var wErr error
		bObs.PreOpened, wErr = openBackendWatchStream(rt.ctx, rt.cfg, bStreamClient, rt.sess, watchIDs)
		if wErr != nil {
			obsDebugErr("turn", "failed to pre-open backend event stream, will retry during wait", wErr)
		}
	}
	return &turnWaitSession{
		rt:        rt,
		target:    target,
		sseClient: sseClient,
		preStream: preStream,
		bObs:      bObs,
		cleanup: func() {
			preStream.Close()
			if bObs.PreOpened != nil {
				bObs.PreOpened.Close()
			}
			if sseClient != nil {
				sseClient.CloseIdleConnections()
			}
			if bStreamClient != nil {
				bStreamClient.CloseIdleConnections()
			}
		},
	}
}

func (w *turnWaitSession) Close() {
	if w != nil && w.cleanup != nil {
		w.cleanup()
		w.cleanup = nil
	}
}

func (w *turnWaitSession) Wait(anchor TurnAnchor) (TurnResult, error) {
	if w == nil || w.rt == nil {
		return TurnResult{}, i18n.Err("err_wait_session_uninitialized")
	}
	return waitForTurnObserved(
		w.rt.ctx,
		w.sseClient,
		w.rt.gatewayClient,
		w.rt.box,
		w.target,
		anchor,
		w.preStream,
		w.bObs,
	)
}

func emitTurnDiagnosticSummary(agentID string, turn TurnResult) {
	if (turn.State != "timeout" && turn.State != "error") || !obsWarnEnabled() {
		return
	}
	st := turn.Stats
	mode := st.WatchMode
	if mode == "" {
		mode = "unknown"
	}
	msg := "turn wait timed out"
	if turn.State == "error" {
		msg = "turn failed"
	}
	obsWarn("turn", msg,
		slog.String("state", turn.State),
		slog.String("agentId", agentID),
		slog.String("watchMode", mode),
		slog.Bool("sawAnchor", st.SawAnchor),
		slog.Bool("sawRun", st.SawRun),
		slog.Bool("isRunning", st.IsBusy),
		slog.Bool("awaitingUser", st.AwaitingUser),
		slog.Bool("hasCursorGap", st.HasCursorGap),
		slog.Int("entries", len(turn.Entries)),
		slog.Int("bufferedEntries", st.BufferedEntries),
		slog.Int("gwEvents", st.GatewayEvents),
		slog.Int("backendFrames", st.BackendFrames),
		slog.Int("reconnects", st.Reconnects),
		slog.Int("syncPolls", st.SyncPolls),
		slog.Int("statusSyncs", st.StatusSyncs),
		slog.Int64("waitMs", st.WaitMs),
	)
}

func emitTurnOutcome(args ParsedArgs, agentID string, extraJSON map[string]any, turn TurnResult) (int, error) {
	if args.HasBool("json") {
		out := map[string]any{
			"agentId": agentID,
			"state":   turn.State,
			"blocks":  turn.Blocks,
			"entries": turn.Entries,
		}
		if turn.FailureSummary != "" {
			out["error"] = turn.FailureSummary
		}
		maps.Copy(out, extraJSON)
		emitTurnDiagnosticSummary(agentID, turn)
		_ = printJSON(out)
		if turn.State == "timeout" || turn.State == "error" {
			return 1, nil
		}
		return 0, nil
	}
	if turn.State == "timeout" {
		fmt.Fprintln(os.Stderr, i18n.T("turn_timeout_notice"))
		if nonce, ok := extraJSON["clientNonce"].(string); ok && nonce != "" {
			fmt.Fprintln(os.Stderr, i18n.Tf("turn_timeout_hint_nonce", i18n.Vars{"Nonce": nonce}))
		} else {
			fmt.Fprintln(os.Stderr, i18n.T("turn_timeout_hint_no_nonce"))
		}
	}
	if turn.State == "needs-you" {
		fmt.Fprintln(os.Stderr, i18n.T("turn_needs_you_notice"))
	}
	if turn.FailureSummary != "" {
		fmt.Fprintln(os.Stderr, i18n.Tf("turn_failure_notice", i18n.Vars{"Summary": turn.FailureSummary}))
	}
	emitTurnDiagnosticSummary(agentID, turn)
	printTurn(turn.Agent, turn.Entries)
	if len(turn.Blocks) > 0 {
		printCards(turn.Blocks)
	}
	if turn.State == "timeout" || turn.State == "error" {
		return 1, nil
	}
	return 0, nil
}

type cliRuntime struct {
	ctx           context.Context
	args          ParsedArgs
	cfg           Config
	backendClient *http.Client
	gatewayClient *http.Client
	sess          *Session
	box           *BoxInfo
	checkedAwake  bool
}

func (rt *cliRuntime) ensureSession() error {
	if rt.sess != nil {
		return nil
	}
	loaded, err := loadSession(rt.cfg)
	if err != nil {
		return err
	}
	if err := ensureFreshSession(rt.ctx, rt.cfg, rt.backendClient, loaded); err != nil {
		return err
	}
	rt.sess = loaded
	return nil
}

func (rt *cliRuntime) getBox(wake bool) (*BoxInfo, error) {
	if err := rt.ensureSession(); err != nil {
		return nil, err
	}
	if rt.box != nil {
		return rt.box, nil
	}
	if !wake && rt.checkedAwake {
		return nil, nil
	}
	b, bErr := ensureBoxWithWake(rt.ctx, rt.cfg, rt.backendClient, rt.sess, wake)
	if !wake {
		rt.checkedAwake = true
	}
	if bErr != nil {
		return nil, bErr
	}
	rt.box = b
	return rt.box, nil
}

func (rt *cliRuntime) loadMergedWithPreloadedServer(srvOrdered []map[string]any, srvByID map[string]map[string]any, srvErr error) ([]map[string]any, error) {
	_, _ = rt.getBox(false)
	var gwList []map[string]any
	var gwErr error
	if rt.gatewayClient != nil && rt.box != nil && strings.TrimSpace(rt.box.GatewayURL) != "" {
		var list []map[string]any
		list, gwErr = loadAgents(rt.ctx, rt.sess.AppDataDir, rt.gatewayClient, rt.box)
		if gwErr == nil {
			gwList = filterNonRoomAgents(list)
		}
	}
	return mergeLoadedAgents(rt.ctx, rt.cfg, rt.backendClient, rt.sess, gwList, gwErr, srvOrdered, srvByID, srvErr)
}

func (rt *cliRuntime) wakeAndReloadMergedAgents() ([]map[string]any, error) {
	obsDebug("roster", "target is a sandbox session and cloud host is asleep, waking host to refresh roster")
	woken, wErr := rt.getBox(true)
	if wErr != nil {
		if rt.ctx.Err() != nil || isAuthError(wErr) {
			return nil, wErr
		}
		obsWarn("roster", "failed to wake cloud host, keeping existing session info", obsErr(wErr))
		return nil, nil
	}
	if woken == nil {
		return nil, nil
	}
	refreshed, refErr := loadMergedAgents(rt.ctx, rt.cfg, rt.backendClient, rt.sess, rt.gatewayClient, woken)
	if refErr != nil {
		if rt.ctx.Err() != nil || isAuthError(refErr) {
			return nil, refErr
		}
		obsWarn("roster", "failed to refresh roster after waking cloud host, keeping existing session info", obsErr(refErr))
		return nil, nil
	}
	return refreshed, nil
}

func (rt *cliRuntime) resolveTargets(specs []targetQuery, requireTemporal bool, wakeBestEffort bool) ([]map[string]any, bool, error) {
	if len(specs) == 0 {
		return nil, false, nil
	}
	if err := rt.ensureSession(); err != nil {
		return nil, false, err
	}
	srvOrdered, srvByID, srvErr := loadServerAgentsMap(rt.ctx, rt.cfg, rt.backendClient, rt.sess)
	if srvErr != nil && (rt.ctx.Err() != nil || isAuthError(srvErr)) {
		return nil, false, srvErr
	}
	if srvErr == nil && len(srvOrdered) > 0 {
		cands, matched, statusLoaded, cErr := resolveServerCandidates(rt.ctx, rt.cfg, rt.backendClient, rt.sess, srvOrdered, srvByID, specs, requireTemporal)
		if cErr != nil {
			return nil, false, cErr
		}
		if matched {
			return cands, statusLoaded, nil
		}
	}

	agents, err := rt.loadMergedWithPreloadedServer(srvOrdered, srvByID, srvErr)
	if err != nil {
		return nil, false, err
	}
	resolveAll := func(list []map[string]any) ([]map[string]any, bool, error) {
		out := make([]map[string]any, len(specs))
		allTemporal := true
		for i, spec := range specs {
			a, aErr := resolveAgent(rt.sess.AppDataDir, list, spec.query, spec.hasQuery)
			if aErr != nil {
				return nil, false, aErr
			}
			if !isServerHosted(a) {
				allTemporal = false
			}
			out[i] = a
		}
		return out, allTemporal, nil
	}

	resolved, allTemporal, err := resolveAll(agents)
	if err != nil {
		return nil, false, err
	}
	statusLoaded := srvErr == nil && allTemporal
	if wakeBestEffort && !allTemporal && rt.box == nil {
		refreshed, rErr := rt.wakeAndReloadMergedAgents()
		if rErr != nil {
			return nil, false, rErr
		}
		if refreshed != nil {
			reResolved, reAllTemporal, reErr := resolveAll(refreshed)
			if reErr != nil {
				return nil, false, reErr
			}
			return reResolved, srvErr == nil && reAllTemporal, nil
		}
	}
	return resolved, statusLoaded, nil
}

func (rt *cliRuntime) resolveTarget(query string, hasQuery bool, requireTemporal bool, wakeBestEffort bool) (map[string]any, bool, error) {
	targets, statusLoaded, err := rt.resolveTargets([]targetQuery{{query: query, hasQuery: hasQuery}}, requireTemporal, wakeBestEffort)
	if err != nil {
		return nil, false, err
	}
	return targets[0], statusLoaded, nil
}

func (rt *cliRuntime) chosenAgentWithStatus() (map[string]any, bool, error) {
	q, hasQ := rt.args.String("agent", "a")
	return rt.resolveTarget(q, hasQ, true, true)
}

func (rt *cliRuntime) chosenAgent() (map[string]any, error) {
	agent, _, err := rt.chosenAgentWithStatus()
	return agent, err
}

func runConfigInit(args ParsedArgs, cfgFlag string) (int, error) {
	target, explicit := resolveConfigPath(cfgFlag)
	if !explicit {
		target = ""
	}
	written, err := writeDefaultConfigFile(target, args.HasBool("force"))
	if err != nil {
		return 1, err
	}
	if args.HasBool("json") {
		_ = printJSON(map[string]any{"configPath": written, "created": true})
	} else {
		fmt.Println(i18n.Tf("cmd_config_init_done", i18n.Vars{"Path": written}))
	}
	return 0, nil
}

func runConfigShow(args ParsedArgs, cfg Config, obsSummary ObsConfigSummary, langSummary i18n.Summary) (int, error) {
	if len(args.Positional) >= 2 && args.Positional[1] == "path" {
		fmt.Println(cfg.ConfigPath)
		return 0, nil
	}
	appData, _ := resolveAppDataDir(cfg)
	safeBackendURL := sanitizeURLForLog(cfg.BackendURL)
	backendDecision := describePlaneProxy(cfg, PlaneBackend, cfg.BackendURL)
	gatewayDecision := describePlaneProxy(cfg, PlaneGateway, "https://sandbox-gateway.cursor.sh")
	if args.HasBool("json") {
		_ = printJSON(map[string]any{
			"configPath":    cfg.ConfigPath,
			"configLoaded":  cfg.ConfigLoaded,
			"appDataDir":    appData,
			"backendUrl":    safeBackendURL,
			"language":      langSummary,
			"observability": obsSummary,
			"proxy":         redactedProxyConfig(cfg.Proxy),
			"resolved": map[string]any{
				"backend": backendDecision,
				"gateway": gatewayDecision,
			},
		})
		return 0, nil
	}
	stateText := i18n.T("config_state_uncreated")
	if cfg.ConfigLoaded {
		stateText = i18n.T("config_state_loaded")
	}
	fmt.Println(i18n.Tf("config_line_config", i18n.Vars{"Path": cfg.ConfigPath, "State": stateText}))
	fmt.Println(i18n.Tf("config_line_data", i18n.Vars{"AppDataDir": appData}))
	fmt.Println(i18n.Tf("config_line_backend", i18n.Vars{"BackendURL": safeBackendURL}))
	fmt.Println(i18n.Tf("config_line_language", i18n.Vars{"Locale": langSummary.Locale, "Source": langSummary.Source}))
	fmt.Println(i18n.Tf("config_line_log", i18n.Vars{"Level": obsSummary.Level, "Source": obsSummary.Source}))
	fmt.Println(i18n.Tf("config_line_proxy_mode", i18n.Vars{"Mode": cfg.Proxy.Mode}))
	fmt.Println(i18n.Tf("config_line_proxy_backend", i18n.Vars{"Proxy": backendDecision.Proxy, "Source": backendDecision.Source}))
	fmt.Println(i18n.Tf("config_line_proxy_gateway", i18n.Vars{"Proxy": gatewayDecision.Proxy, "Source": gatewayDecision.Source}))
	return 0, nil
}

func (rt *cliRuntime) cmdWhoami() (int, error) {
	if err := rt.ensureSession(); err != nil {
		return 1, err
	}
	var expiresISO any
	expiresLocal := i18n.T("unknown")
	if exp, ok := jwtExpSeconds(rt.sess.AccessToken); ok {
		t := time.Unix(exp, 0)
		expiresISO = t.UTC().Format(time.RFC3339)
		expiresLocal = t.Local().Format("2006/01/02 15:04:05")
	}
	var emailVal any
	if rt.sess.Email != "" {
		emailVal = rt.sess.Email
	}
	if rt.args.HasBool("json") {
		_ = printJSON(map[string]any{
			"email":     emailVal,
			"teamId":    rt.sess.TeamID,
			"expiresAt": expiresISO,
		})
	} else {
		emailLabel := rt.sess.Email
		if emailLabel == "" {
			emailLabel = i18n.T("whoami_no_email")
		}
		fmt.Println(i18n.Tf("whoami_line_account", i18n.Vars{"Email": emailLabel}))
		fmt.Println(i18n.Tf("whoami_line_team", i18n.Vars{"TeamID": rt.sess.TeamID}))
		fmt.Println(i18n.Tf("whoami_line_expires", i18n.Vars{"Expires": expiresLocal}))
	}
	return 0, nil
}

func (rt *cliRuntime) cmdCreate() (int, error) {
	nameFlag, hasNameFlag := rt.args.String("name")
	name := strings.TrimSpace(nameFlag)
	if !hasNameFlag && len(rt.args.Positional) >= 2 {
		name = strings.TrimSpace(rt.args.Positional[1])
	}
	if name == "" {
		return 1, i18n.Err("usage_create")
	}
	if err := rt.ensureSession(); err != nil {
		return 1, err
	}
	descFlag, hasDescFlag := rt.args.String("description")
	description := strings.TrimSpace(descFlag)
	if !hasDescFlag {
		startIdx := 2
		if hasNameFlag {
			startIdx = 1
		}
		if len(rt.args.Positional) > startIdx {
			description = strings.TrimSpace(strings.Join(rt.args.Positional[startIdx:], " "))
		}
	}

	newID, err := randomUUID()
	if err != nil {
		return 1, err
	}
	useTemporal := true
	if capsResp, capsErr := backendCall(rt.ctx, rt.cfg, rt.backendClient, rt.sess, "GetGrokBotRuntimeCapabilities", map[string]any{}); capsErr == nil {
		if caps, ok := capsResp["capabilities"].(map[string]any); ok && caps != nil {
			if _, exists := caps["temporalCreationEnabled"]; exists {
				useTemporal = boolVal(caps["temporalCreationEnabled"])
			}
		}
	} else {
		obsDebugErr("backend", "failed to fetch runtime capabilities, defaulting to Temporal session", capsErr)
	}
	var created map[string]any
	if useTemporal {
		created, err = backendCall(rt.ctx, rt.cfg, rt.backendClient, rt.sess, "CreateGrokBotTemporalAgent", map[string]any{
			"agentId":                newID,
			"name":                   name,
			"description":            description,
			"harness":                2, // GrokBotAgentHarnessKind.TEMPORAL
			"introductionSuppressed": true,
			"kickstartRequested":     false,
		})
	} else {
		created, err = backendCall(rt.ctx, rt.cfg, rt.backendClient, rt.sess, "CreateGrokBotAgent", map[string]any{
			"name":                   name,
			"description":            description,
			"agentId":                newID,
			"introductionSuppressed": true,
			"kickstartRequested":     false,
		})
	}
	if err != nil {
		return 1, err
	}
	agentObj := created
	if inner, ok := created["agent"].(map[string]any); ok && inner != nil {
		agentObj = inner
	}
	id := firstNonEmpty(strVal(agentObj["agentId"]), strVal(agentObj["id"]))
	finalName := firstNonEmpty(strVal(agentObj["name"]), name)
	if rt.args.HasBool("json") {
		_ = printJSON(map[string]any{"id": id, "name": finalName})
	} else {
		fmt.Println(strings.TrimSpace(i18n.Tf("cmd_create_done", i18n.Vars{"Name": finalName, "ID": id})))
	}
	return 0, nil
}

func (rt *cliRuntime) cmdBox() (int, error) {
	b, err := rt.getBox(true)
	if err != nil {
		return 1, err
	}
	info := publicBox(b)
	if rt.args.HasBool("json") {
		_ = printJSON(info)
		return 0, nil
	}
	runState := i18n.T("unknown")
	if info.RunState != nil {
		runState = fmt.Sprint(info.RunState)
	}
	cluster := info.Cluster
	if cluster == "" {
		cluster = "-"
	}
	tokenState := i18n.T("box_token_missing")
	if info.HasGatewayToken {
		tokenState = i18n.T("box_token_ready")
	}
	fmt.Println(i18n.Tf("box_line_host", i18n.Vars{"Host": info.Host}))
	fmt.Println(i18n.Tf("box_line_state", i18n.Vars{"State": runState}))
	fmt.Println(i18n.Tf("box_line_cluster", i18n.Vars{"Cluster": cluster}))
	fmt.Println(i18n.Tf("box_line_token", i18n.Vars{"Token": tokenState}))
	return 0, nil
}

func (rt *cliRuntime) cmdHealth() (int, error) {
	b, err := rt.getBox(true)
	if err != nil {
		return 1, err
	}
	health, err := gatewayRequest(rt.ctx, rt.gatewayClient, b, http.MethodGet, "/health", nil, false)
	if err != nil {
		return 1, err
	}
	m, _ := health.(map[string]any)
	healthy := boolVal(m["ok"])
	if rt.args.HasBool("json") {
		_ = printJSON(health)
	} else if healthy {
		fmt.Println(i18n.T("health_ok"))
	} else {
		fmt.Println(i18n.T("health_unhealthy"))
	}
	if !healthy {
		return 1, nil
	}
	return 0, nil
}

func (rt *cliRuntime) cmdAgentSend() (int, error) {
	prompt := strings.TrimSpace(strings.Join(rt.args.Positional[1:], " "))
	fromQ, _ := rt.args.String("from")
	toQ, hasTo := rt.args.String("to", "agent", "a")
	return rt.sendAgentToAgentMessage(fromQ, toQ, hasTo, prompt)
}

func (rt *cliRuntime) sendAgentToAgentMessage(fromQuery string, toQuery string, hasTo bool, text string) (int, error) {
	fromTrimmed := strings.TrimSpace(fromQuery)
	if fromTrimmed == "" {
		return 1, i18n.Err("err_agent_send_missing_from")
	}
	toTrimmed := strings.TrimSpace(toQuery)
	if !hasTo || toTrimmed == "" {
		return 1, i18n.Err("err_agent_send_missing_to")
	}
	if _, hasAttach := rt.args.Values("attach", "attachment"); hasAttach {
		return 1, i18n.Err("err_agent_send_no_attach")
	}
	if _, hasQuote := rt.args.String("quote"); hasQuote {
		return 1, i18n.Err("err_agent_send_no_quote")
	}
	if strings.TrimSpace(text) == "" {
		return 1, i18n.Err("err_missing_message_text")
	}

	targets, _, err := rt.resolveTargets([]targetQuery{
		{query: fromTrimmed, hasQuery: true},
		{query: toTrimmed, hasQuery: true},
	}, true, true)
	if err != nil {
		return 1, err
	}
	fromBot, toTarget := targets[0], targets[1]

	waitSess := rt.openWaitSession(toTarget, rt.args.HasBool("wait"), true)
	defer waitSess.Close()

	msgID, err := randomUUID()
	if err != nil {
		return 1, err
	}
	nowStr := strconv.FormatInt(time.Now().UnixMilli(), 10)
	payload := map[string]any{
		"fromAgentId": strVal(fromBot["id"]),
		"toAgentId":   strVal(toTarget["id"]),
		"messageId":   msgID,
		"text":        text,
		"sentAtMs":    nowStr,
	}
	if replyTo, ok := rt.args.String("reply-to"); ok && strings.TrimSpace(replyTo) != "" {
		payload["replyToId"] = strings.TrimSpace(replyTo)
	}

	res, err := backendCall(rt.ctx, rt.cfg, rt.backendClient, rt.sess, "SendGrokBotAgentMessage", payload)
	if err != nil {
		return 1, err
	}
	state, deliveryCode := classifyAgentMessageDelivery(res)
	if state == "refused" {
		return 1, i18n.Errf("err_agent_send_refused", i18n.Vars{"Code": deliveryCode})
	}

	targetID := strVal(toTarget["id"])
	targetName := firstNonEmpty(strVal(toTarget["name"]), strVal(res["targetName"]), targetID)
	if !rt.args.HasBool("wait") {
		if rt.args.HasBool("json") {
			_ = printJSON(map[string]any{
				"fromAgentId": strVal(fromBot["id"]),
				"fromName":    strVal(fromBot["name"]),
				"toAgentId":   targetID,
				"toName":      targetName,
				"messageId":   msgID,
				"clientNonce": msgID,
				"delivery":    deliveryCode,
				"result":      res,
			})
		} else {
			fmt.Println(i18n.Tf("cmd_agent_send_done", i18n.Vars{
				"From": firstNonEmpty(strVal(fromBot["name"]), strVal(fromBot["id"])),
				"To":   targetName,
				"Code": deliveryCode,
			}))
		}
		return 0, nil
	}

	turn, wErr := waitSess.Wait(TurnAnchor{
		ClientNonce:         msgID,
		BaselineSnapshotSeq: int64Val(toTarget["snapshotSeq"]),
		RequireContinuation: true,
	})
	if wErr != nil {
		return 1, wErr
	}
	return emitTurnOutcome(rt.args, targetID, map[string]any{
		"fromAgentId": strVal(fromBot["id"]),
		"fromName":    strVal(fromBot["name"]),
		"messageId":   msgID,
		"clientNonce": msgID,
		"delivery":    deliveryCode,
	}, turn)
}

func (rt *cliRuntime) cmdAgents() (int, error) {
	if err := rt.ensureSession(); err != nil {
		return 1, err
	}
	var (
		box        *BoxInfo
		gwList     []map[string]any
		gwErr      error
		srvOrdered []map[string]any
		srvByID    map[string]map[string]any
		srvErr     error
		wg         sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		b, bErr := ensureBoxWithWake(rt.ctx, rt.cfg, rt.backendClient, rt.sess, false)
		if bErr != nil {
			return
		}
		box = b
		if rt.gatewayClient != nil && box != nil && strings.TrimSpace(box.GatewayURL) != "" {
			var list []map[string]any
			list, gwErr = loadAgents(rt.ctx, rt.sess.AppDataDir, rt.gatewayClient, box)
			if gwErr == nil {
				gwList = filterNonRoomAgents(list)
			}
		}
	}()
	go func() {
		defer wg.Done()
		srvOrdered, srvByID, srvErr = loadServerAgentsMap(rt.ctx, rt.cfg, rt.backendClient, rt.sess)
	}()
	wg.Wait()
	if rt.ctx.Err() != nil {
		return 1, rt.ctx.Err()
	}
	rt.checkedAwake = true
	rt.box = box

	agents, err := mergeLoadedAgents(rt.ctx, rt.cfg, rt.backendClient, rt.sess, gwList, gwErr, srvOrdered, srvByID, srvErr)
	if err != nil {
		return 1, err
	}
	if rt.args.HasBool("json") {
		_ = printJSON(agents)
	} else {
		printAgents(rt.sess.AppDataDir, agents)
	}
	return 0, nil
}

func (rt *cliRuntime) cmdTail() (int, error) {
	limit, err := rt.args.PositiveInt("limit", 20)
	if err != nil {
		return 1, err
	}
	agent, err := rt.chosenAgent()
	if err != nil {
		return 1, err
	}
	entries, err := latestEntriesForTarget(rt.ctx, rt.cfg, rt.backendClient, rt.sess, rt.gatewayClient, rt.box, agent, limit)
	if err != nil {
		return 1, err
	}
	if rt.args.HasBool("json") {
		_ = printJSON(map[string]any{"entries": entries})
	} else {
		fmt.Printf("%s  %s\n", strVal(agent["name"]), strVal(agent["id"]))
		printTail(entries)
	}
	return 0, nil
}

func (rt *cliRuntime) cmdDelete() (int, error) {
	target, hasTarget := rt.args.String("agent", "a")
	if !hasTarget && len(rt.args.Positional) >= 2 {
		target = rt.args.Positional[1]
		hasTarget = true
	}
	if !hasTarget || strings.TrimSpace(target) == "" {
		return 1, i18n.Err("err_delete_missing_target")
	}
	agent, _, err := rt.resolveTarget(target, true, true, false)
	if err != nil {
		return 1, err
	}
	if !isServerHosted(agent) && rt.box == nil {
		if _, wErr := rt.getBox(true); wErr != nil {
			return 1, wErr
		}
	}
	agentID := strVal(agent["id"])
	agentName := strVal(agent["name"])
	if err := deleteAgentEverywhere(rt.ctx, rt.cfg, rt.backendClient, rt.sess, rt.gatewayClient, rt.box, agent); err != nil {
		return 1, err
	}
	if rt.args.HasBool("json") {
		_ = printJSON(map[string]any{"id": agentID, "name": agentName, "deleted": true})
	} else {
		fmt.Println(i18n.Tf("cmd_delete_done", i18n.Vars{"Name": agentName}))
	}
	return 0, nil
}

func (rt *cliRuntime) cmdStop() (int, error) {
	q, hasQ := rt.args.String("agent", "a")
	agent, _, err := rt.resolveTarget(q, hasQ, false, false)
	if err != nil {
		return 1, err
	}
	agentID := strVal(agent["id"])
	agentName := strVal(agent["name"])
	result, hadActive, err := stopTargetAgent(rt.ctx, rt.cfg, rt.backendClient, rt.sess, agent)
	if err != nil {
		return 1, err
	}
	if rt.args.HasBool("json") {
		_ = printJSON(map[string]any{"agentId": agentID, "name": agentName, "result": result})
	} else if hadActive {
		fmt.Println(i18n.Tf("cmd_stop_done", i18n.Vars{"Name": agentName}))
	} else {
		fmt.Println(i18n.Tf("cmd_stop_not_running", i18n.Vars{"Name": agentName}))
	}
	return 0, nil
}

func (rt *cliRuntime) cmdPending() (int, error) {
	agent, statusLoaded, err := rt.chosenAgentWithStatus()
	if err != nil {
		return 1, err
	}
	agentID := strVal(agent["id"])
	var entries []map[string]any
	if isServerHosted(agent) && !statusLoaded && rt.backendClient != nil && rt.sess != nil {
		statusCopy := maps.Clone(agent)
		agentSnap := maps.Clone(agent)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			enrichAgentsWithBackendStatuses(rt.ctx, rt.cfg, rt.backendClient, rt.sess, map[string]map[string]any{agentID: statusCopy}, []string{agentID})
		}()
		go func() {
			defer wg.Done()
			entries, err = latestEntriesForTarget(rt.ctx, rt.cfg, rt.backendClient, rt.sess, rt.gatewayClient, rt.box, agentSnap, 40)
		}()
		wg.Wait()
		if err != nil {
			return 1, err
		}
		agent = statusCopy
	} else {
		entries, err = latestEntriesForTarget(rt.ctx, rt.cfg, rt.backendClient, rt.sess, rt.gatewayClient, rt.box, agent, 40)
		if err != nil {
			return 1, err
		}
	}
	cards := pendingCards(entries, agentID)
	waiting := agent["awaitingUserResponse"]
	if rt.args.HasBool("json") {
		_ = printJSON(map[string]any{
			"agentId":              agentID,
			"awaitingUserResponse": waiting,
			"cards":                cards,
		})
		return 0, nil
	}
	fmt.Printf("%s  %s\n", strVal(agent["name"]), agentState(agent))
	if len(cards) == 0 {
		if wm, ok := waiting.(map[string]any); ok {
			if reason := formatAwaitingReason(wm); reason != "" {
				fmt.Println(clipText(reason, 500))
			}
		}
	}
	printCards(cards)
	return 0, nil
}

func resolveWidgetAnswer(card PendingCard, answer string) (wireValue, displayValue string, err error) {
	wireValue = answer
	displayValue = answer
	if positiveIntPattern.MatchString(answer) {
		if idx, convErr := strconv.Atoi(answer); convErr == nil && idx >= 1 && idx <= len(card.Options) {
			displayValue = card.Options[idx-1]
			wireValue = displayValue
			if idx <= len(card.OptionValues) && card.OptionValues[idx-1] != "" {
				wireValue = card.OptionValues[idx-1]
			}
			return wireValue, displayValue, nil
		}
	}
	if len(card.Options) == 0 {
		return wireValue, displayValue, nil
	}
	matchedIdx := -1
	for i, opt := range card.Options {
		if opt == answer || (i < len(card.OptionValues) && card.OptionValues[i] == answer) {
			matchedIdx = i
			break
		}
	}
	if matchedIdx >= 0 {
		displayValue = card.Options[matchedIdx]
		wireValue = displayValue
		if matchedIdx < len(card.OptionValues) && card.OptionValues[matchedIdx] != "" {
			wireValue = card.OptionValues[matchedIdx]
		}
		return wireValue, displayValue, nil
	}
	if !card.AllowCustom {
		return "", "", i18n.Errf("err_widget_invalid_option", i18n.Vars{"Options": strings.Join(card.Options, i18n.T("list_separator"))})
	}
	return wireValue, displayValue, nil
}

func (rt *cliRuntime) cmdReply() (int, error) {
	answer := strings.TrimSpace(strings.Join(rt.args.Positional[1:], " "))
	if answer == "" {
		return 1, i18n.Err("usage_reply")
	}
	agent, err := rt.chosenAgent()
	if err != nil {
		return 1, err
	}
	agentID := strVal(agent["id"])
	entries, err := latestEntriesForTarget(rt.ctx, rt.cfg, rt.backendClient, rt.sess, rt.gatewayClient, rt.box, agent, 40)
	if err != nil {
		return 1, err
	}
	var widgetCards []PendingCard
	for _, c := range pendingCards(entries, agentID) {
		if c.Kind == "widget" {
			widgetCards = append(widgetCards, c)
		}
	}
	entryID, hasEntry := rt.args.String("entry")
	card, err := selectCard(widgetCards, entryID, hasEntry)
	if err != nil {
		return 1, err
	}
	wireValue, displayValue, err := resolveWidgetAnswer(card, answer)
	if err != nil {
		return 1, err
	}

	waitSess := rt.openWaitSession(agent, rt.args.HasBool("wait"), true)
	defer waitSess.Close()

	result, err := backendCall(rt.ctx, rt.cfg, rt.backendClient, rt.sess, "RespondGrokBotWidget", map[string]any{
		"agentId":   agentID,
		"entryId":   card.EntryID,
		"value":     wireValue,
		"sessionId": "",
	})
	if err != nil {
		return 1, err
	}
	if reason, refused := extractWireRefusal(result); refused {
		return 1, i18n.Errf("err_reply_submit_failed", i18n.Vars{"Reason": reason})
	}
	if accepted, ok := result["accepted"].(bool); ok && !accepted {
		return 1, i18n.Err("err_reply_not_accepted")
	}

	if !rt.args.HasBool("wait") {
		if rt.args.HasBool("json") {
			_ = printJSON(map[string]any{"entryId": card.EntryID, "value": wireValue, "label": displayValue, "result": result})
		} else {
			fmt.Println(i18n.Tf("cmd_reply_done", i18n.Vars{"Value": displayValue}))
		}
		return 0, nil
	}

	turn, err := waitSess.Wait(TurnAnchor{
		HasAfterSeq:         true,
		AfterSeq:            int64Val(card.Seq),
		IgnoreCardEntryID:   card.EntryID,
		BaselineSnapshotSeq: int64Val(agent["snapshotSeq"]),
		RequireContinuation: true,
	})
	if err != nil {
		return 1, err
	}
	return emitTurnOutcome(rt.args, agentID, map[string]any{
		"entryId": card.EntryID,
		"value":   wireValue,
		"label":   displayValue,
	}, turn)
}

func (rt *cliRuntime) cmdAllowDeny(allowing bool) (int, error) {
	agent, err := rt.chosenAgent()
	if err != nil {
		return 1, err
	}
	agentID := strVal(agent["id"])
	entries, err := latestEntriesForTarget(rt.ctx, rt.cfg, rt.backendClient, rt.sess, rt.gatewayClient, rt.box, agent, 40)
	if err != nil {
		return 1, err
	}
	var nonWidget []PendingCard
	for _, c := range pendingCards(entries, agentID) {
		if c.Kind != "widget" {
			nonWidget = append(nonWidget, c)
		}
	}
	entryID, hasEntry := rt.args.String("entry")
	card, err := selectCard(nonWidget, entryID, hasEntry)
	if err != nil {
		return 1, err
	}
	if card.Kind == "meeting" || card.Kind == "desktop" {
		return 1, i18n.Err("err_card_desktop_only")
	}
	if card.RequestID == "" {
		return 1, i18n.Err("err_card_missing_request_id")
	}

	always := rt.args.HasBool("always")
	resolution := 2
	if allowing {
		resolution = 1
		if always {
			resolution = 3
		}
	}
	var resolutionName string
	if card.Kind == "local-tool" {
		switch {
		case !allowing:
			resolutionName = "deny"
		case always:
			resolutionName = "always"
		default:
			resolutionName = "allow_once"
		}
	} else {
		switch {
		case !allowing:
			resolutionName = "denied"
		case always:
			resolutionName = "always"
		default:
			resolutionName = "approved"
		}
	}

	waitSess := rt.openWaitSession(agent, rt.args.HasBool("wait"), true)
	defer waitSess.Close()

	var result map[string]any
	if card.Kind == "local-tool" {
		result, err = backendCall(rt.ctx, rt.cfg, rt.backendClient, rt.sess, "ResolveGrokBotLocalToolPermission", map[string]any{
			"agentId":    agentID,
			"entryId":    card.EntryID,
			"requestId":  card.RequestID,
			"resolution": resolution,
		})
	} else {
		result, err = backendCall(rt.ctx, rt.cfg, rt.backendClient, rt.sess, "ResolveGrokBotAutoReviewApproval", map[string]any{
			"agentId":          agentID,
			"requestId":        card.RequestID,
			"resolution":       resolution,
			"approvalPlatform": "desktop",
		})
	}
	if err != nil {
		return 1, err
	}
	if reason, refused := extractWireRefusal(result); refused {
		return 1, i18n.Errf("err_approval_refused", i18n.Vars{"Reason": reason})
	}
	if dispatched, ok := result["dispatched"].(bool); ok && !dispatched {
		return 1, i18n.Err("err_approval_not_accepted")
	}

	if !rt.args.HasBool("wait") {
		if rt.args.HasBool("json") {
			_ = printJSON(map[string]any{"entryId": card.EntryID, "resolution": resolutionName, "result": result})
		} else if allowing {
			fmt.Println(i18n.Tf("cmd_allow_done", i18n.Vars{"EntryID": card.EntryID, "Resolution": resolutionName}))
		} else {
			fmt.Println(i18n.Tf("cmd_deny_done", i18n.Vars{"EntryID": card.EntryID, "Resolution": resolutionName}))
		}
		return 0, nil
	}

	turn, err := waitSess.Wait(TurnAnchor{
		HasAfterSeq:         true,
		AfterSeq:            int64Val(card.Seq),
		IgnoreCardEntryID:   card.EntryID,
		BaselineSnapshotSeq: int64Val(agent["snapshotSeq"]),
		RequireContinuation: true,
	})
	if err != nil {
		return 1, err
	}
	return emitTurnOutcome(rt.args, agentID, map[string]any{
		"entryId":    card.EntryID,
		"resolution": resolutionName,
	}, turn)
}

func (rt *cliRuntime) cmdWait() (int, error) {
	agent, err := rt.chosenAgent()
	if err != nil {
		return 1, err
	}
	agentID := strVal(agent["id"])
	nonce, _ := rt.args.String("nonce")
	trimmedNonce := strings.TrimSpace(nonce)
	anchor := TurnAnchor{
		ClientNonce:         trimmedNonce,
		RequireContinuation: trimmedNonce != "",
	}
	waitSess := rt.openWaitSession(agent, true, false)
	defer waitSess.Close()
	turn, err := waitSess.Wait(anchor)
	if err != nil {
		return 1, err
	}
	extra := map[string]any{}
	if anchor.ClientNonce != "" {
		extra["clientNonce"] = anchor.ClientNonce
	}
	return emitTurnOutcome(rt.args, agentID, extra, turn)
}

func (rt *cliRuntime) cmdSend() (int, error) {
	prompt := strings.TrimSpace(strings.Join(rt.args.Positional[1:], " "))
	if fromQ, hasFrom := rt.args.String("from"); hasFrom && strings.TrimSpace(fromQ) != "" {
		toQ, hasTo := rt.args.String("to", "agent", "a")
		return rt.sendAgentToAgentMessage(fromQ, toQ, hasTo, prompt)
	}
	attachSpecs, _ := rt.args.Values("attach", "attachment")
	if slices.Contains(attachSpecs, "") {
		return 1, i18n.Err("err_attach_empty_path")
	}
	if prompt == "" && len(attachSpecs) == 0 {
		return 1, i18n.Err("err_send_empty")
	}
	replyToRaw, hasReplyTo := rt.args.String("reply-to")
	quoteRaw, hasQuote := rt.args.String("quote")
	if hasQuote && strings.TrimSpace(quoteRaw) != "" && (!hasReplyTo || strings.TrimSpace(replyToRaw) == "") {
		return 1, i18n.Err("err_quote_requires_reply_to")
	}

	agent, err := rt.chosenAgent()
	if err != nil {
		return 1, err
	}
	agentID := strVal(agent["id"])
	agentName := strVal(agent["name"])

	var uploadedPaths []string
	var uploadedNames []string
	if len(attachSpecs) > 0 {
		uploadedPaths, uploadedNames, err = uploadUserAttachments(rt.ctx, rt.cfg, rt.backendClient, rt.sess, agentID, attachSpecs)
		if err != nil {
			return 1, err
		}
	}

	nowStr := strconv.FormatInt(time.Now().UnixMilli(), 10)
	clientNonce, err := randomUUID()
	if err != nil {
		return 1, err
	}

	// With --wait, open event streams (gateway SSE and WatchGrokBotTranscripts) before sending so fast responses are not missed.
	waitSess := rt.openWaitSession(agent, rt.args.HasBool("wait"), true)
	defer waitSess.Close()

	sendReq := map[string]any{
		"agentId":                    agentID,
		"messageId":                  clientNonce,
		"text":                       prompt,
		"sentAtMs":                   nowStr,
		"composedAtMs":               nowStr,
		"enterEpochMs":               nowStr,
		"rendersMcpElicitationForms": true,
		"renderedCardKinds":          defaultRenderedCardKinds,
	}
	if len(uploadedPaths) > 0 {
		sendReq["attachmentPaths"] = uploadedPaths
		sendReq["attachmentNames"] = uploadedNames
	}
	if hasReplyTo && strings.TrimSpace(replyToRaw) != "" {
		sendReq["replyToId"] = strings.TrimSpace(replyToRaw)
		if hasQuote && strings.TrimSpace(quoteRaw) != "" {
			sendReq["replyQuote"] = quoteRaw
		}
	}

	result, err := backendCall(rt.ctx, rt.cfg, rt.backendClient, rt.sess, "SendGrokBotUserMessage", sendReq)
	if err != nil {
		return 1, err
	}

	deliveryState := classifySendDelivery(result)
	switch deliveryState {
	case "refused":
		if reason, ok := extractWireRefusal(result); ok {
			return 1, i18n.Errf("err_send_failed_reason", i18n.Vars{"Reason": reason})
		}
		return 1, i18n.Err("err_send_failed")
	case "unknown":
		return 1, i18n.Errf("err_send_unknown_delivery", i18n.Vars{"Delivery": result["delivery"]})
	}

	extraOut := map[string]any{"clientNonce": clientNonce}
	if len(uploadedPaths) > 0 {
		extraOut["attachmentPaths"] = uploadedPaths
		extraOut["attachmentNames"] = uploadedNames
	}

	waiting := rt.args.HasBool("wait")
	if deliveryState != "accepted" {
		acceptState, acceptBody, aErr := waitForAcceptance(rt.ctx, rt.cfg, rt.backendClient, rt.sess, agentID, clientNonce)
		if aErr != nil {
			if waiting && errors.Is(rt.ctx.Err(), context.DeadlineExceeded) {
				return emitTurnOutcome(rt.args, agentID, extraOut, TurnResult{
					State:   "timeout",
					Entries: []map[string]any{},
					Blocks:  []PendingCard{},
					Agent:   agent,
				})
			}
			return 1, aErr
		}
		if acceptState == "rejected" {
			if code := strVal(acceptBody["rejectionCode"]); code != "" {
				return 1, i18n.Errf("err_send_rejected_code", i18n.Vars{"Code": code})
			}
			return 1, i18n.Err("err_send_rejected")
		}
		if !waiting && acceptState != "accepted" {
			return 1, i18n.Err("err_send_unconfirmed")
		}
	}

	if !waiting {
		if rt.args.HasBool("json") {
			out := map[string]any{
				"agentId":     agentID,
				"name":        agentName,
				"clientNonce": clientNonce,
				"result":      result,
			}
			if len(uploadedPaths) > 0 {
				out["attachmentPaths"] = uploadedPaths
				out["attachmentNames"] = uploadedNames
			}
			_ = printJSON(out)
		} else {
			fmt.Println(i18n.Tf("cmd_send_done", i18n.Vars{"Name": agentName}))
		}
		return 0, nil
	}

	turn, err := waitSess.Wait(TurnAnchor{
		ClientNonce:         clientNonce,
		BaselineSnapshotSeq: int64Val(agent["snapshotSeq"]),
		RequireContinuation: true,
	})
	if err != nil {
		return 1, err
	}
	return emitTurnOutcome(rt.args, agentID, extraOut, turn)
}

func (rt *cliRuntime) cmdCall() (int, error) {
	isBackend := rt.args.HasBool("backend")
	name := ""
	if len(rt.args.Positional) >= 2 {
		name = rt.args.Positional[1]
	}
	if name == "" || !gatewayCmdPattern.MatchString(name) {
		if isBackend {
			return 1, i18n.Err("usage_call_backend")
		}
		return 1, i18n.Err("usage_call")
	}
	if isBackend {
		if !isSafeReadOnlyBackendMethod(name) && !rt.args.HasBool("unsafe") {
			return 1, i18n.Errf("err_call_unsafe_backend", i18n.Vars{"Name": name})
		}
	} else if unsafeCommands[name] && !rt.args.HasBool("unsafe") {
		return 1, i18n.Errf("err_call_unsafe_gateway", i18n.Vars{"Name": name})
	}

	var payload any = map[string]any{}
	if bodyStr, ok := rt.args.String("body"); ok {
		if err := json.Unmarshal([]byte(bodyStr), &payload); err != nil {
			return 1, i18n.Err("err_body_invalid_json")
		}
	}
	if isBackend {
		if _, ok := payload.(map[string]any); !ok {
			return 1, i18n.Err("err_body_must_be_object")
		}
		if err := rt.ensureSession(); err != nil {
			return 1, err
		}
		result, err := backendCall(rt.ctx, rt.cfg, rt.backendClient, rt.sess, name, payload)
		if err != nil {
			return 1, err
		}
		_ = printJSON(result)
		return 0, nil
	}

	b, err := rt.getBox(true)
	if err != nil {
		return 1, err
	}
	result, err := gatewayCall(rt.ctx, rt.gatewayClient, b, name, payload, rt.args.HasBool("unsafe"))
	if err != nil {
		return 1, err
	}
	_ = printJSON(result)
	return 0, nil
}

func run(ctx context.Context, argv []string) (exitCode int, err error) {
	defer i18n.ResetDefault()

	sysLocales := platform.DetectSystemLocales()
	envLang := os.Getenv("GROKBOT_LANG")
	if _, lErr := i18n.Configure(i18n.ConfigureOptions{
		FlagLang:      preScanLangFlag(argv),
		EnvLang:       envLang,
		SystemLocales: sysLocales,
	}); lErr != nil {
		if _, lErr2 := i18n.Configure(i18n.ConfigureOptions{
			EnvLang:       envLang,
			SystemLocales: sysLocales,
		}); lErr2 != nil {
			_, _ = i18n.Configure(i18n.ConfigureOptions{
				SystemLocales: sysLocales,
			})
		}
	}

	args := parseArgs(argv)
	if args.Err != nil {
		return 1, args.Err
	}
	for _, item := range []struct {
		key     string
		display string
	}{
		{"config", "--config"},
		{"proxy", "--proxy"},
		{"lang", "--lang"},
		{"log-level", "--log-level"},
		{"agent", "--agent"},
		{"a", "-a"},
		{"entry", "--entry"},
		{"nonce", "--nonce"},
		{"reply-to", "--reply-to"},
		{"quote", "--quote"},
		{"from", "--from"},
		{"to", "--to"},
	} {
		if val, explicit := args.String(item.key); explicit && strings.TrimSpace(val) == "" {
			return 1, i18n.Errf("err_flag_empty", i18n.Vars{"Flag": item.display})
		}
	}

	flagLang, _ := args.String("lang")
	if _, lErr := i18n.Configure(i18n.ConfigureOptions{
		FlagLang:      flagLang,
		EnvLang:       envLang,
		SystemLocales: sysLocales,
	}); lErr != nil {
		return 1, lErr
	}

	cfgFlag, _ := args.String("config")
	if len(args.Positional) == 0 || args.HasBool("help") || args.HasBool("h") || args.Positional[0] == "help" {
		if strings.TrimSpace(flagLang) == "" && strings.TrimSpace(envLang) == "" {
			if cfgLang := readConfigLangBestEffort(cfgFlag); cfgLang != "" {
				_, _ = i18n.Configure(i18n.ConfigureOptions{
					ConfigLang:    cfgLang,
					SystemLocales: sysLocales,
				})
			}
		}
		usage()
		return 0, nil
	}

	runStarted := time.Now()
	if _, oErr := configureObserver(args, "", runStarted); oErr != nil {
		return 1, oErr
	}
	defer resetDefaultObserver()

	command := args.Positional[0]
	proxyFlag, _ := args.String("proxy")
	parentCtx := ctx
	defer func() {
		if parentCtx.Err() != nil && errors.Is(err, context.Canceled) {
			exitCode = 130
			err = i18n.Err("err_canceled")
		}
		obsDebugErr("cli", "command finished", err,
			slog.String("command", command),
			slog.Int("exitCode", exitCode),
			slog.Int64("durationMs", time.Since(runStarted).Milliseconds()),
		)
	}()

	// Apply a single top-level command deadline when --timeout is set or for wait commands.
	_, hasExplicitTimeout := args.String("timeout")
	if hasExplicitTimeout || command == "wait" || args.HasBool("wait") {
		timeoutSec, tErr := args.PositiveFloat("timeout", 180)
		if tErr != nil {
			return 1, tErr
		}
		if timeoutSec > maxTimeoutSeconds {
			return 1, i18n.Err("err_timeout_out_of_range")
		}
		timeoutDur := time.Duration(timeoutSec * float64(time.Second))
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(parentCtx, timeoutDur)
		defer cancel()
	}

	if command == "config" && len(args.Positional) >= 2 && args.Positional[1] == "init" {
		if args.HasBool("force") && strings.TrimSpace(flagLang) == "" && strings.TrimSpace(envLang) == "" {
			if cfgLang := readConfigLangBestEffort(cfgFlag); cfgLang != "" {
				_, _ = i18n.Configure(i18n.ConfigureOptions{
					ConfigLang:    cfgLang,
					SystemLocales: sysLocales,
				})
			}
		}
		return runConfigInit(args, cfgFlag)
	}

	cfg, err := loadConfig(cfgFlag, proxyFlag)
	if err != nil {
		return 1, err
	}
	langSummary, err := i18n.Configure(i18n.ConfigureOptions{
		FlagLang:      flagLang,
		EnvLang:       envLang,
		ConfigLang:    cfg.Lang,
		SystemLocales: sysLocales,
	})
	if err != nil {
		return 1, err
	}
	obsSummary, err := configureObserver(args, cfg.LogLevel, runStarted)
	if err != nil {
		return 1, err
	}
	if obsDebugEnabled() {
		bDec := describePlaneProxy(cfg, PlaneBackend, cfg.BackendURL)
		gDec := describePlaneProxy(cfg, PlaneGateway, "https://sandbox-gateway.cursor.sh")
		obsDebug("cli", "command started",
			slog.String("command", command),
			slog.String("buildMode", obsSummary.BuildMode),
			slog.String("lang", langSummary.Locale),
			slog.String("langSource", langSummary.Source),
			slog.String("logSource", obsSummary.Source),
			slog.Bool("configLoaded", cfg.ConfigLoaded),
			slog.String("backendProxy", bDec.Proxy),
			slog.String("backendProxySrc", bDec.Source),
			slog.String("gatewayProxy", gDec.Proxy),
			slog.String("gatewayProxySrc", gDec.Source),
		)
	}

	if command == "config" {
		return runConfigShow(args, cfg, obsSummary, langSummary)
	}

	backendClient := newHTTPClient(cfg.Proxy, PlaneBackend)
	gatewayClient := newHTTPClient(cfg.Proxy, PlaneGateway)
	defer backendClient.CloseIdleConnections()
	defer gatewayClient.CloseIdleConnections()

	rt := &cliRuntime{
		ctx:           ctx,
		args:          args,
		cfg:           cfg,
		backendClient: backendClient,
		gatewayClient: gatewayClient,
	}

	switch command {
	case "whoami":
		return rt.cmdWhoami()
	case "create", "new":
		return rt.cmdCreate()
	case "box":
		return rt.cmdBox()
	case "health":
		return rt.cmdHealth()
	case "agent-send":
		return rt.cmdAgentSend()
	case "agents", "list":
		return rt.cmdAgents()
	case "tail":
		return rt.cmdTail()
	case "delete":
		return rt.cmdDelete()
	case "stop":
		return rt.cmdStop()
	case "pending":
		return rt.cmdPending()
	case "reply":
		return rt.cmdReply()
	case "allow", "deny":
		return rt.cmdAllowDeny(command == "allow")
	case "wait":
		return rt.cmdWait()
	case "send":
		return rt.cmdSend()
	case "call":
		return rt.cmdCall()
	default:
		return 1, i18n.Errf("err_unknown_command", i18n.Vars{"Command": command})
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	code, err := run(ctx, os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}
