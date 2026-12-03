[English](../../README.md) | **繁體中文** | [All languages](INDEX.md)

# grokbot-cli

沿用本機 Grok Bot 桌面版登入工作階段的 Go 命令列用戶端。

## 概觀

`grokbot` 會從本機已登入的 Grok Bot 桌面版讀取憑證，讓您能透過終端機管理雲端 bot 工作階段：列出 bot、建立或刪除工作階段、傳送附帶檔案的訊息、非同步等待回覆、檢視並處理選項或授權卡片，以及呼叫後端 Connect RPC 或沙箱閘道端點。

任務會在 Grok Bot 提供的持久化 Debian 13 雲端主機上執行。架構邊界請參閱 [DESIGN.md](../../DESIGN.md)，安全模型請參閱 [THREAT-MODEL.md](../../THREAT-MODEL.md)。

## 快速開始

在已登入 Grok Bot 桌面版應用程式的機器上建置並安裝：

```powershell
go build -o bin/grokbot.exe .
# 或安裝至 $GOPATH/bin
go install .
```

驗證工作階段與代理伺服器設定後，建立一個暫時 bot 傳送任務並於完成後刪除：

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "暫時檢查"
grokbot send --agent TmpCheck --wait --timeout 180 "確認目前的雲端工作目錄並回報結果"
grokbot delete --agent TmpCheck
```

預設 `release` 建置使用 `warn` 日誌層級，僅會在切換備援路徑、內容缺失、權杖寫回失敗、HTTP 403 上傳備援或等待逾時／發生錯誤時將警告輸出至 `stderr`。若要建置預設啟用 `debug` 日誌的執行檔：

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## 指令一覽

| 類別 | 指令 | 說明 |
| --- | --- | --- |
| 帳號與設定 | `grokbot whoami` | 顯示登入電子郵件、團隊 ID 與存取權杖到期時間（不會喚醒雲端主機）。 |
| | `grokbot config [init [--force] \| path]` | 顯示目前生效的設定、顯示語言、日誌設定與解析後的代理伺服器；產生預設設定檔或輸出其路徑。 |
| 主機狀態 | `grokbot box` | 喚醒預設雲端主機並檢視閘道主機名稱、執行狀態與叢集資訊。 |
| | `grokbot health` | 檢查閘道 `/health`（會喚醒雲端主機；若異常則以結束代碼 `1` 結束）。 |
| 工作階段 | `grokbot agents`（別名 `list`） | 列出目前帳號下的所有單一 bot（`*` 標記為桌面版上次選取的工作階段）。 |
| | `grokbot create <名稱> [描述]`（別名 `new`） | 建立新的 bot（若後端支援，優先建立 Temporal 工作階段）。 |
| | `grokbot delete --agent <名稱或ID>` | 刪除指定的 bot（Temporal 工作階段僅清除後端紀錄；沙箱工作階段會同時清除後端與閘道紀錄）。 |
| 訊息與等待 | `grokbot send [--agent <名稱或ID>] [--attach <檔案路徑>]... [--reply-to <項目ID> [--quote <引用>]] [--wait] [--timeout <秒>] [<訊息>]` | 傳送訊息或本機附件；加上 `--from <傳送方bot>`（以及 `--to <接收方bot>`）可在 bot 之間傳送訊息（bot 互傳不支援 `--attach` 與 `--quote`）。 |
| | `grokbot agent-send --from <傳送方bot> --to <接收方bot> [--reply-to <項目ID>] [--wait] [--timeout <秒>] <訊息>` | 直接從一個 bot 傳送訊息至另一個 bot。 |
| | `grokbot wait [--agent <名稱或ID>] [--nonce <nonce>] [--timeout <秒>]` | 等待符合 `<nonce>` 或最近一則使用者訊息的回覆。 |
| | `grokbot tail [--agent <名稱或ID>] [--limit <筆數>]` | 顯示最近的訊息紀錄（預設 `20` 筆）。 |
| | `grokbot stop [--agent <名稱或ID>]` | 中斷目標 bot 目前正在執行的輪次。 |
| 授權與選項卡片 | `grokbot pending [--agent <名稱或ID>]` | 列出待處理的選項確認或授權請求卡片。 |
| | `grokbot reply [--agent <名稱或ID>] [--entry <項目ID>] [--wait] [--timeout <秒>] <選項或文字>` | 回覆待處理的選項確認卡片（支援從 1 開始的編號、選項文字，或在允許時輸入自訂文字）。 |
| | `grokbot allow [--agent <名稱或ID>] [--entry <項目ID>] [--always] [--wait] [--timeout <秒>]` | 允許待處理的本機工具授權或執行確認卡片（預設僅允許本次；加上 `--always` 可長期允許同類操作）。 |
| | `grokbot deny [--agent <名稱或ID>] [--entry <項目ID>] [--wait] [--timeout <秒>]` | 拒絕待處理的授權請求。 |
| 原始呼叫 | `grokbot call [--backend] <指令> [--body <JSON>] [--unsafe]` | 呼叫沙箱閘道指令或後端 `GrokBotService` RPC（寫入與高風險方法須加上 `--unsafe`）。 |

所有指令皆支援全域選項 `--config <路徑>`、`--proxy <代理>`、`--lang <語言>`、`--debug`、`--log-level <silent|warn|debug>` 與 `--json`，且可置於位置參數的任意位置；若訊息以 `-` 開頭，請先加上 `--`。`--agent` 可簡寫為 `-a`。省略時，CLI 會選取桌面版上次選取的 bot（或僅存在單一 bot 時自動選取該 bot）；否則會直接回傳錯誤而不會自行猜測。

## 顯示語言（i18n）

CLI 說明、輸出文字、與桌面版同步的授權卡片標題與摘要、錯誤訊息以及 `config init` 註解皆支援 32 種語言：`en`、`zh-CN`、`zh-TW`、`bn`、`cs`、`da`、`de`、`el`、`es`、`fi`、`fr`、`hi`、`hu`、`it`、`ja`、`ko`、`mr`、`nb`、`nl`、`pl`、`pt`、`pt-PT`、`ru`、`sl`、`sv`、`ta`、`te`、`th`、`tr`、`uk`、`ur`、`vi`。

語言解析優先順序：

1. `--lang <語言>`
2. `GROKBOT_LANG` 環境變數
3. `config.toml` 中的 `lang` 欄位
4. 作業系統顯示語言（所有平台皆檢查 POSIX 地區設定環境變數 `LC_ALL`、`LANGUAGE`、`LC_MESSAGES`、`LANG`；在 Windows 上若未以 `LC_ALL=C` 或 `POSIX` 覆寫，亦會查詢 `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName`）
5. 備援回退至 `en`

注意事項：
- 在 `--lang`、`GROKBOT_LANG` 或 `config.toml` 中傳入 `"auto"` 會略過其餘明確指定的覆寫設定，改依作業系統偵測結果決定（若作業系統語言不在支援的 32 種語言內，則回退至 `en`）。
- 在 `--lang`、`GROKBOT_LANG` 或 `config.toml` 中設定無效的語言值時，會立即回傳錯誤，不會靜默回退。
- 從 Grok Bot 桌面版同步的授權卡片文案在每種語言下皆與桌面版字串完全一致。
- 執行期僅會載入 `en` 與目前生效語言的詞條檔；`grokbot config --json` 會在 `"language"` 欄位中回報目前生效的語言與來源。
- `--json` 的欄位名稱與機器識別標記在各語言間保持不變，而如 `pending --json` 的 `.cards[].detail` 與錯誤字串等人類可讀摘要欄位則會使用目前的顯示語言。

## 代理伺服器與設定

`grokbot config init` 會建立 `~/.grokbot/config.toml`，並以目前的顯示語言寫入註解（請參閱 [config.example.toml](../../config.example.toml) 與 [config.example.zh-CN.toml](../../config.example.zh-CN.toml)）。設定檔搜尋順序為：`--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> 執行檔同目錄的 `grokbot.toml`。若包含未知的 TOML 鍵值，驗證會立即失敗。

`[proxy]` 支援 `auto`（預設）、`fixed`、`system`、`env` 與 `direct`，並可選填 `proxy.backend`（`api2.cursor.sh`）與 `proxy.gateway`（`EnsureSandBox` 回傳的沙箱閘道）進行個別目標覆寫。預設的 `auto` 模式會依序檢查 `proxy.url`、`HTTP(S)_PROXY` / `ALL_PROXY`、Windows 系統代理伺服器，最後探測本機常見代理連接埠（`7890`、`7897`、`10809`、`10808`），若皆無法連線則回退為直接連線。單次指令可使用 `--proxy` 覆寫設定。

## 非同步等待與互動卡片

耗時較長的任務可先以不帶 `--wait` 的 `grokbot send --json` 非同步送出，取得 `clientNonce` 後再視需要或於背景執行 `grokbot wait --nonce <clientNonce>` 取得結果：

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "執行測試並將報告寫入 /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` 預設為 `180` 秒，用來限制單次指令的總執行時間。本機逾時或關閉本機 CLI 處理程序只會關閉事件串流，不會中斷遠端執行；您可透過 `grokbot wait --nonce <clientNonce>` 恢復等待。僅有 `grokbot stop` 會取消遠端執行。

當等待回傳 `state: "needs-you"` 時，請使用 `grokbot pending --agent <名稱或ID>` 檢視待處理項目。選項確認卡片請使用 `reply`，本機工具與執行確認卡片請使用 `allow` / `deny`；機密表單、憑證提示與會議同意卡片則需於 Grok Bot 桌面版應用程式中處理。

## 輸出、日誌與結束代碼

一般輸出與 `--json` 結果會寫入 `stdout`。依語言顯示的使用者等待提示與錯誤訊息會輸出至 `stderr`；診斷日誌（`obsWarn` / `obsDebug`）同樣輸出至 `stderr`，且固定使用簡明技術英文。

- `release` 建置預設為 `warn`（僅在切換備援路徑、內容缺失、憑證寫回失敗、HTTP 403 上傳備援與等待逾時／錯誤時輸出警告）。
- 傳入 `--debug` 或 `--log-level debug` 可輸出請求與事件串流日誌。搭配 `--json`、`GROKBOT_DEBUG=json` 或 `GROKBOT_LOG_FORMAT=json` 時，會將 JSONL 紀錄寫入 `stderr`。
- 診斷日誌訊息（`obsDebug`、`obsWarn`）在所有語言環境下皆保持簡明技術英文，確保日誌可搜尋且不會產生執行期範本格式化負擔。

結束代碼：
- `0`：指令執行成功，或等待完成時 `state` 為 `"done"` 或 `"needs-you"`（腳本應檢查 JSON 輸出中的 `"state"`）。
- `1`：參數或設定錯誤、驗證或網路失敗、`/health` 異常，或等待完成時 `state` 為 `"timeout"` 或 `"error"`。
- `130`：本機因 `Ctrl-C` 或 `SIGTERM` 而中斷。

## 配套 Skill

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md)：供 AI 助手呼叫 `grokbot` 的通用 Skill，包含 [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) 與 [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md)。
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md)：檢查目標程式碼儲存庫並產生該專案專屬的 `.agents/grokbot.md`。
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md)：本儲存庫的端對端變更與驗證檢查清單。
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md)：配合 [DESIGN.md](../../DESIGN.md)、[THREAT-MODEL.md](../../THREAT-MODEL.md) 與 [AGENTS.md](../../AGENTS.md) 進行的檢視與精簡清理流程。

## 需求與開發規範

- Go `1.27.4` 或更新版本；支援 Windows（DPAPI 與 `Local State`）、macOS（透過 `/usr/bin/security` 讀取 `Grok Bot Safe Storage`）與 Linux（`v10` `basic_text` 或 `v11` `secret-tool` Secret Service），須在已登入 Grok Bot 桌面版的同一作業系統帳戶下執行。
- 非 Windows 平台的系統代理伺服器查詢目前為佔位實作；請透過 `HTTP(S)_PROXY`、`ALL_PROXY` 或 `config.toml` 設定代理伺服器。
- 可見文案規範、測試規範與提交前檢查項目記載於 [AGENTS.md](../../AGENTS.md)。

## 授權條款與免責聲明

- 本專案採用 [MIT 授權條款](../../LICENSE) 釋出。
- `grokbot-cli` 為獨立的非官方 CLI 用戶端，與 xAI、Grok Bot 或 Cursor 無關，亦未獲得其背書或贊助。
- 本儲存庫中提及的 `Grok Bot`、`xAI`、`Cursor` 及其他產品或服務名稱，皆為其各自所有者的商標。自 Grok Bot 桌面版應用程式對應保留的核准卡片文字（`internal/i18n/locales/` 中的 `asar_*` 項目）僅供顯示相容用途，其權利仍歸原所有者所有，不適用 MIT 授權條款。
- 本工具仰賴本機的 Grok Bot 桌面版工作階段檔案與內部通訊協定，這些內容可能隨時變更而不另行通知。本工具依現狀提供，不附帶任何擔保；使用者須自行評估上游服務條款與相容性風險。
