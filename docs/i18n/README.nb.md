[English](../../README.md) | **Norsk bokmål** | [All languages](INDEX.md)

# grokbot-cli

En Go-CLI-klient som gjenbruker den påloggede lokale Grok Bot-skrivebordsøkten.

## Oversikt

`grokbot` leser lokale tilgangsopplysninger fra en pålogget lokal Grok Bot-skrivebordsinstallasjon slik at du kan administrere skybot-økter fra terminalen: liste boter, opprette eller slette økter, sende meldinger med vedlegg, vente asynkront på svar, inspisere og håndtere valg- eller godkjenningskort og kalle endepunkter for backendens Connect RPC eller sandbox-gateway.

Oppgaver kjører på den persistente Debian 13-skyverten som leveres av Grok Bot. Se [DESIGN.md](../../DESIGN.md) for arkitekturgrenser og [THREAT-MODEL.md](../../THREAT-MODEL.md) for sikkerhetsmodellen.

## Hurtigstart

Bygg og installer på en maskin som er logget inn i Grok Bot-skrivebordsappen:

```powershell
go build -o bin/grokbot.exe .
# Eller installer til $GOPATH/bin
go install .
```

Bekreft økten og proxyinnstillingene dine, opprett deretter en midlertidig bot for å sende en oppgave og slett den etterpå:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Midlertidig kontroll"
grokbot send --agent TmpCheck --wait --timeout 180 "Bekreft gjeldende arbeidsmappe i skyen og rapporter resultatet"
grokbot delete --agent TmpCheck
```

Standard `release`-bygg bruker loggnivået `warn` og skriver bare ut advarsler til `stderr` for reserveløsninger, manglende innhold, feil ved tilbakeskriving av token, reserveløsning ved HTTP 403-opplasting eller tidsavbrudd/feil ved venting. Slik bygger du en binærfil som bruker `debug`-logging som standard:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Kommandoer

| Kategori | Kommando | Beskrivelse |
| --- | --- | --- |
| Konto og konfigurasjon | `grokbot whoami` | Vis pålogget e-post, team-ID og utløp for tilgangstoken (vekker ikke skyverten). |
| | `grokbot config [init [--force] \| path]` | Vis gjeldende konfigurasjon, visningsspråk, logginnstillinger og løste proxyer; opprett en standard konfigurasjonsfil eller skriv ut stien til den. |
| Vertsstatus | `grokbot box` | Vekk standard skyvert og inspiser gatewayens vertsnavn, kjøretilstand og clusterinformasjon. |
| | `grokbot health` | Sjekk gatewayens `/health` (vekker skyverten; avslutter med kode `1` hvis den har feilet). |
| Økter | `grokbot agents` (alias `list`) | List alle enkeltboter på gjeldende konto (`*` markerer økten som sist ble valgt i skrivebordsappen). |
| | `grokbot create <navn> [beskrivelse]` (alias `new`) | Opprett en ny bot (foretrekker Temporal-økter når det støttes av backendens funksjoner). |
| | `grokbot delete --agent <navn-eller-id>` | Slett den angitte boten (fjerner backendoppføringer for Temporal-økter; fjerner både backend- og gatewayoppføringer for box-økter). |
| Meldinger og venting | `grokbot send [--agent <navn-eller-id>] [--attach <sti>]... [--reply-to <oppføring-id> [--quote <sitat>]] [--wait] [--timeout <sekunder>] [<melding>]` | Send en melding eller lokale vedlegg; legg til `--from <avsender-bot>` (og `--to <mottaker-bot>`) for å sende mellom boter (`--attach` og `--quote` støttes ikke for sending mellom boter). |
| | `grokbot agent-send --from <avsender-bot> --to <mottaker-bot> [--reply-to <oppføring-id>] [--wait] [--timeout <sekunder>] <melding>` | Send en melding direkte fra én bot til en annen. |
| | `grokbot wait [--agent <navn-eller-id>] [--nonce <nonce>] [--timeout <sekunder>]` | Vent på svaret som samsvarer med `<nonce>` eller den nyeste brukermeldingen. |
| | `grokbot tail [--agent <navn-eller-id>] [--limit <antall>]` | Vis nylige transkripsjonsoppføringer (standard `20`). |
| | `grokbot stop [--agent <navn-eller-id>]` | Avbryt gjeldende kjørende runde for målboten. |
| Godkjenninger og widgeter | `grokbot pending [--agent <navn-eller-id>]` | List ventende valgwidgeter eller godkjenningskort. |
| | `grokbot reply [--agent <navn-eller-id>] [--entry <oppføring-id>] [--wait] [--timeout <sekunder>] <valg-eller-tekst>` | Svar på en ventende valgwidget (med 1-basert indeks, etikett eller egendefinert tekst hvis tillatt). |
| | `grokbot allow [--agent <navn-eller-id>] [--entry <oppføring-id>] [--always] [--wait] [--timeout <sekunder>]` | Godkjenn en ventende tillatelse for lokalt verktøy eller auto-review-kort (én gang som standard; `--always` godkjenner lignende handlinger permanent). |
| | `grokbot deny [--agent <navn-eller-id>] [--entry <oppføring-id>] [--wait] [--timeout <sekunder>]` | Avvis en ventende godkjenningsforespørsel. |
| Rå kall | `grokbot call [--backend] <kommando> [--body <JSON>] [--unsafe]` | Kall en sandbox-gatewaykommando eller en `GrokBotService`-RPC på backenden (skriving og høyrisikometoder krever `--unsafe`). |

Alle kommandoer godtar globale flagg `--config <sti>`, `--proxy <proxy>`, `--lang <språk>`, `--debug`, `--log-level <silent|warn|debug>` og `--json` i vilkårlig rekkefølge i forhold til posisjonelle argumenter; bruk `--` før meldinger som starter med `-`. `--agent` kan forkortes til `-a`. Når det utelates, velger CLI-en boten som sist ble valgt i skrivebordsappen (eller den eneste boten hvis det bare finnes én); ellers avsluttes den med en feil i stedet for å gjette.

## Visningsspråk (i18n)

CLI-hjelp, utdatatekst, titler og sammendrag på godkjenningskort speilet fra skrivebordsappen, feilmeldinger og kommentarer fra `config init` støtter 32 språk: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Prioritetsrekkefølge for språkvalg:

1. `--lang <språk>`
2. Miljøvariabelen `GROKBOT_LANG`
3. Feltet `lang` i `config.toml`
4. OS-ets visningsspråk (sjekker POSIX-miljøvariablene `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` på alle plattformer; på Windows spørres også `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName` med mindre de overstyres av `LC_ALL=C` eller `POSIX`)
5. Reserveløsning `en`

Merknader:
- Å sende `"auto"` i `--lang`, `GROKBOT_LANG` eller `config.toml` hopper over gjenværende eksplisitte overstyringer og faller tilbake til OS-gjenkjenning (og `en` hvis OS-språket ikke er blant de 32 støttede språkene).
- En ugyldig eksplisitt språkverdi i `--lang`, `GROKBOT_LANG` eller `config.toml` returnerer en feil umiddelbart i stedet for å falle tilbake stille.
- Ordlyden på godkjenningskort speilet fra Grok Bot-skrivebordsappen samsvarer ordrett med strengene i skrivebordsappen for hvert språk.
- Bare `en` og katalogen for det aktive språket lastes ved kjøretid; `grokbot config --json` rapporterer aktivt språk og kilde under `"language"`.
- Feltnavn og maskintokener i `--json` endres aldri mellom språk, mens menneskelig lesbare sammendragsfelter som `.cards[].detail` i `pending --json` og feilstrenger bruker det aktive visningsspråket.

## Proxy og konfigurasjon

`grokbot config init` oppretter `~/.grokbot/config.toml` med kommentarer på det aktive visningsspråket (se [config.example.toml](../../config.example.toml) og [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Konfigurasjonsfiler søkes etter i rekkefølgen: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` ved siden av den kjørbare filen. Ukjente TOML-nøkler feiler validering umiddelbart.

`[proxy]` støtter `auto` (standard), `fixed`, `system`, `env` og `direct`, med valgfrie målbaserte overstyringer via `proxy.backend` (`api2.cursor.sh`) og `proxy.gateway` (sandbox-gateway returnert av `EnsureSandBox`). Standardmodusen `auto` sjekker `proxy.url`, deretter `HTTP(S)_PROXY` / `ALL_PROXY`, deretter Windows-systemproxy, og prøver til slutt vanlige lokale proxyporter (`7890`, `7897`, `10809`, `10808`), med reserveløsning til direkte tilkobling når ingen er tilgjengelig. Bruk `--proxy` for kommandospesifikke overstyringer.

## Asynkron venting og interaktive kort

For langvarige oppgaver kan du sende asynkront med `--json` (uten `--wait`) for å få `clientNonce`, og deretter kjøre `grokbot wait --nonce <clientNonce>` senere eller i bakgrunnen:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Kjør tester og skriv rapporten til /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` har standardverdien `180` sekunder og avgrenser total kjøretid for kommandoen. Lokale tidsavbrudd eller lukking av den lokale CLI-prosessen lukker bare hendelsesstrømmen uten å avbryte den eksterne kjøringen; du kan gjenoppta ventingen med `grokbot wait --nonce <clientNonce>`. Bare `grokbot stop` avbryter den eksterne kjøringen.

Når venting returnerer `state: "needs-you"`, inspiserer du ventende elementer med `grokbot pending --agent <navn-eller-id>`. Bruk `reply` for widgeter og `allow` / `deny` for kort for lokalt verktøy og auto-review; skjemaer for hemmeligheter, forespørsler om tilgangsopplysninger og samtykkekort for møter håndteres i Grok Bot-skrivebordsappen.

## Utdata, logging og avslutningskoder

Vanlige utdata og `--json`-resultater går til `stdout`. Lokaliserte brukerrettede ventevarsler og feil går til `stderr`; diagnostiske logger (`obsWarn` / `obsDebug`) går også til `stderr` på enkelt teknisk engelsk.

- Release-bygg bruker `warn` som standard (skriver ut advarsler bare for reserveløsninger, manglende innhold, feil ved tilbakeskriving av tilgangsopplysninger, reserveløsning ved HTTP 403-opplasting og tidsavbrudd/feil ved venting).
- Send med `--debug` eller `--log-level debug` for logger over forespørsler og hendelsesstrøm. Kombinasjon med `--json`, `GROKBOT_DEBUG=json` eller `GROKBOT_LOG_FORMAT=json` skriver JSONL-oppføringer til `stderr`.
- Diagnostiske loggmeldinger (`obsDebug`, `obsWarn`) forblir på enkelt teknisk engelsk på tvers av alle språk slik at logger forblir søkbare uten kjøretidskostnader til malformatering.

Avslutningskoder:
- `0`: Kommandoen lyktes, eller ventingen ble avsluttet med `state` `"done"` eller `"needs-you"` (skript bør sjekke `"state"` i JSON-utdata).
- `1`: Argument-/konfigurasjonsfeil, autentiserings- eller nettverksfeil, feilet `/health`, eller ventingen ble avsluttet med `state` `"timeout"` eller `"error"`.
- `130`: Avbrutt lokalt av `Ctrl-C` eller `SIGTERM`.

## Tilhørende skills

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Generell skill for AI-assistenter som kaller `grokbot`, med [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) og [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Inspiserer et målrepository og oppretter en repository-lokal `.agents/grokbot.md`.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Ende-til-ende sjekkliste for endringer og verifisering for dette repositoryet.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Arbeidsflyt for kartlegging og opprydding i samsvar med [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) og [AGENTS.md](../../AGENTS.md).

## Krav og konvensjoner

- Go `1.27.4` eller nyere; støtter Windows (DPAPI og `Local State`), macOS (`/usr/bin/security` som leser `Grok Bot Safe Storage`) og Linux (`v10` `basic_text` eller `v11` `secret-tool` Secret Service), kjørt under den samme OS-kontoen som er logget inn i Grok Bot-skrivebordsappen.
- Oppslag av systemproxy på ikke-Windows-plattformer er foreløpig en stub; konfigurer proxyer via `HTTP(S)_PROXY`, `ALL_PROXY` eller `config.toml`.
- Regler for synlig tekst, testregler og kontroller før commit er dokumentert i [AGENTS.md](../../AGENTS.md).

## Lisens og ansvarsfraskrivelse

- Dette prosjektet er utgitt under [MIT-lisensen](../../LICENSE).
- `grokbot-cli` er en uavhengig, uoffisiell CLI-klient og er ikke tilknyttet, godkjent av eller sponset av xAI, Grok Bot eller Cursor.
- `Grok Bot`, `xAI`, `Cursor` og andre produkt- eller tjenestenavn som omtales i dette repositoryet er varemerker tilhørende sine respektive eiere. Formuleringer i godkjenningskort som speiles fra Grok Bot-skrivebordsappen (`asar_*`-oppføringer i `internal/i18n/locales/`) beholdes utelukkende for visningskompatibilitet, forblir eiendommen til sine respektive eiere og dekkes ikke av MIT-lisensen.
- Dette verktøyet er avhengig av lokale øktfiler fra Grok Bot-skrivebordsappen og interne protokoller som kan endres uten varsel. Det leveres som det er, uten garanti; brukere er selv ansvarlige for å vurdere oppstrøms tjenestevilkår og kompatibilitetsrisiko.
