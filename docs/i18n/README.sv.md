[English](../../README.md) | **Svenska** | [All languages](INDEX.md)

# grokbot-cli

En Go-baserad CLI-klient som återanvänder den inloggade lokala Grok Bot-skrivbordssessionen.

## Översikt

`grokbot` läser lokala autentiseringsuppgifter från en inloggad Grok Bot-skrivbordsinstallation så att du kan hantera molnbotsessioner från terminalen: lista botar, skapa eller ta bort sessioner, skicka meddelanden med bilagor, vänta asynkront på svar, granska och besvara alternativwidgetar eller godkännandekort samt anropa Connect RPC-slutpunkter på backend eller slutpunkter på sandbox-gatewayen.

Uppgifter körs på den beständiga Debian 13-molnvärden som tillhandahålls av Grok Bot. Se [DESIGN.md](../../DESIGN.md) för arkitekturgränser och [THREAT-MODEL.md](../../THREAT-MODEL.md) för säkerhetsmodellen.

## Snabbstart

Kompilera och installera på en dator som är inloggad i Grok Bot-skrivbordsappen:

```powershell
go build -o bin/grokbot.exe .
# Eller installera till $GOPATH/bin
go install .
```

Verifiera sessionen och proxyinställningarna, skapa sedan en tillfällig bot för att skicka en uppgift och ta bort den efteråt:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Tillfällig kontroll"
grokbot send --agent TmpCheck --wait --timeout 180 "Verifiera den aktuella arbetskatalogen i molnet och rapportera resultatet"
grokbot delete --agent TmpCheck
```

Som standard använder `release`-byggen loggnivån `warn` och skriver bara varningar till `stderr` vid reservvägar, saknat innehåll, misslyckad återskrivning av token, HTTP 403-reservuppladdning eller vänte-timeouts/fel. För att bygga en binär som använder `debug`-loggning som standard:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Kommandon

| Kategori | Kommando | Beskrivning |
| --- | --- | --- |
| Konto och konfiguration | `grokbot whoami` | Visa inloggad e-postadress, team-ID och utgångstid för åtkomsttoken (väcker inte molnvärden). |
| | `grokbot config [init [--force] \| path]` | Visa aktiv konfiguration, visningsspråk, logginställningar och matchade proxyer; skapa en standardkonfigurationsfil eller skriv ut dess sökväg. |
| Värdstatus | `grokbot box` | Väck standardmolnvärden och granska gatewayens värdnamn, körstatus och klusterinformation. |
| | `grokbot health` | Kontrollera gatewayens `/health` (väcker molnvärden; avslutar med kod `1` om den är ur funktion). |
| Sessioner | `grokbot agents` (alias `list`) | Lista alla enskilda botar på det aktuella kontot (`*` markerar den session som senast valdes i skrivbordsappen). |
| | `grokbot create <namn> [beskrivning]` (alias `new`) | Skapa en ny bot (föredrar Temporal-sessioner när backendens funktioner stöder det). |
| | `grokbot delete --agent <namn-eller-id>` | Ta bort den angivna boten (rensar backend-poster för Temporal-sessioner; rensar både backend- och gateway-poster för box-sessioner). |
| Meddelanden och väntan | `grokbot send [--agent <namn-eller-id>] [--attach <filsökväg>]... [--reply-to <post-id> [--quote <citat>]] [--wait] [--timeout <sekunder>] [<meddelande>]` | Skicka ett meddelande eller lokala bilagor; lägg till `--from <avsändar-bot>` (och `--to <mottagar-bot>`) för att skicka mellan botar (`--attach` och `--quote` stöds inte för sändning mellan botar). |
| | `grokbot agent-send --from <avsändar-bot> --to <mottagar-bot> [--reply-to <post-id>] [--wait] [--timeout <sekunder>] <meddelande>` | Skicka ett meddelande direkt från en bot till en annan. |
| | `grokbot wait [--agent <namn-eller-id>] [--nonce <nonce>] [--timeout <sekunder>]` | Vänta på svaret som matchar `<nonce>` eller det senaste användarmeddelandet. |
| | `grokbot tail [--agent <namn-eller-id>] [--limit <antal>]` | Visa de senaste transkriptposterna (standard `20`). |
| | `grokbot stop [--agent <namn-eller-id>]` | Avbryt den pågående turen för målboten. |
| Godkännanden och widgetar | `grokbot pending [--agent <namn-eller-id>]` | Lista väntande alternativwidgetar eller godkännandekort. |
| | `grokbot reply [--agent <namn-eller-id>] [--entry <post-id>] [--wait] [--timeout <sekunder>] <val-eller-text>` | Svara på en väntande alternativwidget (med 1-baserat index, etikett eller anpassad text om det tillåts). |
| | `grokbot allow [--agent <namn-eller-id>] [--entry <post-id>] [--always] [--wait] [--timeout <sekunder>]` | Godkänn ett väntande kort för behörighet för lokalt verktyg eller automatisk granskning (engångsbehörighet som standard; `--always` godkänner liknande åtgärder permanent). |
| | `grokbot deny [--agent <namn-eller-id>] [--entry <post-id>] [--wait] [--timeout <sekunder>]` | Neka en väntande godkännandebegäran. |
| Råanrop | `grokbot call [--backend] <kommando> [--body <JSON>] [--unsafe]` | Anropa ett kommando på sandbox-gatewayen eller en `GrokBotService`-RPC på backend (skrivningar och högriskmetoder kräver `--unsafe`). |

Alla kommandon godtar de globala flaggorna `--config <sökväg>`, `--proxy <proxy>`, `--lang <språk>`, `--debug`, `--log-level <silent|warn|debug>` och `--json` i valfri position i förhållande till positionella argument; använd `--` före meddelanden som börjar med `-`. `--agent` kan förkortas till `-a`. Om den utelämnas väljer CLI den bot som senast valdes i skrivbordsappen (eller den enda boten om det bara finns en); i annat fall avslutas det med ett fel i stället för att gissa.

## Visningsspråk (i18n)

CLI-hjälp, utdatatexter, titlar och sammanfattningar på godkännandekort speglade från skrivbordsappen, felmeddelanden och kommentarer från `config init` stöder 32 språk: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Prioritetsordning för språkval:

1. `--lang <språk>`
2. Miljövariabeln `GROKBOT_LANG`
3. Fältet `lang` i `config.toml`
4. Operativsystemets visningsspråk (kontrollerar POSIX-miljövariablerna `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` på alla plattformar; på Windows kontrolleras även `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName` om det inte åsidosätts av `LC_ALL=C` eller `POSIX`)
5. Återfall till `en`

Anmärkningar:
- Att ange `"auto"` i `--lang`, `GROKBOT_LANG` eller `config.toml` hoppar över återstående explicita åsidosättningar och faller tillbaka på OS-identifiering (och `en` om OS-språket inte ingår bland de 32 språk som stöds).
- Ett ogiltigt explicit språkvärde i `--lang`, `GROKBOT_LANG` eller `config.toml` returnerar ett fel omedelbart i stället för att falla tillbaka tyst.
- Texter på godkännandekort som speglas från Grok Bot-skrivbordsappen matchar skrivbordsappens strängar ordagrant för varje språk.
- Endast `en` och katalogen för det aktiva språket läses in vid körning; `grokbot config --json` rapporterar det aktiva språket och dess källa under `"language"`.
- Fältnamn i `--json` och maskintokens ändras aldrig mellan olika språk, medan läsbara sammanfattningsfält som `.cards[].detail` i `pending --json` och felsträngar använder det aktiva visningsspråket.

## Proxy och konfiguration

`grokbot config init` skapar `~/.grokbot/config.toml` med kommentarer på det aktiva visningsspråket (se [config.example.toml](../../config.example.toml) och [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Konfigurationsfiler söks i ordningen: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` bredvid den körbara filen. Okända TOML-nycklar misslyckas vid valideringen omedelbart.

`[proxy]` stöder `auto` (standard), `fixed`, `system`, `env` och `direct`, med valfria separata åsidosättningar per mål via `proxy.backend` (`api2.cursor.sh`) och `proxy.gateway` (sandbox-gatewayen som returneras av `EnsureSandBox`). Standardläget `auto` kontrollerar `proxy.url`, därefter `HTTP(S)_PROXY` / `ALL_PROXY`, sedan Windows systemproxy och söker slutligen av vanliga lokala proxyportar (`7890`, `7897`, `10809`, `10808`), med återfall till direkt anslutning när ingen är tillgänglig. Använd `--proxy` för åsidosättning per kommando.

## Asynkron väntan och interaktiva kort

För långvariga uppgifter skickar du asynkront med `--json` (utan `--wait`) för att få `clientNonce` och kör sedan `grokbot wait --nonce <clientNonce>` senare eller i bakgrunden:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Kör tester och skriv rapporten till /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` har `180` sekunder som standard och begränsar den totala kommandokörningstiden. Lokala timeouts eller stängning av den lokala CLI-processen stänger bara händelseströmmen utan att avbryta fjärrkörningen; du kan återuppta väntan med `grokbot wait --nonce <clientNonce>`. Endast `grokbot stop` avbryter fjärrkörningen.

När wait returnerar `state: "needs-you"`, granska väntande objekt med `grokbot pending --agent <namn-eller-id>`. Använd `reply` för widgetar och `allow` / `deny` för kort för lokala verktyg och automatisk granskning; formulär för hemligheter, uppmaningar om autentiseringsuppgifter och kort för mötessamtycke hanteras i Grok Bot-skrivbordsappen.

## Utdata, loggning och slutkoder

Normal utdata och `--json`-resultat skickas till `stdout`. Lokaliserade användarriktade väntemeddelanden och fel skickas till `stderr`; diagnostikloggar (`obsWarn` / `obsDebug`) skickas också till `stderr` på vanlig teknisk engelska.

- Release-byggen använder `warn` som standard (skriver endast ut varningar för reservvägar, saknat innehåll, misslyckad återskrivning av autentiseringsuppgifter, HTTP 403-reservuppladdning samt vänte-timeouts och väntefel).
- Ange `--debug` eller `--log-level debug` för loggar över förfrågningar och händelseströmmar. Kombination med `--json`, `GROKBOT_DEBUG=json` eller `GROKBOT_LOG_FORMAT=json` skriver JSONL-poster till `stderr`.
- Diagnostikloggmeddelanden (`obsDebug`, `obsWarn`) förblir på vanlig teknisk engelska på alla språk så att loggar förblir sökbara utan malltolkningskostnad vid körning.

Slutkoder:
- `0`: Kommandot lyckades, eller wait avslutades med `state` `"done"` eller `"needs-you"` (skript bör kontrollera `"state"` i JSON-utdata).
- `1`: Argument-/konfigurationsfel, autentiserings- eller nätverksfel, `/health` ur funktion eller wait avslutades med `state` `"timeout"` eller `"error"`.
- `130`: Avbröts lokalt med `Ctrl-C` eller `SIGTERM`.

## Kompletterande skills

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Allmän skill för AI-assistenter som anropar `grokbot`, med [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) och [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Granska ett målarkiv och generera en arkivlokal `.agents/grokbot.md`.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Checklista från start till mål för ändringar och verifiering i det här arkivet.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Översikts- och upprensningsarbetsflöde i linje med [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) och [AGENTS.md](../../AGENTS.md).

## Krav och konventioner

- Go `1.27.4` eller senare; stöder Windows (DPAPI och `Local State`), macOS (`/usr/bin/security` som läser `Grok Bot Safe Storage`) och Linux (`v10` `basic_text` eller `v11` `secret-tool` Secret Service), kört under samma OS-konto som är inloggat i Grok Bot-skrivbordsappen.
- Uppslagning av systemproxy på andra plattformar än Windows är för närvarande en stubbe; konfigurera proxyer via `HTTP(S)_PROXY`, `ALL_PROXY` eller `config.toml`.
- Regler för synliga texter, testregler och kontroller före commit finns dokumenterade i [AGENTS.md](../../AGENTS.md).

## Licens och ansvarsfriskrivning

- Det här projektet släpps under [MIT-licensen](../../LICENSE).
- `grokbot-cli` är en oberoende, inofficiell CLI-klient och har ingen anknytning till, stöds inte av och sponsras inte av xAI, Grok Bot eller Cursor.
- `Grok Bot`, `xAI`, `Cursor` och andra produkt- eller tjänstenamn som nämns i det här arkivet är varumärken som tillhör respektive ägare. Texter i godkännandekort som speglas från Grok Bot-skrivbordsappen (`asar_*`-poster i `internal/i18n/locales/`) behålls enbart för visningskompatibilitet, förblir respektive ägares egendom och omfattas inte av MIT-licensen.
- Det här verktyget förlitar sig på lokala sessionsfiler från Grok Bot-skrivbordsappen och interna protokoll som kan ändras utan förvarning. Det tillhandahålls i befintligt skick, utan garanti; användare ansvarar själva för att bedöma uppströms användarvillkor och kompatibilitetsrisker.
