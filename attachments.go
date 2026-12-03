package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"grokbot/internal/i18n"
)

// Attachment upload limits (3 MiB chunk size, 256 MiB file cap) and multipart presign/concurrency settings.
const (
	agentAttachmentChunkBytes          = 3 * 1024 * 1024
	maxLocalAttachmentBytes      int64 = 256 * 1024 * 1024
	attachmentPartPutConcurrency       = 8
	attachmentPresignBatchParts        = 64
)

func normalizeAttachmentUploadMode(v any) string {
	if n, ok := parseInt64(v); ok {
		switch n {
		case 1:
			return "use_box"
		case 2:
			return "single_put"
		case 3:
			return "multipart"
		case 4:
			return "refused"
		case 5:
			return "server_write"
		default:
			return "unknown"
		}
	}
	switch strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(strVal(v))), "GROK_BOT_ATTACHMENT_UPLOAD_MODE_") {
	case "USE_BOX":
		return "use_box"
	case "SINGLE_PUT":
		return "single_put"
	case "MULTIPART":
		return "multipart"
	case "REFUSED":
		return "refused"
	case "SERVER_WRITE":
		return "server_write"
	default:
		return "unknown"
	}
}

func attachmentUseBoxRefusalReason(v any) string {
	raw := strings.TrimSpace(strVal(v))
	if raw == "" {
		return ""
	}
	switch strings.ToLower(raw) {
	case "use_box", "unspecified":
		return ""
	case "too_many_uploads":
		return i18n.T("err_use_box_too_many_uploads")
	case "team_unavailable":
		return i18n.T("err_use_box_team_unavailable")
	case "computer_unreachable":
		return i18n.T("err_use_box_computer_unreachable")
	case "server_write_failed":
		return i18n.T("err_use_box_server_write_failed")
	default:
		return sanitizeTextURLs(raw)
	}
}

var attachmentRefusalMessageKeys = map[string]string{
	"TOO_LARGE":        "err_attach_refusal_too_large",
	"AGENT_FULL":       "err_attach_refusal_agent_full",
	"EXPIRED":          "err_attach_refusal_expired",
	"INCOMPLETE":       "err_attach_refusal_incomplete",
	"SIZE_MISMATCH":    "err_attach_refusal_size_mismatch",
	"NOT_AN_IMAGE":     "err_attach_refusal_not_an_image",
	"TARGET_CHANGED":   "err_attach_refusal_target_changed",
	"UNSUPPORTED_TYPE": "err_attach_refusal_unsupported_type",
}

var attachmentRefusalByNum = []string{
	1: "TOO_LARGE",
	2: "AGENT_FULL",
	3: "EXPIRED",
	4: "INCOMPLETE",
	5: "SIZE_MISMATCH",
	6: "NOT_AN_IMAGE",
	7: "TARGET_CHANGED",
	8: "UNSUPPORTED_TYPE",
}

func attachmentRefusalMessage(v any) string {
	if v == nil {
		return ""
	}
	if code, ok := parseInt64(v); ok {
		if code == 0 {
			return ""
		}
		if code > 0 && code < int64(len(attachmentRefusalByNum)) {
			if key, ok := attachmentRefusalMessageKeys[attachmentRefusalByNum[code]]; ok {
				return i18n.T(key)
			}
		}
		return i18n.Tf("err_error_code", i18n.Vars{"Code": code})
	}
	s := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(strVal(v))), "GROK_BOT_ATTACHMENT_UPLOAD_REFUSAL_")
	if s == "" || s == "UNSPECIFIED" {
		return ""
	}
	if key, ok := attachmentRefusalMessageKeys[s]; ok {
		return i18n.T(key)
	}
	return s
}

type presignedPutStatusError struct {
	StatusCode int
	Detail     string
}

func (e *presignedPutStatusError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Detail)
	}
	return fmt.Sprintf("HTTP %d", e.StatusCode)
}

func putPresignedPart(ctx context.Context, client *http.Client, target map[string]any, body []byte) error {
	putURL := strings.TrimSpace(strVal(target["url"]))
	if putURL == "" {
		return i18n.Err("err_attach_missing_put_url")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPut, putURL, bytes.NewReader(body))
	if err != nil {
		return wrapSanitizedErr("", err)
	}
	req.ContentLength = int64(len(body))
	if hdrs, ok := target["headers"].(map[string]any); ok {
		for k, v := range hdrs {
			if hs := strVal(v); hs != "" {
				req.Header.Set(k, hs)
			}
		}
	}
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		if obsDebugEnabled() {
			obsDebugErr("attachment", "attachment part upload failed", err,
				slog.String("url", sanitizeURLForLog(putURL)),
				slog.Int("bytes", len(body)),
				slog.Int64("durationMs", time.Since(started).Milliseconds()),
			)
		}
		return wrapSanitizedErr("", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if obsDebugEnabled() {
		obsDebug("attachment", "attachment part uploaded",
			slog.String("url", sanitizeURLForLog(putURL)),
			slog.Int("status", resp.StatusCode),
			slog.Int("bytes", len(body)),
			slog.Int64("durationMs", time.Since(started).Milliseconds()),
		)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &presignedPutStatusError{
			StatusCode: resp.StatusCode,
			Detail:     sanitizeTextURLs(strings.TrimSpace(string(respBody))),
		}
	}
	return nil
}

func abortAttachmentUploadBestEffort(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, uploadToken string) {
	if strings.TrimSpace(uploadToken) == "" {
		return
	}
	abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := backendCall(abortCtx, cfg, backendClient, sess, "AbortGrokBotAttachmentUpload", map[string]any{
		"uploadToken": uploadToken,
	}); err != nil {
		obsDebugErr("attachment", "failed to abort incomplete attachment upload", err)
	}
}

func attachmentChunkTimeout(chunkBytes int, isFinal, joinsOnTeamMachine bool) time.Duration {
	timeout := max(90*time.Second, 60*time.Second+time.Duration((chunkBytes+64*1024-1)/(64*1024))*time.Second)
	if isFinal || joinsOnTeamMachine {
		timeout += 120 * time.Second
	}
	return timeout
}

func uploadAttachmentViaChunks(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, agentID, fileName string, data []byte, sha256Hex string) (string, error) {
	uploadID, err := randomUUID()
	if err != nil {
		return "", err
	}
	total := len(data)
	joinsOnTeamMachine := false
	for offset := 0; offset < total || (total == 0 && offset == 0); {
		end := min(offset+agentAttachmentChunkBytes, total)
		chunk := data[offset:end]
		timeout := attachmentChunkTimeout(len(chunk), end == total, joinsOnTeamMachine)
		resp, _, cErr := doBackendJSONCall(ctx, cfg, backendClient, sess, "UploadGrokBotAgentAttachmentChunk", map[string]any{
			"agentId":   agentID,
			"uploadId":  uploadID,
			"fileName":  fileName,
			"offset":    strconv.Itoa(offset),
			"totalSize": strconv.Itoa(total),
			"data":      base64.StdEncoding.EncodeToString(chunk),
			"sha256Hex": sha256Hex,
		}, timeout, "")
		if cErr != nil {
			return "", cErr
		}
		if boolVal(resp["joinsOnTeamMachine"]) {
			joinsOnTeamMachine = true
		}
		if p := strings.TrimSpace(strVal(resp["path"])); p != "" {
			return p, nil
		}
		if total == 0 {
			break
		}
		offset = end
	}
	return "", i18n.Err("err_attach_chunks_no_path")
}

func uploadAttachmentSinglePut(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, fileName, uploadToken string, beginResp map[string]any, data []byte, sum [32]byte) error {
	putTarget, _ := beginResp["put"].(map[string]any)
	if putTarget == nil || strings.TrimSpace(strVal(putTarget["url"])) == "" {
		presigned, pErr := backendCall(ctx, cfg, backendClient, sess, "PresignGrokBotAttachmentUploadParts", map[string]any{
			"uploadToken": uploadToken,
			"parts": []map[string]any{
				{
					"partNumber":     1,
					"checksumSha256": base64.StdEncoding.EncodeToString(sum[:]),
				},
			},
		})
		if pErr != nil {
			return i18n.Wrapf("err_attach_presign_single", i18n.Vars{"File": fileName, "Err": pErr}, pErr)
		}
		putTarget, _ = presigned["put"].(map[string]any)
		if putTarget == nil {
			if parts := toMapSlice(presigned["parts"]); len(parts) > 0 {
				putTarget, _ = parts[0]["target"].(map[string]any)
			}
		}
	}
	if putErr := putPresignedPart(ctx, backendClient, putTarget, data); putErr != nil {
		return i18n.Wrapf("err_attach_put_failed", i18n.Vars{"File": fileName, "Err": putErr}, putErr)
	}
	return nil
}

func uploadAttachmentMultipart(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, fileName, uploadToken string, beginResp map[string]any, data []byte) error {
	partSize := intVal(beginResp["partSizeBytes"])
	if partSize <= 0 {
		partSize = 8 * 1024 * 1024
	}
	partCount := intVal(beginResp["partCount"])
	if partCount <= 0 {
		partCount = max(1, (len(data)+partSize-1)/partSize)
	}
	checksumReq := make([]map[string]any, 0, partCount)
	partSlices := make([][]byte, 0, partCount)
	for idx := range partCount {
		start := min(idx*partSize, len(data))
		end := start + partSize
		if idx == partCount-1 || end > len(data) {
			end = len(data)
		}
		slice := data[start:end]
		partSum := sha256.Sum256(slice)
		partSlices = append(partSlices, slice)
		checksumReq = append(checksumReq, map[string]any{
			"partNumber":     idx + 1,
			"checksumSha256": base64.StdEncoding.EncodeToString(partSum[:]),
		})
	}
	targetsByPart := make(map[int]map[string]any, partCount)
	for start := 0; start < len(checksumReq); start += attachmentPresignBatchParts {
		end := min(start+attachmentPresignBatchParts, len(checksumReq))
		presigned, pErr := backendCall(ctx, cfg, backendClient, sess, "PresignGrokBotAttachmentUploadParts", map[string]any{
			"uploadToken": uploadToken,
			"parts":       checksumReq[start:end],
		})
		if pErr != nil {
			return i18n.Wrapf("err_attach_presign_parts", i18n.Vars{"File": fileName, "Err": pErr}, pErr)
		}
		if ref := attachmentRefusalMessage(presigned["refusal"]); ref != "" {
			return i18n.Errf("err_attach_refused", i18n.Vars{"File": fileName, "Reason": ref})
		}
		for _, p := range toMapSlice(presigned["parts"]) {
			pn := intVal(p["partNumber"])
			if tgt, ok := p["target"].(map[string]any); ok && pn > 0 {
				targetsByPart[pn] = tgt
			}
		}
	}

	targets := make([]map[string]any, len(partSlices))
	for idx := range partSlices {
		tgt := targetsByPart[idx+1]
		if tgt == nil {
			return i18n.Errf("err_attach_missing_part_url", i18n.Vars{"File": fileName, "Part": idx + 1})
		}
		targets[idx] = tgt
	}

	putCtx, cancelPuts := context.WithCancel(ctx)
	defer cancelPuts()

	errs := make([]error, len(partSlices))
	var nextIdx atomic.Int64
	workers := min(attachmentPartPutConcurrency, len(partSlices))
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				idx := int(nextIdx.Add(1) - 1)
				if idx >= len(partSlices) || putCtx.Err() != nil {
					return
				}
				if putErr := putPresignedPart(putCtx, backendClient, targets[idx], partSlices[idx]); putErr != nil {
					errs[idx] = putErr
					cancelPuts()
					return
				}
			}
		}()
	}
	wg.Wait()

	if ctx.Err() == nil {
		for idx, putErr := range errs {
			if putErr != nil && !errors.Is(putErr, context.Canceled) {
				return i18n.Wrapf("err_attach_put_part_failed", i18n.Vars{"File": fileName, "Part": idx + 1, "Err": putErr}, putErr)
			}
		}
	}
	for idx, putErr := range errs {
		if putErr != nil {
			return i18n.Wrapf("err_attach_put_part_failed", i18n.Vars{"File": fileName, "Part": idx + 1, "Err": putErr}, putErr)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

// uploadSingleUserAttachment uploads a local file and returns the remote path and filename for SendGrokBotUserMessage.
func uploadSingleUserAttachment(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, agentID, localPath string) (string, string, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return "", "", i18n.Wrapf("err_attach_stat", i18n.Vars{"Path": localPath, "Err": err}, err)
	}
	if info.IsDir() {
		return "", "", i18n.Errf("err_attach_is_dir", i18n.Vars{"Path": localPath})
	}
	if info.Size() > maxLocalAttachmentBytes {
		return "", "", i18n.Errf("err_attach_too_large", i18n.Vars{"Path": localPath})
	}
	fileName := filepath.Base(localPath)
	if fileName == "" || fileName == "." || fileName == string(filepath.Separator) {
		return "", "", i18n.Errf("err_attach_invalid_name", i18n.Vars{"Path": localPath})
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		return "", "", i18n.Wrapf("err_attach_read", i18n.Vars{"Path": localPath, "Err": err}, err)
	}
	sum := sha256.Sum256(data)
	sha256Hex := hex.EncodeToString(sum[:])

	beginResp, err := backendCall(ctx, cfg, backendClient, sess, "BeginGrokBotAttachmentUpload", map[string]any{
		"agentId":                     agentID,
		"fileName":                    fileName,
		"sizeBytes":                   strconv.Itoa(len(data)),
		"supportsStoreAttachmentRefs": true,
		"supportsMultipart":           true,
		"supportsServerWrite":         true,
		"sha256Hex":                   sha256Hex,
	})
	if err != nil {
		return "", "", i18n.Wrapf("err_attach_begin", i18n.Vars{"File": fileName, "Err": err}, err)
	}

	started := time.Now()
	mode := normalizeAttachmentUploadMode(beginResp["mode"])
	uploadToken := strings.TrimSpace(strVal(beginResp["uploadToken"]))
	obsDebug("attachment", "starting attachment upload",
		slog.String("file", fileName),
		slog.Int("sizeBytes", len(data)),
		slog.String("mode", mode),
	)

	switch mode {
	case "refused":
		reason := attachmentRefusalMessage(beginResp["refusal"])
		if reason == "" {
			reason = i18n.T("err_request_refused")
		}
		return "", "", i18n.Errf("err_attach_refused", i18n.Vars{"File": fileName, "Reason": reason})

	case "use_box", "server_write":
		if mode == "use_box" {
			if reason := attachmentUseBoxRefusalReason(beginResp["useBoxReason"]); reason != "" {
				return "", "", i18n.Errf("err_attach_refused", i18n.Vars{"File": fileName, "Reason": reason})
			}
		}
		remotePath, uErr := uploadAttachmentViaChunks(ctx, cfg, backendClient, sess, agentID, fileName, data, sha256Hex)
		if uErr != nil {
			return "", "", i18n.Wrapf("err_attach_chunk_failed", i18n.Vars{"File": fileName, "Err": uErr}, uErr)
		}
		obsDebug("attachment", "chunked attachment upload completed",
			slog.String("file", fileName),
			slog.Int("sizeBytes", len(data)),
			slog.Int64("durationMs", time.Since(started).Milliseconds()),
		)
		return remotePath, fileName, nil
	}

	var aborted bool
	abortOnce := func() {
		if !aborted {
			aborted = true
			abortAttachmentUploadBestEffort(ctx, cfg, backendClient, sess, uploadToken)
		}
	}
	var committed bool
	defer func() {
		if !committed {
			abortOnce()
		}
	}()

	var putErr error
	switch mode {
	case "single_put":
		putErr = uploadAttachmentSinglePut(ctx, cfg, backendClient, sess, fileName, uploadToken, beginResp, data, sum)
	case "multipart":
		putErr = uploadAttachmentMultipart(ctx, cfg, backendClient, sess, fileName, uploadToken, beginResp, data)
	default:
		return "", "", i18n.Errf("err_attach_unsupported_mode", i18n.Vars{"Mode": beginResp["mode"]})
	}
	if putErr != nil {
		abortOnce()
		var statusErr *presignedPutStatusError
		if errors.As(putErr, &statusErr) && statusErr.StatusCode == http.StatusForbidden {
			obsWarn("attachment", "object storage upload returned HTTP 403, falling back to backend chunked upload",
				slog.String("file", fileName),
				slog.Int("sizeBytes", len(data)),
				slog.String("mode", mode),
			)
			// Fall back to backend chunked upload when the presigned PUT returns 403.
			remotePath, fbErr := uploadAttachmentViaChunks(ctx, cfg, backendClient, sess, agentID, fileName, data, sha256Hex)
			if fbErr == nil {
				committed = true
				obsDebug("attachment", "chunked attachment upload completed",
					slog.String("file", fileName),
					slog.Int("sizeBytes", len(data)),
					slog.String("fallbackFrom", mode),
					slog.Int64("durationMs", time.Since(started).Milliseconds()),
				)
				return remotePath, fileName, nil
			}
			return "", "", i18n.Wrapf("err_attach_403_fallback", i18n.Vars{"File": fileName, "Err": fbErr}, fbErr)
		}
		return "", "", putErr
	}

	compResp, err := backendCall(ctx, cfg, backendClient, sess, "CompleteGrokBotAttachmentUpload", map[string]any{
		"uploadToken": uploadToken,
	})
	if err != nil {
		return "", "", i18n.Wrapf("err_attach_complete", i18n.Vars{"File": fileName, "Err": err}, err)
	}
	if ref := attachmentRefusalMessage(compResp["refusal"]); ref != "" {
		return "", "", i18n.Errf("err_attach_save_refused", i18n.Vars{"File": fileName, "Reason": ref})
	}
	committed = true

	alias := strings.TrimSpace(strVal(compResp["alias"]))
	if alias == "" {
		return "", "", i18n.Errf("err_attach_missing_alias", i18n.Vars{"File": fileName})
	}
	finalName := firstNonEmpty(strings.TrimSpace(strVal(compResp["fileName"])), fileName)
	obsDebug("attachment", "attachment upload completed",
		slog.String("file", finalName),
		slog.Int("sizeBytes", len(data)),
		slog.String("mode", mode),
		slog.Int64("durationMs", time.Since(started).Milliseconds()),
	)
	return alias, finalName, nil
}

func uploadUserAttachments(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, agentID string, localPaths []string) ([]string, []string, error) {
	paths := make([]string, 0, len(localPaths))
	names := make([]string, 0, len(localPaths))
	for _, lp := range localPaths {
		if strings.TrimSpace(lp) == "" {
			return nil, nil, i18n.Err("err_attach_empty_path")
		}
		remotePath, name, err := uploadSingleUserAttachment(ctx, cfg, backendClient, sess, agentID, lp)
		if err != nil {
			return nil, nil, err
		}
		paths = append(paths, remotePath)
		names = append(names, name)
	}
	return paths, names, nil
}
