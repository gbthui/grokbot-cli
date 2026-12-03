[English](../../README.md) | **简体中文** | [All languages](INDEX.md)

# grokbot-cli

复用本机 Grok Bot 桌面端登录会话的 Go 命令行客户端。

## 概述

`grokbot` 直接读取本机已登录的 Grok Bot 桌面端凭据，用于通过命令行管理云端 bot 会话、收发消息、上传附件、等待回复、处理待确认的选项或授权卡片，以及调用后端 Connect RPC 和沙盒网关接口。

任务在 Grok Bot 提供的持久化 Debian 13 云主机上运行。设计原则见 [DESIGN.md](../../DESIGN.md)，安全与信任边界见 [THREAT-MODEL.md](../../THREAT-MODEL.md)。

## 快速开始

在已登录 Grok Bot 桌面端的环境中编译并安装（以下以 Windows PowerShell 为例，macOS / Linux 去掉 `.exe` 后缀即可）：

```powershell
go build -o bin/grokbot.exe .
# 或安装到 $GOPATH/bin
go install .
```

检查登录会话与代理配置，再创建一个临时 bot 发送消息并等待结果：

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "临时检查任务"
grokbot send --agent TmpCheck --wait --timeout 180 "确认当前云端工作目录并输出结果"
grokbot delete --agent TmpCheck
```

默认 `release` 构建使用 `warn` 级别，仅在回退备用路径、消息内容缺失、写回失败、附件 403 回退分块或等待超时/出错时向 `stderr` 输出警告。如需编译默认开启 `debug` 日志的版本：

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## 命令一览

| 分类 | 命令 | 用途 |
| --- | --- | --- |
| 账号与配置 | `grokbot whoami` | 查看登录账号、团队 ID 与访问令牌到期时间（不唤醒云端主机）。 |
| | `grokbot config [init [--force] \| path]` | 查看生效配置、界面语言、日志设置与代理结果、生成默认配置文件或输出配置路径。 |
| 主机状态 | `grokbot box` | 唤醒默认云端主机并查看网关主机名、运行状态与集群信息。 |
| | `grokbot health` | 检查网关 `/health`（会唤醒云端主机，异常时退出码为 `1`）。 |
| 会话管理 | `grokbot agents`（别名 `list`） | 列出当前账号下全部单个 bot（`*` 标记桌面端上次选中的会话）。 |
| | `grokbot create <名称> [描述]`（别名 `new`） | 创建新的 bot（按后端能力优先创建 Temporal 会话）。 |
| | `grokbot delete --agent <名称或ID>` | 删除指定 bot（Temporal 会话清理后端记录，沙盒会话同时清理后端与网关记录）。 |
| 消息与等待 | `grokbot send [--agent <名称或ID>] [--attach <路径>]... [--reply-to <条目ID> [--quote <引用>]] [--wait] [--timeout <秒>] [<消息>]` | 发送消息或本地附件；加 `--from <发送方bot>` 时转为跨 bot 发消息（不支持附件与 `--quote`）。 |
| | `grokbot agent-send --from <发送方bot> --to <接收方bot> [--reply-to <条目ID>] [--wait] [--timeout <秒>] <消息>` | 在两个 bot 之间直接发送消息。 |
| | `grokbot wait [--agent <名称或ID>] [--nonce <nonce>] [--timeout <秒>]` | 等待指定 `nonce` 或最近一条用户消息的回复。 |
| | `grokbot tail [--agent <名称或ID>] [--limit <条数>]` | 查看最近的消息记录（默认 `20` 条）。 |
| | `grokbot stop [--agent <名称或ID>]` | 中断目标 bot 当前正在运行的轮次。 |
| 交互确认 | `grokbot pending [--agent <名称或ID>]` | 查看当前待处理的选项确认或授权请求卡片。 |
| | `grokbot reply [--agent <名称或ID>] [--entry <条目ID>] [--wait] [--timeout <秒>] <选项或文本>` | 回复待处理的选项确认卡片（支持序号、选项文本或自定义文本）。 |
| | `grokbot allow [--agent <名称或ID>] [--entry <条目ID>] [--always] [--wait] [--timeout <秒>]` | 允许待处理的本地工具授权或执行确认（默认仅允许本次，加 `--always` 长期允许同类操作）。 |
| | `grokbot deny [--agent <名称或ID>] [--entry <条目ID>] [--wait] [--timeout <秒>]` | 拒绝待处理的授权请求。 |
| 原始调用 | `grokbot call [--backend] <命令> [--body <JSON>] [--unsafe]` | 调用沙盒网关命令或后端 `GrokBotService` 方法（高风险与写操作需加 `--unsafe`）。 |

所有命令均支持全局选项 `--config <路径>`、`--proxy <代理>`、`--lang <语言>`、`--debug`、`--log-level <silent|warn|debug>` 和 `--json`，选项与位置参数顺序不限；消息文本以 `-` 开头时可用 `--` 分隔。`--agent` 支持简写 `-a`；未指定时，仅当桌面端上次选中的会话仍在列表中或账号下只有 1 个 bot 时才会自动选用，否则直接报错。

## 界面语言与国际化

命令帮助文本、正常输出、与桌面端一致的待处理卡片标题与摘要、报错信息、用户侧轮次提示及 `config init` 生成的配置注释均支持 32 种语言：`en`、`zh-CN`、`zh-TW`、`bn`、`cs`、`da`、`de`、`el`、`es`、`fi`、`fr`、`hi`、`hu`、`it`、`ja`、`ko`、`mr`、`nb`、`nl`、`pl`、`pt`、`pt-PT`、`ru`、`sl`、`sv`、`ta`、`te`、`th`、`tr`、`uk`、`ur`、`vi`。

语言选择按以下优先级生效：

1. 命令行参数 `--lang <语言>`
2. 环境变量 `GROKBOT_LANG`
3. 配置文件 `config.toml` 中的 `lang`
4. 系统语言检测（各平台均按 `LC_ALL`、`LANGUAGE`、`LC_MESSAGES`、`LANG` 顺序读取 POSIX 环境变量；Windows 在未设置 `LC_ALL=C`/`POSIX` 时还会读取 `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName`）
5. 默认回退到英文 `"en"`

说明：
- 在 `--lang`、`GROKBOT_LANG` 或 `config.toml` 中设为 `"auto"` 时，跳过后续显式配置并按系统语言自动选择，未在支持列表内则回退为 `"en"`。
- 在 `--lang`、`GROKBOT_LANG` 或 `config.toml` 中传入不受支持的语言标签时，CLI 会直接报错退出，不会静默回退。
- 来自 Grok Bot 桌面端的审批摘要与待处理卡片文案在每种语言下均与桌面端保持一致。
- 运行时只按需加载英文基准文案和当前生效语言对应的词条文件；执行 `grokbot config --json` 时可在 `"language"` 字段查看当前生效语言与来源。
- `--json` 的字段名与机器状态标识不受显示语言影响；`pending --json` 中的 `.cards[].detail` 和报错文本等人类可读摘要会使用当前生效的显示语言。

## 代理与配置

执行 `grokbot config init` 会在 `~/.grokbot/config.toml` 生成带当前语言注释的默认配置（参考模板见 [config.example.toml](../../config.example.toml) 与 [config.example.zh-CN.toml](../../config.example.zh-CN.toml)）。配置文件按 `--config` → 环境变量 `GROKBOT_CONFIG` → `~/.grokbot/config.toml` → 可执行文件同目录 `grokbot.toml` 顺序查找，包含未知配置项时会直接报错。

`[proxy]` 支持 `auto`（默认）、`fixed`、`system`、`env`、`direct` 五种模式，并可通过 `proxy.backend` 和 `proxy.gateway` 分别为后端（`api2.cursor.sh`）和网关（`EnsureSandBox` 返回地址）指定不同代理。默认 `auto` 模式依次检查 `proxy.url`、环境变量 `HTTP(S)_PROXY`/`ALL_PROXY`、Windows 系统代理与本机常见代理端口（`7890`、`7897`、`10809`、`10808`），均未命中时直连；单次调用可用 `--proxy` 临时覆盖。

## 异步等待与交互卡片

耗时较长的任务可以先执行不带 `--wait` 的 `grokbot send --json` 异步发送，拿到 `clientNonce` 后再按需要或放到后台执行 `grokbot wait --nonce <clientNonce>` 获取结果：

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "请运行测试并将报告写入 /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` 默认为 `180` 秒，限制单次命令的总耗时。本地等待超时或关闭本地进程只会断开事件流连接，不会中断云端运行，后续可用同一 `--nonce` 再次执行 `grokbot wait` 继续获取结果；只有 `grokbot stop` 会中止远端运行。只有在后续步骤必须立刻拿到结果时，才使用 `--wait` 同步等待。

等待返回 `state: "needs-you"` 时，先运行 `grokbot pending --agent <名称或ID>` 查看待处理卡片：选项确认用 `reply`，本地命令授权和执行确认用 `allow` 或 `deny`；密钥表单、会议确认等桌面端专属卡片需在 Grok Bot 桌面端处理。

## 输出、日志与退出码

正常输出与 JSON 结果写入 `stdout`，用户提示、警告、错误与调试日志写入 `stderr`。

- 默认 `release` 构建使用 `warn` 级别，仅在回退备用路径、消息内容缺失、写回失败、附件 403 回退分块或等待超时/出错时输出警告；传入 `--debug` 或 `--log-level debug` 可查看请求与事件流详情。启用 `--json`、`GROKBOT_DEBUG=json` 或 `GROKBOT_LOG_FORMAT=json` 时，`stderr` 日志使用 JSONL 格式。
- 面向用户的等待提示和报错随当前界面语言变化；底层的 `warn` 与 `debug` 诊断日志固定使用简洁的英文技术短句，不随界面语言切换，以保持日志可检索且避免额外的格式解析开销。

退出码定义：

- `0`：命令成功，或等待结果 `state` 为 `done` / `needs-you`（脚本需检查 JSON 中的 `state` 区分完成与待确认）。
- `1`：参数错误、认证或网络失败、`health` 异常，或等待结果 `state` 为 `timeout` / `error`。
- `130`：本地收到 `Ctrl-C` 或 `SIGTERM` 中断信号。

## 配套 Skill

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md)：供 AI 助手调用 `grokbot` 的公版说明，附带 [CLI 与 RPC 参考](../../skills/grokbot/references/cli-and-rpc-reference.md) 及 [多 bot 协作与文件读取模式](../../skills/grokbot/references/collaboration-and-artifact-patterns.md)。
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md)：检查目标代码仓库并生成项目本地的 `.agents/grokbot.md` 使用说明。
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md)：本仓库的修改与验证步骤，涵盖上游行为核对、编码测试、本地与云端验证、构建安装及文档同步。
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md)：结合 [DESIGN.md](../../DESIGN.md)、[THREAT-MODEL.md](../../THREAT-MODEL.md) 与 [AGENTS.md](../../AGENTS.md) 检查本仓库可精简的代码与测试，或修改选定的条目。

## 运行要求与开发规范

- Go `1.27.4` 及以上；支持 Windows（DPAPI 与 `Local State`）、macOS（`/usr/bin/security` 读取钥匙串 `Grok Bot Safe Storage`）与 Linux（`v10` `basic_text` 直接解密，`v11` 通过 `secret-tool` 读取 Secret Service），需使用登录 Grok Bot 桌面端的同一系统账户运行。
- 非 Windows 平台的系统代理读取仍为占位实现，可通过 `HTTP(S)_PROXY`、`ALL_PROXY` 或 `config.toml` 配置代理。
- 可见文本、测试规范与提交前校验见 [AGENTS.md](../../AGENTS.md)。

## 许可证与免责声明

- 本项目基于 [MIT 许可证](../../LICENSE) 发布。
- `grokbot-cli` 是独立的非官方 CLI 客户端，与 xAI、Grok Bot 或 Cursor 无隶属、背书或赞助关系。
- 本仓库中提及的 `Grok Bot`、`xAI`、`Cursor` 及其他产品或服务名称均为各自权利人的商标。`internal/i18n/locales/` 中镜像自 Grok Bot 桌面端的审批卡片文案（`asar_*` 词条）仅用于界面显示兼容，其权利仍归原权利人所有，不在本项目 MIT 许可证授权范围内。
- 本工具依赖本地 Grok Bot 桌面端会话文件及内部协议，上游接口可能随时变更。本软件按现状提供，不附带任何担保；使用本工具涉及的上游服务条款与兼容性风险由使用者自行评估和承担。
