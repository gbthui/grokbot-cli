package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"grokbot/internal/i18n"
)

type PendingCard struct {
	Kind         string   `json:"kind"`
	EntryID      string   `json:"entryId"`
	AgentID      string   `json:"agentId"`
	AuthorName   string   `json:"authorName,omitempty"`
	Seq          any      `json:"seq"`
	Prompt       string   `json:"prompt,omitempty"`
	Options      []string `json:"options,omitempty"`
	OptionValues []string `json:"optionValues,omitempty"`
	AllowCustom  bool     `json:"allowCustom,omitempty"`
	RequestID    string   `json:"requestId,omitempty"`
	Action       string   `json:"action,omitempty"`
	Detail       string   `json:"detail,omitempty"`
}

type TurnWatchStats struct {
	WatchMode       string
	SawAnchor       bool
	SawRun          bool
	IsBusy          bool
	AwaitingUser    bool
	HasCursorGap    bool
	BufferedEntries int
	GatewayEvents   int
	BackendFrames   int
	SyncPolls       int
	StatusSyncs     int // Standalone status refresh count (excluding status checks inside full snapshots)
	Reconnects      int
	WaitMs          int64
}

type TurnResult struct {
	State          string
	Entries        []map[string]any
	Blocks         []PendingCard
	Agent          map[string]any
	FailureSummary string
	Stats          TurnWatchStats
}

type DisplayLine struct {
	Role string
	Text string
}

func decodeBase32Key(name string) (string, bool) {
	const alphabet = "abcdefghijklmnopqrstuvwxyz234567"
	var bitBuf uint32
	var bitCount int
	out := make([]byte, 0, len(name)*5/8)
	for i := 0; i < len(name); i++ {
		idx := strings.IndexByte(alphabet, name[i])
		if idx < 0 {
			return "", false
		}
		bitBuf = (bitBuf << 5) | uint32(idx)
		bitCount += 5
		for bitCount >= 8 {
			bitCount -= 8
			out = append(out, byte((bitBuf>>bitCount)&0xff))
		}
	}
	return string(out), true
}

type sliceEntry struct {
	key  string
	file string
}

func localSlices(appDataDir string) []sliceEntry {
	dir := filepath.Join(appDataDir, "sand-client-persistence")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []sliceEntry
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".blob") {
			continue
		}
		stem := strings.TrimSuffix(entry.Name(), ".blob")
		key, ok := decodeBase32Key(stem)
		if !ok {
			continue
		}
		out = append(out, sliceEntry{
			key:  key,
			file: filepath.Join(dir, entry.Name()),
		})
	}
	return out
}

func readSlice(appDataDir, suffix string) map[string]any {
	for _, item := range localSlices(appDataDir) {
		if strings.HasSuffix(item.key, suffix) {
			raw, err := os.ReadFile(item.file)
			if err != nil {
				return nil
			}
			var parsed map[string]any
			if json.Unmarshal(raw, &parsed) == nil {
				return parsed
			}
			return nil
		}
	}
	return nil
}

func localAgents(appDataDir string) []map[string]any {
	roster := readSlice(appDataDir, ".roster.last-roster")
	val, _ := roster["value"].(map[string]any)
	return toMapSlice(val["rows"])
}

func lastAgentID(appDataDir string) string {
	selected := readSlice(appDataDir, ".selection.last-agent")
	val, _ := selected["value"].(map[string]any)
	return strVal(val["agentId"])
}

func asAgents(data any) []map[string]any {
	if list := toMapSlice(data); list != nil {
		return list
	}
	if m, ok := data.(map[string]any); ok {
		if list := toMapSlice(m["agents"]); list != nil {
			return list
		}
		if list := toMapSlice(m["rows"]); list != nil {
			return list
		}
	}
	return []map[string]any{}
}

type ambiguousAgentError struct {
	msg string
}

func (e *ambiguousAgentError) Error() string { return e.msg }

func resolveAgent(appDataDir string, agents []map[string]any, query string, hasQuery bool) (map[string]any, error) {
	if len(agents) == 0 {
		return nil, i18n.Err("err_no_agents_available")
	}
	if !hasQuery || query == "" {
		selected := lastAgentID(appDataDir)
		if selected != "" {
			for _, a := range agents {
				if strVal(a["id"]) == selected {
					return a, nil
				}
			}
		}
		if len(agents) == 1 {
			return agents[0], nil
		}
		return nil, i18n.Err("err_multiple_agents_no_default")
	}

	for _, a := range agents {
		if strVal(a["id"]) == query {
			return a, nil
		}
	}

	needle := strings.ToLower(query)
	var exact []map[string]any
	for _, a := range agents {
		if strings.ToLower(strVal(a["name"])) == needle {
			exact = append(exact, a)
		}
	}
	if len(exact) == 1 {
		return exact[0], nil
	}
	if len(exact) > 1 {
		return nil, &ambiguousAgentError{msg: i18n.Tf("err_ambiguous_agent_id", i18n.Vars{"Query": strconv.Quote(query)})}
	}

	var partial []map[string]any
	for _, a := range agents {
		if strings.Contains(strings.ToLower(strVal(a["name"])), needle) {
			partial = append(partial, a)
		}
	}
	if len(partial) == 1 {
		return partial[0], nil
	}
	if len(partial) > 1 {
		return nil, &ambiguousAgentError{msg: i18n.Tf("err_ambiguous_agent_exact_or_id", i18n.Vars{"Query": strconv.Quote(query)})}
	}
	return nil, i18n.Errf("err_agent_not_found", i18n.Vars{"Query": query})
}

func agentState(agent map[string]any) string {
	if boolVal(agent["isRunningTurn"]) || boolVal(agent["isRunning"]) || boolVal(agent["isComposingMessage"]) {
		return i18n.T("agent_state_running")
	}
	if agent["awaitingUserResponse"] != nil && agent["awaitingUserResponse"] != false {
		return i18n.T("agent_state_pending")
	}
	return i18n.T("agent_state_idle")
}

func agentKindBadge(agent map[string]any) string {
	if boolVal(agent["isMessagingGroupBot"]) {
		return i18n.T("agent_badge_group")
	}
	return ""
}

func printAgents(appDataDir string, agents []map[string]any) {
	if len(agents) == 0 {
		fmt.Println(i18n.T("agents_empty"))
		return
	}
	selected := lastAgentID(appDataDir)
	for _, agent := range agents {
		id := strVal(agent["id"])
		mark := " "
		if id != "" && id == selected {
			mark = "*"
		}
		name := strVal(agent["name"])
		if name == "" {
			name = i18n.T("agent_unnamed")
		}
		unread := int64Val(agent["unreadCount"])
		fmt.Println(i18n.Tf("agent_list_row", i18n.Vars{
			"Mark":   mark,
			"Badge":  agentKindBadge(agent),
			"Name":   name,
			"State":  agentState(agent),
			"Unread": unread,
			"ID":     id,
		}))
	}
}

func loadAgents(ctx context.Context, appDataDir string, gwClient *http.Client, box *BoxInfo) ([]map[string]any, error) {
	raw, err := gatewayCall(ctx, gwClient, box, "listAgents", map[string]any{}, false)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		cached := localAgents(appDataDir)
		if len(cached) == 0 {
			return nil, err
		}
		obsWarn("gateway", "failed to fetch live bot list, falling back to local cache",
			slog.Int("cachedCount", len(cached)),
			obsErr(err),
		)
		return cached, nil
	}
	return asAgents(raw), nil
}

func transcriptEntries(data any) []map[string]any {
	m, ok := data.(map[string]any)
	if !ok {
		return toMapSlice(data)
	}
	if list := toMapSlice(m["entries"]); list != nil {
		return list
	}
	return []map[string]any{}
}

func clipText(value string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(value), " ")
	return truncateRunes(collapsed, maxRunes)
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes]) + "…"
}

func commandText(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			if t := commandText(item); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, " ")
	case map[string]any:
		for _, key := range []string{"command", "cmd", "text", "summary"} {
			if s := strings.TrimSpace(strVal(v[key])); s != "" {
				return s
			}
		}
		if args, ok := v["args"].([]any); ok {
			return commandText(args)
		}
	}
	return ""
}

func widgetOptions(entry map[string]any) (labels []string, values []string) {
	msg, _ := entry["message"].(map[string]any)
	widget, _ := msg["widget"].(map[string]any)
	rawOpts, ok := widget["options"].([]any)
	if !ok {
		return []string{}, []string{}
	}
	labels = make([]string, 0, len(rawOpts))
	values = make([]string, 0, len(rawOpts))
	for _, opt := range rawOpts {
		var label, val string
		switch v := opt.(type) {
		case string:
			label = strings.TrimSpace(v)
			val = label
		case map[string]any:
			label = strings.TrimSpace(strVal(v["label"]))
			val = strings.TrimSpace(strVal(v["value"]))
			if val == "" {
				val = label
			}
			if label == "" {
				label = val
			}
		}
		if label != "" {
			labels = append(labels, label)
			values = append(values, val)
		}
	}
	return labels, values
}

func entryAuthorInfo(entry map[string]any) (id string, name string) {
	if author, ok := entry["author"].(map[string]any); ok && author != nil {
		return strings.TrimSpace(strVal(author["id"])), strings.TrimSpace(strVal(author["name"]))
	}
	return "", ""
}

// The meeting notices, approval summaries, and pending-card strings below match
// the Grok Bot desktop app locale catalogs verbatim. Only change them when upstream copy changes.

var (
	approvalNeededRe = regexp.MustCompile(`(?s)^Approval needed: (.+)$`)
	approvalWithJSON = regexp.MustCompile(`(?s)^((?:Use .+? tool|Run the browser command) \S*) with (\{.*)$`)
	approvalQuoteSep = regexp.MustCompile(`:\s*“`)
	omittedCharsRe   = regexp.MustCompile(`(?:…|\.\.\.)\[\d+ chars? omitted\](?:…|\.\.\.)`)
	collapseSpaceRe  = regexp.MustCompile(`\s+`)
)

func capitalizeFirstRune(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError && size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

func formatMCPApprovalSummary(params map[string]any) string {
	desc := strVal(params["description"])
	dest := strVal(params["destinationHint"])
	server := strVal(params["serverDisplayName"])
	tool := strVal(params["toolName"])
	if desc != "" {
		if server == "" || strings.Contains(strings.ToLower(desc), strings.ToLower(server)) {
			return desc
		}
		return i18n.Tf("asar_mcp_desc_with_server", i18n.Vars{
			"Description":       desc,
			"ServerDisplayName": server,
		})
	}
	switch {
	case tool != "" && server != "" && dest != "":
		return i18n.Tf("asar_mcp_server_tool_dest", i18n.Vars{
			"ServerDisplayName": server,
			"ToolName":          tool,
			"DestinationHint":   dest,
		})
	case tool != "" && server != "":
		return i18n.Tf("asar_mcp_server_tool", i18n.Vars{
			"ServerDisplayName": server,
			"ToolName":          tool,
		})
	case tool != "" && dest != "":
		return i18n.Tf("asar_mcp_tool_dest", i18n.Vars{
			"ToolName":        tool,
			"DestinationHint": dest,
		})
	case tool != "":
		return i18n.Tf("asar_mcp_tool", i18n.Vars{"ToolName": tool})
	case server != "":
		return i18n.Tf("asar_mcp_server", i18n.Vars{"ServerDisplayName": server})
	default:
		return i18n.T("asar_mcp_default")
	}
}

func formatApprovalSummaryCopy(summaryCopy any, fallbackSummary string) (text string, isEmailInboxClaim bool, ok bool) {
	sc, okMap := summaryCopy.(map[string]any)
	if !okMap || sc == nil {
		return "", false, false
	}
	kind := strVal(sc["kind"])
	switch kind {
	case "sensitive_action":
		return i18n.T("asar_approval_sensitive_action"), false, true
	case "meeting_join_consent":
		return i18n.T("asar_meeting_join_consent_notice"), false, true
	}
	params, okParams := sc["params"].(map[string]any)
	if !okParams || params == nil {
		return "", false, false
	}
	switch kind {
	case "shell":
		surface := strVal(params["surface"])
		desc := strVal(params["description"])
		wd := strVal(params["workingDirectory"])
		switch surface {
		case "host_shell":
			switch {
			case desc != "" && wd != "":
				return i18n.Tf("asar_shell_host_desc_wd", i18n.Vars{"Description": desc, "WorkingDirectory": wd}), false, true
			case desc != "":
				return i18n.Tf("asar_shell_host_desc", i18n.Vars{"Description": desc}), false, true
			case wd != "":
				return i18n.Tf("asar_shell_host_wd", i18n.Vars{"WorkingDirectory": wd}), false, true
			default:
				return i18n.T("asar_shell_host"), false, true
			}
		case "box_shell":
			switch {
			case desc != "" && wd != "":
				return i18n.Tf("asar_shell_box_desc_wd", i18n.Vars{"Description": desc, "WorkingDirectory": wd}), false, true
			case desc != "":
				return i18n.Tf("asar_shell_box_desc", i18n.Vars{"Description": desc}), false, true
			case wd != "":
				return i18n.Tf("asar_shell_box_wd", i18n.Vars{"WorkingDirectory": wd}), false, true
			default:
				return i18n.T("asar_shell_box"), false, true
			}
		default:
			return "", false, false
		}
	case "mcp":
		return formatMCPApprovalSummary(params), false, true
	case "phone_call":
		dest := strVal(params["destination"])
		req := strVal(params["request"])
		if dest == "" || req == "" {
			return "", false, false
		}
		return i18n.Tf("asar_phone_call", i18n.Vars{"Destination": dest}), false, true
	case "phone_call_terms":
		if strVal(params["termsUrl"]) == "" || strVal(params["policyUrl"]) == "" {
			return "", false, false
		}
		return fallbackSummary, false, true
	case "phone_call_context":
		if strVal(params["context"]) == "" {
			return "", false, false
		}
		return i18n.T("asar_phone_call_context"), false, true
	case "unrequested_meeting":
		meeting := strVal(params["meeting"])
		if meeting == "" {
			return "", false, false
		}
		if sched, hasSched := params["schedule"]; hasSched && sched != nil {
			return i18n.Tf("asar_meeting_schedule", i18n.Vars{"Meeting": meeting}), false, true
		}
		return i18n.Tf("asar_meeting_join", i18n.Vars{"Meeting": meeting}), false, true
	case "meeting_instruction":
		meeting := strVal(params["meeting"])
		instruction := strVal(params["instruction"])
		if meeting == "" || instruction == "" {
			return "", false, false
		}
		return i18n.Tf("asar_meeting_instruction", i18n.Vars{"Meeting": meeting, "Instruction": instruction}), false, true
	case "mcp_elicitation":
		msg, isStr := params["message"].(string)
		if !isStr {
			return "", false, false
		}
		if msg != "" {
			return msg, false, true
		}
		return formatMCPApprovalSummary(map[string]any{
			"serverDisplayName": params["serverDisplayName"],
			"toolName":          params["toolName"],
		}), false, true
	case "email_inbox_claim":
		addr := strVal(params["address"])
		if addr == "" {
			return "", false, false
		}
		return addr, true, true
	default:
		return "", false, false
	}
}

func formatApprovalSummary(approval map[string]any) string {
	rawSummary := strings.TrimSpace(strVal(approval["summary"]))
	if text, isEmailClaim, ok := formatApprovalSummaryCopy(approval["summaryCopy"], rawSummary); ok {
		if isEmailClaim {
			return text
		}
		return capitalizeFirstRune(text)
	}
	if rawSummary == "" {
		return ""
	}
	return capitalizeFirstRune(rawSummary)
}

func compactApprovalReason(raw string) string {
	cleaned := omittedCharsRe.ReplaceAllString(raw, "…")
	return strings.TrimSpace(collapseSpaceRe.ReplaceAllString(cleaned, " "))
}

func formatPlainAwaitingReason(reason string) string {
	m := approvalNeededRe.FindStringSubmatch(reason)
	if len(m) != 2 {
		return reason
	}
	body := m[1]
	var resolved string
	if jm := approvalWithJSON.FindStringSubmatch(body); len(jm) >= 2 {
		resolved = compactApprovalReason(jm[1])
	} else if loc := approvalQuoteSep.FindStringIndex(body); loc != nil {
		resolved = compactApprovalReason(body[:loc[0]])
	} else {
		resolved = compactApprovalReason(body)
	}
	if resolved != "" {
		return i18n.Tf("asar_approval_needed", i18n.Vars{"Resolved": resolved})
	}
	return reason
}

func formatAwaitingReason(waiting map[string]any) string {
	if waiting == nil {
		return ""
	}
	if rc, ok := waiting["reasonCopy"].(map[string]any); ok && strVal(rc["kind"]) == "auto_review_approval" {
		if params, ok := rc["params"].(map[string]any); ok {
			if summary := strVal(params["summary"]); summary != "" {
				if addr, isEmailClaim, okCopy := formatApprovalSummaryCopy(params["summaryCopy"], summary); okCopy && isEmailClaim {
					return i18n.Tf("asar_approval_claim_email", i18n.Vars{"Address": addr})
				}
				return i18n.Tf("asar_approval_needed", i18n.Vars{"Resolved": formatApprovalSummary(params)})
			}
		}
	}
	reason := strings.TrimSpace(strVal(waiting["reason"]))
	if reason == "" {
		return ""
	}
	return formatPlainAwaitingReason(reason)
}

func isWalletApprovalPending(approval map[string]any) bool {
	if strVal(approval["status"]) != "pending" {
		return false
	}
	if exp := int64Val(approval["expiresAtMs"]); exp > 0 && time.Now().UnixMilli() >= exp {
		return false
	}
	return true
}

type cardEntryState uint8

const (
	cardStateNone cardEntryState = iota
	cardStatePending
	cardStateResolved
)

func classifyCardEntry(entry map[string]any) (msgType string, sub map[string]any, state cardEntryState) {
	if strVal(entry["kind"]) != "send-message" {
		return "", nil, cardStateNone
	}
	msg, ok := entry["message"].(map[string]any)
	if !ok || msg == nil {
		return "", nil, cardStateNone
	}
	msgType = strVal(msg["type"])
	statusState := func(m map[string]any) cardEntryState {
		st := strVal(m["status"])
		if st == "pending" {
			return cardStatePending
		}
		if st != "" {
			return cardStateResolved
		}
		return cardStateNone
	}
	switch msgType {
	case "widget":
		sub, _ = msg["widget"].(map[string]any)
		if entry["respondedValue"] == nil && !boolVal(entry["widgetSkipped"]) && !boolVal(entry["widgetDismissed"]) {
			return msgType, sub, cardStatePending
		}
		return msgType, sub, cardStateResolved
	case "local-tool-permission", "connector-grant":
		sub, _ = msg["ask"].(map[string]any)
		return msgType, sub, statusState(sub)
	case "auto-review-approval", "meeting-join-consent", "cookie-origin-approval", "virtual-card-approval", "publish-approval":
		sub, _ = msg["approval"].(map[string]any)
		return msgType, sub, statusState(sub)
	case "wallet-approval":
		sub, _ = msg["approval"].(map[string]any)
		if isWalletApprovalPending(sub) {
			return msgType, sub, cardStatePending
		}
		if strVal(sub["status"]) != "" {
			return msgType, sub, cardStateResolved
		}
		return msgType, sub, cardStateNone
	case "x-money-challenge":
		sub, _ = msg["challenge"].(map[string]any)
		return msgType, sub, statusState(sub)
	case "user-form":
		sub, _ = msg["formRequest"].(map[string]any)
		if entry["formResolution"] == nil && entry["formSubmissionEffect"] == nil {
			return msgType, sub, cardStatePending
		}
		return msgType, sub, cardStateResolved
	case "secret-request":
		sub, _ = msg["secretRequest"].(map[string]any)
		if !boolVal(entry["secretProvided"]) && !boolVal(entry["widgetDismissed"]) {
			return msgType, sub, cardStatePending
		}
		return msgType, sub, cardStateResolved
	case "credential-request":
		sub, _ = msg["credentialRequest"].(map[string]any)
		if entry["credentialResolution"] == nil || strVal(entry["credentialResolution"]) == "retryable" {
			return msgType, sub, cardStatePending
		}
		return msgType, sub, cardStateResolved
	default:
		return msgType, nil, cardStateNone
	}
}

func pendingCards(entries []map[string]any, agentID string) []PendingCard {
	cards := []PendingCard{}
	for _, entry := range entries {
		msgType, sub, state := classifyCardEntry(entry)
		if state != cardStatePending {
			continue
		}
		_, authorName := entryAuthorInfo(entry)
		entryID := strVal(entry["id"])
		seq := entry["seq"]
		desktopCard := func(reqID, detail string) PendingCard {
			return PendingCard{
				Kind:       "desktop",
				EntryID:    entryID,
				AgentID:    agentID,
				AuthorName: authorName,
				Seq:        seq,
				RequestID:  reqID,
				Action:     msgType,
				Detail:     detail,
			}
		}

		switch msgType {
		case "widget":
			labels, values := widgetOptions(entry)
			cards = append(cards, PendingCard{
				Kind:         "widget",
				EntryID:      entryID,
				AgentID:      agentID,
				AuthorName:   authorName,
				Seq:          seq,
				Prompt:       strings.TrimSpace(strVal(sub["prompt"])),
				Options:      labels,
				OptionValues: values,
				AllowCustom:  boolVal(sub["allowCustom"]),
			})
		case "local-tool-permission":
			var detailParts []string
			cmd := commandText(sub["command"])
			if cmd != "" {
				detailParts = append(detailParts, cmd)
			}
			target := strings.TrimSpace(strVal(sub["target"]))
			if target != "" {
				detailParts = append(detailParts, target)
			}
			if recipient := strings.TrimSpace(strVal(sub["recipientName"])); recipient != "" && recipient != cmd && recipient != target {
				detailParts = append(detailParts, recipient)
			}
			if len(detailParts) == 0 {
				for _, k := range []string{"description", "title"} {
					if v := strings.TrimSpace(strVal(sub[k])); v != "" {
						detailParts = append(detailParts, v)
						break
					}
				}
			}
			cards = append(cards, PendingCard{
				Kind:       "local-tool",
				EntryID:    entryID,
				AgentID:    agentID,
				AuthorName: authorName,
				Seq:        seq,
				RequestID:  strVal(sub["requestId"]),
				Action:     strVal(sub["action"]),
				Detail:     strings.Join(detailParts, "\n"),
			})
		case "auto-review-approval":
			summary := formatApprovalSummary(sub)
			cmd := commandText(sub["command"])
			var detailParts []string
			if summary != "" {
				detailParts = append(detailParts, summary)
			}
			if cmd != "" && cmd != summary {
				detailParts = append(detailParts, cmd)
			}
			cards = append(cards, PendingCard{
				Kind:       "auto-review",
				EntryID:    entryID,
				AgentID:    agentID,
				AuthorName: authorName,
				Seq:        seq,
				RequestID:  strVal(sub["requestId"]),
				Detail:     strings.Join(detailParts, "\n"),
			})
		case "meeting-join-consent":
			cards = append(cards, PendingCard{
				Kind:       "meeting",
				EntryID:    entryID,
				AgentID:    agentID,
				AuthorName: authorName,
				Seq:        seq,
				RequestID:  strVal(sub["requestId"]),
				Detail:     i18n.T("asar_meeting_join_consent_notice"),
			})
		// These pending-card strings match the Grok Bot desktop app locale catalogs verbatim.
		case "cookie-origin-approval":
			cards = append(cards, desktopCard(strVal(sub["requestId"]), i18n.T("asar_card_cookie_origin")))
		case "connector-grant":
			detail := ""
			if serverName := strings.TrimSpace(strVal(sub["serverName"])); serverName != "" {
				detail = i18n.Tf("asar_card_connector_grant", i18n.Vars{"Connector": serverName})
			}
			cards = append(cards, desktopCard(strVal(sub["requestId"]), detail))
		case "virtual-card-approval":
			detail := strings.TrimSpace(strVal(sub["title"]))
			if detail == "" {
				if merchant := strings.TrimSpace(strVal(sub["merchantName"])); merchant != "" {
					detail = i18n.Tf("asar_card_virtual_card", i18n.Vars{"MerchantName": merchant})
				}
			}
			cards = append(cards, desktopCard(strVal(sub["requestId"]), detail))
		case "publish-approval":
			detail := ""
			if slug := strings.TrimSpace(strVal(sub["slug"])); slug != "" {
				detail = i18n.Tf("asar_card_publish_proposal", i18n.Vars{"Slug": slug})
			}
			cards = append(cards, desktopCard(strVal(sub["proposalId"]), detail))
		case "x-money-challenge":
			cards = append(cards, desktopCard(strVal(sub["requestId"]), i18n.T("asar_card_x_money")))
		case "wallet-approval":
			cards = append(cards, desktopCard(strVal(sub["requestId"]), i18n.T("asar_card_wallet_shop")))
		case "user-form":
			detail := strings.TrimSpace(firstNonEmpty(strVal(sub["title"]), strVal(sub["instruction"])))
			cards = append(cards, desktopCard("", detail))
		case "secret-request":
			cards = append(cards, desktopCard("", strings.TrimSpace(strVal(sub["label"]))))
		case "credential-request":
			detail := strings.TrimSpace(strVal(sub["goal"]))
			if detail == "" {
				detail = i18n.T("asar_card_credential_request_default")
			}
			cards = append(cards, desktopCard("", detail))
		}
	}
	return cards
}

func cardTitle(kind string) string {
	switch kind {
	case "widget":
		return i18n.T("card_title_widget")
	case "local-tool":
		return i18n.T("card_title_local_tool")
	case "auto-review":
		return i18n.T("card_title_auto_review")
	case "meeting":
		return i18n.T("asar_card_title_meeting") // Matches desktop app locale catalog
	case "desktop":
		return i18n.T("card_title_desktop")
	default:
		return kind
	}
}

func printCards(cards []PendingCard) {
	if len(cards) == 0 {
		fmt.Println(i18n.T("cards_none"))
		return
	}
	for i, card := range cards {
		title := cardTitle(card.Kind)
		if card.AuthorName != "" {
			fmt.Printf("\n%s\n", i18n.Tf("card_heading_with_author", i18n.Vars{
				"Index":   i + 1,
				"Title":   title,
				"Author":  card.AuthorName,
				"EntryID": card.EntryID,
			}))
		} else {
			fmt.Printf("\n%d. %s  %s\n", i+1, title, card.EntryID)
		}
		if card.Prompt != "" {
			fmt.Println(card.Prompt)
		}
		if card.Action != "" {
			fmt.Println(card.Action)
		}
		if card.Detail != "" {
			fmt.Println(clipText(card.Detail, 500))
		}
		if len(card.Options) > 0 {
			for optIdx, opt := range card.Options {
				fmt.Printf("  %d) %s\n", optIdx+1, opt)
			}
		}
	}
}

func selectCard(cards []PendingCard, entryID string, hasEntry bool) (PendingCard, error) {
	if len(cards) == 0 {
		return PendingCard{}, i18n.Err("err_cards_none")
	}
	if hasEntry {
		for _, c := range cards {
			if c.EntryID == entryID {
				return c, nil
			}
		}
		return PendingCard{}, i18n.Errf("err_card_not_found", i18n.Vars{"EntryID": entryID})
	}
	if len(cards) > 1 {
		return PendingCard{}, i18n.Err("err_cards_multiple")
	}
	return cards[0], nil
}

func latestEntries(ctx context.Context, gwClient *http.Client, box *BoxInfo, agentID string, limit int) ([]map[string]any, error) {
	tail, err := gatewayCall(ctx, gwClient, box, "getAgentTranscriptTail", map[string]any{
		"id":    agentID,
		"limit": limit,
	}, false)
	if err != nil {
		return nil, err
	}
	return transcriptEntries(tail), nil
}

func nonNilEntries(entries []map[string]any) []map[string]any {
	if entries == nil {
		return []map[string]any{}
	}
	return entries
}

func messageSpeakerLabel(entry map[string]any) string {
	fromAgent, _ := entry["fromAgent"].(map[string]any)
	toAgent, _ := entry["toAgent"].(map[string]any)
	if fromAgent != nil || toAgent != nil {
		fromName := firstNonEmpty(strings.TrimSpace(strVal(fromAgent["name"])), strings.TrimSpace(strVal(fromAgent["id"])))
		toName := firstNonEmpty(strings.TrimSpace(strVal(toAgent["name"])), strings.TrimSpace(strVal(toAgent["id"])))
		switch {
		case fromName != "" && toName != "":
			return i18n.Tf("speaker_bot_pair", i18n.Vars{"From": fromName, "To": toName})
		case fromName != "":
			return i18n.Tf("speaker_from_bot", i18n.Vars{"From": fromName})
		case toName != "":
			return i18n.Tf("speaker_to_bot", i18n.Vars{"To": toName})
		}
	}
	if fromUser, ok := entry["fromUser"].(map[string]any); ok && fromUser != nil {
		if name := strings.TrimSpace(strVal(fromUser["name"])); name != "" {
			return name
		}
	}
	if _, authorName := entryAuthorInfo(entry); authorName != "" {
		return authorName
	}
	if chSender := strings.TrimSpace(strVal(entry["channelSender"])); chSender != "" {
		return chSender
	}
	return i18n.T("speaker_user")
}

func formatAttachmentMessageText(msg map[string]any) string {
	fileName := strings.TrimSpace(firstNonEmpty(strVal(msg["file_name"]), strVal(msg["fileName"])))
	srcPath := strings.TrimSpace(firstNonEmpty(strVal(msg["source_path"]), strVal(msg["sourcePath"]), strVal(msg["path"]), strVal(msg["url"])))
	if fileName == "" && srcPath != "" {
		cleaned := strings.TrimRight(srcPath, "/")
		if idx := strings.LastIndexByte(cleaned, '/'); idx >= 0 && idx+1 < len(cleaned) {
			fileName = cleaned[idx+1:]
		} else {
			fileName = cleaned
		}
	}
	if fileName == "" {
		fileName = i18n.T("attachment_unnamed_file")
	}
	w := intVal(msg["width"])
	h := intVal(msg["height"])
	dim := ""
	if w > 0 && h > 0 {
		dim = fmt.Sprintf(" (%dx%d)", w, h)
	}
	alt := strings.TrimSpace(strVal(msg["alt"]))
	var line string
	if srcPath != "" && srcPath != fileName {
		line = i18n.Tf("attachment_line_path", i18n.Vars{"Name": fileName, "Dim": dim, "Path": srcPath})
	} else {
		line = i18n.Tf("attachment_line", i18n.Vars{"Name": fileName, "Dim": dim})
	}
	if alt != "" && alt != fileName {
		line += "\n" + i18n.Tf("attachment_alt_line", i18n.Vars{"Alt": alt})
	}
	return line
}

func entryLines(entries []map[string]any) []DisplayLine {
	var lines []DisplayLine
	for _, entry := range entries {
		kind := strVal(entry["kind"])
		if kind == "message" {
			if text := strings.TrimSpace(strVal(entry["content"])); text != "" {
				lines = append(lines, DisplayLine{Role: messageSpeakerLabel(entry), Text: text})
			}
			continue
		}
		if kind == "user-attachment" {
			fileName := strings.TrimSpace(firstNonEmpty(strVal(entry["file_name"]), strVal(entry["fileName"])))
			filePath := strings.TrimSpace(firstNonEmpty(strVal(entry["file_path"]), strVal(entry["filePath"])))
			label := firstNonEmpty(fileName, filePath, i18n.T("attachment_unnamed_user"))
			text := i18n.Tf("attachment_line", i18n.Vars{"Name": label, "Dim": ""})
			if fileName != "" && filePath != "" && filePath != fileName {
				text = i18n.Tf("attachment_line_path", i18n.Vars{"Name": fileName, "Dim": "", "Path": filePath})
			}
			lines = append(lines, DisplayLine{Role: messageSpeakerLabel(entry), Text: text})
			continue
		}
		if kind == "notice" {
			text := strings.TrimSpace(firstNonEmpty(strVal(entry["content"]), strVal(entry["text"]), strVal(entry["message"])))
			if text != "" {
				lines = append(lines, DisplayLine{Role: i18n.T("speaker_notice"), Text: text})
			}
			continue
		}
		if kind != "send-message" {
			continue
		}
		_, speaker := entryAuthorInfo(entry)
		if speaker == "" {
			speaker = "Grok"
		}
		msg, _ := entry["message"].(map[string]any)
		switch strVal(msg["type"]) {
		case "text":
			if text := strings.TrimSpace(strVal(msg["content"])); text != "" {
				lines = append(lines, DisplayLine{Role: speaker, Text: text})
			}
		case "attachment":
			lines = append(lines, DisplayLine{Role: speaker, Text: formatAttachmentMessageText(msg)})
		case "visualization":
			title := strings.TrimSpace(firstNonEmpty(strVal(msg["title"]), strVal(msg["caption"]), strVal(msg["content"])))
			if title != "" {
				lines = append(lines, DisplayLine{Role: speaker, Text: i18n.Tf("visualization_title", i18n.Vars{"Title": title})})
			} else {
				lines = append(lines, DisplayLine{Role: speaker, Text: i18n.T("visualization_empty")})
			}
		case "widget":
			widget, _ := msg["widget"].(map[string]any)
			prompt := strings.TrimSpace(strVal(widget["prompt"]))
			answer := strings.TrimSpace(strVal(entry["respondedValue"]))
			var parts []string
			if prompt != "" {
				parts = append(parts, prompt)
			}
			if answer != "" {
				parts = append(parts, i18n.Tf("widget_replied", i18n.Vars{"Answer": answer}))
			}
			if joined := strings.Join(parts, "\n"); joined != "" {
				lines = append(lines, DisplayLine{Role: speaker, Text: joined})
			}
		}
	}
	return lines
}

func printTail(entries []map[string]any) {
	lines := entryLines(entries)
	if len(lines) == 0 {
		fmt.Println(i18n.T("tail_empty"))
		return
	}
	for _, line := range lines {
		fmt.Printf("\n[%s]\n%s\n", line.Role, line.Text)
	}
}

func printTurn(agent map[string]any, entries []map[string]any) {
	fmt.Printf("%s  %s\n", strVal(agent["name"]), strVal(agent["id"]))
	if len(entryLines(entries)) == 0 {
		fmt.Printf("\n%s\n", i18n.T("turn_no_new_text"))
	} else {
		printTail(entries)
	}
}
