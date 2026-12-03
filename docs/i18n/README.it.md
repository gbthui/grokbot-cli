[English](../../README.md) | **Italiano** | [All languages](INDEX.md)

# grokbot-cli

Client CLI in Go che riutilizza la sessione locale dell'app desktop Grok Bot connessa.

## Panoramica

`grokbot` legge le credenziali locali da un'installazione desktop di Grok Bot connessa per consentire la gestione delle sessioni bot sul cloud dal terminale: elencare bot, creare o eliminare sessioni, inviare messaggi con allegati, attendere in modo asincrono le risposte, ispezionare e gestire widget di opzioni o schede di approvazione e invocare endpoint Connect RPC del backend o del gateway sandbox.

Le attività vengono eseguite sull'host cloud persistente Debian 13 fornito da Grok Bot. Vedi [DESIGN.md](../../DESIGN.md) per i confini architetturali e [THREAT-MODEL.md](../../THREAT-MODEL.md) per il modello di sicurezza.

## Avvio rapido

Compila e installa su una macchina connessa all'app desktop Grok Bot:

```powershell
go build -o bin/grokbot.exe .
# Oppure installa in $GOPATH/bin
go install .
```

Verifica la sessione e le impostazioni proxy, quindi crea un bot temporaneo per inviare un'attività ed eliminalo al termine:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Controllo temporaneo"
grokbot send --agent TmpCheck --wait --timeout 180 "Verifica la directory di lavoro cloud corrente e riporta il risultato"
grokbot delete --agent TmpCheck
```

Le build `release` predefinite utilizzano il livello di log `warn` e stampano avvisi su `stderr` solo per percorsi di fallback, contenuto mancante, errori di riscrittura del token, fallback di caricamento HTTP 403 o timeout/errori di attesa. Per compilare un binario con log `debug` predefinito:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Comandi

| Categoria | Comando | Descrizione |
| --- | --- | --- |
| Account e configurazione | `grokbot whoami` | Mostra l'email connessa, l'ID del team e la scadenza del token di accesso (non risveglia l'host cloud). |
| | `grokbot config [init [--force] \| path]` | Mostra la configurazione attiva, la lingua di visualizzazione, le impostazioni di log e i proxy risolti; genera un file di configurazione predefinito o ne stampa il percorso. |
| Stato dell'host | `grokbot box` | Risveglia l'host cloud predefinito e verifica il nome host del gateway, lo stato di esecuzione e le informazioni del cluster. |
| | `grokbot health` | Controlla `/health` del gateway (risveglia l'host cloud; esce con codice `1` se non integro). |
| Sessioni | `grokbot agents` (alias `list`) | Elenca tutti i singoli bot sull'account corrente (`*` indica l'ultima sessione selezionata nell'app desktop). |
| | `grokbot create <nome> [descrizione]` (alias `new`) | Crea un nuovo bot (preferisce sessioni Temporal quando supportate dalle capacità del backend). |
| | `grokbot delete --agent <nome-o-id>` | Elimina il bot specificato (rimuove i record del backend per le sessioni Temporal; rimuove sia i record del backend che quelli del gateway per le sessioni box). |
| Messaggistica e attesa | `grokbot send [--agent <nome-o-id>] [--attach <percorso-file>]... [--reply-to <id-voce> [--quote <citazione>]] [--wait] [--timeout <secondi>] [<messaggio>]` | Invia un messaggio o allegati locali; aggiungi `--from <bot-mittente>` (e `--to <bot-destinatario>`) per inviare tra bot (`--attach` e `--quote` non sono supportati per gli invii tra bot). |
| | `grokbot agent-send --from <bot-mittente> --to <bot-destinatario> [--reply-to <id-voce>] [--wait] [--timeout <secondi>] <messaggio>` | Invia un messaggio direttamente da un bot a un altro. |
| | `grokbot wait [--agent <nome-o-id>] [--nonce <nonce>] [--timeout <secondi>]` | Attende la risposta corrispondente a `<nonce>` o al messaggio utente più recente. |
| | `grokbot tail [--agent <nome-o-id>] [--limit <conteggio>]` | Mostra le voci recenti della trascrizione (predefinito `20`). |
| | `grokbot stop [--agent <nome-o-id>]` | Interrompe il turno attualmente in esecuzione per il bot di destinazione. |
| Approvazioni e widget | `grokbot pending [--agent <nome-o-id>]` | Elenca widget di opzioni o schede di approvazione in sospeso. |
| | `grokbot reply [--agent <nome-o-id>] [--entry <id-voce>] [--wait] [--timeout <secondi>] <opzione-o-testo>` | Risponde a un widget di opzioni in sospeso (tramite indice in base 1, etichetta o testo personalizzato se consentito). |
| | `grokbot allow [--agent <nome-o-id>] [--entry <id-voce>] [--always] [--wait] [--timeout <secondi>]` | Approva una scheda in sospeso per l'autorizzazione di uno strumento locale o per la revisione automatica (una sola volta per impostazione predefinita; `--always` approva azioni simili in modo permanente). |
| | `grokbot deny [--agent <nome-o-id>] [--entry <id-voce>] [--wait] [--timeout <secondi>]` | Rifiuta una richiesta di approvazione in sospeso. |
| Chiamate dirette | `grokbot call [--backend] <comando> [--body <JSON>] [--unsafe]` | Invoca un comando del gateway sandbox o una RPC `GrokBotService` del backend (scritture e metodi ad alto rischio richiedono `--unsafe`). |

Tutti i comandi accettano i flag globali `--config <percorso>`, `--proxy <proxy>`, `--lang <lingua>`, `--debug`, `--log-level <silent|warn|debug>` e `--json` in qualsiasi posizione rispetto agli argomenti posizionali; usa `--` prima dei messaggi che iniziano con `-`. `--agent` può essere abbreviato in `-a`. Se omesso, la CLI seleziona l'ultimo bot selezionato nell'app desktop (o l'unico bot se ne esiste solo uno); altrimenti esce con un errore invece di indovinare.

## Lingua di visualizzazione (i18n)

La guida CLI, il testo di output, i titoli e riepiloghi delle schede di approvazione replicati dall'app desktop, i messaggi di errore e i commenti di `config init` supportano 32 lingue: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Precedenza nella risoluzione della lingua:

1. `--lang <lingua>`
2. Variabile d'ambiente `GROKBOT_LANG`
3. Campo `lang` in `config.toml`
4. Lingua di visualizzazione del sistema operativo (controlla le variabili d'ambiente POSIX `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` su tutte le piattaforme; su Windows interroga anche `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName` se non sovrascritto da `LC_ALL=C` o `POSIX`)
5. Fallback su `en`

Note:
- Passare `"auto"` in `--lang`, `GROKBOT_LANG` o `config.toml` salta le altre sostituzioni esplicite e ripiega sul rilevamento del sistema operativo (e su `en` se la locale del sistema non rientra nelle 32 lingue supportate).
- Un valore di lingua esplicito non valido in `--lang`, `GROKBOT_LANG` o `config.toml` restituisce immediatamente un errore invece di effettuare un fallback silenzioso.
- Il testo delle schede di approvazione replicato dall'app desktop Grok Bot corrisponde esattamente alle stringhe desktop per ogni lingua.
- A runtime vengono caricati solo `en` e il catalogo della lingua attiva; `grokbot config --json` riporta la lingua attiva e la relativa origine sotto `"language"`.
- I nomi dei campi `--json` e i token macchina non cambiano mai tra le lingue, mentre i campi di riepilogo leggibili come `.cards[].detail` di `pending --json` e le stringhe di errore utilizzano la lingua di visualizzazione attiva.

## Proxy e configurazione

`grokbot config init` crea `~/.grokbot/config.toml` con commenti nella lingua di visualizzazione attiva (vedi [config.example.toml](../../config.example.toml) e [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). I file di configurazione vengono cercati nell'ordine: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` accanto all'eseguibile. Chiavi TOML sconosciute fanno fallire immediatamente la convalida.

`[proxy]` supporta `auto` (predefinito), `fixed`, `system`, `env` e `direct`, con sostituzioni opzionali per singola destinazione tramite `proxy.backend` (`api2.cursor.sh`) e `proxy.gateway` (gateway sandbox restituito da `EnsureSandBox`). La modalità predefinita `auto` controlla `proxy.url`, poi `HTTP(S)_PROXY` / `ALL_PROXY`, poi il proxy di sistema Windows e infine verifica le comuni porte proxy locali (`7890`, `7897`, `10809`, `10808`), ripiegando sulla connessione diretta quando nessuna è disponibile. Usa `--proxy` per sostituzioni per singolo comando.

## Attesa asincrona e schede interattive

Per attività lunghe, invia la richiesta in modo asincrono con `--json` (senza `--wait`) per ottenere `clientNonce`, quindi esegui `grokbot wait --nonce <clientNonce>` in seguito o in background:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Esegui i test e scrivi il report in /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` ha come valore predefinito `180` secondi e limita il tempo totale di esecuzione del comando. I timeout locali o la chiusura del processo CLI locale chiudono solo il flusso eventi senza interrompere l'esecuzione remota; puoi riprendere l'attesa con `grokbot wait --nonce <clientNonce>`. Solo `grokbot stop` annulla l'esecuzione remota.

Quando l'attesa restituisce `state: "needs-you"`, ispeziona gli elementi in sospeso con `grokbot pending --agent <nome-o-id>`. Usa `reply` per i widget e `allow` / `deny` per le schede di strumenti locali e revisione automatica; i moduli per i segreti, le richieste di credenziali e le schede di consenso alle riunioni vengono gestiti nell'app desktop Grok Bot.

## Output, log e codici di uscita

L'output normale e i risultati `--json` vengono scritti su `stdout`. Gli avvisi di attesa localizzati destinati all'utente e gli errori vanno su `stderr`; anche i log di diagnostica (`obsWarn` / `obsDebug`) vanno su `stderr` in inglese tecnico semplice.

- Le build release usano per impostazione predefinita `warn` (stampando avvisi solo per percorsi di fallback, contenuto mancante, errori di riscrittura delle credenziali, fallback di caricamento HTTP 403 e timeout o errori di attesa).
- Passa `--debug` o `--log-level debug` per ottenere i log delle richieste e del flusso eventi. In combinazione con `--json`, `GROKBOT_DEBUG=json` o `GROKBOT_LOG_FORMAT=json`, scrive record JSONL su `stderr`.
- I messaggi di log diagnostici (`obsDebug`, `obsWarn`) restano in inglese tecnico semplice in tutte le lingue, in modo che i log rimangano ricercabili senza overhead dei template a runtime.

Codici di uscita:
- `0`: Comando riuscito, oppure attesa terminata con `state` `"done"` o `"needs-you"` (gli script devono controllare `"state"` nell'output JSON).
- `1`: Errore di argomento o configurazione, errore di autenticazione o di rete, `/health` non integro, oppure attesa terminata con `state` `"timeout"` o `"error"`.
- `130`: Interrotto localmente da `Ctrl-C` o `SIGTERM`.

## Skill complementari

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Skill generale per gli assistenti IA che invocano `grokbot`, con [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) e [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Ispeziona un repository di destinazione e genera un `.agents/grokbot.md` locale del repository.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Checklist completa di modifica e verifica per questo repository.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Flusso di analisi e pulizia allineato con [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) e [AGENTS.md](../../AGENTS.md).

## Requisiti e convenzioni

- Go `1.27.4` o successivo; supporta Windows (DPAPI e `Local State`), macOS (`/usr/bin/security` che legge `Grok Bot Safe Storage`) e Linux (`v10` `basic_text` o `v11` `secret-tool` Secret Service), eseguito con lo stesso account del sistema operativo connesso all'app desktop Grok Bot.
- La ricerca del proxy di sistema su piattaforme diverse da Windows è attualmente uno stub; configura i proxy tramite `HTTP(S)_PROXY`, `ALL_PROXY` o `config.toml`.
- Le regole per i testi visibili, le regole di test e i controlli pre-commit sono documentati in [AGENTS.md](../../AGENTS.md).

## Licenza e dichiarazione di non responsabilità

- Questo progetto è rilasciato sotto [licenza MIT](../../LICENSE).
- `grokbot-cli` è un client CLI indipendente e non ufficiale e non è affiliato, approvato né sponsorizzato da xAI, Grok Bot o Cursor.
- `Grok Bot`, `xAI`, `Cursor` e gli altri nomi di prodotti o servizi menzionati in questo repository sono marchi dei rispettivi proprietari. I testi delle schede di approvazione rispecchiati dall'app desktop Grok Bot (voci `asar_*` in `internal/i18n/locales/`) sono mantenuti esclusivamente per compatibilità di visualizzazione, rimangono di proprietà dei rispettivi titolari e non sono coperti dalla licenza MIT.
- Questo strumento si basa su file di sessione locali dell'app desktop Grok Bot e su protocolli interni che possono cambiare senza preavviso. È fornito così com'è, senza alcuna garanzia; gli utenti sono responsabili della valutazione dei termini di servizio upstream e dei rischi di compatibilità.
