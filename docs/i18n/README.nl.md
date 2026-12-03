[English](../../README.md) | **Nederlands** | [All languages](INDEX.md)

# grokbot-cli

Een Go-CLI-client die de lokaal aangemelde desktopsessie van Grok Bot hergebruikt.

## Overzicht

`grokbot` leest lokale inloggegevens uit een aangemelde Grok Bot desktop-installatie zodat je cloud-botsessies vanaf de terminal kunt beheren: bots tonen, sessies aanmaken of verwijderen, berichten met bijlagen verzenden, asynchroon wachten op antwoorden, optiewidgets of goedkeuringskaarten bekijken en afhandelen, en Connect RPC-endpoints van de backend of sandbox-gateway-endpoints aanroepen.

Taken draaien op de persistente Debian 13-cloudhost van Grok Bot. Zie [DESIGN.md](../../DESIGN.md) voor architectuurgrenzen en [THREAT-MODEL.md](../../THREAT-MODEL.md) voor het beveiligingsmodel.

## Snelstart

Bouw en installeer op een machine die is aangemeld bij de Grok Bot desktop-app:

```powershell
go build -o bin/grokbot.exe .
# Of installeer naar $GOPATH/bin
go install .
```

Controleer je sessie en proxy-instellingen, maak daarna een tijdelijke bot aan om een taak te versturen en verwijder deze achteraf:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Tijdelijke controle"
grokbot send --agent TmpCheck --wait --timeout 180 "Controleer de huidige cloud-werkmap en rapporteer het resultaat"
grokbot delete --agent TmpCheck
```

Standaard `release`-builds gebruiken het logniveau `warn` en schrijven alleen waarschuwingen naar `stderr` bij fallback-paden, ontbrekende inhoud, schrijffouten bij terugschrijven van tokens, HTTP 403 upload-fallback of time-outs en fouten tijdens het wachten. Een binary bouwen die standaard `debug`-logging gebruikt:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Opdrachten

| Categorie | Opdracht | Beschrijving |
| --- | --- | --- |
| Account en configuratie | `grokbot whoami` | Toon het aangemelde e-mailadres, de team-ID en de vervaltijd van het toegangstoken (wekt de cloudhost niet). |
| | `grokbot config [init [--force] \| path]` | Toon de actieve configuratie, weergavetaal, loginstellingen en opgeloste proxy's; genereer een standaardconfiguratiebestand of druk het pad ervan af. |
| Hoststatus | `grokbot box` | Wek de standaard cloudhost en inspecteer hostnaam van de gateway, uitvoeringsstatus en clusterinformatie. |
| | `grokbot health` | Controleer `/health` van de gateway (wekt de cloudhost; sluit af met exitcode `1` indien niet gezond). |
| Sessies | `grokbot agents` (alias `list`) | Toon alle individuele bots op het huidige account (`*` markeert de sessie die als laatste in de desktop-app is geselecteerd). |
| | `grokbot create <naam> [beschrijving]` (alias `new`) | Maak een nieuwe bot aan (geeft voorkeur aan Temporal-sessies wanneer ondersteund door backend-mogelijkheden). |
| | `grokbot delete --agent <naam-of-id>` | Verwijder de opgegeven bot (wist backend-records voor Temporal-sessies; wist zowel backend- als gateway-records voor box-sessies). |
| Berichten en wachten | `grokbot send [--agent <naam-of-id>] [--attach <bestandspad>]... [--reply-to <item-id> [--quote <citaat>]] [--wait] [--timeout <seconden>] [<bericht>]` | Verzend een bericht of lokale bijlagen; voeg `--from <afzender-bot>` (en `--to <ontvanger-bot>`) toe om tussen bots te verzenden (`--attach` en `--quote` worden niet ondersteund bij verzending tussen bots). |
| | `grokbot agent-send --from <afzender-bot> --to <ontvanger-bot> [--reply-to <item-id>] [--wait] [--timeout <seconden>] <bericht>` | Verzend een bericht rechtstreeks van de ene bot naar de andere. |
| | `grokbot wait [--agent <naam-of-id>] [--nonce <nonce>] [--timeout <seconden>]` | Wacht op het antwoord dat overeenkomt met `<nonce>` of het meest recente gebruikersbericht. |
| | `grokbot tail [--agent <naam-of-id>] [--limit <aantal>]` | Toon recente transcriptie-items (standaard `20`). |
| | `grokbot stop [--agent <naam-of-id>]` | Onderbreek de momenteel actieve beurt voor de doel-bot. |
| Goedkeuringen en widgets | `grokbot pending [--agent <naam-of-id>]` | Toon openstaande optiewidgets of goedkeuringskaarten. |
| | `grokbot reply [--agent <naam-of-id>] [--entry <item-id>] [--wait] [--timeout <seconden>] <optie-of-tekst>` | Reageer op een openstaande optiewidget (via 1-gebaseerde index, label of aangepaste tekst indien toegestaan). |
| | `grokbot allow [--agent <naam-of-id>] [--entry <item-id>] [--always] [--wait] [--timeout <seconden>]` | Keur een openstaande machtiging voor een lokaal hulpprogramma of auto-review-kaart goed (standaard eenmalig; `--always` keurt vergelijkbare acties permanent goed). |
| | `grokbot deny [--agent <naam-of-id>] [--entry <item-id>] [--wait] [--timeout <seconden>]` | Weiger een openstaand goedkeuringsverzoek. |
| Directe aanroepen | `grokbot call [--backend] <opdracht> [--body <JSON>] [--unsafe]` | Roep een sandbox-gateway-opdracht of backend `GrokBotService` RPC aan (schrijfbewerkingen en risicovolle methoden vereisen `--unsafe`). |

Alle opdrachten accepteren de globale opties `--config <pad>`, `--proxy <proxy>`, `--lang <taal>`, `--debug`, `--log-level <silent|warn|debug>` en `--json` op elke positie ten opzichte van positionele argumenten; gebruik `--` vóór berichten die beginnen met `-`. `--agent` kan worden afgekort tot `-a`. Indien weggelaten kiest de CLI de laatst geselecteerde bot in de desktop-app (of de enige bot als er maar één bestaat); anders sluit de CLI af met een fout in plaats van te gokken.

## Weergavetaal (i18n)

CLI-hulp, uitvoerteksten, van desktop overgenomen titels en samenvattingen van goedkeuringskaarten, foutmeldingen en opmerkingen van `config init` ondersteunen 32 talen: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Volgorde van taalresolutie:

1. `--lang <taal>`
2. Omgevingsvariabele `GROKBOT_LANG`
3. Veld `lang` in `config.toml`
4. Weergavetaal van het besturingssysteem (controleert POSIX-omgevingsvariabelen `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` op alle platformen; op Windows wordt ook `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName` geraadpleegd tenzij overschreven door `LC_ALL=C` of `POSIX`)
5. Fallback naar `en`

Opmerkingen:
- `"auto"` doorgeven in `--lang`, `GROKBOT_LANG` of `config.toml` slaat overige expliciete overschrijvingen over en valt terug op OS-detectie (en op `en` als de OS-locale niet tot de 32 ondersteunde talen behoort).
- Een ongeldige expliciete taalwaarde in `--lang`, `GROKBOT_LANG` of `config.toml` geeft direct een fout terug in plaats van stilzwijgend terug te vallen.
- Tekst op goedkeuringskaarten die vanuit Grok Bot desktop wordt overgenomen, komt voor elke taal letterlijk overeen met de desktopteksten.
- Alleen `en` en de actieve taalcatalogus worden tijdens uitvoering geladen; `grokbot config --json` rapporteert de actieve taal en bron onder `"language"`.
- `--json`-veldnamen en machinetokens veranderen nooit per taal, terwijl voor mensen leesbare samenvattingsvelden zoals `.cards[].detail` van `pending --json` en foutteksten de actieve weergavetaal gebruiken.

## Proxy en configuratie

`grokbot config init` maakt `~/.grokbot/config.toml` aan met opmerkingen in de actieve weergavetaal (zie [config.example.toml](../../config.example.toml) en [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Configuratiebestanden worden in volgorde gezocht: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` naast het uitvoerbare bestand. Onbekende TOML-sleutels laten de validatie direct mislukken.

`[proxy]` ondersteunt `auto` (standaard), `fixed`, `system`, `env` en `direct`, met optionele overschrijvingen per doel via `proxy.backend` (`api2.cursor.sh`) en `proxy.gateway` (sandbox-gateway geretourneerd door `EnsureSandBox`). De standaardmodus `auto` controleert `proxy.url`, daarna `HTTP(S)_PROXY` / `ALL_PROXY`, daarna de Windows-systeemproxy, en test tot slot veelgebruikte lokale proxypoorten (`7890`, `7897`, `10809`, `10808`), met fallback naar een rechtstreekse verbinding als er geen beschikbaar is. Gebruik `--proxy` voor overschrijvingen per opdracht.

## Asynchroon wachten en interactieve kaarten

Verstuur langlopende taken asynchroon met `--json` (zonder `--wait`) om `clientNonce` op te halen en voer daarna later of op de achtergrond `grokbot wait --nonce <clientNonce>` uit:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Voer tests uit en schrijf het rapport naar /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` is standaard `180` seconden en begrenst de totale uitvoeringstijd van de opdracht. Lokale time-outs of het sluiten van het lokale CLI-proces sluiten alleen de eventstream zonder de externe uitvoering te onderbreken; je kunt het wachten hervatten met `grokbot wait --nonce <clientNonce>`. Alleen `grokbot stop` annuleert de externe uitvoering.

Wanneer wachten `state: "needs-you"` retourneert, inspecteer je openstaande items met `grokbot pending --agent <naam-of-id>`. Gebruik `reply` voor widgets en `allow` / `deny` voor kaarten voor lokale hulpprogramma's en auto-review; formulieren voor secrets, aanmeldverzoeken en toestemmingskaarten voor vergaderingen worden in de Grok Bot desktop-app afgehandeld.

## Uitvoer, logging en exitcodes

Normale uitvoer en `--json`-resultaten gaan naar `stdout`. Gelokaliseerde wachtmeldingen voor de gebruiker en fouten gaan naar `stderr`; diagnostische logs (`obsWarn` / `obsDebug`) gaan eveneens naar `stderr` in eenvoudig technisch Engels.

- Release-builds gebruiken standaard `warn` (en tonen alleen waarschuwingen voor fallback-paden, ontbrekende inhoud, schrijffouten bij terugschrijven van inloggegevens, HTTP 403 upload-fallback en time-outs/fouten bij wachten).
- Geef `--debug` of `--log-level debug` mee voor verzoek- en eventstreamlogs. Gecombineerd met `--json`, `GROKBOT_DEBUG=json` of `GROKBOT_LOG_FORMAT=json` worden JSONL-records naar `stderr` geschreven.
- Diagnostische logberichten (`obsDebug`, `obsWarn`) blijven in alle talen in eenvoudig technisch Engels zodat logs doorzoekbaar blijven zonder runtime-sjabloonoverhead.

Exitcodes:
- `0`: Opdracht geslaagd, of wachten afgerond met `state` `"done"` of `"needs-you"` (scripts moeten `"state"` in de JSON-uitvoer controleren).
- `1`: Argument-/configuratiefout, authenticatie- of netwerkfout, ongezonde `/health`, of wachten geëindigd met `state` `"timeout"` of `"error"`.
- `130`: Lokaal onderbroken door `Ctrl-C` of `SIGTERM`.

## Bijbehorende skills

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Algemene skill voor AI-assistenten die `grokbot` aanroepen, met [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) en [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Onderzoek een doelrepository en genereer een repository-lokaal `.agents/grokbot.md`.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): End-to-end wijzigings- en verificatiechecklist voor deze repository.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Onderzoeks- en opschoonworkflow in lijn met [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) en [AGENTS.md](../../AGENTS.md).

## Vereisten en conventies

- Go `1.27.4` of hoger; ondersteunt Windows (DPAPI en `Local State`), macOS (`/usr/bin/security` die `Grok Bot Safe Storage` leest) en Linux (`v10` `basic_text` of `v11` `secret-tool` Secret Service), uitgevoerd onder hetzelfde OS-account dat is aangemeld bij Grok Bot desktop.
- Systeemproxy-opzoeking op andere platformen dan Windows is momenteel een stub; configureer proxy's via `HTTP(S)_PROXY`, `ALL_PROXY` of `config.toml`.
- Regels voor zichtbare teksten, testregels en pre-commitcontroles zijn gedocumenteerd in [AGENTS.md](../../AGENTS.md).

## Licentie en disclaimer

- Dit project wordt uitgebracht onder de [MIT-licentie](../../LICENSE).
- `grokbot-cli` is een onafhankelijke, onofficiële CLI-client en is niet gelieerd aan, goedgekeurd door of gesponsord door xAI, Grok Bot of Cursor.
- `Grok Bot`, `xAI`, `Cursor` en andere product- of servicenamen waarnaar in deze repository wordt verwezen, zijn handelsmerken van hun respectieve eigenaren. Teksten voor goedkeuringskaarten die uit de Grok Bot-desktopapp zijn overgenomen (`asar_*`-vermeldingen in `internal/i18n/locales/`) worden uitsluitend behouden voor weergavecompatibiliteit, blijven eigendom van hun respectieve eigenaren en vallen niet onder de MIT-licentie.
- Deze tool is afhankelijk van lokale sessiebestanden van Grok Bot desktop en interne protocollen die zonder voorafgaande kennisgeving kunnen wijzigen. De tool wordt geleverd zoals deze is, zonder garantie; gebruikers zijn zelf verantwoordelijk voor het beoordelen van upstream gebruiksvoorwaarden en compatibiliteitsrisico's.
