package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testCountingReadCloser struct {
	io.ReadCloser
	readBytes *atomic.Int64
}

func (c *testCountingReadCloser) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	if n > 0 {
		c.readBytes.Add(int64(n))
	}
	return n, err
}

type testCountingTransport struct {
	base      http.RoundTripper
	readBytes *atomic.Int64
}

func (t *testCountingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = &testCountingReadCloser{
		ReadCloser: resp.Body,
		readBytes:  t.readBytes,
	}
	return resp, nil
}

func TestCLIWaitCommandsPreOpenAcceptanceDefaultAnchorAndInterrupt(t *testing.T) {
	var (
		watchOpenedBeforeSend atomic.Bool
		watchOpenCount        atomic.Int32
		interruptCalls        atomic.Int32
		sendRejectMode        atomic.Bool
		sendPendingMode       atomic.Bool
		hangMode              atomic.Bool
		replyCompleted        atomic.Bool
		allowCompleted        atomic.Bool
		sendStatusNumVal      atomic.Int32
		sendDeliveryVal       atomic.Int32
		sendStatusCalls       atomic.Int32
		lastSentNonce         atomic.Value
	)

	sendDoneCh := make(chan string, 4)
	replyDoneCh := make(chan struct{}, 2)
	allowDoneCh := make(chan struct{}, 2)
	hangEnteredCh := make(chan struct{}, 4)
	stopHang := make(chan struct{})

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if r.Body != nil && r.Header.Get("Content-Type") == "application/json" {
			_ = json.NewDecoder(r.Body).Decode(&req)
		}
		switch r.URL.Path {
		case "/" + connectService + "/EnsureSandBox":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"runState":2}`))
		case "/" + connectService + "/ListGrokBotAgents":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"agents":[{"id":"s1","agentId":"bot-1","name":"Alpha","kind":"AGENT","harness":"temporal"}]}`))
		case "/" + connectService + "/ListGrokBotAgentStatuses":
			w.Header().Set("Content-Type", "application/json")
			isRun := hangMode.Load()
			_, _ = fmt.Fprintf(w, `{"statuses":[{"agentId":"bot-1","isRunning":%v}]}`, isRun)
		case "/" + connectService + "/InterruptGrokBotAgentRun":
			interruptCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"hadActiveRun":false}`))
		case "/" + connectService + "/SendGrokBotUserMessage":
			if watchOpenCount.Load() > 0 {
				watchOpenedBeforeSend.Store(true)
			}
			nonce := strVal(req["messageId"])
			lastSentNonce.Store(nonce)
			w.Header().Set("Content-Type", "application/json")
			if dv := sendDeliveryVal.Load(); dv != 0 {
				_, _ = fmt.Fprintf(w, `{"delivery":%d}`, dv)
			} else {
				// Return an unspecified delivery status to trigger GetGrokBotSendStatus polling.
				_, _ = w.Write([]byte(`{}`))
			}
			if !sendRejectMode.Load() && !sendPendingMode.Load() && !hangMode.Load() {
				sendDoneCh <- nonce
			}
		case "/" + connectService + "/GetGrokBotSendStatus":
			sendStatusCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if sendRejectMode.Load() {
				if sendStatusNumVal.Load() == 3 {
					_, _ = w.Write([]byte(`{"status":3,"rejectionCode":"QUOTA_EXCEEDED"}`))
					return
				}
				_, _ = w.Write([]byte(`{"status":"GROK_BOT_SEND_STATUS_REJECTED","rejectionCode":"QUOTA_EXCEEDED"}`))
				return
			}
			if sendPendingMode.Load() {
				_, _ = w.Write([]byte(`{"status":"GROK_BOT_SEND_STATUS_PENDING"}`))
				select {
				case hangEnteredCh <- struct{}{}:
				default:
				}
				return
			}
			if sv := sendStatusNumVal.Load(); sv < 0 {
				_, _ = w.Write([]byte(`{}`))
				return
			} else if sv > 0 {
				_, _ = fmt.Fprintf(w, `{"status":%d}`, sv)
				return
			}
			_, _ = w.Write([]byte(`{"status":"GROK_BOT_SEND_STATUS_ACCEPTED"}`))
		case "/" + connectService + "/RespondGrokBotWidget":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"accepted":true}`))
			replyDoneCh <- struct{}{}
		case "/" + connectService + "/ResolveGrokBotLocalToolPermission":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"dispatched":true}`))
			allowDoneCh <- struct{}{}
		case "/" + connectService + "/ListGrokBotTranscriptEntries":
			w.Header().Set("Content-Type", "application/json")
			var rows []string
			if n, _ := lastSentNonce.Load().(string); n != "" && !sendRejectMode.Load() {
				rows = []string{
					fmt.Sprintf(`{"seq":"9007199254740993","entryId":"a-send","body":%q}`, b64JSON(t, map[string]any{"id": "a-send", "kind": "send-message", "message": map[string]any{"type": "text", "content": "SEND_WAIT_PONG"}})),
					fmt.Sprintf(`{"seq":"9007199254740992","entryId":"u-send","body":%q}`, b64JSON(t, map[string]any{"id": "u-send", "kind": "message", "clientNonce": n, "content": "ping"})),
				}
			} else if allowCompleted.Load() {
				rows = []string{
					fmt.Sprintf(`{"seq":"16","entryId":"a-allow-fin","body":%q}`, b64JSON(t, map[string]any{"id": "a-allow-fin", "kind": "send-message", "message": map[string]any{"type": "text", "content": "授权命令已执行"}})),
					fmt.Sprintf(`{"seq":"15","entryId":"p-allow","body":%q}`, b64JSON(t, map[string]any{
						"id": "p-allow", "kind": "send-message",
						"message": map[string]any{"type": "local-tool-permission", "ask": map[string]any{"status": "approved", "requestId": "req-allow-1", "action": "exec", "command": "git status"}},
					})),
				}
			} else if replyCompleted.Load() {
				rows = []string{
					fmt.Sprintf(`{"seq":"15","entryId":"p-allow","body":%q}`, b64JSON(t, map[string]any{
						"id": "p-allow", "kind": "send-message",
						"message": map[string]any{"type": "local-tool-permission", "ask": map[string]any{"status": "pending", "requestId": "req-allow-1", "action": "exec", "command": "git status"}},
					})),
					fmt.Sprintf(`{"seq":"14","entryId":"a-fin","body":%q}`, b64JSON(t, map[string]any{"id": "a-fin", "kind": "send-message", "message": map[string]any{"type": "text", "content": "部署已完成"}})),
					fmt.Sprintf(`{"seq":"13","entryId":"a-pre","body":%q}`, b64JSON(t, map[string]any{"id": "a-pre", "kind": "send-message", "message": map[string]any{"type": "text", "content": "先检查配置"}})),
					fmt.Sprintf(`{"seq":"12","entryId":"w-pending","body":%q}`, b64JSON(t, map[string]any{
						"id": "w-pending", "kind": "send-message", "respondedValue": "继续",
						"message": map[string]any{"type": "widget", "widget": map[string]any{"prompt": "继续？", "options": []any{"继续"}}},
					})),
				}
			} else {
				// Initial transcript: prior user message (seq=1), reply (seq=2), handled cards (seq=3..10, latest widgetSkipped), post-card reply (seq=11), and a pending card (seq=12) for reply --wait.
				rows = []string{
					fmt.Sprintf(`{"seq":"12","entryId":"w-pending","body":%q}`, b64JSON(t, map[string]any{
						"id": "w-pending", "kind": "send-message",
						"message": map[string]any{"type": "widget", "widget": map[string]any{"prompt": "继续？", "options": []any{"继续"}}},
					})),
					fmt.Sprintf(`{"seq":"11","entryId":"a-after-card","body":%q}`, b64JSON(t, map[string]any{
						"id": "a-after-card", "kind": "send-message",
						"message": map[string]any{"type": "text", "content": "卡片后最新回复"},
					})),
					fmt.Sprintf(`{"seq":"10","entryId":"w-skipped","body":%q}`, b64JSON(t, map[string]any{
						"id": "w-skipped", "kind": "send-message", "widgetSkipped": true,
						"message": map[string]any{"type": "widget", "widget": map[string]any{"prompt": "跳过卡片", "options": []any{"A"}}},
					})),
					fmt.Sprintf(`{"seq":"9","entryId":"c-cred-done","body":%q}`, b64JSON(t, map[string]any{
						"id": "c-cred-done", "kind": "send-message", "credentialResolution": "provided",
						"message": map[string]any{"type": "credential-request", "credentialRequest": map[string]any{"goal": "读取密钥"}},
					})),
					fmt.Sprintf(`{"seq":"8","entryId":"c-sec-done","body":%q}`, b64JSON(t, map[string]any{
						"id": "c-sec-done", "kind": "send-message", "secretProvided": true,
						"message": map[string]any{"type": "secret-request", "secretRequest": map[string]any{"label": "API_KEY"}},
					})),
					fmt.Sprintf(`{"seq":"7","entryId":"c-form-done","body":%q}`, b64JSON(t, map[string]any{
						"id": "c-form-done", "kind": "send-message", "formResolution": "submitted",
						"message": map[string]any{"type": "user-form", "formRequest": map[string]any{"title": "填写参数"}},
					})),
					fmt.Sprintf(`{"seq":"6","entryId":"c-xm-done","body":%q}`, b64JSON(t, map[string]any{
						"id": "c-xm-done", "kind": "send-message",
						"message": map[string]any{"type": "x-money-challenge", "challenge": map[string]any{"status": "approved"}},
					})),
					fmt.Sprintf(`{"seq":"5","entryId":"c-wal-done","body":%q}`, b64JSON(t, map[string]any{
						"id": "c-wal-done", "kind": "send-message",
						"message": map[string]any{"type": "wallet-approval", "approval": map[string]any{"status": "pending", "expiresAtMs": 1}},
					})),
					fmt.Sprintf(`{"seq":"4","entryId":"c-pub-done","body":%q}`, b64JSON(t, map[string]any{
						"id": "c-pub-done", "kind": "send-message",
						"message": map[string]any{"type": "publish-approval", "approval": map[string]any{"status": "approved", "proposalId": "p-old"}},
					})),
					fmt.Sprintf(`{"seq":"3","entryId":"w-resolved","body":%q}`, b64JSON(t, map[string]any{
						"id": "w-resolved", "kind": "send-message", "respondedValue": "prod",
						"message": map[string]any{"type": "widget", "widget": map[string]any{"prompt": "环境", "options": []any{"prod"}}},
					})),
					fmt.Sprintf(`{"seq":"2","entryId":"old-before-skip","body":%q}`, b64JSON(t, map[string]any{
						"id": "old-before-skip", "kind": "send-message",
						"message": map[string]any{"type": "text", "content": "OLD_BEFORE_SKIP"},
					})),
					fmt.Sprintf(`{"seq":"1","entryId":"u-old","body":%q}`, b64JSON(t, map[string]any{
						"id": "u-old", "kind": "message", "role": "user", "content": "old-question",
					})),
				}
			}
			_, _ = fmt.Fprintf(w, `{"generation":1,"entries":[%s]}`, strings.Join(rows, ","))
		case "/" + connectService + "/WatchGrokBotTranscripts":
			if hangMode.Load() {
				select {
				case hangEnteredCh <- struct{}{}:
				default:
				}
				select {
				case <-stopHang:
				case <-r.Context().Done():
				}
				return
			}
			watchOpenCount.Add(1)
			w.Header().Set("Content-Type", "application/connect+json")
			flusher := w.(http.Flusher)
			writeConnectFrame(t, w, flusher, map[string]any{"connected": map[string]any{"streamId": "w1"}}, false)

			select {
			case nonce := <-sendDoneCh:
				writeConnectFrame(t, w, flusher, map[string]any{
					"rows": map[string]any{
						"agentId":    "bot-1",
						"generation": 1,
						"entries": []any{
							map[string]any{"seq": "9007199254740992", "entryId": "u-send", "body": b64JSON(t, map[string]any{"id": "u-send", "kind": "message", "clientNonce": nonce, "content": "ping"})},
							map[string]any{"seq": "9007199254740993", "entryId": "a-send", "body": b64JSON(t, map[string]any{"id": "a-send", "kind": "send-message", "message": map[string]any{"type": "text", "content": "SEND_WAIT_PONG"}})},
						},
					},
				}, false)
				writeConnectFrame(t, w, flusher, map[string]any{
					"agentState": map[string]any{
						"live": []any{map[string]any{"agentId": "bot-1", "isRunning": false}},
					},
				}, false)
			case <-replyDoneCh:
				writeConnectFrame(t, w, flusher, map[string]any{
					"agentState": map[string]any{
						"live": []any{map[string]any{"agentId": "bot-1", "isRunning": true}},
					},
				}, false)
				writeConnectFrame(t, w, flusher, map[string]any{
					"rows": map[string]any{
						"agentId":    "bot-1",
						"generation": 1,
						"entries": []any{
							map[string]any{"seq": "13", "entryId": "a-pre", "body": b64JSON(t, map[string]any{"id": "a-pre", "kind": "send-message", "message": map[string]any{"type": "text", "content": "先检查配置"}})},
							map[string]any{"seq": "14", "entryId": "a-fin", "body": b64JSON(t, map[string]any{"id": "a-fin", "kind": "send-message", "message": map[string]any{"type": "text", "content": "部署已完成"}})},
						},
					},
				}, false)
				replyCompleted.Store(true)
				writeConnectFrame(t, w, flusher, map[string]any{
					"agentState": map[string]any{
						"live": []any{map[string]any{"agentId": "bot-1", "isRunning": false}},
					},
				}, false)
			case <-allowDoneCh:
				allowCompleted.Store(true)
				writeConnectFrame(t, w, flusher, map[string]any{
					"rows": map[string]any{
						"agentId":    "bot-1",
						"generation": 1,
						"entries": []any{
							map[string]any{"seq": "16", "entryId": "a-allow-fin", "body": b64JSON(t, map[string]any{"id": "a-allow-fin", "kind": "send-message", "message": map[string]any{"type": "text", "content": "授权命令已执行"}})},
						},
					},
				}, false)
				writeConnectFrame(t, w, flusher, map[string]any{
					"agentState": map[string]any{
						"live": []any{map[string]any{"agentId": "bot-1", "isRunning": false}},
					},
				}, false)
			case <-r.Context().Done():
				return
			}
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	defer close(stopHang)

	env := newTestCLIEnv(t, srv.URL)

	// 1. Plain wait (no --nonce): infer anchor from the latest handled card, skip older entries, and return needs-you on w-pending.
	code, bareOut, _, err := env.runJSON(context.Background(), "wait", "--agent", "Alpha", "--timeout", "5")
	if err != nil || code != 0 || strVal(bareOut["state"]) != "needs-you" {
		t.Fatalf("expected bare wait to infer anchor after resolved card and report needs-you on w-pending, got code=%d err=%v out=%+v", code, err, bareOut)
	}
	bareEntries := toMapSlice(bareOut["entries"])
	if len(bareEntries) != 2 || strVal(bareEntries[0]["id"]) != "a-after-card" || strVal(bareEntries[1]["id"]) != "w-pending" {
		t.Fatalf("bare wait leaked entries before skipped card seq=10: %+v", bareEntries)
	}

	// 2. reply --wait and allow --wait: open event streams before submitting, ignore the just-handled card, and collect subsequent replies.
	code, replyOut, _, err := env.run(context.Background(), "reply", "--agent", "Alpha", "--wait", "--timeout", "5", "1")
	if err != nil || code != 0 || !strings.Contains(replyOut, "先检查配置") || !strings.Contains(replyOut, "部署已完成") {
		t.Fatalf("reply --wait failed: code=%d err=%v out=%q", code, err, replyOut)
	}
	code, allowOut, _, err := env.runJSON(context.Background(), "allow", "--agent", "Alpha", "--wait", "--timeout", "5")
	if err != nil || code != 0 || strVal(allowOut["state"]) != "done" || strVal(allowOut["resolution"]) != "allow_once" {
		t.Fatalf("allow --wait failed: code=%d err=%v out=%+v", code, err, allowOut)
	}

	// 3. send --wait: fail immediately when GetGrokBotSendStatus returns REJECTED (string or numeric enum 3).
	lastSentNonce.Store("")
	sendRejectMode.Store(true)
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--wait", "--timeout", "5", "ping"); err == nil || code != 1 || !strings.Contains(err.Error(), "QUOTA_EXCEEDED") {
		t.Fatalf("expected send --wait GetGrokBotSendStatus rejection, got code=%d err=%v", code, err)
	}
	sendStatusNumVal.Store(3)
	numRejectStartPolls := sendStatusCalls.Load()
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--wait", "--timeout", "5", "ping"); err == nil || code != 1 || !strings.Contains(err.Error(), "QUOTA_EXCEEDED") || sendStatusCalls.Load() != numRejectStartPolls+1 {
		t.Fatalf("expected numeric GetGrokBotSendStatus=3 immediate rejection on single poll, got code=%d err=%v polls=%d", code, err, sendStatusCalls.Load()-numRejectStartPolls)
	}
	sendStatusNumVal.Store(0)

	// 4. send --wait: open streams before sending, confirm acceptance via GetGrokBotSendStatus, and collect replies (including 64-bit ProtoJSON seq > 2^53 and numeric enums).
	watchOpenCount.Store(0)
	watchOpenedBeforeSend.Store(false)
	sendRejectMode.Store(false)
	code, sendWaitRaw, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--wait", "--timeout", "5", "--json", "ping")
	var sendWaitJSON map[string]any
	if err == nil {
		err = json.Unmarshal([]byte(sendWaitRaw), &sendWaitJSON)
	}
	if err != nil || code != 0 || strVal(sendWaitJSON["state"]) != "done" || strVal(sendWaitJSON["clientNonce"]) == "" {
		t.Fatalf("send --wait failed: code=%d err=%v raw=%s", code, err, sendWaitRaw)
	}
	sendWaitEntries := toMapSlice(sendWaitJSON["entries"])
	if len(sendWaitEntries) != 1 || strVal(sendWaitEntries[0]["id"]) != "a-send" || !strings.Contains(sendWaitRaw, `"seq": 9007199254740993`) {
		t.Fatalf("expected send --wait to retain 64-bit seq precision above 2^53, got raw=%s", sendWaitRaw)
	}
	if !watchOpenedBeforeSend.Load() {
		t.Fatal("expected prepareWaitStreams to open WatchGrokBotTranscripts before SendGrokBotUserMessage")
	}

	for _, sv := range []int32{0, 2, 5, 99} {
		sendStatusNumVal.Store(sv)
		if sv == 0 {
			// For sv==0, GetGrokBotSendStatus returns an empty object (proto3 omitting zero UNSPECIFIED);
			// classify it as unknown to stop polling immediately and let the stream finish waiting instead of waiting the full 20s.
			sendStatusNumVal.Store(-1)
		}
		beforePolls := sendStatusCalls.Load()
		code, numStOut, _, err := env.runJSON(context.Background(), "send", "--agent", "Alpha", "--wait", "--timeout", "5", "ping")
		sendStatusNumVal.Store(0)
		if err != nil || code != 0 || strVal(numStOut["state"]) != "done" || sendStatusCalls.Load() != beforePolls+1 {
			t.Fatalf("expected numeric status=%d single poll acceptance, got code=%d err=%v polls=%d out=%+v", sv, code, err, sendStatusCalls.Load()-beforePolls, numStOut)
		}
	}

	for _, dv := range []int32{2, 3} {
		sendDeliveryVal.Store(dv)
		beforeDelPolls := sendStatusCalls.Load()
		code, delOut, _, err := env.runJSON(context.Background(), "send", "--agent", "Alpha", "--wait", "--timeout", "5", "ping")
		sendDeliveryVal.Store(0)
		if err != nil || code != 0 || strVal(delOut["state"]) != "done" || sendStatusCalls.Load() != beforeDelPolls {
			t.Fatalf("expected numeric delivery=%d to skip GetGrokBotSendStatus polling, got code=%d err=%v pollDelta=%d out=%+v", dv, code, err, sendStatusCalls.Load()-beforeDelPolls, delOut)
		}
	}

	// 5. Local timeout (exit 1) and cancellation (exit 130) close local streams only and never call InterruptGrokBotAgentRun.
	hangMode.Store(true)
	code, timeoutJSON, _, err := env.runJSON(context.Background(), "wait", "--agent", "Alpha", "--nonce", "n-hang", "--timeout", "0.4")
	if err != nil || code != 1 || strVal(timeoutJSON["state"]) != "timeout" {
		t.Fatalf("expected timeout state and exit 1, got code=%d err=%v out=%+v", code, err, timeoutJSON)
	}
	for len(hangEnteredCh) > 0 {
		<-hangEnteredCh
	}

	sigCtx, sigCancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-hangEnteredCh:
			sigCancel()
		case <-sigCtx.Done():
		}
	}()
	cancelCode, _, _, cancelErr := env.run(sigCtx, "wait", "--agent", "Alpha", "--nonce", "n-cancel", "--timeout", "10")
	if cancelCode != 130 || cancelErr == nil {
		t.Fatalf("expected exit code 130 on parent context cancel, got code=%d err=%v", cancelCode, cancelErr)
	}

	hangMode.Store(false)
	sendPendingMode.Store(true)
	lastSentNonce.Store("")
	for len(hangEnteredCh) > 0 {
		<-hangEnteredCh
	}
	code, acceptTimeoutJSON, _, err := env.runJSON(context.Background(), "send", "--agent", "Alpha", "--wait", "--timeout", "0.3", "ping")
	if err != nil || code != 1 || strVal(acceptTimeoutJSON["state"]) != "timeout" {
		t.Fatalf("expected send --wait acceptance timeout to exit 1 with timeout state, got code=%d err=%v out=%+v", code, err, acceptTimeoutJSON)
	}
	for len(hangEnteredCh) > 0 {
		<-hangEnteredCh
	}
	acceptSigCtx, acceptSigCancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-hangEnteredCh:
			acceptSigCancel()
		case <-acceptSigCtx.Done():
		}
	}()
	if aCancelCode, _, _, aCancelErr := env.run(acceptSigCtx, "send", "--agent", "Alpha", "--wait", "--timeout", "10", "ping"); aCancelCode != 130 || aCancelErr == nil {
		t.Fatalf("expected send --wait parent cancel during acceptance to exit 130, got code=%d err=%v", aCancelCode, aCancelErr)
	}
	if interruptCalls.Load() != 0 {
		t.Fatalf("local timeout/cancel must never send InterruptGrokBotAgentRun, got %d calls", interruptCalls.Load())
	}
}

func TestGatewaySSEWaitZeroPollingCardFallbackAndBackoff(t *testing.T) {
	// 1. Complete a turn using gateway SSE only (including updated/removed events, without exiting early on a preamble).
	var listCalls atomic.Int32
	var tailCalls atomic.Int32
	baselineDone := make(chan struct{}, 1)

	sseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/listAgents":
			listCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"agents":[{"id":"bot-1","name":"Tester","isRunningTurn":true}]}`))
		case "/api/getAgentTranscriptTail":
			tailCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"entries":[]}`))
			select {
			case baselineDone <- struct{}{}:
			default:
			}
		case "/events":
			w.Header().Set("Content-Type", "text/event-stream")
			flusher := w.(http.Flusher)
			flusher.Flush()

			select {
			case <-baselineDone:
			case <-r.Context().Done():
				return
			}
			_, _ = fmt.Fprint(w, `data: {"channel":"transcript","payload":{"agentId":"bot-1","type":"appended","entry":{"id":"u1","seq":10,"kind":"message","clientNonce":"nonce-xyz","content":"ping"}}}`+"\n\n")
			_, _ = fmt.Fprint(w, `data: {"channel":"transcript","payload":{"agentId":"bot-1","type":"unknown_future_evt","entry":{"id":"u-bad","seq":10,"kind":"send-message","message":{"type":"text","content":"IGNORED_UNKNOWN_EVT"}}}}`+"\n\n")
			_, _ = fmt.Fprint(w, `data: {"channel":"transcript","payload":{"agentId":"bot-1","type":"appended","entry":{"id":"tmp","seq":11,"kind":"send-message","message":{"type":"text","content":"draft"}}}}`+"\n\n")
			_, _ = fmt.Fprint(w, `data: {"channel":"transcript","payload":{"agentId":"bot-1","type":"removed","id":"tmp","seq":11}}`+"\n\n")
			_, _ = fmt.Fprint(w, `data: {"channel":"transcript","payload":{"ordered":{"replicaKey":"transcript:bot-1"},"type":"appended","entry":{"id":"a1","seq":12,"kind":"send-message","message":{"type":"text","content":"pong"}}}}`+"\n\n")
			_, _ = fmt.Fprint(w, `data: {"channel":"agent-activity","payload":{"agentId":"bot-1","live":{"agentId":"bot-1","isRunning":true,"isComposingMessage":true},"client":{"agentId":"bot-1","lastEntryId":"a1"}}}`+"\n\n")
			_, _ = fmt.Fprint(w, `data: {"channel":"transcript","payload":{"agentId":"bot-1","type":"updated","after":{"id":"a1","seq":12,"kind":"send-message","message":{"type":"text","content":"pong from sse"}}}}`+"\n\n")
			_, _ = fmt.Fprint(w, `data: {"channel":"agent-upserted","payload":{"agent":{"id":"bot-1","name":"Tester","isRunningTurn":false,"isComposingMessage":false}}}`+"\n\n")
			flusher.Flush()
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer sseSrv.Close()

	directCfg := ProxyConfig{Mode: "direct"}
	gwClient := newHTTPClient(directCfg, PlaneGateway)
	sseClient := newSSEHTTPClient(directCfg)
	box := &BoxInfo{GatewayURL: sseSrv.URL, GatewayToken: "gw-secret"}

	pre, err := openGatewayEventStream(context.Background(), sseClient, gwClient, box)
	if err != nil {
		t.Fatalf("openGatewayEventStream failed: %v", err)
	}
	wCtx, wCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer wCancel()
	turn, err := waitForTurnObserved(
		wCtx,
		sseClient,
		gwClient,
		box,
		map[string]any{"id": "bot-1", "name": "Tester"},
		TurnAnchor{ClientNonce: "nonce-xyz", RequireContinuation: true},
		pre,
		nil,
	)
	if err != nil {
		t.Fatalf("waitForTurnObserved error: %v", err)
	}
	lines := entryLines(turn.Entries)
	if turn.State != "done" || len(lines) != 1 || lines[0].Text != "pong from sse" || strings.Contains(fmt.Sprint(turn.Entries), "IGNORED_UNKNOWN_EVT") {
		t.Fatalf("unexpected SSE turn result: state=%q lines=%+v entries=%+v", turn.State, lines, turn.Entries)
	}
	if listCalls.Load() != 1 || tailCalls.Load() != 1 {
		t.Fatalf("expected 1 baseline listAgents and 1 baseline getAgentTranscriptTail (zero polling), got list=%d tail=%d", listCalls.Load(), tailCalls.Load())
	}

	// 2. Return needs-you with a desktop pending card immediately on a desktop-only card (secret-prompt).
	fbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/listAgents":
			_, _ = w.Write([]byte(`{"agents":[{"id":"bot-1","name":"Tester","isRunningTurn":false,"snapshotSeq":15,"newestEntryId":"t0s1","awaitingUserResponse":{"tabId":"secret","reason":"需要填写 API 密钥"}}]}`))
		case "/api/getAgentTranscriptTail":
			_, _ = w.Write([]byte(`{"entries":[{"id":"t0u","seq":10,"kind":"message","clientNonce":"n-secret","content":"run"},{"id":"t0s1","seq":11,"kind":"send-message","message":{"type":"secret-prompt"}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer fbSrv.Close()

	fbTurn, err := waitForTurnObserved(
		wCtx,
		sseClient,
		gwClient,
		&BoxInfo{GatewayURL: fbSrv.URL, GatewayToken: "gw-secret"},
		map[string]any{"id": "bot-1", "name": "Tester", "snapshotSeq": float64(10)},
		TurnAnchor{ClientNonce: "n-secret", BaselineSnapshotSeq: 10, RequireContinuation: true},
		nil,
		nil,
	)
	if err != nil || fbTurn.State != "needs-you" || len(fbTurn.Blocks) != 1 || fbTurn.Blocks[0].Kind != "desktop" || fbTurn.Blocks[0].Detail != "需要填写 API 密钥" {
		t.Fatalf("unexpected desktop fallback result: err=%v turn=%+v", err, fbTurn)
	}

	// 3. Gateway SSE and backend Watch (including drops immediately after connected and the initial snapshot) reconnect with backoff rather than retrying without delay, then finish after reconnecting and syncing.
	var sseOpens, watchOpens, backendListEntriesCalls atomic.Int32
	var recoverOnSecondOpen atomic.Bool
	var watchRecoverOnSecondOpen atomic.Bool
	eofSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/listAgents":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"agents":[{"id":"bot-eof","name":"EOF","isRunningTurn":true}]}`))
		case "/api/getAgentTranscriptTail":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"entries":[{"id":"u1","seq":1,"kind":"message","clientNonce":"n-eof","content":"hi"}]}`))
		case "/events":
			n := sseOpens.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if recoverOnSecondOpen.Load() && n >= 2 {
				flusher := w.(http.Flusher)
				_, _ = fmt.Fprint(w, `data: {"channel":"transcript","payload":{"agentId":"bot-eof","type":"appended","entry":{"id":"a-rec","seq":2,"kind":"send-message","message":{"type":"text","content":"RECOVERED_AFTER_BACKOFF"}}}}`+"\n\n")
				_, _ = fmt.Fprint(w, `data: {"channel":"agent-upserted","payload":{"agent":{"id":"bot-eof","name":"EOF","isRunningTurn":false}}}`+"\n\n")
				flusher.Flush()
				<-r.Context().Done()
			}
		case "/" + connectService + "/ListGrokBotAgentStatuses":
			w.Header().Set("Content-Type", "application/json")
			if watchRecoverOnSecondOpen.Load() && watchOpens.Load() >= 2 {
				_, _ = w.Write([]byte(`{"statuses":[{"agentId":"bot-eof","isRunning":false}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"statuses":[{"agentId":"bot-eof","isRunning":true}]}`))
		case "/" + connectService + "/ListGrokBotTranscriptEntries":
			backendListEntriesCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if watchRecoverOnSecondOpen.Load() && watchOpens.Load() >= 2 {
				_, _ = fmt.Fprintf(w, `{"generation":1,"entries":[{"seq":"1","entryId":"u1","body":%q},{"seq":"2","entryId":"a-watch-rec","body":%q}]}`,
					b64JSON(t, map[string]any{"id": "u1", "kind": "message", "clientNonce": "n-eof", "content": "hi"}),
					b64JSON(t, map[string]any{"id": "a-watch-rec", "kind": "send-message", "message": map[string]any{"type": "text", "content": "RECOVERED_ON_RECONNECT_SYNC"}}),
				)
				return
			}
			_, _ = w.Write([]byte(`{"generation":1,"entries":[]}`))
		case "/" + connectService + "/WatchGrokBotTranscripts":
			n := watchOpens.Add(1)
			w.Header().Set("Content-Type", "application/connect+json")
			flusher := w.(http.Flusher)
			writeConnectFrame(t, w, flusher, map[string]any{"connected": map[string]any{"streamId": fmt.Sprintf("eof-%d", n)}}, false)
			if watchRecoverOnSecondOpen.Load() && n >= 2 {
				writeConnectFrame(t, w, flusher, map[string]any{"heartbeat": map[string]any{"serverTimeMs": "200"}}, false)
				<-r.Context().Done()
				return
			}
			writeConnectFrame(t, w, flusher, map[string]any{"agentState": map[string]any{"snapshot": true, "live": []any{}}}, false)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer eofSrv.Close()

	eofCfg := Config{BackendURL: eofSrv.URL, Proxy: directCfg}
	eofSess := &Session{AppDataDir: t.TempDir(), AccessToken: "tok", TeamID: "t", MachineID: "m"}

	var sseTimeoutErr, watchTimeoutErr string
	var timeoutWG sync.WaitGroup
	timeoutWG.Add(2)
	go func() {
		defer timeoutWG.Done()
		ctxSSE, cancelSSE := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancelSSE()
		resSSE, errSSE := waitForTurnObserved(
			ctxSSE, sseClient, gwClient, &BoxInfo{GatewayURL: eofSrv.URL, GatewayToken: "gw"},
			map[string]any{"id": "bot-eof", "name": "EOF"},
			TurnAnchor{ClientNonce: "n-eof", RequireContinuation: true}, nil, nil,
		)
		if errSSE != nil || resSSE.State != "timeout" || sseOpens.Load() > 2 {
			sseTimeoutErr = fmt.Sprintf("expected SSE clean-EOF backoff timeout with <=2 opens, got state=%q err=%v opens=%d", resSSE.State, errSSE, sseOpens.Load())
		}
	}()
	go func() {
		defer timeoutWG.Done()
		ctxWatch, cancelWatch := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancelWatch()
		resWatch, errWatch := waitForTurnObserved(
			ctxWatch, nil, nil, nil,
			map[string]any{"id": "bot-eof", "name": "EOF", "harness": "temporal"},
			TurnAnchor{ClientNonce: "n-eof", RequireContinuation: true}, nil,
			&TurnBackendObserver{
				Cfg:          eofCfg,
				Client:       newHTTPClient(directCfg, PlaneBackend),
				StreamClient: newBackendStreamHTTPClient(directCfg),
				Sess:         eofSess,
			},
		)
		if errWatch != nil || resWatch.State != "timeout" || watchOpens.Load() > 2 {
			watchTimeoutErr = fmt.Sprintf("expected Watch snapshot+EOF backoff timeout with <=2 opens, got state=%q err=%v opens=%d", resWatch.State, errWatch, watchOpens.Load())
		}
	}()
	timeoutWG.Wait()
	if sseTimeoutErr != "" {
		t.Fatal(sseTimeoutErr)
	}
	if watchTimeoutErr != "" {
		t.Fatal(watchTimeoutErr)
	}

	sseOpens.Store(0)
	watchOpens.Store(0)
	backendListEntriesCalls.Store(0)
	recoverOnSecondOpen.Store(true)
	watchRecoverOnSecondOpen.Store(true)

	var sseRecErr, watchRecErr string
	var recWG sync.WaitGroup
	recWG.Add(2)
	go func() {
		defer recWG.Done()
		ctxRec, cancelRec := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancelRec()
		resRec, errRec := waitForTurnObserved(
			ctxRec, sseClient, gwClient, &BoxInfo{GatewayURL: eofSrv.URL, GatewayToken: "gw"},
			map[string]any{"id": "bot-eof", "name": "EOF"},
			TurnAnchor{ClientNonce: "n-eof", RequireContinuation: true}, nil, nil,
		)
		if errRec != nil || resRec.State != "done" || sseOpens.Load() != 2 {
			sseRecErr = fmt.Sprintf("expected SSE reconnect after 1s backoff to recover on 2nd open, got state=%q err=%v opens=%d", resRec.State, errRec, sseOpens.Load())
		}
	}()
	go func() {
		defer recWG.Done()
		ctxWatchRec, cancelWatchRec := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancelWatchRec()
		resWatchRec, errWatchRec := waitForTurnObserved(
			ctxWatchRec, nil, nil, nil,
			map[string]any{"id": "bot-eof", "name": "EOF", "harness": "temporal"},
			TurnAnchor{ClientNonce: "n-eof", RequireContinuation: true}, nil,
			&TurnBackendObserver{
				Cfg:          eofCfg,
				Client:       newHTTPClient(directCfg, PlaneBackend),
				StreamClient: newBackendStreamHTTPClient(directCfg),
				Sess:         eofSess,
			},
		)
		if errWatchRec != nil || resWatchRec.State != "done" || watchOpens.Load() != 2 {
			watchRecErr = fmt.Sprintf("expected Watch reconnect sync to recover on 2nd open, got state=%q err=%v opens=%d", resWatchRec.State, errWatchRec, watchOpens.Load())
			return
		}
		if lines := entryLines(resWatchRec.Entries); len(lines) != 1 || lines[0].Text != "RECOVERED_ON_RECONNECT_SYNC" {
			watchRecErr = fmt.Sprintf("expected Watch reconnect sync reply, got %+v", lines)
			return
		}
		if calls := backendListEntriesCalls.Load(); calls > 2 {
			watchRecErr = fmt.Sprintf("expected <=2 ListGrokBotTranscriptEntries calls (initial + single reconnect sync), got %d", calls)
		}
	}()
	recWG.Wait()
	if sseRecErr != "" {
		t.Fatal(sseRecErr)
	}
	if watchRecErr != "" {
		t.Fatal(watchRecErr)
	}

	// 4. Echo probe must cap response body draining at 2048 bytes to bound reads on oversized responses.
	reg := &echoRegistry{waiters: map[string]chan struct{}{}}
	largeEchoBody := bytes.Repeat([]byte("A"), 64*1024)
	echoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/events/echo" {
			reg.notify(r.URL.Query().Get("nonce"))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(largeEchoBody)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer echoSrv.Close()
	var echoReadBytes atomic.Int64
	boundedGwClient := newHTTPClient(directCfg, PlaneGateway)
	boundedGwClient.Transport = &testCountingTransport{
		base:      boundedGwClient.Transport,
		readBytes: &echoReadBytes,
	}
	if !probeGatewayStreamEcho(context.Background(), boundedGwClient, &BoxInfo{GatewayURL: echoSrv.URL, GatewayToken: "gw"}, reg) {
		t.Fatal("expected probeGatewayStreamEcho to succeed with bounded body drain")
	}
	if echoReadBytes.Load() > 2048 {
		t.Fatalf("expected probeGatewayStreamEcho to cap body read at 2048 bytes, got %d", echoReadBytes.Load())
	}
}

func TestTemporalWatchStreamOrderingSubagentsAndFailures(t *testing.T) {
	t.Run("gzip_cursor_resync_and_silent_settlement", func(t *testing.T) {
		var listStage atomic.Int32
		var gwTailCalls atomic.Int32
		baselineSynced := make(chan struct{}, 1)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/getAgentTranscriptTail":
				gwTailCalls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"entries":[{"id":"gw-old","seq":1,"kind":"send-message","message":{"type":"text","content":"stale gateway entry"}}]}`))
			case "/" + connectService + "/ListGrokBotAgentStatuses":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"statuses":[]}`))
			case "/" + connectService + "/ListGrokBotTranscriptEntries":
				w.Header().Set("Content-Type", "application/json")
				if listStage.Load() == 0 {
					_, _ = fmt.Fprintf(w, `{"generation":2,"entries":[{"seq":"5","entryId":"s-latest","body":%q}]}`,
						b64JSON(t, map[string]any{"id": "s-latest", "kind": "send-message", "message": map[string]any{"type": "text", "content": "fresh server entry"}}))
				} else {
					_, _ = fmt.Fprintf(w, `{"generation":3,"entries":[{"seq":"10","entryId":"u1","body":%q}]}`,
						b64JSON(t, map[string]any{"id": "u1", "kind": "message", "clientNonce": "nonce-settle", "content": "silent run"}))
					select {
					case baselineSynced <- struct{}{}:
					default:
					}
				}
			case "/" + connectService + "/WatchGrokBotTranscripts":
				w.Header().Set("Content-Type", "application/connect+json")
				flusher := w.(http.Flusher)
				writeConnectFrame(t, w, flusher, map[string]any{"connected": map[string]any{"streamId": "gz-1"}}, true)
				writeConnectFrame(t, w, flusher, map[string]any{"heartbeat": map[string]any{"serverTimeMs": "100"}}, true)
				writeConnectFrame(t, w, flusher, map[string]any{
					"rosterChanged": map[string]any{
						"agent": map[string]any{"id": "srv-room", "agentId": "bot-t1", "kind": 2},
					},
				}, true)
				writeConnectFrame(t, w, flusher, map[string]any{
					"rosterChanged": map[string]any{
						"agent": map[string]any{"id": "srv-t1", "agentId": "bot-t1", "kind": "AGENT", "harness": "GROK_BOT_AGENT_HARNESS_KIND_UNSPECIFIED", "ownerDisplayName": "OwnerA"},
					},
				}, true)
				listStage.Store(1)
				writeConnectFrame(t, w, flusher, map[string]any{"cursorTooOld": map[string]any{"agentId": "bot-t1", "generation": 3}}, true)
				select {
				case <-baselineSynced:
				case <-r.Context().Done():
					return
				}
				writeConnectFrame(t, w, flusher, map[string]any{
					"agentState": map[string]any{
						"live": []any{
							map[string]any{
								"agentId":   "bot-t1",
								"isRunning": false,
								"lastTurnSettlement": map[string]any{
									"clientNonce": "nonce-settle",
									"outcome":     "success",
									"settledAtMs": "12345",
								},
							},
						},
					},
				}, true)
				<-r.Context().Done()
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		cfg := Config{BackendURL: srv.URL, Proxy: ProxyConfig{Mode: "direct"}}
		sess := &Session{AppDataDir: t.TempDir(), AccessToken: "tok", TeamID: "team-1", MachineID: "m-1"}
		client := newHTTPClient(cfg.Proxy, PlaneBackend)
		bStreamClient := newBackendStreamHTTPClient(cfg.Proxy)
		box := &BoxInfo{GatewayURL: srv.URL, GatewayToken: "gw"}
		agent := map[string]any{"id": "bot-t1", "name": "TemporalBot", "harness": "temporal"}

		tailEntries, err := latestEntriesForTarget(context.Background(), cfg, client, sess, client, box, agent, 20)
		if err != nil || len(tailEntries) != 1 || strVal(tailEntries[0]["id"]) != "s-latest" || gwTailCalls.Load() != 0 {
			t.Fatalf("expected temporal tail to read backend only (0 gateway calls), got err=%v gwTail=%d entries=%+v", err, gwTailCalls.Load(), tailEntries)
		}

		preB, err := openBackendWatchStream(context.Background(), cfg, bStreamClient, sess, []string{"bot-t1"})
		if err != nil {
			t.Fatal(err)
		}
		wCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		turn, err := waitForTurnObserved(
			wCtx, nil, client, box, agent,
			TurnAnchor{ClientNonce: "nonce-settle", RequireContinuation: true},
			nil,
			&TurnBackendObserver{Cfg: cfg, Client: client, StreamClient: bStreamClient, Sess: sess, PreOpened: preB},
		)
		if err != nil || turn.State != "done" || gwTailCalls.Load() != 0 || strVal(agent["serverId"]) != "srv-t1" || strVal(agent["ownerDisplayName"]) != "OwnerA" || strVal(agent["harness"]) != "temporal" {
			t.Fatalf("expected fast settlement via gzip Watch stream without UNSPECIFIED overwriting harness, got err=%v state=%q gwTail=%d agent=%+v", err, turn.State, gwTailCalls.Load(), agent)
		}
	})

	t.Run("optimistic_seq_zero_guard_and_turn_failed_exit_code", func(t *testing.T) {
		for range 5 {
			baselineDone := make(chan struct{}, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/" + connectService + "/EnsureSandBox":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"runState":2}`))
				case "/" + connectService + "/ListGrokBotAgents":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"agents":[{"id":"s1","agentId":"bot-f","name":"FailBot","kind":"AGENT","harness":"temporal"}]}`))
				case "/" + connectService + "/ListGrokBotAgentStatuses":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"statuses":[{"agentId":"bot-f","isRunning":false}]}`))
				case "/" + connectService + "/ListGrokBotTranscriptEntries":
					w.Header().Set("Content-Type", "application/json")
					// Do not anchor on an optimistic seq=0 user message or treat the prior seq=2 reply as output for this turn.
					rows := []string{
						fmt.Sprintf(`{"seq":"0","entryId":"new-u","body":%q}`, b64JSON(t, map[string]any{"id": "new-u", "kind": "message", "clientNonce": "n-fail", "content": "new q"})),
						fmt.Sprintf(`{"seq":"2","entryId":"old-a","body":%q}`, b64JSON(t, map[string]any{"id": "old-a", "kind": "send-message", "message": map[string]any{"type": "text", "content": "OLD_HISTORICAL_REPLY"}})),
						fmt.Sprintf(`{"seq":"1","entryId":"old-u","body":%q}`, b64JSON(t, map[string]any{"id": "old-u", "kind": "message", "content": "old q"})),
					}
					_, _ = fmt.Fprintf(w, `{"generation":1,"entries":[%s]}`, strings.Join(rows, ","))
					select {
					case baselineDone <- struct{}{}:
					default:
					}
				case "/" + connectService + "/WatchGrokBotTranscripts":
					w.Header().Set("Content-Type", "application/connect+json")
					flusher := w.(http.Flusher)
					writeConnectFrame(t, w, flusher, map[string]any{"connected": map[string]any{"streamId": "f1"}}, false)
					select {
					case <-baselineDone:
					case <-r.Context().Done():
						return
					}
					// Ignore turnFailed for other agents.
					writeConnectFrame(t, w, flusher, map[string]any{
						"turnFailed": map[string]any{"agentId": "other-bot", "summary": "无关会话报错"},
					}, false)
					// Assign seq=3 to the user message, then send turnFailed immediately followed by EndStream to verify buffered frames are not lost on close.
					writeConnectFrame(t, w, flusher, map[string]any{
						"rows": map[string]any{
							"agentId":    "bot-f",
							"generation": 1,
							"entries": []any{
								map[string]any{"seq": "3", "updatedSeq": "3", "entryId": "new-u", "body": b64JSON(t, map[string]any{"id": "new-u", "kind": "message", "clientNonce": "n-fail", "content": "new q"})},
							},
						},
					}, false)
					writeConnectFrame(t, w, flusher, map[string]any{
						"turnFailed": map[string]any{"agentId": "bot-f", "code": "policy_blocked", "summary": "组织策略拒绝响应"},
					}, false)
					_, _ = w.Write([]byte{0x02, 0, 0, 0, 2, '{', '}'})
					flusher.Flush()
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))

			env := newTestCLIEnv(t, srv.URL)
			code, outJSON, _, err := env.runJSON(context.Background(), "wait", "--agent", "FailBot", "--nonce", "n-fail", "--timeout", "5")
			srv.Close()
			if err != nil || code != 1 || strVal(outJSON["state"]) != "error" || strVal(outJSON["error"]) != "组织策略拒绝响应" {
				t.Fatalf("expected wait exit 1 with state=error and summary, got code=%d err=%v out=%+v", code, err, outJSON)
			}
			if len(toMapSlice(outJSON["entries"])) != 0 {
				t.Fatalf("expected historical OLD_HISTORICAL_REPLY excluded, got entries=%+v", outJSON["entries"])
			}
		}
	})

	t.Run("subagent_handoff_busy_and_out_of_order_state_recovery", func(t *testing.T) {
		cases := []struct {
			name      string
			mode      string // "subagent_handoff" | "settlement_races_ahead" | "idle_races_ahead_after_preamble" | "multi_session_isolation" | "stale_subsession_reconcile" | "initial_snapshot_missing_newest_entry"
			wantTexts []string
		}{
			{
				name:      "subagent_and_box_handoff_keep_busy_until_synthesis",
				mode:      "subagent_handoff",
				wantTexts: []string{"Checking environment...", "FINAL_REPORT_OK"},
			},
			{
				name:      "settlement_ahead_of_rows_recovers_reply_via_sync",
				mode:      "settlement_races_ahead",
				wantTexts: []string{"PONG_OK"},
			},
			{
				name:      "idle_state_ahead_of_rows_does_not_truncate_at_preamble",
				mode:      "idle_races_ahead_after_preamble",
				wantTexts: []string{"先解压跑测试", "实证全部完成"},
			},
			{
				name:      "multi_session_live_aggregation_and_session_isolation",
				mode:      "multi_session_isolation",
				wantTexts: []string{"Checking environment...", "FINAL_REPORT_OK"},
			},
			{
				name:      "stale_subsession_cleared_by_status_reconciliation",
				mode:      "stale_subsession_reconcile",
				wantTexts: []string{"Checking environment...", "FINAL_REPORT_OK"},
			},
			{
				name:      "initial_snapshot_missing_newest_entry_waits_for_stream",
				mode:      "initial_snapshot_missing_newest_entry",
				wantTexts: []string{"先解压跑测试", "实证全部完成"},
			},
			{
				name:      "mid_turn_stream_reconnect_reconcile",
				mode:      "mid_turn_stream_reconnect_reconcile",
				wantTexts: []string{"FINAL_REPORT_OK"},
			},
			{
				name:      "mid_turn_reconnect_status_error_continues",
				mode:      "mid_turn_reconnect_status_error",
				wantTexts: []string{"FINAL_REPORT_OK"},
			},
			{
				name:      "reconnect_heals_omitted_row_cursor_gap",
				mode:      "reconnect_heals_omitted_row_cursor_gap",
				wantTexts: []string{"Checking environment...", "FINAL_REPORT_OK"},
			},
			{
				name:      "reconnect_done_status_waits_when_tail_sync_fails",
				mode:      "reconnect_done_status_waits_when_tail_sync_fails",
				wantTexts: []string{"先解压跑测试", "实证全部完成"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var (
					baselineCompleted         atomic.Bool
					finalCommitted            atomic.Bool
					tailSyncFailedOnce        atomic.Bool
					reconnectStatusFailedOnce atomic.Bool
					watchOpens                atomic.Int32
					listCalls                 atomic.Int32
				)
				baselineDone := make(chan struct{})
				var closeBaselineOnce sync.Once
				midSyncDone := make(chan struct{}, 1)
				reconnectStatusDone := make(chan struct{}, 1)
				reconnectListDone := make(chan struct{}, 1)
				reconnectListFailed := make(chan struct{}, 1)

				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/api/listAgents", "/events":
						t.Errorf("server-hosted temporal wait must not hit gateway %s", r.URL.Path)
						w.WriteHeader(http.StatusInternalServerError)
					case "/" + connectService + "/ListGrokBotAgentStatuses":
						if tc.mode == "mid_turn_reconnect_status_error" && watchOpens.Load() >= 2 && !reconnectStatusFailedOnce.Swap(true) {
							w.Header().Set("Content-Type", "application/json")
							w.WriteHeader(http.StatusInternalServerError)
							_, _ = w.Write([]byte(`{"code":"internal","message":"status check failed"}`))
							select {
							case reconnectStatusDone <- struct{}{}:
							default:
							}
							return
						}
						w.Header().Set("Content-Type", "application/json")
						if finalCommitted.Load() || tc.mode == "initial_snapshot_missing_newest_entry" {
							_, _ = w.Write([]byte(`{"statuses":[{"agentId":"bot-x","isRunning":false,"client":{"agentId":"bot-x","lastEntryId":"e-final"}}]}`))
						} else if tc.mode == "reconnect_done_status_waits_when_tail_sync_fails" && watchOpens.Load() >= 2 {
							_, _ = w.Write([]byte(`{"statuses":[{"agentId":"bot-x","isRunning":false}]}`))
						} else if tc.mode == "subagent_handoff" {
							_, _ = w.Write([]byte(`{"statuses":[{"agentId":"bot-x","isRunning":false,"live":{"agentId":"bot-x","boxHandoffRequestId":"req-99","lastTurnSettlement":{"clientNonce":"n-x","outcome":"success","settledAtMs":"1000"}}}]}`))
						} else if tc.mode == "multi_session_isolation" && baselineCompleted.Load() {
							_, _ = w.Write([]byte(`{"statuses":[{"agentId":"bot-x","isRunning":true,"live":{"agentId":"bot-x","sessionId":"","isRunning":false}}]}`))
							select {
							case midSyncDone <- struct{}{}:
							default:
							}
						} else {
							_, _ = w.Write([]byte(`{"statuses":[{"agentId":"bot-x","isRunning":true}]}`))
						}
						if tc.mode == "mid_turn_stream_reconnect_reconcile" && watchOpens.Load() >= 2 {
							select {
							case reconnectStatusDone <- struct{}{}:
							default:
							}
						}
					case "/" + connectService + "/ListGrokBotTranscriptEntries":
						listCalls.Add(1)
						reqBody, _ := io.ReadAll(r.Body)
						var reqObj map[string]any
						_ = json.Unmarshal(reqBody, &reqObj)
						if tc.mode == "reconnect_heals_omitted_row_cursor_gap" && intVal(reqObj["limit"]) == 1 {
							w.WriteHeader(http.StatusInternalServerError)
							_, _ = w.Write([]byte(`{"code":"internal","message":"omitted fetch failed"}`))
							return
						}
						if tc.mode == "reconnect_done_status_waits_when_tail_sync_fails" && watchOpens.Load() >= 2 && !finalCommitted.Load() {
							tailSyncFailedOnce.Store(true)
							w.WriteHeader(http.StatusInternalServerError)
							_, _ = w.Write([]byte(`{"code":"unavailable","message":"transient sync failure"}`))
							select {
							case reconnectListFailed <- struct{}{}:
							default:
							}
							return
						}
						w.Header().Set("Content-Type", "application/json")
						rows := []string{
							fmt.Sprintf(`{"seq":"1","entryId":"e-u","body":%q}`, b64JSON(t, map[string]any{"id": "e-u", "kind": "message", "clientNonce": "n-x", "content": "go"})),
						}
						switch tc.mode {
						case "subagent_handoff", "multi_session_isolation", "stale_subsession_reconcile":
							rows = append(rows, fmt.Sprintf(`{"seq":"2","entryId":"e-pre","body":%q}`, b64JSON(t, map[string]any{"id": "e-pre", "kind": "send-message", "message": map[string]any{"type": "text", "content": "Checking environment..."}})))
							if finalCommitted.Load() {
								rows = append(rows, fmt.Sprintf(`{"seq":"3","entryId":"e-final","body":%q}`, b64JSON(t, map[string]any{"id": "e-final", "kind": "send-message", "message": map[string]any{"type": "text", "content": "FINAL_REPORT_OK"}})))
							}
						case "reconnect_heals_omitted_row_cursor_gap":
							if watchOpens.Load() >= 2 {
								rows = append(rows, fmt.Sprintf(`{"seq":"2","entryId":"e-pre","body":%q}`, b64JSON(t, map[string]any{"id": "e-pre", "kind": "send-message", "message": map[string]any{"type": "text", "content": "Checking environment..."}})))
								if finalCommitted.Load() {
									rows = append(rows, fmt.Sprintf(`{"seq":"3","entryId":"e-final","body":%q}`, b64JSON(t, map[string]any{"id": "e-final", "kind": "send-message", "message": map[string]any{"type": "text", "content": "FINAL_REPORT_OK"}})))
								}
							}
						case "settlement_races_ahead", "mid_turn_stream_reconnect_reconcile", "mid_turn_reconnect_status_error":
							if finalCommitted.Load() {
								rows = append(rows, fmt.Sprintf(`{"seq":"2","entryId":"e-final","body":%q}`, b64JSON(t, map[string]any{"id": "e-final", "kind": "send-message", "message": map[string]any{"type": "text", "content": "PONG_OK"}})))
								if tc.mode == "mid_turn_stream_reconnect_reconcile" || tc.mode == "mid_turn_reconnect_status_error" {
									rows[len(rows)-1] = fmt.Sprintf(`{"seq":"2","entryId":"e-final","body":%q}`, b64JSON(t, map[string]any{"id": "e-final", "kind": "send-message", "message": map[string]any{"type": "text", "content": "FINAL_REPORT_OK"}}))
								}
							}
						case "idle_races_ahead_after_preamble", "initial_snapshot_missing_newest_entry", "reconnect_done_status_waits_when_tail_sync_fails":
							rows = append(rows, fmt.Sprintf(`{"seq":"2","entryId":"e-pre","body":%q}`, b64JSON(t, map[string]any{"id": "e-pre", "kind": "send-message", "message": map[string]any{"type": "text", "content": "先解压跑测试"}})))
							if finalCommitted.Load() {
								rows = append(rows, fmt.Sprintf(`{"seq":"25","entryId":"e-final","body":%q}`, b64JSON(t, map[string]any{"id": "e-final", "kind": "send-message", "message": map[string]any{"type": "text", "content": "实证全部完成"}})))
							}
						}
						_, _ = fmt.Fprintf(w, `{"generation":1,"entries":[%s]}`, strings.Join(rows, ","))
						baselineCompleted.Store(true)
						closeBaselineOnce.Do(func() {
							close(baselineDone)
						})
						if tc.mode == "reconnect_heals_omitted_row_cursor_gap" && watchOpens.Load() >= 2 {
							select {
							case reconnectListDone <- struct{}{}:
							default:
							}
						}
					case "/" + connectService + "/WatchGrokBotTranscripts":
						openN := watchOpens.Add(1)
						w.Header().Set("Content-Type", "application/connect+json")
						flusher := w.(http.Flusher)
						writeConnectFrame(t, w, flusher, map[string]any{"connected": map[string]any{"streamId": "s-x"}}, false)
						select {
						case <-baselineDone:
						case <-r.Context().Done():
							return
						}

						switch tc.mode {
						case "subagent_handoff":
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentState": map[string]any{
									"live": []any{
										map[string]any{
											"agentId":             "bot-x",
											"isRunning":           false,
											"hasRunningSubagents": true,
											"lastTurnSettlement":  map[string]any{"clientNonce": "n-x", "outcome": "success"},
										},
									},
								},
							}, false)
							finalCommitted.Store(true)
							writeConnectFrame(t, w, flusher, map[string]any{
								"rows": map[string]any{
									"agentId":    "bot-x",
									"generation": 1,
									"entries": []any{
										map[string]any{"seq": "3", "entryId": "e-final", "body": b64JSON(t, map[string]any{"id": "e-final", "kind": "send-message", "message": map[string]any{"type": "text", "content": "FINAL_REPORT_OK"}})},
									},
								},
							}, false)
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentState": map[string]any{"snapshot": true, "live": []any{}},
							}, false)

						case "settlement_races_ahead":
							finalCommitted.Store(true)
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentState": map[string]any{
									"live": []any{
										map[string]any{
											"agentId":            "bot-x",
											"isRunning":          false,
											"lastTurnSettlement": map[string]any{"clientNonce": "n-x", "outcome": "success"},
										},
									},
									"client": []any{
										map[string]any{"agentId": "bot-x", "lastEntryId": "e-final"},
									},
								},
							}, false)

						case "idle_races_ahead_after_preamble":
							finalCommitted.Store(true)
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentState": map[string]any{
									"live": []any{
										map[string]any{"agentId": "bot-x", "isRunning": false, "hasRunningSubagents": false},
									},
								},
							}, false)

						case "initial_snapshot_missing_newest_entry":
							finalCommitted.Store(true)
							writeConnectFrame(t, w, flusher, map[string]any{
								"rows": map[string]any{
									"agentId":    "bot-x",
									"generation": 1,
									"entries": []any{
										map[string]any{"seq": "25", "entryId": "e-final", "body": b64JSON(t, map[string]any{"id": "e-final", "kind": "send-message", "message": map[string]any{"type": "text", "content": "实证全部完成"}})},
									},
								},
							}, false)

						case "multi_session_isolation":
							// Main session just dispatched a subagent task (sessionId="task-sub-1") while group:room-1 is also active.
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentState": map[string]any{
									"live": []any{
										map[string]any{
											"agentId":            "bot-x",
											"sessionId":          "",
											"updatedAtMs":        "200",
											"isRunning":          false,
											"lastTurnSettlement": map[string]any{"clientNonce": "n-x", "outcome": "success", "settledAtMs": "190"},
										},
										map[string]any{
											"agentId":     "bot-x",
											"sessionId":   "task-sub-1",
											"updatedAtMs": "210",
											"isRunning":   true,
										},
										map[string]any{
											"agentId":     "bot-x",
											"sessionId":   "group:room-1",
											"updatedAtMs": "220",
											"isRunning":   true,
										},
									},
								},
							}, false)
							// Non-main session rows, cleared, cursorTooOld, turnFailed, and older timestamp frames must not pollute or end the main session.
							writeConnectFrame(t, w, flusher, map[string]any{
								"rows": map[string]any{
									"agentId":    "bot-x",
									"sessionId":  "task-sub-1",
									"generation": 9,
									"entries": []any{
										map[string]any{"seq": "2", "entryId": "sub-noise", "body": b64JSON(t, map[string]any{"id": "sub-noise", "kind": "send-message", "message": map[string]any{"type": "text", "content": "SUB_TASK_NOISE"}})},
									},
								},
							}, false)
							writeConnectFrame(t, w, flusher, map[string]any{
								"cleared": map[string]any{"agentId": "bot-x", "sessionId": "task-sub-1", "newGeneration": 10},
							}, false)
							writeConnectFrame(t, w, flusher, map[string]any{
								"cursorTooOld": map[string]any{"agentId": "bot-x", "sessionId": "task-sub-1", "generation": 11},
							}, false)
							writeConnectFrame(t, w, flusher, map[string]any{
								"turnFailed": map[string]any{"agentId": "bot-x", "sessionId": "group:room-1", "summary": "房间子会话报错"},
							}, false)
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentState": map[string]any{
									"live": []any{
										map[string]any{"agentId": "bot-x", "sessionId": "task-sub-1", "updatedAtMs": "150", "isRunning": false},
									},
								},
							}, false)
							// Trigger mid-turn status sync: even when ListGrokBotAgentStatuses.live shows the main session idle, keep waiting while aggregate isRunning=true and task-sub-1 is still running.
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentStateChanged": map[string]any{"agentId": "bot-x"},
							}, false)
							select {
							case <-midSyncDone:
							case <-r.Context().Done():
								return
							}
							// Subagent finishes (also checks that omitted zero updatedAtMs in proto3 still updates a session with a prior non-zero timestamp) and the main session emits its final reply.
							finalCommitted.Store(true)
							writeConnectFrame(t, w, flusher, map[string]any{
								"rows": map[string]any{
									"agentId":    "bot-x",
									"sessionId":  "",
									"generation": 1,
									"entries": []any{
										map[string]any{"seq": "3", "entryId": "e-final", "body": b64JSON(t, map[string]any{"id": "e-final", "kind": "send-message", "message": map[string]any{"type": "text", "content": "FINAL_REPORT_OK"}})},
									},
								},
							}, false)
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentState": map[string]any{
									"live": []any{
										map[string]any{
											"agentId":            "bot-x",
											"sessionId":          "task-sub-1",
											"isRunning":          false,
											"lastTurnSettlement": map[string]any{"clientNonce": "n-x", "outcome": "success", "settledAtMs": "300"},
										},
									},
								},
							}, false)

						case "stale_subsession_reconcile":
							// Watch saw a running subsession frame but missed its isRunning:false update; reconciling isRunning:false via agentStateChanged must clear stale subsessions.
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentState": map[string]any{
									"live": []any{
										map[string]any{"agentId": "bot-x", "sessionId": "task-sub-1", "updatedAtMs": "210", "isRunning": true},
									},
								},
							}, false)
							finalCommitted.Store(true)
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentStateChanged": map[string]any{"agentId": "bot-x"},
							}, false)

						case "mid_turn_stream_reconnect_reconcile", "mid_turn_reconnect_status_error":
							if openN == 1 {
								writeConnectFrame(t, w, flusher, map[string]any{
									"rows": map[string]any{
										"agentId":    "bot-x",
										"generation": 1,
										"entries": []any{
											map[string]any{"seq": "1", "updatedSeq": "1", "entryId": "e-u", "body": b64JSON(t, map[string]any{"id": "e-u", "kind": "message", "clientNonce": "n-x", "content": "go"})},
										},
									},
								}, false)
								return
							}
							select {
							case <-reconnectStatusDone:
							case <-r.Context().Done():
								return
							}
							finalCommitted.Store(true)
							writeConnectFrame(t, w, flusher, map[string]any{
								"rows": map[string]any{
									"agentId":    "bot-x",
									"generation": 1,
									"entries": []any{
										map[string]any{"seq": "2", "updatedSeq": "2", "entryId": "e-final", "body": b64JSON(t, map[string]any{"id": "e-final", "kind": "send-message", "message": map[string]any{"type": "text", "content": "FINAL_REPORT_OK"}})},
									},
								},
							}, false)
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentState": map[string]any{
									"live": []any{
										map[string]any{
											"agentId":            "bot-x",
											"isRunning":          false,
											"lastTurnSettlement": map[string]any{"clientNonce": "n-x", "outcome": "success"},
										},
									},
								},
							}, false)

						case "reconnect_heals_omitted_row_cursor_gap":
							if openN == 1 {
								writeConnectFrame(t, w, flusher, map[string]any{
									"rows": map[string]any{
										"agentId":    "bot-x",
										"generation": 1,
										"entries": []any{
											map[string]any{"seq": "1", "updatedSeq": "1", "entryId": "e-u", "body": b64JSON(t, map[string]any{"id": "e-u", "kind": "message", "clientNonce": "n-x", "content": "go"})},
											map[string]any{"seq": "2", "updatedSeq": "2", "entryId": "e-pre", "bodyOmitted": true},
										},
									},
								}, false)
								return
							}
							select {
							case <-reconnectListDone:
							case <-r.Context().Done():
								return
							}
							finalCommitted.Store(true)
							writeConnectFrame(t, w, flusher, map[string]any{
								"rows": map[string]any{
									"agentId":    "bot-x",
									"generation": 1,
									"entries": []any{
										map[string]any{"seq": "3", "updatedSeq": "3", "entryId": "e-final", "body": b64JSON(t, map[string]any{"id": "e-final", "kind": "send-message", "message": map[string]any{"type": "text", "content": "FINAL_REPORT_OK"}})},
									},
								},
							}, false)
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentState": map[string]any{
									"live": []any{
										map[string]any{
											"agentId":            "bot-x",
											"isRunning":          false,
											"lastTurnSettlement": map[string]any{"clientNonce": "n-x", "outcome": "success"},
										},
									},
								},
							}, false)

						case "reconnect_done_status_waits_when_tail_sync_fails":
							if openN == 1 {
								writeConnectFrame(t, w, flusher, map[string]any{
									"rows": map[string]any{
										"agentId":    "bot-x",
										"generation": 1,
										"entries": []any{
											map[string]any{"seq": "1", "updatedSeq": "1", "entryId": "e-u", "body": b64JSON(t, map[string]any{"id": "e-u", "kind": "message", "clientNonce": "n-x", "content": "go"})},
										},
									},
								}, false)
								return
							}
							select {
							case <-reconnectListFailed:
							case <-r.Context().Done():
								return
							}
							finalCommitted.Store(true)
							writeConnectFrame(t, w, flusher, map[string]any{
								"rows": map[string]any{
									"agentId":    "bot-x",
									"generation": 1,
									"entries": []any{
										map[string]any{"seq": "25", "updatedSeq": "25", "entryId": "e-final", "body": b64JSON(t, map[string]any{"id": "e-final", "kind": "send-message", "message": map[string]any{"type": "text", "content": "实证全部完成"}})},
									},
								},
							}, false)
							writeConnectFrame(t, w, flusher, map[string]any{
								"agentState": map[string]any{
									"live": []any{
										map[string]any{
											"agentId":            "bot-x",
											"isRunning":          false,
											"lastTurnSettlement": map[string]any{"clientNonce": "n-x", "outcome": "success"},
										},
									},
								},
							}, false)
						}
						<-r.Context().Done()
					default:
						w.WriteHeader(http.StatusNotFound)
					}
				}))
				defer srv.Close()

				directCfg := ProxyConfig{Mode: "direct"}
				cfg := Config{BackendURL: srv.URL, Proxy: directCfg}
				sess := &Session{AppDataDir: t.TempDir(), AccessToken: "tok", TeamID: "t", MachineID: "m"}
				boxToken := "gw"
				var obsBuf syncBuffer
				if tc.mode == "mid_turn_reconnect_status_error" {
					sess.AccessToken = "secret-access-tok-reconnect"
					boxToken = "secret-gw-tok-reconnect"
					setObsTestWriter(&obsBuf)
					_, _ = configureObserver(parseArgs([]string{"wait", "--debug", "--json"}), "", time.Now())
					defer func() {
						setObsTestWriter(nil)
						resetDefaultObserver()
					}()
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				turn, err := waitForTurnObserved(
					ctx,
					newSSEHTTPClient(directCfg),
					newHTTPClient(directCfg, PlaneGateway),
					&BoxInfo{GatewayURL: srv.URL, GatewayToken: boxToken},
					map[string]any{"id": "bot-x", "name": "BotX", "harness": "temporal"},
					TurnAnchor{ClientNonce: "n-x", RequireContinuation: true},
					nil,
					&TurnBackendObserver{
						Cfg:          cfg,
						Client:       newHTTPClient(directCfg, PlaneBackend),
						StreamClient: newBackendStreamHTTPClient(directCfg),
						Sess:         sess,
					},
				)
				if err != nil || turn.State != "done" {
					t.Fatalf("waitForTurnObserved failed: err=%v state=%q", err, turn.State)
				}
				lines := entryLines(turn.Entries)
				var gotTexts []string
				for _, l := range lines {
					gotTexts = append(gotTexts, l.Text)
				}
				if strings.Join(gotTexts, "|") != strings.Join(tc.wantTexts, "|") {
					t.Fatalf("got lines %v, want %v", gotTexts, tc.wantTexts)
				}
				if (tc.mode == "mid_turn_stream_reconnect_reconcile" || tc.mode == "mid_turn_reconnect_status_error") && (watchOpens.Load() != 2 || listCalls.Load() > 2) {
					t.Fatalf("expected 2 watch opens and <=2 ListGrokBotTranscriptEntries calls (skip full list on cursor reconnect), got opens=%d listCalls=%d", watchOpens.Load(), listCalls.Load())
				}
				if tc.mode == "mid_turn_reconnect_status_error" {
					if !reconnectStatusFailedOnce.Load() {
						t.Fatal("expected reconnect status sync error to be exercised")
					}
					obsOut := obsBuf.String()
					assertValidJSONL(t, obsOut, "secret-access-tok-reconnect", "secret-gw-tok-reconnect")
					if !strings.Contains(obsOut, `"statusSyncs":1`) {
						t.Fatalf("expected statusSyncs=1 in debug JSONL output, got %s", obsOut)
					}
				}
				if tc.mode == "reconnect_done_status_waits_when_tail_sync_fails" && !tailSyncFailedOnce.Load() {
					t.Fatal("expected reconnect tail sync failure to be exercised before final completion")
				}
			})
		}
	})

	t.Run("cleared_and_cursor_too_old_reset_saw_anchor", func(t *testing.T) {
		t.Run("cleared_empty_resync_does_not_false_done", func(t *testing.T) {
			var (
				listEmpty       atomic.Bool
				idleStatus      atomic.Bool
				waitForBaseline atomic.Bool
			)
			baselineCh := make(chan struct{}, 2)
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/" + connectService + "/EnsureSandBox":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"runState":2}`))
				case "/" + connectService + "/ListGrokBotAgents":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"agents":[{"id":"s1","agentId":"bot-clr","name":"ClearBot","kind":"AGENT","harness":"temporal"}]}`))
				case "/" + connectService + "/ListGrokBotAgentStatuses":
					w.Header().Set("Content-Type", "application/json")
					_, _ = fmt.Fprintf(w, `{"statuses":[{"agentId":"bot-clr","isRunning":%v}]}`, !idleStatus.Load())
				case "/" + connectService + "/ListGrokBotTranscriptEntries":
					w.Header().Set("Content-Type", "application/json")
					if listEmpty.Load() {
						_, _ = w.Write([]byte(`{"generation":2,"entries":[]}`))
						return
					}
					_, _ = fmt.Fprintf(w, `{"generation":1,"entries":[{"seq":"10","entryId":"u-clr","body":%q}]}`,
						b64JSON(t, map[string]any{"id": "u-clr", "kind": "message", "clientNonce": "n-clr", "content": "q"}))
					select {
					case baselineCh <- struct{}{}:
					default:
					}
				case "/" + connectService + "/WatchGrokBotTranscripts":
					w.Header().Set("Content-Type", "application/connect+json")
					flusher := w.(http.Flusher)
					writeConnectFrame(t, w, flusher, map[string]any{"connected": map[string]any{"streamId": "w-clr"}}, false)
					if waitForBaseline.Load() {
						select {
						case <-baselineCh:
						case <-r.Context().Done():
							return
						}
					}
					writeConnectFrame(t, w, flusher, map[string]any{"cleared": map[string]any{"agentId": "bot-clr", "sessionId": "", "newGeneration": 2}}, false)
					listEmpty.Store(true)
					idleStatus.Store(true)
					writeConnectFrame(t, w, flusher, map[string]any{"agentState": map[string]any{"live": []any{map[string]any{"agentId": "bot-clr", "isRunning": false}}}}, false)
					<-r.Context().Done()
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			env := newTestCLIEnv(t, srv.URL)
			code, out, _, err := env.runJSON(context.Background(), "wait", "--agent", "ClearBot", "--nonce", "n-clr", "--timeout", "0.6")
			if err != nil || code != 1 || strVal(out["state"]) != "timeout" {
				t.Fatalf("expected cleared empty resync to stay unanchored and time out with exit 1, got code=%d err=%v out=%+v", code, err, out)
			}

			// Without --nonce, if running state and a default anchor were seen before cleared, reset state and time out instead of falsely reporting completion.
			listEmpty.Store(false)
			idleStatus.Store(false)
			waitForBaseline.Store(true)
			for len(baselineCh) > 0 {
				<-baselineCh
			}
			code, defOut, _, err := env.runJSON(context.Background(), "wait", "--agent", "ClearBot", "--timeout", "0.6")
			if err != nil || code != 1 || strVal(defOut["state"]) != "timeout" {
				t.Fatalf("expected cleared default-anchor wait to reset sawRun/AfterSeq and time out with exit 1, got code=%d err=%v out=%+v", code, err, defOut)
			}
		})

		t.Run("cursor_too_old_500_recovers_via_idle_settle", func(t *testing.T) {
			var stage atomic.Int32
			baselineCh := make(chan struct{}, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/" + connectService + "/EnsureSandBox":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"runState":2}`))
				case "/" + connectService + "/ListGrokBotAgents":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"agents":[{"id":"s1","agentId":"bot-old","name":"OldBot","kind":"AGENT","harness":"temporal"}]}`))
				case "/" + connectService + "/ListGrokBotAgentStatuses":
					w.Header().Set("Content-Type", "application/json")
					_, _ = fmt.Fprintf(w, `{"statuses":[{"agentId":"bot-old","isRunning":%v}]}`, stage.Load() == 0)
				case "/" + connectService + "/ListGrokBotTranscriptEntries":
					w.Header().Set("Content-Type", "application/json")
					switch stage.Load() {
					case 0:
						_, _ = fmt.Fprintf(w, `{"generation":1,"entries":[{"seq":"10","entryId":"u-old","body":%q}]}`,
							b64JSON(t, map[string]any{"id": "u-old", "kind": "message", "clientNonce": "n-old", "content": "q"}))
						select {
						case baselineCh <- struct{}{}:
						default:
						}
					case 1:
						stage.Store(2)
						w.WriteHeader(http.StatusInternalServerError)
						_, _ = w.Write([]byte(`{"code":"internal","message":"transient resync error"}`))
					default:
						_, _ = fmt.Fprintf(w, `{"generation":2,"entries":[{"seq":"10","entryId":"u-old","body":%q},{"seq":"11","entryId":"a-old","body":%q}]}`,
							b64JSON(t, map[string]any{"id": "u-old", "kind": "message", "clientNonce": "n-old", "content": "q"}),
							b64JSON(t, map[string]any{"id": "a-old", "kind": "send-message", "message": map[string]any{"type": "text", "content": "RECOVERED_AFTER_TOO_OLD"}}))
					}
				case "/" + connectService + "/WatchGrokBotTranscripts":
					w.Header().Set("Content-Type", "application/connect+json")
					flusher := w.(http.Flusher)
					writeConnectFrame(t, w, flusher, map[string]any{"connected": map[string]any{"streamId": "w-old"}}, false)
					select {
					case <-baselineCh:
					case <-r.Context().Done():
						return
					}
					stage.Store(1)
					writeConnectFrame(t, w, flusher, map[string]any{"cursorTooOld": map[string]any{"agentId": "bot-old", "sessionId": "", "generation": 2}}, false)
					<-r.Context().Done()
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			env := newTestCLIEnv(t, srv.URL)
			code, out, _, err := env.runJSON(context.Background(), "wait", "--agent", "OldBot", "--nonce", "n-old", "--timeout", "8")
			if err != nil || code != 0 || strVal(out["state"]) != "done" || !strings.Contains(fmt.Sprint(out["entries"]), "RECOVERED_AFTER_TOO_OLD") {
				t.Fatalf("expected cursorTooOld transient 500 not to false-done and recover reply on settle retry, got code=%d err=%v out=%+v", code, err, out)
			}
		})
	})
}
