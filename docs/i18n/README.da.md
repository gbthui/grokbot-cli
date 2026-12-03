[English](../../README.md) | **Dansk** | [All languages](INDEX.md)

# grokbot-cli

En Go-CLI-klient, der genbruger den lokale Grok Bot-desktopsession med aktivt login.

## Oversigt

`grokbot` læser lokale adgangsoplysninger fra en Grok Bot-desktopinstallation med aktivt login, så du kan administrere cloud-botsessioner fra terminalen: vise bots, oprette eller slette sessioner, sende beskeder med vedhæftede filer, vente asynkront på svar, inspicere og håndtere valgmulighedswidgets eller godkendelseskort samt kalde backendens Connect RPC-slutpunkter eller sandbox-gatewayens slutpunkter.

Opgaver kører på den persistente Debian 13-cloudvært, der leveres af Grok Bot. Se [DESIGN.md](../../DESIGN.md) for arkitekturgrænser og [THREAT-MODEL.md](../../THREAT-MODEL.md) for sikkerhedsmodellen.

## Hurtig start

Byg og installer på en maskine, der er logget ind i Grok Bot-desktopappen:

```powershell
go build -o bin/grokbot.exe .
# Eller installer i $GOPATH/bin
go install .
```

Bekræft din session og dine proxyindstillinger, og opret derefter en midlertidig bot til at sende en opgave og slette den bagefter:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Midlertidig kontrol"
grokbot send --agent TmpCheck --wait --timeout 180 "Bekræft den aktuelle arbejdsmappe i skyen og rapportér resultatet"
grokbot delete --agent TmpCheck
```

Standard `release`-builds bruger logniveauet `warn` og udskriver kun advarsler til `stderr` ved fallbacks, manglende indhold, fejl ved tilbageskrivning af tokens, HTTP 403-uploadfallback eller wait-timeouts/fejl. Sådan bygger du en binær fil med `debug`-logning som standard:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Kommandoer

| Kategori | Kommando | Beskrivelse |
| --- | --- | --- |
| Konto og konfiguration | `grokbot whoami` | Viser den e-mail, der er logget ind med, team-ID og udløb for adgangstoken (vækker ikke cloudværten). |
| | `grokbot config [init [--force] \| path]` | Viser den aktive konfiguration, visningssprog, logindstillinger og løste proxyer; genererer en standardkonfigurationsfil eller udskriver dens sti. |
| Værtsstatus | `grokbot box` | Vækker standardcloudværten og inspicerer gatewayens værtsnavn, kørselstilstand og clusteroplysninger. |
| | `grokbot health` | Kontrollerer gatewayens `/health` (vækker cloudværten; afslutter med kode `1`, hvis fejlramt). |
| Sessioner | `grokbot agents` (alias `list`) | Viser alle individuelle bots på den aktuelle konto (`*` markerer den session, der sidst blev valgt i desktopappen). |
| | `grokbot create <navn> [beskrivelse]` (alias `new`) | Opretter en ny bot (foretrækker Temporal-sessioner, når det understøttes af backendens funktioner). |
| | `grokbot delete --agent <navn-eller-id>` | Sletter den angivne bot (rydder backendposter for Temporal-sessioner; rydder både backend- og gatewayposter for box-sessioner). |
| Beskeder og venten | `grokbot send [--agent <navn-eller-id>] [--attach <sti>]... [--reply-to <post-id> [--quote <citat>]] [--wait] [--timeout <sekunder>] [<besked>]` | Sender en besked eller lokale vedhæftede filer; tilføj `--from <afsender-bot>` (og `--to <modtager-bot>`) for at sende mellem bots (`--attach` og `--quote` understøttes ikke ved afsendelse mellem bots). |
| | `grokbot agent-send --from <afsender-bot> --to <modtager-bot> [--reply-to <post-id>] [--wait] [--timeout <sekunder>] <besked>` | Sender en besked direkte fra én bot til en anden. |
| | `grokbot wait [--agent <navn-eller-id>] [--nonce <nonce>] [--timeout <sekunder>]` | Venter på det svar, der matcher `<nonce>` eller den seneste brugerbesked. |
| | `grokbot tail [--agent <navn-eller-id>] [--limit <antal>]` | Viser seneste transskriptionsposter (standard `20`). |
| | `grokbot stop [--agent <navn-eller-id>]` | Afbryder den aktuelt kørende tur for mål-botten. |
| Godkendelser og widgets | `grokbot pending [--agent <navn-eller-id>]` | Viser afventende valgmulighedswidgets eller godkendelseskort. |
| | `grokbot reply [--agent <navn-eller-id>] [--entry <post-id>] [--wait] [--timeout <sekunder>] <valgmulighed-eller-tekst>` | Svarer på en afventende valgmulighedswidget (med 1-baseret indeks, etiket eller brugerdefineret tekst, hvis tilladt). |
| | `grokbot allow [--agent <navn-eller-id>] [--entry <post-id>] [--always] [--wait] [--timeout <sekunder>]` | Godkender en afventende tilladelse til lokalt værktøj eller auto-review-kort (som standard én gang; `--always` tillader lignende handlinger permanent). |
| | `grokbot deny [--agent <navn-eller-id>] [--entry <post-id>] [--wait] [--timeout <sekunder>]` | Afviser en afventende godkendelsesanmodning. |
| Rå kald | `grokbot call [--backend] <kommando> [--body <JSON>] [--unsafe]` | Kalder en sandbox-gatewaykommando eller en `GrokBotService`-RPC på backenden (skrivehandlinger og højrisikometoder kræver `--unsafe`). |

Alle kommandoer accepterer de globale flag `--config <sti>`, `--proxy <proxy>`, `--lang <sprog>`, `--debug`, `--log-level <silent|warn|debug>` og `--json` i vilkårlig rækkefølge i forhold til positionelle argumenter; brug `--` før beskeder, der starter med `-`. `--agent` kan forkortes til `-a`. Hvis det udelades, vælger CLI'en den bot, der sidst blev valgt i desktopappen (eller den eneste bot, hvis der kun findes én); ellers afsluttes der med en fejl i stedet for at gætte.

## Visningssprog (i18n)

CLI-hjælp, outputtekst, titler og resuméer på godkendelseskort spejlet fra desktopappen, fejlbeskeder og kommentarer fra `config init` understøtter 32 sprog: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Prioritetsrækkefølge for sprogvalg:

1. `--lang <sprog>`
2. Miljøvariablen `GROKBOT_LANG`
3. Feltet `lang` i `config.toml`
4. Operativsystemets visningssprog (kontrollerer POSIX-miljøvariablerne `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` på alle platforme; på Windows forespørges også `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName`, medmindre det tilsidesættes af `LC_ALL=C` eller `POSIX`)
5. Fallback til `en`

Bemærkninger:
- Angives `"auto"` i `--lang`, `GROKBOT_LANG` eller `config.toml`, springes resterende eksplicitte tilsidesættelser over, og der faldes tilbage til registrering af operativsystemets sprog (og `en`, hvis OS-sproget ikke er blandt de 32 understøttede sprog).
- En ugyldig eksplicit sprogværdi i `--lang`, `GROKBOT_LANG` eller `config.toml` returnerer en fejl med det samme i stedet for at falde tilbage lydløst.
- Tekster på godkendelseskort spejlet fra Grok Bot-desktopappen matcher desktopteksterne ordret for hvert sprog.
- Kun `en` og kataloget for det aktive sprog indlæses ved kørselstid; `grokbot config --json` rapporterer det aktive sprog og dets kilde under `"language"`.
- Feltnavne og maskintokens i `--json` ændres aldrig mellem sprog, mens menneskeligt læsbare resuméfelter såsom `.cards[].detail` fra `pending --json` og fejltekster bruger det aktive visningssprog.

## Proxy og konfiguration

`grokbot config init` opretter `~/.grokbot/config.toml` med kommentarer på det aktive visningssprog (se [config.example.toml](../../config.example.toml) og [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Konfigurationsfiler søges i rækkefølgen: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` ved siden af den eksekverbare fil. Ukendte TOML-nøgler fejler validering med det samme.

`[proxy]` understøtter `auto` (standard), `fixed`, `system`, `env` og `direct`, med valgfri tilsidesættelser pr. mål via `proxy.backend` (`api2.cursor.sh`) og `proxy.gateway` (sandbox-gateway returneret af `EnsureSandBox`). Standardtilstanden `auto` kontrollerer `proxy.url`, derefter `HTTP(S)_PROXY` / `ALL_PROXY`, derefter Windows-systemproxy og prøver til sidst almindelige lokale proxyporte (`7890`, `7897`, `10809`, `10808`), med fallback til direkte forbindelse, hvis ingen er tilgængelig. Brug `--proxy` til tilsidesættelser pr. kommando.

## Asynkron venten og interaktive kort

Ved længerevarende opgaver kan du sende asynkront med `--json` (uden `--wait`) for at få `clientNonce` og derefter køre `grokbot wait --nonce <clientNonce>` senere eller i baggrunden:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Kør tests og skriv rapporten til /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` har standardværdien `180` sekunder og begrænser den samlede udførelsestid for kommandoen. Lokale timeouts eller lukning af den lokale CLI-proces lukker kun hændelsesstrømmen uden at afbryde den eksterne kørsel; du kan genoptage ventningen med `grokbot wait --nonce <clientNonce>`. Kun `grokbot stop` annullerer den eksterne kørsel.

Når ventningen returnerer `state: "needs-you"`, skal du inspicere afventende elementer med `grokbot pending --agent <navn-eller-id>`. Brug `reply` til widgets og `allow` / `deny` til kort for lokale værktøjer og auto-review; formularer til hemmeligheder, anmodninger om adgangsoplysninger og kort til mødesamtykke håndteres i Grok Bot-desktopappen.

## Output, logning og afslutningskoder

Normalt output og `--json`-resultater sendes til `stdout`. Lokaliserede brugerrettede meddelelser under venten og fejl sendes til `stderr`; diagnostiske logge (`obsWarn` / `obsDebug`) sendes også til `stderr` på klart teknisk engelsk.

- Release-builds bruger som standard `warn` (udskriver kun advarsler ved fallbacks, manglende indhold, fejl ved tilbageskrivning af adgangsoplysninger, HTTP 403-uploadfallback og wait-timeouts/fejl).
- Angiv `--debug` eller `--log-level debug` for logge over forespørgsler og hændelsesstrøm. Kombination med `--json`, `GROKBOT_DEBUG=json` eller `GROKBOT_LOG_FORMAT=json` skriver JSONL-poster til `stderr`.
- Diagnostiske logbeskeder (`obsDebug`, `obsWarn`) forbliver på klart teknisk engelsk på tværs af alle sprog, så logge forbliver søgbare uden skabelon-omkostninger under kørsel.

Afslutningskoder:
- `0`: Kommandoen lykkedes, eller ventningen blev afsluttet med `state` `"done"` eller `"needs-you"` (scripts skal kontrollere `"state"` i JSON-output).
- `1`: Argument-/konfigurationsfejl, godkendelses- eller netværksfejl, fejlramt `/health`, eller ventningen blev afsluttet med `state` `"timeout"` eller `"error"`.
- `130`: Afbrudt lokalt af `Ctrl-C` eller `SIGTERM`.

## Tilhørende skills

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Generel skill til AI-assistenter, der kalder `grokbot`, med [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) og [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Inspicerer et målrepository og genererer en repository-lokal `.agents/grokbot.md`.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Komplet tjekliste til ændringer og verificering for dette repository.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Arbejdsgang til gennemgang og oprydning i overensstemmelse med [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) og [AGENTS.md](../../AGENTS.md).

## Krav og konventioner

- Go `1.27.4` eller nyere; understøtter Windows (DPAPI og `Local State`), macOS (`/usr/bin/security`, der læser `Grok Bot Safe Storage`) og Linux (`v10` `basic_text` eller `v11` `secret-tool` Secret Service), kørt under den samme OS-konto, der er logget ind i Grok Bot-desktopappen.
- Opslag af systemproxy på ikke-Windows-platforme er i øjeblikket en stub; konfigurer proxyer via `HTTP(S)_PROXY`, `ALL_PROXY` eller `config.toml`.
- Regler for synlig tekst, testregler og kontroller før commit er dokumenteret i [AGENTS.md](../../AGENTS.md).

## Licens og ansvarsfraskrivelse

- Dette projekt er udgivet under [MIT-licensen](../../LICENSE).
- `grokbot-cli` er en uafhængig, uofficiel CLI-klient og er ikke tilknyttet, godkendt eller sponsoreret af xAI, Grok Bot eller Cursor.
- `Grok Bot`, `xAI`, `Cursor` og andre produkt- eller tjenestenavne, der nævnes i dette repository, er varemærker tilhørende deres respektive ejere. Ordlyden i godkendelseskort afspejlet fra Grok Bot-desktopappen (`asar_*`-poster i `internal/i18n/locales/`) bevares udelukkende af hensyn til visningskompatibilitet, forbliver de respektive ejeres ejendom og er ikke omfattet af MIT-licensen.
- Dette værktøj afhænger af lokale sessionsfiler fra Grok Bot-desktopappen og interne protokoller, der kan ændres uden varsel. Det leveres som det er uden garanti; brugerne er selv ansvarlige for at vurdere upstream-servicevilkår og kompatibilitetsrisici.
