[English](../../README.md) | **Čeština** | [All languages](INDEX.md)

# grokbot-cli

CLI klient v jazyce Go, který znovu využívá přihlášenou místní relaci desktopové aplikace Grok Bot.

## Přehled

`grokbot` čte místní přihlašovací údaje z přihlášené instalace desktopové aplikace Grok Bot, takže můžete z terminálu spravovat cloudové relace botů: vypisovat boty, vytvářet nebo mazat relace, odesílat zprávy s přílohami, asynchronně čekat na odpovědi, kontrolovat a vyřizovat widgety voleb nebo karty ke schválení a volat koncové body Connect RPC backendu nebo sandboxové brány.

Úlohy běží na trvalém cloudovém hostiteli Debian 13 poskytovaném službou Grok Bot. Architektonické hranice viz [DESIGN.md](../../DESIGN.md) a model zabezpečení viz [THREAT-MODEL.md](../../THREAT-MODEL.md).

## Rychlý start

Sestavte a nainstalujte na počítači přihlášeném do desktopové aplikace Grok Bot:

```powershell
go build -o bin/grokbot.exe .
# Nebo nainstalujte do $GOPATH/bin
go install .
```

Ověřte svou relaci a nastavení proxy, poté vytvořte dočasného bota, odešlete úlohu a následně jej smažte:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Dočasná kontrola"
grokbot send --agent TmpCheck --wait --timeout 180 "Ověř aktuální cloudový pracovní adresář a nahlas výsledek"
grokbot delete --agent TmpCheck
```

Výchozí sestavení `release` používají úroveň logování `warn` a vypisují varování na `stderr` pouze pro záložní cesty, chybějící obsah, selhání zpětného zápisu tokenu, záložní nahrání při HTTP 403 nebo vypršení/chyby čekání. Pro sestavení binárního souboru, který ve výchozím nastavení používá logování `debug`:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Příkazy

| Kategorie | Příkaz | Popis |
| --- | --- | --- |
| Účet a konfigurace | `grokbot whoami` | Zobrazí přihlášený e-mail, ID týmu a vypršení platnosti přístupového tokenu (neprobouzí cloudového hostitele). |
| | `grokbot config [init [--force] \| path]` | Zobrazí aktivní konfiguraci, jazyk zobrazení, nastavení logování a vyhodnocené proxy; vygeneruje výchozí konfigurační soubor nebo vypíše jeho cestu. |
| Stav hostitele | `grokbot box` | Probudí výchozího cloudového hostitele a zkontroluje název hostitele brány, stav běhu a informace o clusteru. |
| | `grokbot health` | Zkontroluje `/health` brány (probouzí cloudového hostitele; skončí s kódem `1`, pokud brána není v pořádku). |
| Relace | `grokbot agents` (alias `list`) | Vypíše všechny jednotlivé boty na aktuálním účtu (`*` označuje relaci naposledy vybranou v desktopové aplikaci). |
| | `grokbot create <název> [popis]` (alias `new`) | Vytvoří nového bota (upřednostňuje relace Temporal, pokud to možnosti backendu podporují). |
| | `grokbot delete --agent <název-nebo-id>` | Smaže zadaného bota (vymaže záznamy backendu u relací Temporal; vymaže záznamy backendu i brány u relací box). |
| Zprávy a čekání | `grokbot send [--agent <název-nebo-id>] [--attach <cesta-k-souboru>]... [--reply-to <id-záznamu> [--quote <citace>]] [--wait] [--timeout <sekundy>] [<zpráva>]` | Odešle zprávu nebo místní přílohy; přidejte `--from <odesílající-bot>` (a `--to <cílový-bot>`) pro odesílání mezi boty (`--attach` a `--quote` nejsou u zpráv mezi boty podporovány). |
| | `grokbot agent-send --from <odesílající-bot> --to <cílový-bot> [--reply-to <id-záznamu>] [--wait] [--timeout <sekundy>] <zpráva>` | Odešle zprávu přímo od jednoho bota druhému. |
| | `grokbot wait [--agent <název-nebo-id>] [--nonce <nonce>] [--timeout <sekundy>]` | Čeká na odpověď odpovídající `<nonce>` nebo na nejnovější uživatelskou zprávu. |
| | `grokbot tail [--agent <název-nebo-id>] [--limit <počet>]` | Zobrazí nedávné záznamy přepisu (výchozí `20`). |
| | `grokbot stop [--agent <název-nebo-id>]` | Přeruší aktuálně běžící tah cílového bota. |
| Schválení a widgety | `grokbot pending [--agent <název-nebo-id>]` | Vypíše čekající widgety voleb nebo karty ke schválení. |
| | `grokbot reply [--agent <název-nebo-id>] [--entry <id-záznamu>] [--wait] [--timeout <sekundy>] <volba-nebo-text>` | Odpoví na čekající widget volby (indexem počítaným od 1, popiskem nebo vlastním textem, je-li povolen). |
| | `grokbot allow [--agent <název-nebo-id>] [--entry <id-záznamu>] [--always] [--wait] [--timeout <sekundy>]` | Schválí čekající kartu oprávnění místního nástroje nebo automatické kontroly (ve výchozím nastavení jednorázově; `--always` schvaluje podobné akce trvale). |
| | `grokbot deny [--agent <název-nebo-id>] [--entry <id-záznamu>] [--wait] [--timeout <sekundy>]` | Zamítne čekající požadavek na schválení. |
| Přímá volání | `grokbot call [--backend] <příkaz> [--body <JSON>] [--unsafe]` | Vyvolá příkaz sandboxové brány nebo RPC `GrokBotService` backendu (zápisy a vysoce rizikové metody vyžadují `--unsafe`). |

Všechny příkazy přijímají globální přepínače `--config <cesta>`, `--proxy <proxy>`, `--lang <jazyk>`, `--debug`, `--log-level <silent|warn|debug>` a `--json` na libovolném místě vzhledem k pozičním argumentům; před zprávami začínajícími na `-` použijte `--`. `--agent` lze zkrátit na `-a`. Pokud je vynechán, CLI vybere bota naposledy vybraného v desktopové aplikaci (nebo jediného bota, pokud existuje jen jeden); v opačném případě skončí s chybou, místo aby hádalo.

## Jazyk zobrazení (i18n)

Nápověda CLI, výstupní texty, názvy a souhrny karet ke schválení převzaté z desktopové aplikace, chybové zprávy a komentáře vytvářené příkazem `config init` podporují 32 jazyků: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Pořadí přednosti výběru jazyka:

1. `--lang <jazyk>`
2. Proměnná prostředí `GROKBOT_LANG`
3. Pole `lang` v `config.toml`
4. Jazyk zobrazení OS (na všech platformách kontroluje proměnné prostředí POSIX `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG`; v systému Windows také dotazuje `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName`, pokud není přepsáno pomocí `LC_ALL=C` nebo `POSIX`)
5. Záložní hodnota `en`

Poznámky:
- Zadání `"auto"` v `--lang`, `GROKBOT_LANG` nebo `config.toml` přeskočí zbývající explicitní přepisy a přejde na detekci OS (a na `en`, pokud jazyk OS není mezi 32 podporovanými jazyky).
- Neplatná explicitní hodnota jazyka v `--lang`, `GROKBOT_LANG` nebo `config.toml` vrátí okamžitě chybu místo tichého přechodu na záložní hodnotu.
- Texty karet ke schválení převzaté z desktopové aplikace Grok Bot doslovně odpovídají řetězcům desktopové aplikace pro každý jazyk.
- Za běhu se načítá pouze `en` a katalog aktivního jazyka; `grokbot config --json` uvádí aktivní jazyk a zdroj pod klíčem `"language"`.
- Názvy polí `--json` a strojové tokeny se mezi jazyky nikdy nemění, zatímco lidsky čitelná souhrnná pole, například `.cards[].detail` u `pending --json` a chybové řetězce, používají aktivní jazyk zobrazení.

## Proxy a konfigurace

`grokbot config init` vytvoří `~/.grokbot/config.toml` s komentáři v aktivním jazyce zobrazení (viz [config.example.toml](../../config.example.toml) a [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Konfigurační soubory se vyhledávají v pořadí: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` vedle spustitelného souboru. Neznámé klíče TOML při ověření okamžitě selžou.

`[proxy]` podporuje režimy `auto` (výchozí), `fixed`, `system`, `env` a `direct` s volitelným samostatným přepsáním pro cíl pomocí `proxy.backend` (`api2.cursor.sh`) a `proxy.gateway` (sandboxová brána vrácená z `EnsureSandBox`). Výchozí režim `auto` zkontroluje `proxy.url`, poté `HTTP(S)_PROXY` / `ALL_PROXY`, následně systémovou proxy Windows a nakonec otestuje běžné místní porty proxy (`7890`, `7897`, `10809`, `10808`); pokud není žádná dostupná, přejde na přímé připojení. Pro přepsání pro jednotlivý příkaz použijte `--proxy`.

## Asynchronní čekání a interaktivní karty

U déle běžících úloh odešlete požadavek asynchronně s `--json` (bez `--wait`), abyste získali `clientNonce`, a poté spusťte `grokbot wait --nonce <clientNonce>` později nebo na pozadí:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Spusť testy a zapiš zprávu do /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` má výchozí hodnotu `180` sekund a omezuje celkovou dobu běhu příkazu. Místní vypršení času nebo ukončení místního procesu CLI pouze uzavře proud událostí bez přerušení vzdáleného běhu; v čekání můžete pokračovat pomocí `grokbot wait --nonce <clientNonce>`. Vzdálený běh zruší pouze `grokbot stop`.

Když čekání vrátí `state: "needs-you"`, zkontrolujte čekající položky pomocí `grokbot pending --agent <název-nebo-id>`. Pro widgety použijte `reply` a pro karty místního nástroje a automatické kontroly použijte `allow` / `deny`; formuláře pro tajné údaje, výzvy k přihlašovacím údajům a karty souhlasu se schůzkou se vyřizují v desktopové aplikaci Grok Bot.

## Výstup, logování a návratové kódy

Normální výstup a výsledky `--json` směrují na `stdout`. Lokalizovaná uživatelská upozornění při čekání a chyby směrují na `stderr`; diagnostické logy (`obsWarn` / `obsDebug`) směrují také na `stderr` v prosté technické angličtině.

- Sestavení release mají jako výchozí úroveň `warn` (vypisují varování pouze pro záložní cesty, chybějící obsah, selhání zpětného zápisu přihlašovacích údajů, záložní nahrání při HTTP 403 a vypršení či chyby čekání).
- Pro logy požadavků a proudu událostí zadejte `--debug` nebo `--log-level debug`. Kombinace s `--json`, `GROKBOT_DEBUG=json` nebo `GROKBOT_LOG_FORMAT=json` zapisuje záznamy JSONL na `stderr`.
- Diagnostické zprávy logu (`obsDebug`, `obsWarn`) zůstávají napříč všemi jazyky v prosté technické angličtině, aby logy zůstaly prohledávatelné bez režie šablon za běhu.

Návratové kódy:
- `0`: Příkaz uspěl nebo čekání skončilo se stavem `state` `"done"` či `"needs-you"` (skripty by měly kontrolovat `"state"` ve výstupu JSON).
- `1`: Chyba argumentu/konfigurace, selhání ověření nebo sítě, nefunkční `/health` nebo čekání skončilo se stavem `state` `"timeout"` či `"error"`.
- `130`: Přerušeno místně klávesou `Ctrl-C` nebo signálem `SIGTERM`.

## Doprovodné skills

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Obecný skill pro AI asistenty volající `grokbot`, s referencemi [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) a [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Zkontroluje cílový repozitář a vygeneruje místní soubor `.agents/grokbot.md` v repozitáři.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Kontrolní seznam změn a ověření od začátku do konce pro tento repozitář.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Postup revize a úklidu v souladu s [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) a [AGENTS.md](../../AGENTS.md).

## Požadavky a konvence

- Go `1.27.4` nebo novější; podporuje Windows (DPAPI a `Local State`), macOS (`/usr/bin/security` čtoucí `Grok Bot Safe Storage`) a Linux (`v10` `basic_text` nebo `v11` `secret-tool` Secret Service), spuštěno pod stejným účtem OS přihlášeným do desktopové aplikace Grok Bot.
- Vyhledávání systémové proxy na jiných platformách než Windows je v současnosti pouze zástupné; konfigurujte proxy přes `HTTP(S)_PROXY`, `ALL_PROXY` nebo `config.toml`.
- Pravidla pro viditelné texty, pravidla testování a kontroly před odevzdáním commitu jsou popsány v [AGENTS.md](../../AGENTS.md).

## Licence a vyloučení odpovědnosti

- Tento projekt je vydán pod [licencí MIT](../../LICENSE).
- `grokbot-cli` je nezávislý, neoficiální CLI klient a není spojen s xAI, Grok Bot ani Cursor, ani jimi není schválen či sponzorován.
- `Grok Bot`, `xAI`, `Cursor` a další názvy produktů nebo služeb uvedené v tomto repozitáři jsou ochrannými známkami příslušných vlastníků. Texty schvalovacích karet převzaté z desktopové aplikace Grok Bot (položky `asar_*` v `internal/i18n/locales/`) jsou zachovány výhradně pro kompatibilitu zobrazení, zůstávají majetkem příslušných vlastníků a nevztahuje se na ně licence MIT.
- Tento nástroj spoléhá na místní soubory relace desktopové aplikace Grok Bot a interní protokoly, které se mohou bez předchozího upozornění změnit. Je poskytován „tak, jak je“, bez jakékoli záruky; za posouzení podmínek používání nadřazené služby a rizik kompatibility odpovídají uživatelé.
