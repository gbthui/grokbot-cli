package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCLIGuardrailsAndCallAllowlist(t *testing.T) {
	// 0. help / --help exits 0 and prints usage to stdout (including --lang, --quote, list/new aliases, and log/timeout options).
	if code, out, _, err := runCLICaptured(t, context.Background(), []string{"--lang", "zh-CN", "--help"}); err != nil || code != 0 ||
		!strings.Contains(out, "grokbot whoami") || !strings.Contains(out, "[--attach <文件路径>]...") ||
		!strings.Contains(out, "--lang <语言>") || !strings.Contains(out, "GROKBOT_LANG") ||
		!strings.Contains(out, "--quote") || !strings.Contains(out, "list") || !strings.Contains(out, "new") ||
		!strings.Contains(out, "GROKBOT_DEBUG") || !strings.Contains(out, "GROKBOT_LOG_FORMAT") || !strings.Contains(out, "180") {
		t.Fatalf("--lang zh-CN --help failed: code=%d err=%v out=%s", code, err, out)
	}
	if code, out, _, err := runCLICaptured(t, context.Background(), []string{"--lang", "zh-TW", "--help"}); err != nil || code != 0 ||
		!strings.Contains(out, "grokbot whoami") || !strings.Contains(out, "[--attach <檔案路徑>]...") ||
		!strings.Contains(out, "--lang <語言>") || !strings.Contains(out, "GROKBOT_LANG") ||
		!strings.Contains(out, "--quote") || !strings.Contains(out, "list") || !strings.Contains(out, "new") ||
		!strings.Contains(out, "GROKBOT_DEBUG") || !strings.Contains(out, "GROKBOT_LOG_FORMAT") || !strings.Contains(out, "180") {
		t.Fatalf("--lang zh-TW --help failed: code=%d err=%v out=%s", code, err, out)
	}
	if code, out, _, err := runCLICaptured(t, context.Background(), []string{"--lang", "en", "--help"}); err != nil || code != 0 ||
		!strings.Contains(out, "grokbot whoami") || !strings.Contains(out, "[--attach <file-path>]...") ||
		!strings.Contains(out, "--lang <locale>") || !strings.Contains(out, "GROKBOT_LANG") ||
		!strings.Contains(out, "--quote") || !strings.Contains(out, "list") || !strings.Contains(out, "new") ||
		!strings.Contains(out, "GROKBOT_DEBUG") || !strings.Contains(out, "GROKBOT_LOG_FORMAT") || !strings.Contains(out, "180") {
		t.Fatalf("--lang en --help failed: code=%d err=%v out=%s", code, err, out)
	}

	var (
		httpCalls        atomic.Int32
		ensureCalls      atomic.Int32
		startFreshCalls  atomic.Int32
		gatewayReadCalls atomic.Int32
		oauthCalls       atomic.Int32
	)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/oauth/token":
			oauthCalls.Add(1)
			_, _ = w.Write([]byte(`{"access_token":"unexpected","refresh_token":"unexpected"}`))
		case "/" + connectService + "/EnsureSandBox":
			ensureCalls.Add(1)
			_, _ = fmt.Fprintf(w, `{"gatewayUrl":%q,"gatewayToken":"gw-tok","runState":1}`, srv.URL)
		case "/" + connectService + "/GetGrokBotRuntimeCapabilities",
			"/" + connectService + "/ListGrokBotAgents",
			"/" + connectService + "/ListGrokBotUserFormVaultKeys",
			"/" + connectService + "/ReadGrokBotGroupChatDocument",
			"/" + connectService + "/SearchGrokBotTranscripts",
			"/" + connectService + "/BrowseGrokBotTeamAgents",
			"/" + connectService + "/HasGrokBotAgentPastMeetings",
			"/" + connectService + "/ResolveGrokBotAttachmentReads",
			"/" + connectService + "/ResolveGrokBotAgentFileReads":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/" + connectService + "/StartFreshGrokBotConversation":
			startFreshCalls.Add(1)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/readAttachmentText":
			gatewayReadCalls.Add(1)
			_, _ = w.Write([]byte(`{"text":"hello"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	env := newTestCLIEnv(t, srv.URL)

	// 1. Removed room commands, empty target flags, and unknown commands fail before any network request (even with an expired token, without refreshing or modifying files on disk).
	offlineRejected := [][]string{
		{"rooms"},
		{"room", "list"},
		{"group", "log", "--agent", "Alpha"},
		{"group", "leave", "--agent", "Alpha"},
		{"send", "--agent=", "hi"},
		{"send", "-a=", "hi"},
		{"send", "--agent", "Alpha", "--reply-to=", "hi"},
		{"wait", "--nonce="},
		{"reply", "--entry=", "1"},
		{"agent-send", "--from=", "--to", "Beta", "hi"},
		{"agent-send", "--from", "Alpha", "--to=", "hi"},
		{"agents", "--lang="},
		{"agents", "--lang", "xx-YY"},
		{"agents", "--log-level="},
		{"--wat"},
		{"--agent"},
		{"--debug=banana"},
		{"wait", "--timeout", "1e20"},
		{"tail", "--limit", "0.5"},
		{"tail", "--limit", "1e30"},
		{"tail", "--limit", "0"},
		{"send", "--agent", "Alpha", "--reply-to", "e1", "--quote=", "hi"},
		{"agent-send", "--from", "Alpha", "--to", "Beta", "--quote", "原文", "hi"},
		{"agent-send", "--from", "Alpha", "--to", "Beta", "--attach", "x.txt", "hi"},
		{"send", "--from", "Alpha", "--to", "Beta", "--reply-to", "e1", "--quote", "原文", "hi"},
	}
	for _, argv := range offlineRejected {
		if code, _, _, err := env.run(context.Background(), argv...); err == nil || code != 1 {
			t.Fatalf("expected %v rejected offline with exit 1, got code=%d err=%v", argv, code, err)
		}
	}
	if got := httpCalls.Load(); got != 0 {
		t.Fatalf("expected 0 HTTP calls for offline-rejected commands, got %d", got)
	}

	expJWT := makeTestJWT(time.Now().Add(-10*time.Minute).Unix(), "expired@example.com")
	expAccSealed, _ := seal(env.Secrets, expJWT)
	expRefSealed, _ := seal(env.Secrets, "ref-expired-test")
	expMachSealed, _ := seal(env.Secrets, "mach-expired-test")
	expAppData := writeTestAppDataSecrets(t, map[string]any{"cursor-machine-id": expMachSealed}, map[string]map[string]string{
		"acc-exp": {
			"cursor-access-token":  expAccSealed,
			"cursor-refresh-token": expRefSealed,
		},
	}, "acc-exp")
	expSecretsPath := filepath.Join(expAppData, "sand-secrets.json")
	beforeExpSecrets, _ := os.ReadFile(expSecretsPath)
	expCfgPath := filepath.Join(t.TempDir(), "expired.toml")
	_ = os.WriteFile(expCfgPath, []byte(fmt.Sprintf("app_data_dir = %q\nbackend_url = %q\n\n[proxy]\nmode = \"direct\"\n", expAppData, srv.URL)), 0o600)
	for _, argv := range [][]string{
		{"--config", expCfgPath, "rooms"},
		{"--config", expCfgPath, "delete"},
		{"--config", expCfgPath, "create"},
		{"--config", expCfgPath, "reply"},
		{"--config", expCfgPath, "send"},
		{"--config", expCfgPath, "tail", "--limit", "-1"},
		{"--config", expCfgPath, "call", "resetForeverBox"},
		{"--config", expCfgPath, "call", "deleteAgent"},
		{"--config", expCfgPath, "call", "--backend", "DeleteGrokBotAgent"},
		{"--config", expCfgPath, "call", "--backend", "GetGrokBotRuntimeCapabilities", "--body", "[]"},
	} {
		if code, _, _, err := runCLICaptured(t, context.Background(), argv); err == nil || code != 1 {
			t.Fatalf("expected %v rejected offline with expired token, got code=%d err=%v", argv, code, err)
		}
	}
	afterExpSecrets, _ := os.ReadFile(expSecretsPath)
	if httpCalls.Load() != 0 || oauthCalls.Load() != 0 || !bytes.Equal(beforeExpSecrets, afterExpSecrets) {
		t.Fatalf("offline-rejected commands with expired token must not hit network or modify secrets: http=%d oauth=%d", httpCalls.Load(), oauthCalls.Load())
	}

	// 2. delete without a target must fail rather than deleting the default agent.
	if code, _, _, err := env.run(context.Background(), "delete"); err == nil || code != 1 {
		t.Fatalf("expected bare delete to fail with exit 1, got code=%d err=%v", code, err)
	}

	// 3. call read-only allowlist, Admin*/write method blocking, high-risk gateway command blocking, and on-demand wake.
	for _, safeMethod := range []string{
		"GetGrokBotRuntimeCapabilities",
		"ListGrokBotAgents",
		"ListGrokBotUserFormVaultKeys",
		"ReadGrokBotGroupChatDocument",
		"SearchGrokBotTranscripts",
		"BrowseGrokBotTeamAgents",
		"HasGrokBotAgentPastMeetings",
		"ResolveGrokBotAttachmentReads",
		"ResolveGrokBotAgentFileReads",
	} {
		if code, _, _, err := env.run(context.Background(), "call", "--backend", safeMethod, "--body", "{}"); err != nil || code != 0 {
			t.Fatalf("expected safe backend method %s to succeed, got code=%d err=%v", safeMethod, code, err)
		}
	}
	if ensureCalls.Load() != 0 {
		t.Fatalf("expected 0 EnsureSandBox calls for --backend read-only methods, got %d", ensureCalls.Load())
	}

	if code, _, _, err := env.run(context.Background(), "call", "--backend", "GetGrokBotRuntimeCapabilities", "--body", "[]"); err == nil || code != 1 {
		t.Fatalf("expected non-object --body rejected for --backend, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "call", "--backend", "GetGrokBotRuntimeCapabilities", "--body", "{bad"); err == nil || code != 1 {
		t.Fatalf("expected malformed --body JSON rejected, got code=%d err=%v", code, err)
	}

	for _, unsafeMethod := range []string{
		"AdminGetGrokBotSessionBox",
		"AdminListGrokBotSessionBoxes",
		"ListGrokBotUserFormVaultEntries",
		"ListSandSetupManifests",
		"ListGrokBotAgentsForOperatorInternal",
		"ResolveGrokBotAutoReviewApproval",
		"ResolveGrokBotLocalToolPermission",
		"StartFreshGrokBotConversation",
		"RollBackGrokBotConversation",
		"DeleteGrokBotAgent",
		"RecreateSandBox",
		"SetGrokBotRoomMembers",
	} {
		if code, _, _, err := env.run(context.Background(), "call", "--backend", unsafeMethod); err == nil || code != 1 || !strings.Contains(err.Error(), "--unsafe") {
			t.Fatalf("expected backend method %s to require --unsafe, got code=%d err=%v", unsafeMethod, code, err)
		}
	}
	if startFreshCalls.Load() != 0 {
		t.Fatalf("expected blocked backend call not to invoke RPC, got %d", startFreshCalls.Load())
	}
	if code, _, _, err := env.run(context.Background(), "call", "--backend", "StartFreshGrokBotConversation", "--unsafe", "--body", `{"agentId":"bot-1"}`); err != nil || code != 0 || startFreshCalls.Load() != 1 {
		t.Fatalf("expected --unsafe backend call to run once, got code=%d err=%v calls=%d", code, err, startFreshCalls.Load())
	}

	for _, gwUnsafe := range []string{
		"resetForeverBox",
		"clearBoxStoreNow",
		"deleteAgent",
		"deleteAgents",
		"updateHostNow",
		"updateForeverBox",
		"setHostSettings",
		"connectChannel",
		"disconnectChannel",
		"refreshChannel",
		"submitSecret",
		"storeSecret",
		"setBoxSecrets",
		"carryBoxSecretsToBot",
		"revealBoxCardSecrets",
		"getCloudAgentAppSecrets",
		"getAutomationWebhookCredential",
		"requestWebAuthnCeremony",
	} {
		if code, _, _, err := env.run(context.Background(), "call", gwUnsafe); err == nil || code != 1 || !strings.Contains(err.Error(), "--unsafe") {
			t.Fatalf("expected gateway command %s to require --unsafe, got code=%d err=%v", gwUnsafe, code, err)
		}
	}
	if ensureCalls.Load() != 0 {
		t.Fatalf("expected blocked gateway unsafe commands not to wake box, got %d", ensureCalls.Load())
	}

	if code, _, _, err := env.run(context.Background(), "call", "readAttachmentText", "--body", `{"path":"/tmp/x"}`); err != nil || code != 0 || ensureCalls.Load() != 1 || gatewayReadCalls.Load() != 1 {
		t.Fatalf("expected safe gateway call to wake box once and succeed, got code=%d err=%v ensure=%d gw=%d", code, err, ensureCalls.Load(), gatewayReadCalls.Load())
	}
	if code, out, _, err := env.run(context.Background(), "call", "--backend", "EnsureSandBox", "--unsafe"); err != nil || code != 0 || !strings.Contains(out, `"gw-tok"`) {
		t.Fatalf("expected --unsafe EnsureSandBox call to output raw JSON, got code=%d err=%v out=%s", code, err, out)
	}
	canceledBoxCtx, cancelBox := context.WithCancel(context.Background())
	cancelBox()
	if code, _, _, err := env.run(canceledBoxCtx, "box"); code != 130 || err == nil {
		t.Fatalf("expected canceled box wakeup to exit 130, got code=%d err=%v", code, err)
	}
}

func TestAgentSelectionPersistenceFallbackLifecycleAndStop(t *testing.T) {
	var (
		temporalCreationEnabled atomic.Bool
		refuseGwDelete          atomic.Bool
		backendDown             atomic.Bool
		gatewayDown             atomic.Bool
		failBoxWake             atomic.Bool
		failReloadOnWake        atomic.Bool
		sleepUntilWake          atomic.Bool
		failNextBackendList     atomic.Bool
		teamDefOverlap          atomic.Bool
		dupBoxMode              atomic.Bool
		createTemporalCalls     atomic.Int32
		createBoxCalls          atomic.Int32
		listAgentsCalls         atomic.Int32
		gwDeleteCalls           atomic.Int32
		ensureMu                sync.Mutex
		ensureWakeValues        []any
		deletedBackendIDs       []string
	)
	temporalCreationEnabled.Store(true)

	serverAgents := []map[string]any{
		{
			"id":               "srv-live",
			"agentId":          "bot-live",
			"name":             "LiveBot",
			"kind":             "GROK_BOT_AGENT_KIND_AGENT",
			"harness":          "GROK_BOT_AGENT_HARNESS_KIND_TEMPORAL",
			"viewerIsOwner":    false,
			"viewerCanManage":  true,
			"sharedWithOthers": false,
			"ownerDisplayName": "TeamOwner",
		},
		{"id": "srv-only", "agentId": "bot-srv-only", "name": "ServerOnlyBot", "kind": "GROK_BOT_AGENT_KIND_AGENT", "harness": 1, "role": "messaging_group_bot", "createdAtMs": "1700000000000", "updatedAtMs": "1700000005000"},
		{"id": "srv-rem", "agentId": "bot-rem", "name": "RemovedTemp", "kind": "GROK_BOT_AGENT_KIND_AGENT", "harness": "temporal"},
		{"id": "srv-hid", "agentId": "bot-hid", "name": "HiddenKept", "kind": "GROK_BOT_AGENT_KIND_AGENT", "harness": "temporal"},
		{"id": "srv-room", "agentId": "room-1", "name": "架构讨论室", "kind": "GROK_BOT_AGENT_KIND_ROOM", "harness": "temporal"},
		{"id": "srv-room-num", "agentId": "room-2", "name": "数字房间", "kind": 2, "harness": "temporal"},
		{"id": "srv-missing-aid", "name": "无AgentID记录", "kind": "AGENT", "harness": "temporal"},
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		if backendDown.Load() && r.URL.Path != "/"+connectService+"/EnsureSandBox" {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"code":"unavailable","message":"down"}`))
			return
		}
		switch r.URL.Path {
		case "/" + connectService + "/EnsureSandBox":
			ensureMu.Lock()
			ensureWakeValues = append(ensureWakeValues, body["wake"])
			ensureMu.Unlock()
			if failBoxWake.Load() {
				if boolVal(body["wake"]) {
					w.WriteHeader(http.StatusBadGateway)
					_, _ = w.Write([]byte(`{"code":"unavailable","message":"wake failed"}`))
					return
				}
				_, _ = w.Write([]byte(`{"runState":2}`))
				return
			}
			if boolVal(body["wake"]) && failReloadOnWake.Load() {
				failNextBackendList.Store(true)
			}
			if (failReloadOnWake.Load() || sleepUntilWake.Load()) && !boolVal(body["wake"]) {
				_, _ = w.Write([]byte(`{"runState":2}`))
				return
			}
			_, _ = fmt.Fprintf(w, `{"gatewayUrl":%q,"gatewayToken":"gw-tok","runState":1}`, srv.URL)
		case "/" + connectService + "/GetGrokBotRuntimeCapabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"capabilities": map[string]any{"temporalCreationEnabled": temporalCreationEnabled.Load()},
			})
		case "/" + connectService + "/CreateGrokBotTemporalAgent":
			createTemporalCalls.Add(1)
			ag := map[string]any{"id": "srv-t", "agentId": strVal(body["agentId"]), "name": strVal(body["name"]), "kind": "AGENT", "harness": "temporal"}
			serverAgents = append(serverAgents, ag)
			_ = json.NewEncoder(w).Encode(map[string]any{"agent": ag, "harness": 2})
		case "/" + connectService + "/CreateGrokBotAgent":
			createBoxCalls.Add(1)
			ag := map[string]any{"id": "srv-b", "agentId": strVal(body["agentId"]), "name": strVal(body["name"]), "kind": "AGENT", "harness": "box"}
			serverAgents = append(serverAgents, ag)
			_ = json.NewEncoder(w).Encode(map[string]any{"agent": ag})
		case "/api/listAgents":
			listAgentsCalls.Add(1)
			if gatewayDown.Load() {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"message":"gateway down"}`))
				return
			}
			gwAgents := []map[string]any{
				{"id": "bot-live", "name": "LiveBot", "harness": "temporal", "isGroup": false},
				{"id": "ghost-temporal", "name": "GhostTemp", "harness": "temporal", "isGroup": false},
				{"id": "ghost-box", "name": "GhostBox", "harness": "box", "isGroup": false},
				{"id": "active-box", "name": "ActiveBox", "harness": "box", "isGroup": false},
				{"id": "gw-room-legacy", "name": "旧房间", "isGroup": true},
			}
			if teamDefOverlap.Load() {
				gwAgents = append(gwAgents, map[string]any{
					"id":                   "bot-team-def",
					"name":                 "TeamDefaultBot",
					"harness":              "temporal",
					"isGroup":              false,
					"viewerIsOwner":        true,
					"isHiddenFromSidebar":  true,
					"isRemovedFromSidebar": true,
				})
			}
			if dupBoxMode.Load() {
				gwAgents = append(gwAgents,
					map[string]any{"id": "gw-dup-1", "name": "DupBox", "harness": "box", "isGroup": false},
					map[string]any{"id": "gw-dup-2", "name": "DupBox", "harness": "box", "isGroup": false},
				)
			}
			if sleepUntilWake.Load() {
				gwAgents = append(gwAgents, map[string]any{
					"id": "wake-gone-box", "name": "WakeGoneBox", "harness": "box", "isGroup": false, "isRemovedFromSidebar": true,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"agents": gwAgents})
		case "/" + connectService + "/ListGrokBotAgents":
			if failNextBackendList.Swap(false) {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"code":"unavailable","message":"reload failed"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"agents": serverAgents})
		case "/" + connectService + "/ListGrokBotAgentStatuses":
			_, _ = w.Write([]byte(`{"statuses":[
				{"agentId":"bot-live","isRunning":false,"live":{"agentId":"bot-live","isRunning":false},"client":{"agentId":"bot-live","unreadCount":3}},
				{"agentId":"bot-rem","isRunning":false,"client":{"agentId":"bot-rem","removedFromSidebar":true}},
				{"agentId":"bot-rem-keep","isRunning":false,"client":{"agentId":"bot-rem-keep","removedFromSidebar":false}},
				{"agentId":"bot-hid","isRunning":false,"client":{"agentId":"bot-hid","hiddenFromSidebar":true,"removedFromSidebar":false}},
				{"agentId":"bot-team-def","isRunning":false,"client":{"agentId":"bot-team-def","hiddenFromSidebar":true,"removedFromSidebar":true}},
				{"agentId":"bot-team-owner","isRunning":false,"client":{"agentId":"bot-team-owner","removedFromSidebar":true}}
			]}`))
		case "/" + connectService + "/ListDeletedGrokBotAgentIds":
			for _, id := range stringSliceVal(body["agentIds"]) {
				if id == "ghost-temporal" {
					t.Errorf("server-hosted ghost-temporal should not query ListDeletedGrokBotAgentIds")
				}
			}
			_, _ = w.Write([]byte(`{"agentIds":["ghost-box"]}`))
		case "/" + connectService + "/DeleteGrokBotAgent":
			target := strVal(body["id"])
			deletedBackendIDs = append(deletedBackendIDs, target)
			if target == "srv-perm-deny" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"code":"permission_denied","message":"owner required"}`))
				return
			}
			filtered := serverAgents[:0]
			for _, item := range serverAgents {
				if strVal(item["id"]) != target && strVal(item["agentId"]) != target {
					filtered = append(filtered, item)
				}
			}
			serverAgents = filtered
			_, _ = w.Write([]byte(`{}`))
		case "/api/deleteAgents":
			gwDeleteCalls.Add(1)
			if refuseGwDelete.Load() {
				_, _ = w.Write([]byte(`{"refusedAgentIds":["active-box"]}`))
				return
			}
			_, _ = w.Write([]byte(`{}`))
		case "/" + connectService + "/InterruptGrokBotAgentRun":
			_, _ = fmt.Fprintf(w, `{"hadActiveRun":%v}`, strVal(body["agentId"]) == "bot-live")
		case "/" + connectService + "/ListGrokBotTranscriptEntries":
			_, _ = w.Write([]byte(`{"generation":1,"entries":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	env := newTestCLIEnv(t, srv.URL)

	// 1. With multiple agents and no desktop default, omitting --agent must fail; once Base32 last-agent is persisted, it is selected and marked with *.
	if code, _, _, err := env.run(context.Background(), "stop"); err == nil || code != 1 {
		t.Fatalf("expected ambiguous default bot without last-agent to fail, got code=%d err=%v", code, err)
	}
	writePersistenceSlice(t, env.AppDataDir, "u1.selection.last-agent", map[string]any{"agentId": "bot-live"})

	// stop queries backend agents directly without calling EnsureSandBox.
	ensureMu.Lock()
	ensureBeforeStop := len(ensureWakeValues)
	ensureMu.Unlock()
	code, stopOut, _, err := env.run(context.Background(), "stop", "--lang", "zh-CN")
	if err != nil || code != 0 || !strings.Contains(stopOut, "已停止 LiveBot") {
		t.Fatalf("expected stop via last-agent to interrupt LiveBot, got code=%d err=%v out=%q", code, err, stopOut)
	}
	ensureMu.Lock()
	ensureAfterStop := len(ensureWakeValues)
	ensureMu.Unlock()
	if ensureAfterStop != ensureBeforeStop {
		t.Fatalf("expected stop on temporal bot to make 0 EnsureSandBox calls, got %d", ensureAfterStop-ensureBeforeStop)
	}

	// 2. create routes between Temporal and standard creation by feature flag; agents filters rooms, deleted entries, and removedFromSidebar while keeping hidden-only entries and showing * and group markers.
	if code, _, _, err := env.run(context.Background(), "create", "FreshTemp", "desc"); err != nil || code != 0 || createTemporalCalls.Load() != 1 {
		t.Fatalf("create Temporal failed: code=%d err=%v calls=%d", code, err, createTemporalCalls.Load())
	}
	temporalCreationEnabled.Store(false)
	if code, _, _, err := env.run(context.Background(), "new", "--name", "FreshBox", "--description", "box-desc", "--json"); err != nil || code != 0 || createBoxCalls.Load() != 1 {
		t.Fatalf("create Box fallback failed: code=%d err=%v calls=%d", code, err, createBoxCalls.Load())
	}

	code, agentsText, _, err := env.run(context.Background(), "agents", "--lang", "zh-CN")
	if err != nil || code != 0 {
		t.Fatalf("agents failed: code=%d err=%v", code, err)
	}
	for _, hidden := range []string{"GhostTemp", "GhostBox", "RemovedTemp", "架构讨论室", "数字房间", "无AgentID记录", "旧房间"} {
		if strings.Contains(agentsText, hidden) {
			t.Fatalf("agents output leaked filtered entry %q:\n%s", hidden, agentsText)
		}
	}
	if !strings.Contains(agentsText, "* LiveBot") || !strings.Contains(agentsText, "[群聊] ServerOnlyBot") || !strings.Contains(agentsText, "HiddenKept") || !strings.Contains(agentsText, "未读 3") {
		t.Fatalf("unexpected agents text output:\n%s", agentsText)
	}
	code, agentsTextEN, _, err := env.run(context.Background(), "agents", "--lang", "en")
	if err != nil || code != 0 {
		t.Fatalf("agents --lang en failed: code=%d err=%v", code, err)
	}
	if !strings.Contains(agentsTextEN, "* LiveBot") || !strings.Contains(agentsTextEN, "[group] ServerOnlyBot") || !strings.Contains(agentsTextEN, "HiddenKept") || !strings.Contains(agentsTextEN, "unread 3") {
		t.Fatalf("unexpected agents --lang en text output:\n%s", agentsTextEN)
	}
	ensureMu.Lock()
	sawWakeFalse := false
	for _, wv := range ensureWakeValues {
		if b, ok := wv.(bool); ok && !b {
			sawWakeFalse = true
		}
	}
	ensureMu.Unlock()
	if !sawWakeFalse {
		t.Fatal("expected agents listing to probe EnsureSandBox with wake=false")
	}

	savedBeforeNorm := append([]map[string]any(nil), serverAgents...)
	teamDefOverlap.Store(true)
	serverAgents = append(serverAgents,
		map[string]any{"id": "srv-active-box", "agentId": "active-box", "name": "ActiveBox", "kind": "AGENT", "harness": "GROK_BOT_AGENT_HARNESS_KIND_UNSPECIFIED"},
		map[string]any{"id": "srv-sandbox", "agentId": "bot-sandbox", "name": "SandboxKind", "kind": "CUSTOM_ROOM", "harness": "sandbox"},
		map[string]any{"id": "srv-team-def", "agentId": "bot-team-def", "name": "TeamDefaultBot", "kind": "AGENT", "harness": "temporal", "teamDefaultForViewer": true},
		map[string]any{"id": "srv-team-owner", "agentId": "bot-team-owner", "name": "TeamOwnerBot", "kind": "AGENT", "harness": "temporal", "viewerIsOwner": true, "teamDefaultForViewer": true},
	)
	code, rawJSONOut, _, err := env.run(context.Background(), "agents", "--json")
	teamDefOverlap.Store(false)
	serverAgents = savedBeforeNorm
	if err != nil || code != 0 {
		t.Fatalf("agents --json failed: code=%d err=%v", code, err)
	}
	var listedAgents []map[string]any
	if uErr := json.Unmarshal([]byte(rawJSONOut), &listedAgents); uErr != nil {
		t.Fatalf("unmarshal agents --json failed: %v\nout=%s", uErr, rawJSONOut)
	}
	byID := map[string]map[string]any{}
	for _, item := range listedAgents {
		byID[strVal(item["id"])] = item
	}
	if live := byID["bot-live"]; live == nil ||
		strVal(live["harness"]) != "temporal" ||
		live["viewerIsOwner"] != false ||
		!boolVal(live["viewerCanManage"]) ||
		live["sharedWithOthers"] != false ||
		strVal(live["ownerDisplayName"]) != "TeamOwner" {
		t.Fatalf("unexpected normalized bot-live: %+v", live)
	}
	if srvOnly := byID["bot-srv-only"]; srvOnly == nil ||
		strVal(srvOnly["harness"]) != "box" ||
		!boolVal(srvOnly["isMessagingGroupBot"]) ||
		int64Val(srvOnly["createdAt"]) != 1700000000000 ||
		int64Val(srvOnly["updatedAt"]) != 1700000005000 {
		t.Fatalf("unexpected normalized bot-srv-only: %+v", srvOnly)
	}
	if activeBox := byID["active-box"]; activeBox == nil || strVal(activeBox["harness"]) != "box" || strVal(activeBox["serverId"]) != "srv-active-box" {
		t.Fatalf("expected UNSPECIFIED backend harness not to overwrite gateway box: %+v", activeBox)
	}
	if sbox := byID["bot-sandbox"]; sbox == nil || strVal(sbox["harness"]) != "sandbox" {
		t.Fatalf("expected CUSTOM_ROOM kept and sandbox harness preserved, got %+v", sbox)
	}
	if teamDef := byID["bot-team-def"]; teamDef == nil || !boolVal(teamDef["isTeamDefault"]) || teamDef["viewerIsOwner"] != false || teamDef["isHiddenFromSidebar"] != false || teamDef["isRemovedFromSidebar"] != false {
		t.Fatalf("expected non-owner teamDefaultForViewer bot merged from gateway to remain visible in sidebar, got %+v", teamDef)
	}
	if byID["bot-team-owner"] != nil {
		t.Fatalf("expected owner teamDefaultForViewer bot removedFromSidebar to stay filtered, got %+v", byID["bot-team-owner"])
	}

	// 2.5 Exact match filters removedFromSidebar without touching the gateway; explicit --agent or last-agent targeting a removed entry is rejected; partial matches merge backend and gateway results and report ambiguity.
	serverAgents = append(serverAgents, map[string]any{"id": "srv-rem-keep", "agentId": "bot-rem-keep", "name": "RemovedTemp", "kind": "AGENT", "harness": "temporal"})
	ensureMu.Lock()
	ensureBeforeTempOps := len(ensureWakeValues)
	ensureMu.Unlock()
	listBeforeTempOps := listAgentsCalls.Load()
	gwDelBeforeTempOps := gwDeleteCalls.Load()
	if code, stopRes, _, err := env.runJSON(context.Background(), "stop", "--agent", "RemovedTemp"); err != nil || code != 0 || strVal(stopRes["agentId"]) != "bot-rem-keep" {
		t.Fatalf("expected exact match to filter removedFromSidebar and pick bot-rem-keep, got code=%d err=%v res=%+v", code, err, stopRes)
	}
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "FreshTemp", "--json"); err != nil || code != 0 {
		t.Fatalf("delete temporal FreshTemp failed: code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "bot-rem-keep", "--json"); err != nil || code != 0 {
		t.Fatalf("delete temporal bot-rem-keep failed: code=%d err=%v", code, err)
	}
	ensureMu.Lock()
	ensureAfterTempOps := len(ensureWakeValues)
	ensureMu.Unlock()
	if ensureAfterTempOps != ensureBeforeTempOps || listAgentsCalls.Load() != listBeforeTempOps || gwDeleteCalls.Load() != gwDelBeforeTempOps {
		t.Fatalf("expected temporal stop/delete not to call EnsureSandBox or gateway, ensure=%d->%d list=%d->%d gwDel=%d->%d",
			ensureBeforeTempOps, ensureAfterTempOps, listBeforeTempOps, listAgentsCalls.Load(), gwDelBeforeTempOps, gwDeleteCalls.Load())
	}

	// When only removed bot-rem remains, both --agent RemovedTemp and last-agent=bot-rem must filter it out.
	if code, _, _, err := env.run(context.Background(), "stop", "--agent", "RemovedTemp"); err == nil || code != 1 {
		t.Fatalf("expected explicit query matching only removedFromSidebar bot to fail, got code=%d err=%v", code, err)
	}
	writePersistenceSlice(t, env.AppDataDir, "u1.selection.last-agent", map[string]any{"agentId": "bot-rem"})
	if code, _, _, err := env.run(context.Background(), "stop"); err == nil || code != 1 {
		t.Fatalf("expected stop with removed last-agent to fail across multiple remaining bots, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "send", "hi"); err == nil || code != 1 {
		t.Fatalf("expected send with removed last-agent to fail across multiple remaining bots, got code=%d err=%v", code, err)
	}
	writePersistenceSlice(t, env.AppDataDir, "u1.selection.last-agent", map[string]any{"agentId": "bot-live"})

	// Substring match hitting both backend ActiveTemp and gateway ActiveBox must merge both lists and report ambiguity.
	serverAgents = append(serverAgents, map[string]any{"id": "srv-active-temp", "agentId": "bot-active-temp", "name": "ActiveTemp", "kind": "AGENT", "harness": "temporal"})
	deletedBeforePartialAmbig := len(deletedBackendIDs)
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "Active"); err == nil || code != 1 || !isAmbiguousAgentError(err) {
		t.Fatalf("expected cross-plane partial match ambiguity error, got code=%d err=%v", code, err)
	}
	if len(deletedBackendIDs) != deletedBeforePartialAmbig {
		t.Fatalf("expected no DeleteGrokBotAgent on ambiguous partial match, got %v", deletedBackendIDs[deletedBeforePartialAmbig:])
	}
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "ActiveTemp", "--json"); err != nil || code != 0 {
		t.Fatalf("cleanup ActiveTemp failed: code=%d err=%v", code, err)
	}

	// Duplicate active agents with the same name must report ambiguity without deleting the first or waking the gateway; passing an ID selects uniquely.
	serverAgents = append(serverAgents,
		map[string]any{"id": "bot-dup-1", "agentId": "bot-dup-1", "name": "DupBot", "kind": "AGENT", "harness": "temporal"},
		map[string]any{"id": "bot-dup-2", "agentId": "bot-dup-2", "name": "DupBot", "kind": "AGENT", "harness": "temporal"},
	)
	deletedBeforeDupAmbig := len(deletedBackendIDs)
	ensureMu.Lock()
	ensureBeforeDupAmbig := len(ensureWakeValues)
	ensureMu.Unlock()
	gwListBeforeDupAmbig := listAgentsCalls.Load()
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "DupBot"); err == nil || code != 1 || !isAmbiguousAgentError(err) {
		t.Fatalf("expected duplicate exact agent name on delete to report ambiguity, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "stop", "--agent", "DupBot"); err == nil || code != 1 || !isAmbiguousAgentError(err) {
		t.Fatalf("expected duplicate exact agent name on stop to report ambiguity, got code=%d err=%v", code, err)
	}
	ensureMu.Lock()
	ensureAfterDupAmbig := len(ensureWakeValues)
	ensureMu.Unlock()
	if len(deletedBackendIDs) != deletedBeforeDupAmbig || ensureAfterDupAmbig != ensureBeforeDupAmbig || listAgentsCalls.Load() != gwListBeforeDupAmbig {
		t.Fatalf("expected duplicate exact match rejection before delete/sandbox/gateway, del=%d->%d ensure=%d->%d gwList=%d->%d",
			deletedBeforeDupAmbig, len(deletedBackendIDs), ensureBeforeDupAmbig, ensureAfterDupAmbig, gwListBeforeDupAmbig, listAgentsCalls.Load())
	}
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "bot-dup-1", "--json"); err != nil || code != 0 {
		t.Fatalf("expected exact id delete of bot-dup-1 to succeed despite duplicate name, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "DupBot", "--json"); err != nil || code != 0 {
		t.Fatalf("cleanup remaining DupBot after removing bot-dup-1 failed: code=%d err=%v", code, err)
	}
	dupBoxMode.Store(true)
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "DupBox"); err == nil || code != 1 || !isAmbiguousAgentError(err) {
		t.Fatalf("expected gateway-merged duplicate exact name DupBox to report ambiguity, got code=%d err=%v", code, err)
	}
	dupBoxMode.Store(false)

	// 3. delete removes both backend and gateway records and fails on gateway refusal or wake failure (without deleting only on the backend when wake fails).
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "ServerOnlyBot", "--json"); err != nil || code != 0 {
		t.Fatalf("delete ServerOnlyBot failed: code=%d err=%v", code, err)
	}
	if len(deletedBackendIDs) == 0 || deletedBackendIDs[len(deletedBackendIDs)-1] != "srv-only" {
		t.Fatalf("expected DeleteGrokBotAgent with srv-only, got %v", deletedBackendIDs)
	}
	refuseGwDelete.Store(true)
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "ActiveBox"); err == nil || code != 1 {
		t.Fatalf("expected gateway-refused delete to fail with exit 1, got code=%d err=%v", code, err)
	}
	serverAgents = append(serverAgents, map[string]any{"id": "srv-perm-deny", "agentId": "bot-perm-deny", "name": "PermDenyBot", "kind": "AGENT", "harness": "temporal"})
	deletedBeforePermDeny := len(deletedBackendIDs)
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "PermDenyBot"); err == nil || code != 1 || !strings.Contains(err.Error(), "permission_denied") {
		t.Fatalf("expected backend permission_denied delete to surface error and exit 1, got code=%d err=%v", code, err)
	}
	if gotCalls := deletedBackendIDs[deletedBeforePermDeny:]; len(gotCalls) != 1 || gotCalls[0] != "srv-perm-deny" {
		t.Fatalf("expected non-not_found delete failure not to retry with agentId, got %v", gotCalls)
	}

	deletedBeforeWakeFail := len(deletedBackendIDs)
	failBoxWake.Store(true)
	serverAgents = append(serverAgents, map[string]any{"id": "srv-box-wake-fail", "agentId": "box-wake-fail", "name": "WakeFailBox", "kind": "AGENT", "harness": "box"})
	if code, _, _, err := env.run(context.Background(), "delete", "--agent", "WakeFailBox"); err == nil || code != 1 {
		t.Fatalf("expected box delete when waking host fails to exit 1, got code=%d err=%v", code, err)
	}
	if len(deletedBackendIDs) != deletedBeforeWakeFail {
		t.Fatalf("expected no DeleteGrokBotAgent when waking box host fails, got %v", deletedBackendIDs[deletedBeforeWakeFail:])
	}
	ensureMu.Lock()
	sawWakeTrue := false
	for _, wv := range ensureWakeValues {
		if b, ok := wv.(bool); ok && b {
			sawWakeTrue = true
		}
	}
	ensureMu.Unlock()
	if !sawWakeTrue {
		t.Fatal("expected deleting box-hosted agent to wake box with wake=true")
	}
	code, _, wakeErrLog, err := env.runJSON(context.Background(), "tail", "--agent", "WakeFailBox", "--debug")
	if err != nil || code != 0 || !strings.Contains(wakeErrLog, `"level":"WARN"`) {
		t.Fatalf("expected tail fallback on wake failure to warn and exit 0, got code=%d err=%v stderr=%s", code, err, wakeErrLog)
	}
	assertValidJSONL(t, wakeErrLog, env.AccessToken, "gw-tok")
	failBoxWake.Store(false)
	failReloadOnWake.Store(true)
	gatewayDown.Store(true)
	code, _, reloadErrLog, err := env.runJSON(context.Background(), "tail", "--agent", "WakeFailBox", "--debug")
	failReloadOnWake.Store(false)
	gatewayDown.Store(false)
	if err != nil || code != 0 || !strings.Contains(reloadErrLog, `"level":"WARN"`) {
		t.Fatalf("expected tail fallback on post-wake reload failure to warn and exit 0, got code=%d err=%v stderr=%s", code, err, reloadErrLog)
	}
	assertValidJSONL(t, reloadErrLog, env.AccessToken, "gw-tok")

	// If the target is already gone in the post-wake merged list, return the error instead of falling back to the stale list.
	savedForWakeGone := append([]map[string]any(nil), serverAgents...)
	sleepUntilWake.Store(true)
	serverAgents = append(serverAgents, map[string]any{"id": "srv-wake-gone", "agentId": "wake-gone-box", "name": "WakeGoneBox", "kind": "AGENT", "harness": "box"})
	if code, _, _, err := env.run(context.Background(), "tail", "--agent", "WakeGoneBox"); err == nil || code != 1 {
		sleepUntilWake.Store(false)
		serverAgents = savedForWakeGone
		t.Fatalf("expected tail to fail when post-wake refreshed roster removes WakeGoneBox, got code=%d err=%v", code, err)
	}
	sleepUntilWake.Store(false)
	serverAgents = savedForWakeGone

	// 3.5 Without a default selection, omitting --agent must still fail when 1 Temporal agent remains on the backend alongside other gateway agents.
	savedServerAgents := append([]map[string]any(nil), serverAgents...)
	writePersistenceSlice(t, env.AppDataDir, "u1.selection.last-agent", map[string]any{"agentId": ""})
	serverAgents = []map[string]any{{"id": "srv-live", "agentId": "bot-live", "name": "LiveBot", "kind": "AGENT", "harness": "temporal"}}
	if code, _, _, err := env.run(context.Background(), "stop"); err == nil || code != 1 {
		t.Fatalf("expected stop without last-agent to fail when gateway has other agents, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "send", "hi"); err == nil || code != 1 {
		t.Fatalf("expected send without last-agent to fail when gateway has other agents, got code=%d err=%v", code, err)
	}
	serverAgents = savedServerAgents

	// 4. Fall back to the desktop app's .roster.last-roster cache when the live gateway roster fails (verified via the agents command).
	writePersistenceSlice(t, env.AppDataDir, "u1.roster.last-roster", map[string]any{
		"rows": []any{map[string]any{"id": "cached-bot", "name": "CachedBot"}},
	})
	backendDown.Store(true)
	gatewayDown.Store(true)
	code, cachedOut, _, lErr := env.run(context.Background(), "agents")
	if lErr != nil || code != 0 || !strings.Contains(cachedOut, "CachedBot") {
		t.Fatalf("expected local persistence roster fallback via CLI agents, got code=%d err=%v out=%q", code, lErr, cachedOut)
	}
}

func TestTranscriptTailPendingReplyAllowAndDeny(t *testing.T) {
	var (
		widgetReplyValues []string
		localToolRes      []map[string]any
		autoReviewRes     []map[string]any
		ensureCalls       atomic.Int32
		gwListCalls       atomic.Int32
		gwTailCalls       atomic.Int32
		forceRefusal      atomic.Bool
		multiWidget       atomic.Bool
		awaitingOnlyMode  atomic.Bool
		presignHangMode   atomic.Bool
	)
	presignEnteredCh := make(chan struct{}, 2)
	stopPresignHang := make(chan struct{})
	defer close(stopPresignHang)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var req map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&req)
		}
		switch r.URL.Path {
		case "/" + connectService + "/EnsureSandBox":
			ensureCalls.Add(1)
			_, _ = fmt.Fprintf(w, `{"gatewayUrl":%q,"gatewayToken":"gw-tok","runState":1}`, srv.URL)
		case "/api/listAgents":
			gwListCalls.Add(1)
			_, _ = w.Write([]byte(`{"agents":[]}`))
		case "/api/getAgentTranscriptTail":
			gwTailCalls.Add(1)
			_, _ = w.Write([]byte(`{"entries":[{"id":"gw-stale","seq":1,"kind":"send-message","message":{"type":"text","content":"STALE_GW"}}]}`))
		case "/" + connectService + "/ListGrokBotAgents":
			_, _ = w.Write([]byte(`{"agents":[{"id":"s1","agentId":"bot-1","name":"Reviewer","kind":"AGENT","harness":"temporal"}]}`))
		case "/" + connectService + "/ListGrokBotAgentStatuses":
			if awaitingOnlyMode.Load() {
				_, _ = w.Write([]byte(`{"statuses":[{"agentId":"bot-1","isRunning":false,"live":{"agentId":"bot-1","isRunning":false,"awaiting":{"reason":"Approval needed: Use GitHub tool search_code with {\"q\":\"bug\"}"}}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"statuses":[]}`))
		case "/" + connectService + "/ListGrokBotTranscriptEntries":
			if awaitingOnlyMode.Load() {
				_, _ = w.Write([]byte(`{"generation":4,"entries":[]}`))
				return
			}
			if strVal(req["beforeSeq"]) == "21" {
				omittedBody := b64JSON(t, map[string]any{
					"id": "e2", "kind": "send-message", "author": map[string]any{"id": "bot-1", "name": "Reviewer"},
					"message": map[string]any{"type": "attachment", "file_name": "badge.png", "source_path": "/tmp/badge.png", "width": 160, "height": 60, "alt": "OK-42"},
				})
				_, _ = fmt.Fprintf(w, `{"generation":4,"entries":[{"seq":"20","entryId":"e2","body":%q}]}`, omittedBody)
				return
			}
			if strVal(req["beforeSeq"]) == "20" {
				omittedBody := b64JSON(t, map[string]any{
					"id": "e-omit-2", "kind": "send-message", "message": map[string]any{"type": "text", "content": "OMITTED_TEXT_OK"},
				})
				_, _ = fmt.Fprintf(w, `{"generation":4,"entries":[{"seq":"19","entryId":"e-omit-2","body":%q}]}`, omittedBody)
				return
			}
			if strVal(req["beforeSeq"]) == "19" {
				_, _ = w.Write([]byte(`{"generation":4,"entries":[{"seq":"18","entryId":"e-omit-blob","blobHash":"blob-h4"}]}`))
				return
			}
			rows := []string{
				fmt.Sprintf(`{"seq":"78","entryId":"e-cred","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-cred", "kind": "send-message", "credentialResolution": "retryable",
					"message": map[string]any{"type": "credential-request", "credentialRequest": map[string]any{}},
				})),
				fmt.Sprintf(`{"seq":"77","entryId":"e-form","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-form", "kind": "send-message",
					"message": map[string]any{"type": "user-form", "formRequest": map[string]any{"instruction": "请填写部署参数"}},
				})),
				fmt.Sprintf(`{"seq":"76","entryId":"e-wal-exp","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-wal-exp", "kind": "send-message",
					"message": map[string]any{"type": "wallet-approval", "approval": map[string]any{"status": "pending", "requestId": "req-wal-exp", "expiresAtMs": 1}},
				})),
				fmt.Sprintf(`{"seq":"75","entryId":"e-wal-ok","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-wal-ok", "kind": "send-message",
					"message": map[string]any{"type": "wallet-approval", "approval": map[string]any{"status": "pending", "requestId": "req-wal-ok", "expiresAtMs": 4102444800000}},
				})),
				fmt.Sprintf(`{"seq":"74","entryId":"e-xm","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-xm", "kind": "send-message",
					"message": map[string]any{"type": "x-money-challenge", "challenge": map[string]any{"status": "pending", "requestId": "req-xm"}},
				})),
				fmt.Sprintf(`{"seq":"73","entryId":"e-vcard","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-vcard", "kind": "send-message",
					"message": map[string]any{"type": "virtual-card-approval", "approval": map[string]any{"status": "pending", "requestId": "req-vc", "merchantName": "Cloudflare"}},
				})),
				fmt.Sprintf(`{"seq":"72","entryId":"e-conn","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-conn", "kind": "send-message",
					"message": map[string]any{"type": "connector-grant", "ask": map[string]any{"status": "pending", "requestId": "req-cg", "serverName": "Linear"}},
				})),
				fmt.Sprintf(`{"seq":"71","entryId":"e-cookie","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-cookie", "kind": "send-message",
					"message": map[string]any{"type": "cookie-origin-approval", "approval": map[string]any{"status": "pending", "requestId": "req-ck"}},
				})),
				fmt.Sprintf(`{"seq":"70","entryId":"e-mcp","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-mcp", "kind": "send-message",
					"message": map[string]any{"type": "auto-review-approval", "approval": map[string]any{
						"status": "pending", "requestId": "req-mcp",
						"summaryCopy": map[string]any{"kind": "mcp", "params": map[string]any{"serverDisplayName": "GitHub", "toolName": "create_issue", "destinationHint": "repo-a"}},
					}},
				})),
				fmt.Sprintf(`{"seq":"69","entryId":"e-host","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-host", "kind": "send-message",
					"message": map[string]any{"type": "auto-review-approval", "approval": map[string]any{
						"status": "pending", "requestId": "req-host",
						"summaryCopy": map[string]any{"kind": "shell", "params": map[string]any{"surface": "host_shell", "description": "检查本地构建"}},
					}},
				})),
				fmt.Sprintf(`{"seq":"68","entryId":"e-pub","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-pub", "kind": "send-message",
					"message": map[string]any{"type": "publish-approval", "approval": map[string]any{"status": "pending", "proposalId": "prop-pub-1", "slug": "my-page"}},
				})),
				fmt.Sprintf(`{"seq":"65","entryId":"e-sec","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-sec", "kind": "send-message",
					"message": map[string]any{"type": "secret-request", "secretRequest": map[string]any{"label": "OPENAI_API_KEY"}},
				})),
				fmt.Sprintf(`{"seq":"60","entryId":"e-meet","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-meet", "kind": "send-message",
					"message": map[string]any{"type": "meeting-join-consent", "approval": map[string]any{"status": "pending", "requestId": "req-m", "summary": "加入视频会议"}},
				})),
				fmt.Sprintf(`{"seq":"50","entryId":"e-auto","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-auto", "kind": "send-message",
					"message": map[string]any{"type": "auto-review-approval", "approval": map[string]any{
						"status": "pending", "requestId": "req-ar",
						"command":     []any{"rm", "-rf", "/tmp/x"},
						"summaryCopy": map[string]any{"kind": "shell", "params": map[string]any{"surface": "box_shell", "description": "清理临时目录", "workingDirectory": "/tmp"}},
					}},
				})),
				fmt.Sprintf(`{"seq":"40","entryId":"e-perm","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-perm", "kind": "send-message",
					"message": map[string]any{"type": "local-tool-permission", "ask": map[string]any{"status": "pending", "requestId": "req-lt", "action": "exec", "command": map[string]any{"cmd": "git status"}, "target": "C:\\repo"}},
				})),
				fmt.Sprintf(`{"seq":"41","entryId":"e-perm-app","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-perm-app", "kind": "send-message",
					"message": map[string]any{"type": "local-tool-permission", "ask": map[string]any{"status": "pending", "requestId": "req-app", "action": "use-app", "target": "Notes", "recipientName": "Notes"}},
				})),
				fmt.Sprintf(`{"seq":"42","entryId":"e-perm-phone","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-perm-phone", "kind": "send-message",
					"message": map[string]any{"type": "local-tool-permission", "ask": map[string]any{"status": "pending", "requestId": "req-phone", "action": "run-phone-tool", "description": "查看短信验证码"}},
				})),
				fmt.Sprintf(`{"seq":"43","entryId":"e-perm-title","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-perm-title", "kind": "send-message",
					"message": map[string]any{"type": "local-tool-permission", "ask": map[string]any{"status": "pending", "requestId": "req-title", "action": "run-phone-tool", "title": "拨打客服电话"}},
				})),
				fmt.Sprintf(`{"seq":"44","entryId":"e-perm-tid","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-perm-tid", "kind": "send-message",
					"message": map[string]any{"type": "local-tool-permission", "ask": map[string]any{"status": "pending", "requestId": "req-tid", "action": "use-app", "toolId": "com.apple.Notes"}},
				})),
				fmt.Sprintf(`{"seq":"35","entryId":"e-w1","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-w1", "kind": "send-message", "author": map[string]any{"id": "bot-1", "name": "Reviewer"},
					"message": map[string]any{"type": "widget", "widget": map[string]any{
						"prompt":  "请选择发布环境",
						"options": []any{map[string]any{"label": "生产环境", "value": "prod"}, map[string]any{"label": "预发环境", "value": "staging"}},
					}},
				})),
				`{"seq":"31","entryId":"e4","blobHash":"blob-h5"}`,
				`{"seq":"30","entryId":"e3","blobHash":"blob-h3"}`,
				`{"seq":"20","entryId":"e2","bodyOmitted":true}`,
				`{"seq":"19","entryId":"e-omit-2","bodyOmitted":true}`,
				`{"seq":"18","entryId":"e-omit-blob","bodyOmitted":true}`,
				fmt.Sprintf(`{"seq":"15","entryId":"e-b2b","body":%q}`, b64JSON(t, map[string]any{
					"id": "e-b2b", "kind": "message", "fromAgent": map[string]any{"id": "bot-c", "name": "Coder"}, "toAgent": map[string]any{"id": "bot-1", "name": "Reviewer"}, "content": "请复核边界条件",
				})),
				fmt.Sprintf(`{"seq":"10","entryId":"e1","body":%q}`, b64JSON(t, map[string]any{
					"id": "e1", "kind": "message", "fromUser": map[string]any{"name": "Alice"}, "content": "第一条消息",
				})),
				fmt.Sprintf(`{"seq":"10","entryId":"e1-dup","body":%q}`, b64JSON(t, map[string]any{
					"id": "e1-dup", "kind": "notice", "content": "同序号系统提示",
				})),
			}
			if multiWidget.Load() {
				rows = append([]string{
					fmt.Sprintf(`{"seq":"36","entryId":"e-w2","body":%q}`, b64JSON(t, map[string]any{
						"id": "e-w2", "kind": "send-message",
						"message": map[string]any{"type": "widget", "widget": map[string]any{"prompt": "附加问题", "options": []any{"确认"}}},
					})),
				}, rows...)
			}
			_, _ = fmt.Fprintf(w, `{"generation":4,"entries":[%s]}`, strings.Join(rows, ","))
		case "/" + connectService + "/PresignSandBoxStoreReads":
			if presignHangMode.Load() {
				select {
				case presignEnteredCh <- struct{}{}:
				default:
				}
				select {
				case <-stopPresignHang:
				case <-r.Context().Done():
				}
				return
			}
			relPaths := stringSliceVal(req["relPaths"])
			insts := make([]map[string]any, 0, len(relPaths))
			for _, rp := range relPaths {
				hash := strings.TrimPrefix(rp, "blobs/")
				insts = append(insts, map[string]any{"relPath": rp, "url": srv.URL + "/blob/" + hash})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"instructions": insts})
		case "/blob/blob-h3":
			_, _ = w.Write([]byte(`{"id":"e3","kind":"send-message","message":{"type":"visualization","title":"延迟分布"}}`))
		case "/blob/blob-h4":
			_, _ = w.Write([]byte(`{"id":"e-omit-blob","kind":"send-message","message":{"type":"text","content":"OMITTED_TO_BLOB_OK"}}`))
		case "/blob/blob-h5":
			_, _ = w.Write([]byte(`{"id":"e4","kind":"send-message","message":{"type":"text","content":"MULTI_BLOB_OK"}}`))
		case "/" + connectService + "/RespondGrokBotWidget":
			if forceRefusal.Load() {
				_, _ = w.Write([]byte(`{"refusal":{"message":"卡片已过期"}}`))
				return
			}
			widgetReplyValues = append(widgetReplyValues, strVal(req["value"]))
			_, _ = w.Write([]byte(`{"accepted":true}`))
		case "/" + connectService + "/ResolveGrokBotLocalToolPermission":
			if forceRefusal.Load() {
				_, _ = w.Write([]byte(`{"refusal":{"message":"授权请求已被其他终端处理"}}`))
				return
			}
			localToolRes = append(localToolRes, req)
			_, _ = w.Write([]byte(`{"dispatched":true}`))
		case "/" + connectService + "/ResolveGrokBotAutoReviewApproval":
			autoReviewRes = append(autoReviewRes, req)
			_, _ = w.Write([]byte(`{"dispatched":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	env := newTestCLIEnv(t, srv.URL)

	// 1. tail: inline messages, bodyOmitted on-demand fetches, presigned object downloads, same-seq preservation, and localized output formatting.
	code, tailOut, _, err := env.run(context.Background(), "tail", "--agent", "Reviewer", "--limit", "30", "--lang", "zh-CN")
	if err != nil || code != 0 {
		t.Fatalf("tail failed: code=%d err=%v", code, err)
	}
	for _, expected := range []string{"[Alice]\n第一条消息", "[系统提示]\n同序号系统提示", "[bot Coder -> Reviewer]\n请复核边界条件", "[附件] badge.png (160x60)  /tmp/badge.png\n说明：OK-42", "[图表] 延迟分布", "OMITTED_TEXT_OK", "OMITTED_TO_BLOB_OK", "MULTI_BLOB_OK"} {
		if !strings.Contains(tailOut, expected) {
			t.Fatalf("tail output missing %q:\n%s", expected, tailOut)
		}
	}
	if strings.Contains(tailOut, "STALE_GW") {
		t.Fatalf("temporal tail must not include stale gateway entry:\n%s", tailOut)
	}
	code, tailOutEN, _, err := env.run(context.Background(), "tail", "--agent", "Reviewer", "--limit", "30", "--lang", "en")
	if err != nil || code != 0 {
		t.Fatalf("tail --lang en failed: code=%d err=%v", code, err)
	}
	for _, expected := range []string{"[Alice]\n第一条消息", "[System notice]\n同序号系统提示", "[bot Coder -> Reviewer]\n请复核边界条件", "[attachment] badge.png (160x60)  /tmp/badge.png\nAlt: OK-42", "[chart] 延迟分布", "OMITTED_TEXT_OK", "OMITTED_TO_BLOB_OK", "MULTI_BLOB_OK"} {
		if !strings.Contains(tailOutEN, expected) {
			t.Fatalf("tail --lang en output missing %q:\n%s", expected, tailOutEN)
		}
	}

	// 2. pending prints all pending card kinds (widget, local-tool, auto-review, meeting, desktop) and verifies zh-CN / en / zh-TW / ja copy and desktop placeholder ordering.
	code, pendingOut, _, err := env.run(context.Background(), "pending", "--agent", "Reviewer", "--lang", "zh-CN")
	if err != nil || code != 0 {
		t.Fatalf("pending failed: code=%d err=%v", code, err)
	}
	for _, title := range []string{
		"1. 选项确认（Reviewer）  e-w1",
		"选项确认", "本地工具授权", "执行确认", "先征得参会者同意", "桌面端确认",
		"OPENAI_API_KEY", "发布 my-page？", "在 Grok Bot 的电脑上执行",
		"检查本地构建（在你的本地电脑上执行）", "使用 GitHub 的 create_issue 工具处理 repo-a",
		"Bot 想要使用你已有的登录", "允许本轮使用 Linear", "为 Cloudflare 批准一张卡",
		"请在 X 应用中批准", "在 Shop 中批准", "请填写部署参数", "1Password 访问请求",
		"Notes", "查看短信验证码", "拨打客服电话",
	} {
		if !strings.Contains(pendingOut, title) {
			t.Fatalf("pending output missing %q:\n%s", title, pendingOut)
		}
	}
	if strings.Contains(pendingOut, "com.apple.Notes") {
		t.Fatalf("local-tool-permission should not guess mobile toolId field:\n%s", pendingOut)
	}
	code, pendingOutEN, _, err := env.run(context.Background(), "pending", "--agent", "Reviewer", "--lang", "en")
	if err != nil || code != 0 {
		t.Fatalf("pending --lang en failed: code=%d err=%v", code, err)
	}
	for _, title := range []string{
		"1. Select option (Reviewer)  e-w1",
		"Select option", "Local tool permission", "Approval needed", "Check in with participants first", "Desktop approval",
		"OPENAI_API_KEY", "Publish my-page?", "清理临时目录 on Grok Bot's computer from /tmp",
		"检查本地构建 on your local computer", "Use GitHub tool create_issue for repo-a",
		"The Bot wants to use your existing logins", "Allow Linear for this turn", "Approve a card for Cloudflare",
		"Approve in the X app", "Approve in Shop", "请填写部署参数", "1Password access request",
		"Notes", "查看短信验证码", "拨打客服电话",
		"Always check with participants before you add the Bot to a meeting. Participants can see that the Bot is transcribing.",
	} {
		if !strings.Contains(pendingOutEN, title) {
			t.Fatalf("pending --lang en output missing %q:\n%s", title, pendingOutEN)
		}
	}
	code, pendingOutTW, _, err := env.run(context.Background(), "pending", "--agent", "Reviewer", "--lang", "zh-TW")
	if err != nil || code != 0 {
		t.Fatalf("pending --lang zh-TW failed: code=%d err=%v", code, err)
	}
	for _, title := range []string{
		"1. 選項確認（Reviewer）  e-w1",
		"選項確認", "本機工具授權", "執行確認", "先徵得與會者同意", "桌面版確認",
		"要發佈 my-page 嗎？", "清理临时目录（在 Grok Bot 的電腦上執行，工作目錄：/tmp）",
		"检查本地构建（在你的本機電腦上執行）", "使用 GitHub 的 create_issue 工具處理 repo-a",
		"Bot 想要使用你現有的登入", "允許本輪使用 Linear", "為 Cloudflare 核准一張卡",
		"請在 X 應用程式中核准", "在 Shop 中核准", "1Password 存取要求",
		"將 Bot 加入會議前，請務必先徵得參與者的同意。參與者可以看到 Bot 正在轉錄。",
	} {
		if !strings.Contains(pendingOutTW, title) {
			t.Fatalf("pending --lang zh-TW output missing %q:\n%s", title, pendingOutTW)
		}
	}
	code, pendingOutJA, _, err := env.run(context.Background(), "pending", "--agent", "Reviewer", "--lang", "ja")
	if err != nil || code != 0 {
		t.Fatalf("pending --lang ja failed: code=%d err=%v", code, err)
	}
	for _, title := range []string{
		"オプション選択", "ローカルツールの許可", "承認が必要", "まずは参加者に確認しましょう", "デスクトップ承認",
		"my-pageを公開しますか？", "Repo-aにGitHubのツールcreate_issueを使用",
		"ローカルコンピューター上の检查本地构建", "Cloudflare用のカードを承認",
		"X アプリで承認してください", "Shop で承認", "1Passwordアクセスリクエスト",
	} {
		if !strings.Contains(pendingOutJA, title) {
			t.Fatalf("pending --lang ja output missing %q:\n%s", title, pendingOutJA)
		}
	}
	code, pendingJSON, _, err := env.runJSON(context.Background(), "pending", "--agent", "Reviewer")
	if err != nil || code != 0 {
		t.Fatalf("pending --json failed: code=%d err=%v", code, err)
	}
	sawPublishProposalID := false
	sawAppRecipient := false
	sawPhoneDesc := false
	sawTitleFallback := false
	sawToolIDCard := false
	for _, c := range toMapSlice(pendingJSON["cards"]) {
		if strVal(c["entryId"]) == "e-wal-exp" {
			t.Fatalf("expired wallet-approval must not be listed as pending: %+v", c)
		}
		if strVal(c["entryId"]) == "e-pub" && strVal(c["requestId"]) == "prop-pub-1" {
			sawPublishProposalID = true
		}
		if strVal(c["entryId"]) == "e-perm-app" && strVal(c["detail"]) == "Notes" {
			sawAppRecipient = true
		}
		if strVal(c["entryId"]) == "e-perm-phone" && strVal(c["detail"]) == "查看短信验证码" {
			sawPhoneDesc = true
		}
		if strVal(c["entryId"]) == "e-perm-title" && strVal(c["detail"]) == "拨打客服电话" {
			sawTitleFallback = true
		}
		if strVal(c["entryId"]) == "e-perm-tid" {
			sawToolIDCard = true
			if strVal(c["detail"]) != "" {
				t.Fatalf("expected e-perm-tid without command/target/description/title to have empty detail, got %+v", c)
			}
		}
	}
	if !sawPublishProposalID || !sawAppRecipient || !sawPhoneDesc || !sawTitleFallback || !sawToolIDCard {
		t.Fatalf("unexpected pending --json card details (pub=%v app=%v phone=%v title=%v tid=%v): %+v", sawPublishProposalID, sawAppRecipient, sawPhoneDesc, sawTitleFallback, sawToolIDCard, pendingJSON["cards"])
	}

	// 3. reply: index and label mapping to wireValue, rejecting disallowed custom text, and requiring --entry when multiple cards are pending.
	if code, _, _, err := env.run(context.Background(), "reply", "--agent", "Reviewer", "1"); err != nil || code != 0 {
		t.Fatalf("reply by index failed: code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "reply", "--agent", "Reviewer", "预发环境"); err != nil || code != 0 {
		t.Fatalf("reply by label failed: code=%d err=%v", code, err)
	}
	if len(widgetReplyValues) != 2 || widgetReplyValues[0] != "prod" || widgetReplyValues[1] != "staging" {
		t.Fatalf("expected wire values [prod staging], got %v", widgetReplyValues)
	}
	if code, _, _, err := env.run(context.Background(), "reply", "--agent", "Reviewer", "随便填"); err == nil || code != 1 {
		t.Fatalf("expected custom reply rejected when allowCustom=false, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "reply", "--agent", "Reviewer", "99"); err == nil || code != 1 {
		t.Fatalf("expected out-of-range numeric index rejected when allowCustom=false, got code=%d err=%v", code, err)
	}
	multiWidget.Store(true)
	if code, _, _, err := env.run(context.Background(), "reply", "--agent", "Reviewer", "1"); err == nil || code != 1 {
		t.Fatalf("expected multiple pending widgets without --entry to fail, got code=%d err=%v", code, err)
	}
	multiWidget.Store(false)

	// 4. allow / allow --always / deny: require --entry when multiple approvals are pending, and block desktop-only meeting consent in the CLI.
	if code, _, _, err := env.run(context.Background(), "allow", "--agent", "Reviewer"); err == nil || code != 1 {
		t.Fatalf("expected multiple non-widget cards without --entry to fail, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "allow", "--agent", "Reviewer", "--entry", "e-meet"); err == nil || code != 1 {
		t.Fatalf("expected meeting card to be rejected on CLI, got code=%d err=%v", code, err)
	}
	if code, out, _, err := env.runJSON(context.Background(), "allow", "--agent", "Reviewer", "--entry", "e-perm", "--always"); err != nil || code != 0 || strVal(out["resolution"]) != "always" {
		t.Fatalf("allow --always local-tool failed: code=%d err=%v out=%+v", code, err, out)
	}
	if code, out, _, err := env.runJSON(context.Background(), "deny", "--agent", "Reviewer", "--entry", "e-auto"); err != nil || code != 0 || strVal(out["resolution"]) != "denied" {
		t.Fatalf("deny auto-review failed: code=%d err=%v out=%+v", code, err, out)
	}
	if len(localToolRes) != 1 || intVal(localToolRes[0]["resolution"]) != 3 || len(autoReviewRes) != 1 || intVal(autoReviewRes[0]["resolution"]) != 2 {
		t.Fatalf("unexpected resolution codes: localTool=%+v autoReview=%+v", localToolRes, autoReviewRes)
	}

	// 5. Exit with an error when proto3 omits the bool field and returns only a refusal object.
	forceRefusal.Store(true)
	if code, _, _, err := env.run(context.Background(), "reply", "--agent", "Reviewer", "1"); err == nil || code != 1 || !strings.Contains(err.Error(), "卡片已过期") {
		t.Fatalf("expected reply refusal error, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "allow", "--agent", "Reviewer", "--entry", "e-perm"); err == nil || code != 1 || !strings.Contains(err.Error(), "授权请求已被其他终端处理") {
		t.Fatalf("expected allow refusal error, got code=%d err=%v", code, err)
	}

	// 6. When awaitingUserResponse is set with no transcript cards, pending formats the compact waiting reason without creating a synthetic card.
	awaitingOnlyMode.Store(true)
	code, awaitingTxt, _, err := env.run(context.Background(), "pending", "--agent", "Reviewer", "--lang", "zh-CN")
	if err != nil || code != 0 || !strings.Contains(awaitingTxt, "需要批准：Use GitHub tool search_code") || strings.Contains(awaitingTxt, `{"q":"bug"}`) {
		t.Fatalf("unexpected awaiting-only pending text: code=%d err=%v out=%q", code, err, awaitingTxt)
	}
	code, awaitingTxtEN, _, err := env.run(context.Background(), "pending", "--agent", "Reviewer", "--lang", "en")
	if err != nil || code != 0 || !strings.Contains(awaitingTxtEN, "Approval needed: Use GitHub tool search_code") || strings.Contains(awaitingTxtEN, `{"q":"bug"}`) {
		t.Fatalf("unexpected awaiting-only pending --lang en text: code=%d err=%v out=%q", code, err, awaitingTxtEN)
	}
	if ensureCalls.Load() != 0 || gwListCalls.Load() != 0 || gwTailCalls.Load() != 0 {
		t.Fatalf("expected temporal tail/pending/reply/allow/deny not to probe box or hit gateway, got ensure=%d list=%d tail=%d",
			ensureCalls.Load(), gwListCalls.Load(), gwTailCalls.Load())
	}

	// 7. tail must exit 130 when the parent context is canceled during presign or object download instead of printing a placeholder.
	awaitingOnlyMode.Store(false)
	presignHangMode.Store(true)
	tailCancelCtx, tailCancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-presignEnteredCh:
			tailCancel()
		case <-tailCancelCtx.Done():
		}
	}()
	cancelCode, cancelOut, _, cancelErr := env.run(tailCancelCtx, "tail", "--agent", "Reviewer", "--limit", "5")
	presignHangMode.Store(false)
	if cancelCode != 130 || cancelErr == nil || strings.TrimSpace(cancelOut) != "" {
		t.Fatalf("expected tail cancel during presign to return exit 130 without empty placeholder, got code=%d err=%v out=%q", cancelCode, cancelErr, cancelOut)
	}
}

func TestSendAttachmentsAndAgentToAgentMessaging(t *testing.T) {
	var (
		abortMu             sync.Mutex
		abortedTokens       []string
		putParts            atomic.Int32
		chunkCalls          atomic.Int32
		ensureCalls         atomic.Int32
		ensureWakeTrueCalls atomic.Int32
		ensureSleepMode     atomic.Bool
		gwListCalls         atomic.Int32
		lastSendReq         map[string]any
		sendRefusedMode     atomic.Int32
		agentSendRefuse     atomic.Bool
		includeDupBots      atomic.Bool
	)
	presignEnteredCh := make(chan struct{}, 2)
	stopPresignHang := make(chan struct{})
	defer close(stopPresignHang)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			if strings.HasPrefix(r.URL.Path, "/s3-denied/") {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("AccessDenied"))
				return
			}
			if r.URL.Path == "/s3-fail-mid/part-2" {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("mid part failed"))
				return
			}
			putParts.Add(1)
			w.WriteHeader(http.StatusOK)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}

		switch r.URL.Path {
		case "/" + connectService + "/EnsureSandBox":
			ensureCalls.Add(1)
			if boolVal(body["wake"]) {
				ensureWakeTrueCalls.Add(1)
			}
			if ensureSleepMode.Load() && !boolVal(body["wake"]) {
				_, _ = w.Write([]byte(`{"runState":2}`))
				return
			}
			_, _ = fmt.Fprintf(w, `{"gatewayUrl":%q,"gatewayToken":"gw-tok","runState":1}`, srv.URL)
		case "/api/listAgents":
			gwListCalls.Add(1)
			_, _ = w.Write([]byte(`{"agents":[]}`))
		case "/" + connectService + "/ListGrokBotAgents":
			agents := []map[string]any{
				{"id": "s-1", "agentId": "bot-1", "name": "Alpha", "kind": "AGENT", "harness": "temporal"},
				{"id": "s-2", "agentId": "bot-2", "name": "Beta", "kind": "AGENT", "harness": "temporal"},
			}
			if includeDupBots.Load() {
				agents = append(agents,
					map[string]any{"id": "s-dup-1", "agentId": "bot-dup-1", "name": "DupBot", "kind": "AGENT", "harness": "temporal"},
					map[string]any{"id": "s-dup-2", "agentId": "bot-dup-2", "name": "DupBot", "kind": "AGENT", "harness": "temporal"},
				)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"agents": agents})
		case "/" + connectService + "/ListGrokBotAgentStatuses":
			_, _ = w.Write([]byte(`{"statuses":[]}`))
		case "/" + connectService + "/BeginGrokBotAttachmentUpload":
			if !boolVal(body["supportsServerWrite"]) {
				t.Errorf("expected supportsServerWrite=true in BeginGrokBotAttachmentUpload, got %+v", body)
			}
			switch strVal(body["fileName"]) {
			case "single.png":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":        2, // Numeric enum: SINGLE_PUT
					"uploadToken": "tok-single",
					"put":         map[string]any{"url": srv.URL + "/s3-ok/single", "headers": map[string]any{"x-amz-meta-test": "1"}},
				})
			case "presign-single.png":
				// single_put omits put.url to trigger PresignGrokBotAttachmentUploadParts.
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":        "GROK_BOT_ATTACHMENT_UPLOAD_MODE_SINGLE_PUT",
					"uploadToken": "tok-presign-single",
				})
			case "fallback403.png":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":        "GROK_BOT_ATTACHMENT_UPLOAD_MODE_SINGLE_PUT",
					"uploadToken": "tok-403",
					"put":         map[string]any{"url": srv.URL + "/s3-denied/fallback"},
				})
			case "fail403both.png":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":        "GROK_BOT_ATTACHMENT_UPLOAD_MODE_SINGLE_PUT",
					"uploadToken": "tok-403-fail",
					"put":         map[string]any{"url": srv.URL + "/s3-denied/both"},
				})
			case "badputurl.png":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":        "GROK_BOT_ATTACHMENT_UPLOAD_MODE_SINGLE_PUT",
					"uploadToken": "tok-bad-put-url",
					"put":         map[string]any{"url": srv.URL + "/s3-bad/part\x00?X-Amz-Signature=deadbeef-ctrl-sig"},
				})
			case "cancel-presign.png":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":        "GROK_BOT_ATTACHMENT_UPLOAD_MODE_SINGLE_PUT",
					"uploadToken": "tok-cancel-presign",
				})
			case "complete-refused.png":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":        "GROK_BOT_ATTACHMENT_UPLOAD_MODE_SINGLE_PUT",
					"uploadToken": "tok-comp-ref",
					"put":         map[string]any{"url": srv.URL + "/s3-ok/comp-ref"},
				})
			case "multi.bin":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":          3, // Numeric enum: MULTIPART
					"uploadToken":   "tok-multi",
					"partSizeBytes": "6",
					"partCount":     3,
				})
			case "multi-fail.bin":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":          3,
					"uploadToken":   "tok-multi-fail",
					"partSizeBytes": "6",
					"partCount":     3,
				})
			case "multi403.bin":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":          3,
					"uploadToken":   "tok-multi-403",
					"partSizeBytes": "6",
					"partCount":     3,
				})
			case "blocked.exe":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":    "4", // Numeric string enum: REFUSED
					"refusal": "8", // Numeric string enum: UNSUPPORTED_TYPE
				})
			case "blocked-enum.exe":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":    "GROK_BOT_ATTACHMENT_UPLOAD_MODE_REFUSED",
					"refusal": "GROK_BOT_ATTACHMENT_UPLOAD_REFUSAL_TOO_LARGE",
				})
			case "badmode.bin":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode": "FOO_SINGLE_PUT",
				})
			case "server-write-num.bin":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode": 5,
				})
			case "server-write-str.bin":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode": "GROK_BOT_ATTACHMENT_UPLOAD_MODE_SERVER_WRITE",
				})
			default:
				if reason, ok := strings.CutPrefix(strVal(body["fileName"]), "usebox-reason-"); ok {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"mode":         1,
						"useBoxReason": strings.TrimSuffix(reason, ".png"),
					})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode": 1, // Numeric enum: USE_BOX
				})
			}
		case "/" + connectService + "/PresignGrokBotAttachmentUploadParts":
			if strVal(body["uploadToken"]) == "tok-cancel-presign" {
				select {
				case presignEnteredCh <- struct{}{}:
				default:
				}
				select {
				case <-stopPresignHang:
				case <-r.Context().Done():
				}
				return
			}
			tok := strVal(body["uploadToken"])
			parts := toMapSlice(body["parts"])
			outParts := make([]map[string]any, 0, len(parts))
			for _, p := range parts {
				pn := intVal(p["partNumber"])
				putURL := fmt.Sprintf("%s/s3-ok/part-%d", srv.URL, pn)
				if tok == "tok-multi-fail" && pn == 2 {
					putURL = srv.URL + "/s3-fail-mid/part-2"
				} else if tok == "tok-multi-403" && pn == 2 {
					putURL = srv.URL + "/s3-denied/multi-part-2"
				}
				outParts = append(outParts, map[string]any{
					"partNumber": pn,
					"target":     map[string]any{"url": putURL},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"parts": outParts})
		case "/" + connectService + "/CompleteGrokBotAttachmentUpload":
			tok := strVal(body["uploadToken"])
			if tok == "tok-comp-ref" {
				_ = json.NewEncoder(w).Encode(map[string]any{"refusal": 5})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"alias": "/store/alias/" + tok, "fileName": tok + ".dat"})
		case "/" + connectService + "/AbortGrokBotAttachmentUpload":
			abortMu.Lock()
			abortedTokens = append(abortedTokens, strVal(body["uploadToken"]))
			abortMu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		case "/" + connectService + "/UploadGrokBotAgentAttachmentChunk":
			chunkCalls.Add(1)
			if strVal(body["fileName"]) == "fail403both.png" {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"code":"unavailable","message":"chunk failed"}`))
				return
			}
			if strVal(body["fileName"]) == "server-write-str.bin" && strVal(body["offset"]) == "0" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"receivedBytes":      fmt.Sprintf("%d", agentAttachmentChunkBytes),
					"joinsOnTeamMachine": true,
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"receivedBytes": body["totalSize"],
				"path":          "/home/box/sand-data/attachments/" + strVal(body["fileName"]),
			})
		case "/" + connectService + "/SendGrokBotUserMessage":
			lastSendReq = body
			switch sendRefusedMode.Load() {
			case 1:
				_, _ = w.Write([]byte(`{"delivery":"GROK_BOT_USER_MESSAGE_DELIVERY_REFUSED","refusal":{"message":"消息触发限制"}}`))
				return
			case 2:
				_, _ = w.Write([]byte(`{"delivery":"GROK_BOT_USER_MESSAGE_DELIVERY_REFUSED","refusal":{"code":"RATE_LIMITED"}}`))
				return
			case 3:
				_, _ = w.Write([]byte(`{"delivery":4}`))
				return
			case 4:
				_, _ = w.Write([]byte(`{"delivery":99}`))
				return
			case 5:
				_, _ = w.Write([]byte(`{}`))
				return
			}
			_, _ = w.Write([]byte(`{"delivery":"GROK_BOT_USER_MESSAGE_DELIVERY_ACCEPTED_TEMPORAL","dispatched":true}`))
		case "/" + connectService + "/GetGrokBotSendStatus":
			_, _ = w.Write([]byte(`{}`))
		case "/" + connectService + "/SendGrokBotAgentMessage":
			if agentSendRefuse.Load() {
				_, _ = w.Write([]byte(`{"delivery":4}`)) // TARGET_NOT_FOUND
				return
			}
			// Production responses can return a numeric backend serverId in targetAgentId; the CLI should keep outputting the target agent UUID.
			_, _ = w.Write([]byte(`{"delivery":"GROK_BOT_AGENT_MESSAGE_DELIVERY_DELIVERED_TEMPORAL","targetAgentId":"10000001","targetName":"Beta"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	env := newTestCLIEnv(t, srv.URL)
	tmpDir := t.TempDir()
	fSingle := filepath.Join(tmpDir, "single.png")
	fPresignSingle := filepath.Join(tmpDir, "presign-single.png")
	fFallback := filepath.Join(tmpDir, "fallback403.png")
	fMulti := filepath.Join(tmpDir, "multi.bin")
	fBox := filepath.Join(tmpDir, "box,comma.png")
	fBlocked := filepath.Join(tmpDir, "blocked.exe")
	fBlockedEnum := filepath.Join(tmpDir, "blocked-enum.exe")
	fBadMode := filepath.Join(tmpDir, "badmode.bin")
	fServerWriteNum := filepath.Join(tmpDir, "server-write-num.bin")
	fServerWriteStr := filepath.Join(tmpDir, "server-write-str.bin")
	for p, content := range map[string]string{
		fSingle:         "single",
		fPresignSingle:  "presign-single",
		fFallback:       "fallback-403",
		fMulti:          "0123456789abcdef",
		fBox:            "use-box",
		fBlocked:        "mz",
		fBlockedEnum:    "mz-large",
		fBadMode:        "bad-mode",
		fServerWriteNum: "sw-num",
		fServerWriteStr: strings.Repeat("a", agentAttachmentChunkBytes+1),
	} {
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// 1. send argument validation: empty message, --quote without --reply-to, directory attachment, server-refused attachment types, and unknown upload mode.
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha"); err == nil || code != 1 {
		t.Fatalf("expected empty send rejected, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--quote", "q", "hi"); err == nil || code != 1 {
		t.Fatalf("expected --quote without --reply-to rejected, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", tmpDir, "hi"); err == nil || code != 1 {
		t.Fatalf("expected directory --attach rejected, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", fBlocked, "--lang", "zh-CN", "hi"); err == nil || code != 1 || !strings.Contains(err.Error(), "不支持该文件类型") {
		t.Fatalf("expected refused attachment error for numeric string enum, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", fBlocked, "--lang", "en", "hi"); err == nil || code != 1 || !strings.Contains(err.Error(), "unsupported file type") {
		t.Fatalf("expected refused attachment English error for numeric string enum, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", fBlockedEnum, "--lang", "zh-CN", "hi"); err == nil || code != 1 || !strings.Contains(err.Error(), "文件大小超出上限") {
		t.Fatalf("expected refused attachment error for prefixed enum, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", fBlockedEnum, "--lang", "en", "hi"); err == nil || code != 1 || !strings.Contains(err.Error(), "file size exceeds limit") {
		t.Fatalf("expected refused attachment English error for prefixed enum, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", fBadMode, "hi"); err == nil || code != 1 {
		t.Fatalf("expected unknown upload mode FOO_SINGLE_PUT rejected, got code=%d err=%v", code, err)
	}
	chunksBeforeRefused := chunkCalls.Load()
	for _, reason := range []string{"too_many_uploads", "team_unavailable", "computer_unreachable", "server_write_failed", "future_policy_blocked"} {
		refFile := filepath.Join(tmpDir, "usebox-reason-"+reason+".png")
		if err := os.WriteFile(refFile, []byte("refused-box"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", refFile, "hi")
		if err == nil || code != 1 || !strings.Contains(err.Error(), filepath.Base(refFile)) {
			t.Fatalf("expected useBoxReason %q rejected, got code=%d err=%v", reason, code, err)
		}
		if reason == "future_policy_blocked" && !strings.Contains(err.Error(), reason) {
			t.Fatalf("expected unknown useBoxReason %q echoed in error, got %v", reason, err)
		}
	}
	if chunkCalls.Load() != chunksBeforeRefused {
		t.Fatalf("expected 0 chunk uploads when useBoxReason refuses, got %d", chunkCalls.Load()-chunksBeforeRefused)
	}

	// 2. All attachment upload modes (inline single_put, presigned single_put, 403 fallback to chunked upload with abort, multipart, and use_box with commas in filename) plus quoted replies.
	code, sendOut, _, err := env.runJSON(
		context.Background(),
		"send", "--agent", "Alpha",
		"--attach", fSingle,
		"--attach", fPresignSingle,
		"--attach", fFallback,
		"--attach", fMulti,
		"--attach", fBox,
		"--reply-to", "e-prev",
		"--quote", "上一条结论",
		"请核对附件",
	)
	if err != nil || code != 0 {
		t.Fatalf("send with attachments failed: code=%d err=%v", code, err)
	}
	gotPaths := stringSliceVal(sendOut["attachmentPaths"])
	wantPaths := []string{
		"/store/alias/tok-single",
		"/store/alias/tok-presign-single",
		"/home/box/sand-data/attachments/fallback403.png",
		"/store/alias/tok-multi",
		"/home/box/sand-data/attachments/box,comma.png",
	}
	if strings.Join(gotPaths, "|") != strings.Join(wantPaths, "|") {
		t.Fatalf("unexpected attachmentPaths: got %v, want %v", gotPaths, wantPaths)
	}
	if putParts.Load() != 5 { // 1 inline single + 1 presigned single + 3 multipart
		t.Fatalf("expected 5 successful S3 PUTs, got %d", putParts.Load())
	}
	abortMu.Lock()
	firstAborted := append([]string(nil), abortedTokens...)
	abortMu.Unlock()
	if len(firstAborted) != 1 || firstAborted[0] != "tok-403" {
		t.Fatalf("expected tok-403 aborted on 403 fallback, got %v", firstAborted)
	}
	if strVal(lastSendReq["replyToId"]) != "e-prev" || strVal(lastSendReq["replyQuote"]) != "上一条结论" {
		t.Fatalf("expected replyToId and replyQuote forwarded, got %+v", lastSendReq)
	}
	if !boolVal(lastSendReq["rendersMcpElicitationForms"]) {
		t.Fatalf("expected rendersMcpElicitationForms=true in SendGrokBotUserMessage, got %+v", lastSendReq["rendersMcpElicitationForms"])
	}
	gotKinds := stringSliceVal(lastSendReq["renderedCardKinds"])
	if len(gotKinds) != len(defaultRenderedCardKinds) || gotKinds[len(gotKinds)-1] != "auto_approve_ask" {
		t.Fatalf("expected 32 renderedCardKinds ending with auto_approve_ask, got len=%d %v", len(gotKinds), gotKinds)
	}

	// SERVER_WRITE numeric/string enums and multi-chunk + joinsOnTeamMachine uploads.
	chunksBeforeSW := chunkCalls.Load()
	code, swOut, _, err := env.runJSON(context.Background(), "send", "--agent", "Alpha", "--attach", fServerWriteNum, "--attach", fServerWriteStr, "hi")
	if err != nil || code != 0 {
		t.Fatalf("send with SERVER_WRITE attachments failed: code=%d err=%v", code, err)
	}
	if gotSW := strings.Join(stringSliceVal(swOut["attachmentPaths"]), "|"); gotSW != "/home/box/sand-data/attachments/server-write-num.bin|/home/box/sand-data/attachments/server-write-str.bin" {
		t.Fatalf("unexpected SERVER_WRITE attachmentPaths: %q", gotSW)
	}
	if chunkCalls.Load()-chunksBeforeSW != 3 { // 1 (server-write-num) + 2 (server-write-str)
		t.Fatalf("expected 3 chunk uploads for SERVER_WRITE files, got %d", chunkCalls.Load()-chunksBeforeSW)
	}

	// Abort multipart upload and fall back to backend chunked upload on HTTP 403.
	fMulti403 := filepath.Join(tmpDir, "multi403.bin")
	_ = os.WriteFile(fMulti403, []byte("0123456789abcdef"), 0o600)
	code, multi403Out, multi403Stderr, err := env.runJSON(context.Background(), "send", "--debug", "--agent", "Alpha", "--attach", fMulti403, "hi")
	if err != nil || code != 0 || strings.Join(stringSliceVal(multi403Out["attachmentPaths"]), ",") != "/home/box/sand-data/attachments/multi403.bin" {
		t.Fatalf("expected multipart 403 fallback to chunk upload, got code=%d err=%v out=%+v", code, err, multi403Out)
	}
	assertValidJSONL(t, multi403Stderr, env.AccessToken)

	// Trigger AbortGrokBotAttachmentUpload exactly once (exit 130 on cancel, no leaked signature params) when 403 fallback chunks fail (returning the chunk error), presigned URL is malformed, Complete is refused, or upload is canceled.
	fFailBoth := filepath.Join(tmpDir, "fail403both.png")
	fBadPutURL := filepath.Join(tmpDir, "badputurl.png")
	fCompRef := filepath.Join(tmpDir, "complete-refused.png")
	fCancelPresign := filepath.Join(tmpDir, "cancel-presign.png")
	fMultiFail := filepath.Join(tmpDir, "multi-fail.bin")
	_ = os.WriteFile(fFailBoth, []byte("x"), 0o600)
	_ = os.WriteFile(fBadPutURL, []byte("z"), 0o600)
	_ = os.WriteFile(fCompRef, []byte("y"), 0o600)
	_ = os.WriteFile(fCancelPresign, []byte("c"), 0o600)
	_ = os.WriteFile(fMultiFail, []byte("0123456789abcdef"), 0o600)
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", fFailBoth, "hi"); err == nil || code != 1 || !strings.Contains(err.Error(), "unavailable") || !strings.Contains(err.Error(), "chunk failed") {
		t.Fatalf("expected 403 + chunk failure to exit 1 with chunk error surfaced, got code=%d err=%v", code, err)
	}
	if code, _, rawBadErr, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", fBadPutURL, "--debug", "hi"); err == nil || code != 1 || strings.Contains(err.Error(), "deadbeef-ctrl-sig") || strings.Contains(rawBadErr, "deadbeef-ctrl-sig") {
		t.Fatalf("expected malformed presigned PUT URL to fail without leaking signature, got code=%d err=%v stderr=%s", code, err, rawBadErr)
	}
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", fCompRef, "hi"); err == nil || code != 1 {
		t.Fatalf("expected Complete refusal to exit 1, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", fMultiFail, "hi"); err == nil || code != 1 || !strings.Contains(err.Error(), "mid part failed") {
		t.Fatalf("expected multipart failure on part 2 to exit 1 with server error surfaced, got code=%d err=%v", code, err)
	}
	uploadSigCtx, uploadSigCancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-presignEnteredCh:
			uploadSigCancel()
		case <-uploadSigCtx.Done():
		}
	}()
	if code, _, _, err := env.run(uploadSigCtx, "send", "--agent", "Alpha", "--attach", fCancelPresign, "hi"); code != 130 || err == nil {
		t.Fatalf("expected parent cancel during attachment upload to exit 130, got code=%d err=%v", code, err)
	}
	abortMu.Lock()
	gotAborted := strings.Join(abortedTokens, "|")
	abortMu.Unlock()
	if gotAborted != "tok-403|tok-multi-403|tok-403-fail|tok-bad-put-url|tok-comp-ref|tok-multi-fail|tok-cancel-presign" {
		t.Fatalf("expected exactly one abort per failed/canceled upload token, got %v", gotAborted)
	}

	sendRefusedMode.Store(1)
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "hi"); err == nil || code != 1 || !strings.Contains(err.Error(), "消息触发限制") {
		t.Fatalf("expected refused user send to fail with exit 1, got code=%d err=%v", code, err)
	}
	sendRefusedMode.Store(2)
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "hi"); err == nil || code != 1 || !strings.Contains(err.Error(), "RATE_LIMITED") {
		t.Fatalf("expected structured refusal code surfaced, got code=%d err=%v", code, err)
	}
	sendRefusedMode.Store(0)

	// 3. Bot-to-bot messaging: reject --attach, return recipient UUID on success, fail on refusal statuses, and do not wake a sleeping host when the target is not found.
	if code, _, _, err := env.run(context.Background(), "send", "--from", "Alpha", "--to", "Beta", "--attach", fSingle, "hi"); err == nil || code != 1 {
		t.Fatalf("expected bot-to-bot send with --attach rejected, got code=%d err=%v", code, err)
	}
	code, a2aOut, _, err := env.runJSON(context.Background(), "agent-send", "--from", "Alpha", "--to", "Beta", "--reply-to", "m1", "同步进度")
	if err != nil || code != 0 || strVal(a2aOut["toAgentId"]) != "bot-2" || strVal(a2aOut["delivery"]) != "DELIVERED_TEMPORAL" {
		t.Fatalf("agent-send failed: code=%d err=%v out=%+v", code, err, a2aOut)
	}
	code, sendFromOut, _, err := env.runJSON(context.Background(), "send", "--from", "Alpha", "--to", "Beta", "通过 send 转发进度")
	if err != nil || code != 0 || strVal(sendFromOut["toAgentId"]) != "bot-2" {
		t.Fatalf("send --from --to failed: code=%d err=%v out=%+v", code, err, sendFromOut)
	}
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", fSingle, "--attach=", "hi"); err == nil || code != 1 {
		t.Fatalf("expected empty --attach= among multiple --attach flags to exit 1, got code=%d err=%v", code, err)
	}
	sendRefusedMode.Store(3)
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "hi"); err == nil || code != 1 {
		t.Fatalf("expected numeric REFUSED delivery=4 without refusal object to exit 1, got code=%d err=%v", code, err)
	}
	sendRefusedMode.Store(4)
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "hi"); err == nil || code != 1 {
		t.Fatalf("expected unknown numeric delivery=99 without --wait to exit 1, got code=%d err=%v", code, err)
	}
	sendRefusedMode.Store(5)
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "hi"); err == nil || code != 1 {
		t.Fatalf("expected unspecified delivery without accepted status to exit 1, got code=%d err=%v", code, err)
	}
	sendRefusedMode.Store(0)

	agentSendRefuse.Store(true)
	if code, _, _, err := env.run(context.Background(), "agent-send", "--from", "Alpha", "--to", "Beta", "同步进度"); err == nil || code != 1 || !strings.Contains(err.Error(), "TARGET_NOT_FOUND") {
		t.Fatalf("expected refused agent-send to fail with exit 1, got code=%d err=%v", code, err)
	}
	agentSendRefuse.Store(false)
	if ensureCalls.Load() != 0 || gwListCalls.Load() != 0 {
		t.Fatalf("expected temporal send and agent-send not to call EnsureSandBox or gateway listAgents, got ensure=%d list=%d",
			ensureCalls.Load(), gwListCalls.Load())
	}

	ensureSleepMode.Store(true)
	wakeTrueBefore := ensureWakeTrueCalls.Load()
	includeDupBots.Store(true)
	if code, _, _, err := env.run(context.Background(), "agent-send", "--from", "DupBot", "--to", "Beta", "hi"); err == nil || code != 1 || !isAmbiguousAgentError(err) {
		t.Fatalf("expected duplicate exact --from in agent-send to report ambiguity, got code=%d err=%v", code, err)
	}
	if code, _, _, err := env.run(context.Background(), "send", "--from", "DupBot", "--to", "Beta", "hi"); err == nil || code != 1 || !isAmbiguousAgentError(err) {
		t.Fatalf("expected duplicate exact --from in send to report ambiguity, got code=%d err=%v", code, err)
	}
	includeDupBots.Store(false)
	if code, _, _, err := env.run(context.Background(), "agent-send", "--from", "Alpha", "--to", "NoSuchBot", "hi"); err == nil || code != 1 {
		t.Fatalf("expected unknown agent-send target on sleeping box to exit 1, got code=%d err=%v", code, err)
	}
	if ensureWakeTrueCalls.Load() != wakeTrueBefore {
		t.Fatalf("expected duplicate/unknown agent-send target not to wake sleeping box, got wake=true calls delta=%d", ensureWakeTrueCalls.Load()-wakeTrueBefore)
	}
	if code, finalOut, _, err := env.runJSON(context.Background(), "agent-send", "--from", "Alpha", "--to", "Beta", "收尾消息"); err != nil || code != 0 || strVal(finalOut["toAgentId"]) != "bot-2" {
		t.Fatalf("expected agent-send after resetting agentSendRefuse to succeed, got code=%d err=%v out=%+v", code, err, finalOut)
	}
}
