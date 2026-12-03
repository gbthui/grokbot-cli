[English](../../README.md) | **한국어** | [All languages](INDEX.md)

# grokbot-cli

로그인된 로컬 Grok Bot 데스크톱 세션을 재사용하는 Go CLI 클라이언트입니다.

## 개요

`grokbot`은 로그인된 Grok Bot 데스크톱 설치 환경에서 로컬 자격 증명을 읽어 터미널에서 클라우드 bot 세션을 관리할 수 있도록 합니다. bot 목록 조회, 세션 생성 및 삭제, 첨부 파일이 포함된 메시지 전송, 응답 비동기 대기, 옵션 또는 승인 카드 확인 및 처리, 백엔드 Connect RPC 또는 샌드박스 게이트웨이 엔드포인트 호출을 지원합니다.

작업은 Grok Bot이 제공하는 영구 Debian 13 클라우드 호스트에서 실행됩니다. 아키텍처 경계는 [DESIGN.md](../../DESIGN.md), 보안 모델은 [THREAT-MODEL.md](../../THREAT-MODEL.md)를 참조하세요.

## 빠른 시작

Grok Bot 데스크톱 앱에 로그인된 머신에서 빌드 및 설치합니다:

```powershell
go build -o bin/grokbot.exe .
# 또는 $GOPATH/bin에 설치
go install .
```

세션과 프록시 설정을 확인한 뒤 임시 bot을 생성해 작업을 보내고 완료 후 삭제합니다:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "임시 확인"
grokbot send --agent TmpCheck --wait --timeout 180 "현재 클라우드 작업 디렉터리를 확인하고 결과를 보고하세요"
grokbot delete --agent TmpCheck
```

기본 `release` 빌드는 `warn` 로그 레벨을 사용하며, 폴백 경로, 내용 누락, 토큰 다시 쓰기 실패, HTTP 403 업로드 폴백 또는 대기 시간 초과/오류 시에만 `stderr`로 경고를 출력합니다. 기본값이 `debug` 로깅인 바이너리를 빌드하려면 다음을 실행하세요:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## 명령어

| 분류 | 명령어 | 설명 |
| --- | --- | --- |
| 계정 및 설정 | `grokbot whoami` | 로그인된 이메일, 팀 ID, 액세스 토큰 만료 시각을 표시합니다(클라우드 호스트를 깨우지 않음). |
| | `grokbot config [init [--force] \| path]` | 현재 적용된 설정, 표시 언어, 로그 설정, 확인된 프록시를 표시하거나 기본 설정 파일을 생성 또는 경로를 출력합니다. |
| 호스트 상태 | `grokbot box` | 기본 클라우드 호스트를 깨우고 게이트웨이 호스트 이름, 실행 상태, 클러스터 정보를 확인합니다. |
| | `grokbot health` | 게이트웨이 `/health`를 확인합니다(클라우드 호스트를 깨우며 비정상일 경우 종료 코드 `1`로 종료). |
| 세션 | `grokbot agents` (별칭 `list`) | 현재 계정의 모든 개별 bot을 나열합니다(`*`는 데스크톱 앱에서 마지막으로 선택한 세션을 표시). |
| | `grokbot create <이름> [설명]` (별칭 `new`) | 새 bot을 생성합니다(백엔드 기능이 지원하는 경우 Temporal 세션을 우선 사용). |
| | `grokbot delete --agent <이름-또는-ID>` | 지정한 bot을 삭제합니다(Temporal 세션은 백엔드 레코드만 제거하고, box 세션은 백엔드와 게이트웨이 레코드를 모두 제거). |
| 메시지 및 대기 | `grokbot send [--agent <이름-또는-ID>] [--attach <파일-경로>]... [--reply-to <항목-ID> [--quote <인용>]] [--wait] [--timeout <초>] [<메시지>]` | 메시지나 로컬 첨부 파일을 보냅니다. bot 간 전송 시 `--from <보내는-bot>`(및 `--to <받는-bot>`)을 추가합니다(bot 간 전송에서는 `--attach`와 `--quote` 미지원). |
| | `grokbot agent-send --from <보내는-bot> --to <받는-bot> [--reply-to <항목-ID>] [--wait] [--timeout <초>] <메시지>` | 한 bot에서 다른 bot으로 직접 메시지를 보냅니다. |
| | `grokbot wait [--agent <이름-또는-ID>] [--nonce <nonce>] [--timeout <초>]` | `<nonce>` 또는 가장 최근 사용자 메시지에 해당하는 응답을 기다립니다. |
| | `grokbot tail [--agent <이름-또는-ID>] [--limit <개수>]` | 최근 대화 기록 항목을 표시합니다(기본값 `20`). |
| | `grokbot stop [--agent <이름-또는-ID>]` | 대상 bot에서 현재 실행 중인 턴을 중단합니다. |
| 승인 및 위젯 | `grokbot pending [--agent <이름-또는-ID>]` | 대기 중인 옵션 위젯이나 승인 카드를 나열합니다. |
| | `grokbot reply [--agent <이름-또는-ID>] [--entry <항목-ID>] [--wait] [--timeout <초>] <옵션-또는-텍스트>` | 대기 중인 옵션 위젯에 응답합니다(1부터 시작하는 번호, 레이블 또는 허용된 경우 사용자 지정 텍스트 사용). |
| | `grokbot allow [--agent <이름-또는-ID>] [--entry <항목-ID>] [--always] [--wait] [--timeout <초>]` | 대기 중인 로컬 도구 권한 또는 자동 검토 카드를 승인합니다(기본값은 일회성 허용, `--always`는 유사 작업을 영구적으로 허용). |
| | `grokbot deny [--agent <이름-또는-ID>] [--entry <항목-ID>] [--wait] [--timeout <초>]` | 대기 중인 승인 요청을 거부합니다. |
| 직접 호출 | `grokbot call [--backend] <명령> [--body <JSON>] [--unsafe]` | 샌드박스 게이트웨이 명령 또는 백엔드 `GrokBotService` RPC를 호출합니다(쓰기 및 고위험 메서드에는 `--unsafe` 필요). |

모든 명령은 위치 인수와 무관한 임의 위치에서 전역 플래그 `--config <경로>`, `--proxy <프록시>`, `--lang <언어>`, `--debug`, `--log-level <silent|warn|debug>`, `--json`을 받습니다. `-`로 시작하는 메시지 앞에는 `--`를 사용하세요. `--agent`는 `-a`로 줄여 쓸 수 있습니다. 생략하면 CLI가 데스크톱 앱에서 마지막으로 선택한 bot(또는 bot이 하나만 있는 경우 해당 bot)을 선택하며, 그렇지 않으면 추측하지 않고 오류로 종료합니다.

## 표시 언어(i18n)

CLI 도움말, 출력 텍스트, 데스크톱에서 미러링된 승인 카드 제목 및 요약, 오류 메시지, `config init` 주석은 32개 언어를 지원합니다: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

언어 결정 우선순위:

1. `--lang <언어>`
2. `GROKBOT_LANG` 환경 변수
3. `config.toml`의 `lang` 필드
4. OS 표시 언어(모든 플랫폼에서 POSIX 로캘 환경 변수 `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG`을 확인하며, Windows에서는 `LC_ALL=C` 또는 `POSIX`로 재정의되지 않은 경우 `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName`도 조회)
5. `en`으로 폴백

참고:
- `--lang`, `GROKBOT_LANG` 또는 `config.toml`에 `"auto"`를 전달하면 나머지 명시적 재정의를 건너뛰고 OS 감지로 폴백합니다(OS 로캘이 지원되는 32개 언어에 없으면 `en`으로 폴백).
- `--lang`, `GROKBOT_LANG` 또는 `config.toml`에 잘못된 언어 값을 명시적으로 지정하면 조용히 폴백하지 않고 즉시 오류를 반환합니다.
- Grok Bot 데스크톱에서 미러링된 승인 카드 문구는 각 언어의 데스크톱 문자열과 정확히 일치합니다.
- 런타임에는 `en`과 활성 언어 카탈로그만 로드되며, `grokbot config --json`은 `"language"` 항목에 활성 언어와 출처를 보고합니다.
- `--json` 필드 이름과 머신 토큰은 언어에 따라 변하지 않지만, `pending --json`의 `.cards[].detail` 및 오류 문자열과 같은 사람이 읽는 요약 필드에는 활성 표시 언어가 사용됩니다.

## 프록시 및 설정

`grokbot config init`은 현재 표시 언어의 주석이 포함된 `~/.grokbot/config.toml`을 생성합니다([config.example.toml](../../config.example.toml) 및 [config.example.zh-CN.toml](../../config.example.zh-CN.toml) 참조). 설정 파일은 `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> 실행 파일 옆의 `grokbot.toml` 순서로 검색합니다. 알 수 없는 TOML 키가 있으면 검증이 즉시 실패합니다.

`[proxy]`는 `auto`(기본값), `fixed`, `system`, `env`, `direct`를 지원하며, `proxy.backend`(`api2.cursor.sh`) 및 `proxy.gateway`(`EnsureSandBox`가 반환한 샌드박스 게이트웨이)를 통해 대상별 개별 재정의도 가능합니다. 기본 `auto` 모드는 `proxy.url`, 이어서 `HTTP(S)_PROXY` / `ALL_PROXY`, 그다음 Windows 시스템 프록시를 확인하고, 마지막으로 일반적인 로컬 프록시 포트(`7890`, `7897`, `10809`, `10808`)를 탐색한 뒤 사용 가능한 프록시가 없으면 직접 연결로 폴백합니다. 단일 명령에서 재정의하려면 `--proxy`를 사용하세요.

## 비동기 대기 및 대화형 카드

시간이 오래 걸리는 작업은 `--wait` 없이 `--json`으로 비동기 전송해 `clientNonce`를 받은 뒤, 나중에 또는 백그라운드에서 `grokbot wait --nonce <clientNonce>`를 실행하세요:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "테스트를 실행하고 보고서를 /tmp/check/report.json에 작성하세요"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout`의 기본값은 `180`초이며 전체 명령 실행 시간을 제한합니다. 로컬 시간 초과나 로컬 CLI 프로세스 종료는 이벤트 스트림만 닫을 뿐 원격 실행을 중단하지 않으므로 `grokbot wait --nonce <clientNonce>`로 대기를 재개할 수 있습니다. 원격 실행을 취소하는 명령은 `grokbot stop`뿐입니다.

대기가 `state: "needs-you"`를 반환하면 `grokbot pending --agent <이름-또는-ID>`로 대기 중인 항목을 확인하세요. 위젯에는 `reply`, 로컬 도구 및 자동 검토 카드에는 `allow` / `deny`를 사용하며, 시크릿 양식, 자격 증명 프롬프트, 회의 동의 카드는 Grok Bot 데스크톱 앱에서 처리합니다.

## 출력, 로깅 및 종료 코드

일반 출력과 `--json` 결과는 `stdout`으로 출력됩니다. 현지화된 사용자용 대기 알림 및 오류는 `stderr`로 출력되며, 진단 로그(`obsWarn` / `obsDebug`) 역시 간결한 기술 영어로 `stderr`에 출력됩니다.

- `release` 빌드의 기본값은 `warn`입니다(폴백 경로, 내용 누락, 자격 증명 다시 쓰기 실패, HTTP 403 업로드 폴백 및 대기 시간 초과/오류에 대해서만 경고를 출력함).
- 요청 및 이벤트 스트림 로그를 보려면 `--debug` 또는 `--log-level debug`를 전달하세요. `--json`, `GROKBOT_DEBUG=json` 또는 `GROKBOT_LOG_FORMAT=json`과 함께 사용하면 `stderr`에 JSONL 레코드를 기록합니다.
- 진단 로그 메시지(`obsDebug`, `obsWarn`)는 로그 검색 가능성을 유지하고 런타임 템플릿 부하를 없애기 위해 모든 언어에서 간결한 기술 영어로 유지됩니다.

종료 코드:
- `0`: 명령이 성공했거나 대기가 `state` `"done"` 또는 `"needs-you"`로 종료됨(스크립트는 JSON 출력의 `"state"`를 확인해야 함).
- `1`: 인수/설정 오류, 인증 또는 네트워크 실패, `/health` 비정상 또는 대기가 `state` `"timeout"` 또는 `"error"`로 종료됨.
- `130`: `Ctrl-C` 또는 `SIGTERM`에 의해 로컬에서 중단됨.

## 도우미 스킬

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): AI 어시스턴트가 `grokbot`을 호출하기 위한 범용 스킬이며, [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) 및 [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md)를 포함합니다.
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): 대상 저장소를 점검하고 저장소 로컬 `.agents/grokbot.md`를 생성합니다.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): 이 저장소용 엔드투엔드 변경 및 검증 체크리스트입니다.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) 및 [AGENTS.md](../../AGENTS.md)에 맞춘 점검 및 정리 워크플로입니다.

## 요구 사항 및 규칙

- Go `1.27.4` 이상; Windows(DPAPI 및 `Local State`), macOS(`/usr/bin/security`로 `Grok Bot Safe Storage` 읽기) 및 Linux(`v10` `basic_text` 또는 `v11` `secret-tool` Secret Service)를 지원하며 Grok Bot 데스크톱에 로그인된 동일한 OS 계정으로 실행해야 합니다.
- Windows 외 플랫폼의 시스템 프록시 조회는 현재 스텁 상태이므로 `HTTP(S)_PROXY`, `ALL_PROXY` 또는 `config.toml`을 통해 프록시를 구성하세요.
- 표시 문구 규칙, 테스트 규칙 및 커밋 전 검사는 [AGENTS.md](../../AGENTS.md)에 문서화되어 있습니다.

## 라이선스 및 면책 조항

- 이 프로젝트는 [MIT 라이선스](../../LICENSE)에 따라 배포됩니다.
- `grokbot-cli`는 독립적인 비공식 CLI 클라이언트이며 xAI, Grok Bot 또는 Cursor와 제휴하거나 그로부터 보증 또는 후원을 받지 않습니다.
- `Grok Bot`, `xAI`, `Cursor` 및 이 저장소에 언급된 기타 제품 또는 서비스 이름은 각 소유자의 상표입니다. Grok Bot 데스크톱 앱의 문구를 그대로 반영한 승인 카드 텍스트(`internal/i18n/locales/`의 `asar_*` 항목)는 표시 호환성만을 위해 유지되며, 각 소유자의 자산으로 남아 있고 MIT 라이선스의 적용 대상이 아닙니다.
- 이 도구는 사전 통지 없이 변경될 수 있는 로컬 Grok Bot 데스크톱 세션 파일 및 내부 프로토콜에 의존합니다. 어떠한 보증도 없이 있는 그대로 제공되며, 업스트림 서비스 약관과 호환성 위험에 대한 평가는 사용자의 책임입니다.
