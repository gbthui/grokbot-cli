[English](../../README.md) | **Deutsch** | [All languages](INDEX.md)

# grokbot-cli

Ein Go-CLI-Client, der die lokal angemeldete Desktop-Sitzung von Grok Bot wiederverwendet.

## Überblick

`grokbot` liest lokale Anmeldedaten aus einer angemeldeten Desktop-Installation von Grok Bot, sodass sich Cloud-bot-Sitzungen direkt über das Terminal verwalten lassen: bots auflisten, Sitzungen erstellen oder löschen, Nachrichten mit Anhängen senden, asynchron auf Antworten warten, Options-Widgets oder Freigabekarten prüfen und beantworten sowie Connect RPC-Endpunkte des Backends oder Sandbox-Gateway-Endpunkte aufrufen.

Aufgaben laufen auf dem persistenten Debian-13-Cloud-Host von Grok Bot. Siehe [DESIGN.md](../../DESIGN.md) für Architekturgrenzen und [THREAT-MODEL.md](../../THREAT-MODEL.md) für das Sicherheitsmodell.

## Schnellstart

Auf einem Rechner kompilieren und installieren, der in der Grok Bot-Desktop-App angemeldet ist:

```powershell
go build -o bin/grokbot.exe .
# Oder in $GOPATH/bin installieren
go install .
```

Sitzung und Proxy-Einstellungen prüfen, anschließend einen temporären bot erstellen, eine Aufgabe senden und ihn danach wieder löschen:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Temporäre Prüfung"
grokbot send --agent TmpCheck --wait --timeout 180 "Aktuelles Cloud-Arbeitsverzeichnis prüfen und Ergebnis melden"
grokbot delete --agent TmpCheck
```

Standardmäßige `release`-Builds verwenden das Log-Level `warn` und geben Warnungen nur für Fallback-Pfade, fehlende Inhalte, Fehler beim Zurückschreiben von Token, HTTP 403-Upload-Fallbacks oder Wait-Timeouts/-Fehler nach `stderr` aus. So wird eine Binary erstellt, die standardmäßig `debug`-Logging verwendet:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Befehle

| Kategorie | Befehl | Beschreibung |
| --- | --- | --- |
| Konto & Konfiguration | `grokbot whoami` | Angemeldete E-Mail-Adresse, Team-ID und Ablaufzeit des Zugriffstokens anzeigen (weckt den Cloud-Host nicht). |
| | `grokbot config [init [--force] \| path]` | Aktive Konfiguration, Anzeigesprache, Log-Einstellungen und aufgelöste Proxys anzeigen; eine Standardkonfigurationsdatei erzeugen oder ihren Pfad ausgeben. |
| Host-Status | `grokbot box` | Standard-Cloud-Host wecken sowie Gateway-Hostname, Ausführungsstatus und Cluster-Informationen prüfen. |
| | `grokbot health` | Gateway-`/health` prüfen (weckt den Cloud-Host; beendet sich bei Fehlerhaftigkeit mit Exit-Code `1`). |
| Sitzungen | `grokbot agents` (Alias `list`) | Alle einzelnen bots des aktuellen Kontos auflisten (`*` markiert die zuletzt in der Desktop-App ausgewählte Sitzung). |
| | `grokbot create <Name> [Beschreibung]` (Alias `new`) | Neuen bot erstellen (bevorzugt Temporal-Sitzungen, sofern durch Backend-Funktionen unterstützt). |
| | `grokbot delete --agent <Name-oder-ID>` | Angegebenen bot löschen (bereinigt Backend-Einträge für Temporal-Sitzungen; bereinigt sowohl Backend- als auch Gateway-Einträge für Box-Sitzungen). |
| Nachrichten & Warten | `grokbot send [--agent <Name-oder-ID>] [--attach <Dateipfad>]... [--reply-to <Eintrags-ID> [--quote <Zitat>]] [--wait] [--timeout <Sekunden>] [<Nachricht>]` | Nachricht oder lokale Anhänge senden; `--from <Absender-bot>` (und `--to <Empfänger-bot>`) hinzufügen, um zwischen bots zu senden (`--attach` und `--quote` werden für Nachrichten zwischen bots nicht unterstützt). |
| | `grokbot agent-send --from <Absender-bot> --to <Empfänger-bot> [--reply-to <Eintrags-ID>] [--wait] [--timeout <Sekunden>] <Nachricht>` | Nachricht direkt von einem bot an einen anderen senden. |
| | `grokbot wait [--agent <Name-oder-ID>] [--nonce <nonce>] [--timeout <Sekunden>]` | Auf die Antwort zu `<nonce>` oder zur letzten Benutzernachricht warten. |
| | `grokbot tail [--agent <Name-oder-ID>] [--limit <Anzahl>]` | Aktuelle Verlaufs-Einträge anzeigen (Standard: `20`). |
| | `grokbot stop [--agent <Name-oder-ID>]` | Aktuell laufenden Durchlauf für den Ziel-bot unterbrechen. |
| Freigaben & Widgets | `grokbot pending [--agent <Name-oder-ID>]` | Ausstehende Options-Widgets oder Freigabekarten auflisten. |
| | `grokbot reply [--agent <Name-oder-ID>] [--entry <Eintrags-ID>] [--wait] [--timeout <Sekunden>] <Option-oder-Text>` | Auf ein ausstehendes Options-Widget antworten (per 1-basiertem Index, Bezeichnung oder benutzerdefiniertem Text, falls zulässig). |
| | `grokbot allow [--agent <Name-oder-ID>] [--entry <Eintrags-ID>] [--always] [--wait] [--timeout <Sekunden>]` | Ausstehende Berechtigung für lokales Tool oder Auto-Review-Karte genehmigen (standardmäßig einmalig; `--always` genehmigt ähnliche Aktionen dauerhaft). |
| | `grokbot deny [--agent <Name-oder-ID>] [--entry <Eintrags-ID>] [--wait] [--timeout <Sekunden>]` | Ausstehende Freigabeanfrage ablehnen. |
| Rohaufrufe | `grokbot call [--backend] <Befehl> [--body <JSON>] [--unsafe]` | Sandbox-Gateway-Befehl oder Backend-`GrokBotService`-RPC aufrufen (Schreibvorgänge und Methoden mit hohem Risiko erfordern `--unsafe`). |

Alle Befehle akzeptieren die globalen Flags `--config <Pfad>`, `--proxy <Proxy>`, `--lang <Sprache>`, `--debug`, `--log-level <silent|warn|debug>` und `--json` an beliebiger Position relativ zu Positionsargumenten; vor Nachrichten, die mit `-` beginnen, `--` verwenden. `--agent` kann zu `-a` abgekürzt werden. Fehlt die Angabe, wählt die CLI den zuletzt in der Desktop-App ausgewählten bot (oder den einzigen bot, falls nur einer existiert); andernfalls bricht sie mit einem Fehler ab, statt zu raten.

## Anzeigesprache (i18n)

CLI-Hilfe, Ausgabetexte, aus der Desktop-App gespiegelte Titel und Zusammenfassungen von Freigabekarten, Fehlermeldungen und `config init`-Kommentare unterstützen 32 Sprachen: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Rangfolge der Sprachauflösung:

1. `--lang <Sprache>`
2. Umgebungsvariable `GROKBOT_LANG`
3. Feld `lang` in `config.toml`
4. Betriebssystem-Anzeigesprache (prüft auf allen Plattformen die POSIX-Locale-Umgebungsvariablen `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG`; unter Windows zusätzlich Abfrage von `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName`, sofern nicht durch `LC_ALL=C` oder `POSIX` überschrieben)
5. Fallback auf `en`

Hinweise:
- Wird `"auto"` über `--lang`, `GROKBOT_LANG` oder `config.toml` übergeben, werden weitere explizite Überschreibungen übersprungen und es erfolgt ein Fallback auf die Betriebssystemerkennung (sowie auf `en`, falls die OS-Locale nicht zu den 32 unterstützten Sprachen gehört).
- Ein ungültiger expliziter Sprachwert in `--lang`, `GROKBOT_LANG` oder `config.toml` liefert sofort einen Fehler, statt stillschweigend zurückzufallen.
- Von Grok Bot-Desktop gespiegelte Texte auf Freigabekarten entsprechen in jeder Sprache wortwörtlich den Desktop-Strings.
- Zur Laufzeit werden nur `en` und der aktive Sprachkatalog geladen; `grokbot config --json` meldet die aktive Sprache und Quelle unter `"language"`.
- `--json`-Feldnamen und maschinelle Tokens ändern sich über Sprachen hinweg nie, während für Menschen lesbare Zusammenfassungsfelder wie `.cards[].detail` von `pending --json` und Fehlertexte die aktive Anzeigesprache verwenden.

## Proxy und Konfiguration

`grokbot config init` erstellt `~/.grokbot/config.toml` mit Kommentaren in der aktiven Anzeigesprache (siehe [config.example.toml](../../config.example.toml) und [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Konfigurationsdateien werden in folgender Reihenfolge gesucht: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` neben der ausführbaren Datei. Unbekannte TOML-Schlüssel schlagen bei der Validierung sofort fehl.

`[proxy]` unterstützt `auto` (Standard), `fixed`, `system`, `env` und `direct`, mit optionalen zielspezifischen Überschreibungen über `proxy.backend` (`api2.cursor.sh`) und `proxy.gateway` (das von `EnsureSandBox` zurückgegebene Sandbox-Gateway). Der Standardmodus `auto` prüft `proxy.url`, dann `HTTP(S)_PROXY` / `ALL_PROXY`, dann den Windows-Systemproxy und testet schließlich gängige lokale Proxy-Ports (`7890`, `7897`, `10809`, `10808`), mit Fallback auf eine direkte Verbindung, falls keiner verfügbar ist. Für einzelne Befehle kann `--proxy` verwendet werden.

## Asynchrones Warten und interaktive Karten

Bei länger laufenden Aufgaben empfiehlt es sich, asynchron mit `--json` (ohne `--wait`) zu senden, um `clientNonce` zu erhalten, und anschließend später oder im Hintergrund `grokbot wait --nonce <clientNonce>` auszuführen:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Tests ausführen und den Bericht nach /tmp/check/report.json schreiben"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` ist standardmäßig `180` Sekunden und begrenzt die gesamte Befehlsausführungszeit. Lokale Timeouts oder das Beenden des lokalen CLI-Prozesses schließen nur den Event-Stream, ohne den Remote-Durchlauf zu unterbrechen; das Warten lässt sich mit `grokbot wait --nonce <clientNonce>` fortsetzen. Nur `grokbot stop` bricht den Remote-Durchlauf ab.

Wenn `wait` `state: "needs-you"` zurückgibt, ausstehende Elemente mit `grokbot pending --agent <Name-oder-ID>` prüfen. `reply` für Widgets und `allow` / `deny` für Karten zu lokalen Tools und Auto-Review verwenden; Secret-Formulare, Anmeldeinformationsabfragen und Meeting-Einwilligungskarten werden in der Grok Bot-Desktop-App bearbeitet.

## Ausgabe, Logging und Exit-Codes

Normale Ausgaben und `--json`-Ergebnisse gehen nach `stdout`. Lokalisierte benutzerseitige Wartehinweise und Fehlermeldungen gehen nach `stderr`; Diagnose-Logs (`obsWarn` / `obsDebug`) gehen ebenfalls in einfachem technischem Englisch nach `stderr`.

- Release-Builds verwenden standardmäßig `warn` (Warnungen werden nur für Fallback-Pfade, fehlende Inhalte, Fehler beim Zurückschreiben von Anmeldedaten, HTTP 403-Upload-Fallbacks sowie Wait-Timeouts/-Fehler ausgegeben).
- `--debug` oder `--log-level debug` übergeben, um Anfrage- und Event-Stream-Logs zu erhalten. In Kombination mit `--json`, `GROKBOT_DEBUG=json` oder `GROKBOT_LOG_FORMAT=json` werden JSONL-Einträge nach `stderr` geschrieben.
- Diagnose-Logmeldungen (`obsDebug`, `obsWarn`) bleiben in allen Sprachen in einfachem technischem Englisch, damit Logs ohne Laufzeit-Template-Overhead durchsuchbar bleiben.

Exit-Codes:
- `0`: Befehl erfolgreich, oder `wait` endete mit `state` `"done"` oder `"needs-you"` (Skripte sollten `"state"` in der JSON-Ausgabe prüfen).
- `1`: Argument-/Konfigurationsfehler, Authentifizierungs- oder Netzwerkfehler, fehlerhaftes `/health`, oder `wait` endete mit `state` `"timeout"` oder `"error"`.
- `130`: Lokal durch `Ctrl-C` oder `SIGTERM` unterbrochen.

## Begleitende Skills

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Allgemeiner Skill für KI-Assistenten zum Aufrufen von `grokbot`, zusammen mit [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) und [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Ziel-Repository untersuchen und eine repository-lokale `.agents/grokbot.md` erzeugen.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): End-to-End-Checkliste für Änderungen und Verifizierung in diesem Repository.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Prüf- und Bereinigungs-Workflow ausgerichtet an [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) und [AGENTS.md](../../AGENTS.md).

## Anforderungen und Konventionen

- Go `1.27.4` oder neuer; unterstützt Windows (DPAPI und `Local State`), macOS (`/usr/bin/security` zum Lesen von `Grok Bot Safe Storage`) und Linux (`v10` `basic_text` oder `v11` `secret-tool` Secret Service), ausgeführt unter demselben Betriebssystemkonto, das bei Grok Bot-Desktop angemeldet ist.
- Die Systemproxy-Abfrage auf Nicht-Windows-Plattformen ist derzeit ein Stub; Proxys über `HTTP(S)_PROXY`, `ALL_PROXY` oder `config.toml` konfigurieren.
- Regeln für sichtbare Texte, Testregeln und Vor-Commit-Prüfungen sind in [AGENTS.md](../../AGENTS.md) dokumentiert.

## Lizenz und Haftungsausschluss

- Dieses Projekt steht unter der [MIT-Lizenz](../../LICENSE).
- `grokbot-cli` ist ein unabhängiger, inoffizieller CLI-Client und steht in keiner Verbindung zu xAI, Grok Bot oder Cursor und wird von diesen weder gebilligt noch gesponsert.
- `Grok Bot`, `xAI`, `Cursor` und andere in diesem Repository genannte Produkt- oder Dienstnamen sind Marken ihrer jeweiligen Inhaber. Aus der Grok Bot-Desktop-App übernommene Texte für Genehmigungskarten (`asar_*`-Einträge in `internal/i18n/locales/`) werden ausschließlich zur Anzeigekompatibilität beibehalten, bleiben Eigentum ihrer jeweiligen Inhaber und fallen nicht unter die MIT-Lizenz.
- Dieses Tool stützt sich auf lokale Sitzungsdateien der Grok Bot-Desktop-App sowie auf interne Protokolle, die sich ohne Vorankündigung ändern können. Es wird wie besehen und ohne Gewährleistung bereitgestellt; die Bewertung von Nutzungsbedingungen vorgelagerter Dienste und Kompatibilitätsrisiken liegt in der Verantwortung der Nutzer.
