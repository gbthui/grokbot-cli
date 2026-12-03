[English](../../README.md) | **日本語** | [All languages](INDEX.md)

# grokbot-cli

サインイン済みのローカル Grok Bot デスクトップセッションを再利用する Go 製 CLI クライアント。

## 概要

`grokbot` はサインイン済みのローカル Grok Bot デスクトップ環境から認証情報を読み取り、ターミナルからクラウド bot セッションを管理します。bot の一覧表示、セッションの作成・削除、添付ファイル付きメッセージの送信、返信の非同期待機、選択肢や承認カードの確認と処理、バックエンド Connect RPC やサンドボックスゲートウェイエンドポイントの呼び出しを行えます。

タスクは Grok Bot が提供する永続的な Debian 13 クラウドホスト上で実行されます。アーキテクチャの境界については [DESIGN.md](../../DESIGN.md)、セキュリティモデルについては [THREAT-MODEL.md](../../THREAT-MODEL.md) を参照してください。

## クイックスタート

Grok Bot デスクトップアプリにサインイン済みのマシンでビルドしてインストールします：

```powershell
go build -o bin/grokbot.exe .
# または $GOPATH/bin にインストール
go install .
```

セッションとプロキシ設定を確認したうえで、一時的な bot を作成してタスクを送信し、完了後に削除します：

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "一時確認"
grokbot send --agent TmpCheck --wait --timeout 180 "現在のクラウドワークスペースディレクトリを確認して結果を報告してください"
grokbot delete --agent TmpCheck
```

デフォルトの `release` ビルドでは `warn` ログレベルが使用され、フォールバック経路、内容欠損、トークン書き戻し失敗、HTTP 403 アップロードフォールバック、または待機タイムアウト／エラーの場合にのみ `stderr` へ警告を出力します。デフォルトで `debug` ログを有効にしたバイナリをビルドするには次のように実行します：

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## コマンド

| カテゴリ | コマンド | 説明 |
| --- | --- | --- |
| アカウントと設定 | `grokbot whoami` | サインイン中のメールアドレス、チーム ID、アクセストークン有効期限を表示します（クラウドホストは起動しません）。 |
| | `grokbot config [init [--force] \| path]` | 有効な設定、表示言語、ログ設定、解決済みプロキシを表示します。また、デフォルト設定ファイルの生成やパス出力も行います。 |
| ホスト状態 | `grokbot box` | デフォルトのクラウドホストを起動し、ゲートウェイのホスト名、実行状態、クラスター情報を確認します。 |
| | `grokbot health` | ゲートウェイの `/health` を確認します（クラウドホストを起動します。異常時は終了コード `1` で終了します）。 |
| セッション | `grokbot agents`（エイリアス `list`） | 現在のアカウント上のすべての個別 bot を一覧表示します（`*` はデスクトップアプリで最後に選択されたセッションを示します）。 |
| | `grokbot create <名前> [説明]`（エイリアス `new`） | 新しい bot を作成します（バックエンド機能が対応している場合は Temporal セッションを優先します）。 |
| | `grokbot delete --agent <名前またはID>` | 指定した bot を削除します（Temporal セッションはバックエンドレコードのみ、box セッションはバックエンドとゲートウェイ双方のレコードを削除します）。 |
| メッセージと待機 | `grokbot send [--agent <名前またはID>] [--attach <ファイルパス>]... [--reply-to <エントリID> [--quote <引用>]] [--wait] [--timeout <秒>] [<メッセージ>]` | メッセージまたはローカルの添付ファイルを送信します。bot 間で送信する場合は `--from <送信元bot>`（および `--to <送信先bot>`）を追加します（bot 間送信では `--attach` と `--quote` は非対応です）。 |
| | `grokbot agent-send --from <送信元bot> --to <送信先bot> [--reply-to <エントリID>] [--wait] [--timeout <秒>] <メッセージ>` | ある bot から別の bot へ直接メッセージを送信します。 |
| | `grokbot wait [--agent <名前またはID>] [--nonce <nonce>] [--timeout <秒>]` | `<nonce>` または直近のユーザーメッセージに対応する返信を待機します。 |
| | `grokbot tail [--agent <名前またはID>] [--limit <件数>]` | 最近のトランスクリプト項目を表示します（デフォルト `20`）。 |
| | `grokbot stop [--agent <名前またはID>]` | 対象 bot で現在実行中のターンを中断します。 |
| 承認とウィジェット | `grokbot pending [--agent <名前またはID>]` | 保留中の選択肢ウィジェットまたは承認カードを一覧表示します。 |
| | `grokbot reply [--agent <名前またはID>] [--entry <エントリID>] [--wait] [--timeout <秒>] <選択肢またはテキスト>` | 保留中の選択肢ウィジェットに応答します（1 始まりの番号、ラベル、または許可されている場合はカスタムテキストを指定）。 |
| | `grokbot allow [--agent <名前またはID>] [--entry <エントリID>] [--always] [--wait] [--timeout <秒>]` | 保留中のローカルツール権限カードまたは自動レビューカードを承認します（デフォルトは今回のみ許可、`--always` で同様の操作を恒久的に許可）。 |
| | `grokbot deny [--agent <名前またはID>] [--entry <エントリID>] [--wait] [--timeout <秒>]` | 保留中の承認リクエストを拒否します。 |
| 直接呼び出し | `grokbot call [--backend] <コマンド> [--body <JSON>] [--unsafe]` | サンドボックスゲートウェイコマンドまたはバックエンドの `GrokBotService` RPC を呼び出します（書き込みや高リスクメソッドには `--unsafe` が必要です）。 |

すべてのコマンドでグローバルフラグ `--config <パス>`、`--proxy <プロキシ>`、`--lang <言語>`、`--debug`、`--log-level <silent|warn|debug>`、`--json` を位置引数に対する任意の位置で指定できます。`-` で始まるメッセージの前には `--` を使用してください。`--agent` は `-a` に省略可能です。省略された場合、CLI はデスクトップアプリで最後に選択された bot（または bot が 1 つしか存在しない場合はその bot）を選択します。それ以外の場合は推測せずエラー終了します。

## 表示言語（i18n）

CLI のヘルプ、出力テキスト、デスクトップからミラーリングされる承認カードのタイトルと要約、エラーメッセージ、および `config init` のコメントは 32 言語に対応しています：`en`、`zh-CN`、`zh-TW`、`bn`、`cs`、`da`、`de`、`el`、`es`、`fi`、`fr`、`hi`、`hu`、`it`、`ja`、`ko`、`mr`、`nb`、`nl`、`pl`、`pt`、`pt-PT`、`ru`、`sl`、`sv`、`ta`、`te`、`th`、`tr`、`uk`、`ur`、`vi`。

言語解決の優先順位：

1. `--lang <言語>`
2. `GROKBOT_LANG` 環境変数
3. `config.toml` 内の `lang` フィールド
4. OS の表示言語（すべてのプラットフォームで POSIX ロケール環境変数 `LC_ALL`、`LANGUAGE`、`LC_MESSAGES`、`LANG` を確認します。Windows では `LC_ALL=C` または `POSIX` で上書きされていない限り、`GetUserPreferredUILanguages` / `GetUserDefaultLocaleName` も照会します）
5. `en` へのフォールバック

注記：
- `--lang`、`GROKBOT_LANG`、または `config.toml` に `"auto"` を指定すると、それ以降の明示的な上書き指定をスキップして OS 検出にフォールバックします（OS のロケールが対応 32 言語に含まれない場合は `en` にフォールバックします）。
- `--lang`、`GROKBOT_LANG`、または `config.toml` に無効な言語値が明示的に指定された場合、暗黙的にフォールバックせず直ちにエラーを返します。
- Grok Bot デスクトップからミラーリングされる承認カードの文言は、各言語でデスクトップ側の文字列と一字一句一致します。
- 実行時には `en` と有効な言語のカタログのみが読み込まれます。`grokbot config --json` は有効な言語と取得元を `"language"` フィールドに出力します。
- `--json` のフィールド名と機械向けトークンは言語によって変化しませんが、`pending --json` の `.cards[].detail` やエラー文字列などの人間が読む要約フィールドには現在の表示言語が使われます。

## プロキシと設定

`grokbot config init` は、現在の表示言語のコメント付きで `~/.grokbot/config.toml` を作成します（[config.example.toml](../../config.example.toml) および [config.example.zh-CN.toml](../../config.example.zh-CN.toml) を参照）。設定ファイルは `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> 実行ファイルと同じディレクトリの `grokbot.toml` の順に探索されます。不明な TOML キーが含まれる場合は直ちに検証エラーになります。

`[proxy]` は `auto`（デフォルト）、`fixed`、`system`、`env`、`direct` に対応し、`proxy.backend`（`api2.cursor.sh`）と `proxy.gateway`（`EnsureSandBox` が返すサンドボックスゲートウェイ）によって対象別の個別指定も可能です。デフォルトの `auto` モードは `proxy.url`、続いて `HTTP(S)_PROXY` / `ALL_PROXY`、次に Windows システムプロキシを確認し、最後に一般的なローカルプロキシポート（`7890`、`7897`、`10809`、`10808`）を探索して、いずれも利用できない場合は直接接続にフォールバックします。コマンド単位で上書きするには `--proxy` を使用してください。

## 非同期待機とインタラクティブカード

時間のかかるタスクは `--wait` を付けずに `--json` で非同期送信して `clientNonce` を取得し、後からまたはバックグラウンドで `grokbot wait --nonce <clientNonce>` を実行してください：

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "テストを実行し、レポートを /tmp/check/report.json に書き出してください"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` のデフォルトは `180` 秒で、コマンド全体の実行時間の上限となります。ローカルでのタイムアウトやローカル CLI プロセスの終了はイベントストリームを閉じるだけであり、リモート実行を中断しません。`grokbot wait --nonce <clientNonce>` で待機を再開できます。リモート実行をキャンセルするのは `grokbot stop` のみです。

待機結果が `state: "needs-you"` を返した場合は、`grokbot pending --agent <名前またはID>` で保留項目を確認してください。ウィジェットには `reply`、ローカルツールおよび自動レビューカードには `allow` / `deny` を使用します。シークレット入力フォーム、認証情報プロンプト、会議参加同意カードは Grok Bot デスクトップアプリで処理します。

## 出力、ログ、および終了コード

通常出力と `--json` の結果は `stdout` に出力されます。ローカライズされたユーザー向けの待機通知とエラーは `stderr` に出力され、診断ログ（`obsWarn` / `obsDebug`）も技術的な英語のまま `stderr` に出力されます。

- `release` ビルドのデフォルトは `warn` です（フォールバック経路、内容欠損、認証情報書き戻し失敗、HTTP 403 アップロードフォールバック、待機タイムアウト／エラーの場合にのみ警告を出力します）。
- リクエストおよびイベントストリームのログを出力するには `--debug` または `--log-level debug` を指定してください。`--json`、`GROKBOT_DEBUG=json`、または `GROKBOT_LOG_FORMAT=json` と組み合わせると、`stderr` に JSONL レコードが出力されます。
- 診断ログメッセージ（`obsDebug`、`obsWarn`）は検索性を維持し実行時のテンプレート処理負荷を避けるため、すべての言語設定において平易な技術英語のまま維持されます。

終了コード：
- `0`：コマンドが成功したか、待機が `state` `"done"` または `"needs-you"` で終了しました（スクリプトは JSON 出力の `"state"` を確認する必要があります）。
- `1`：引数または設定エラー、認証またはネットワーク失敗、`/health` 異常、または待機が `state` `"timeout"` または `"error"` で終了しました。
- `130`：`Ctrl-C` または `SIGTERM` によりローカルで中断されました。

## コンパニオンスキル

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md)：AI アシスタントが `grokbot` を呼び出すための汎用スキル。[cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) および [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md) が付属します。
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md)：対象リポジトリを調査してリポジトリローカルの `.agents/grokbot.md` を生成します。
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md)：このリポジトリ向けのエンドツーエンドの変更および検証チェックリスト。
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md)：[DESIGN.md](../../DESIGN.md)、[THREAT-MODEL.md](../../THREAT-MODEL.md)、および [AGENTS.md](../../AGENTS.md) に沿った調査および整理ワークフロー。

## 動作要件と規約

- Go `1.27.4` 以降。Windows（DPAPI および `Local State`）、macOS（`/usr/bin/security` 経由で `Grok Bot Safe Storage` を読み取り）、Linux（`v10` `basic_text` または `v11` `secret-tool` Secret Service）に対応し、Grok Bot デスクトップにサインインしているのと同じ OS アカウントで実行します。
- Windows 以外のプラットフォームでのシステムプロキシ参照は現在スタブ実装です。`HTTP(S)_PROXY`、`ALL_PROXY`、または `config.toml` でプロキシを設定してください。
- 表示テキストの規約、テスト規約、コミット前チェックは [AGENTS.md](../../AGENTS.md) に記載されています。

## ライセンスと免責事項

- このプロジェクトは [MIT ライセンス](../../LICENSE) の下で公開されています。
- `grokbot-cli` は独立した非公式 CLI クライアントであり、xAI、Grok Bot、または Cursor との提携、推奨、後援関係はありません。
- `Grok Bot`、`xAI`、`Cursor`、およびこのリポジトリで言及されているその他の製品名やサービス名は、それぞれの所有者の商標です。Grok Bot デスクトップアプリからミラーリングされた承認カードの文言（`internal/i18n/locales/` 内の `asar_*` エントリ）は表示互換性のためにのみ保持されており、それぞれの権利者に帰属し、MIT ライセンスの対象外です。
- このツールは、予告なく変更される可能性があるローカルの Grok Bot デスクトップセッションファイルおよび内部プロトコルに依存しています。無保証の現状有姿で提供されており、アップストリームの利用規約や互換性リスクの評価は利用者の責任となります。
