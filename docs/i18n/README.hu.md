[English](../../README.md) | **Magyar** | [All languages](INDEX.md)

# grokbot-cli

A bejelentkezett helyi Grok Bot asztali munkamenetet újrahasznosító Go CLI-kliens.

## Áttekintés

A `grokbot` kiolvassa a helyi hitelesítő adatokat egy bejelentkezett Grok Bot asztali telepítésből, így a terminálból kezelheted a felhőbeli bot-munkameneteket: listázhatod a botokat, létrehozhatsz vagy törölhetsz munkameneteket, üzeneteket küldhetsz mellékletekkel, aszinkron módon várhatsz a válaszokra, megtekintheted és lezárhatod az opciós widgeteket vagy jóváhagyási kártyákat, valamint meghívhatod a backend Connect RPC vagy a sandbox-átjáró végpontjait.

A feladatok a Grok Bot által biztosított tartós Debian 13 felhőgazdagépen futnak. Az architekturális határokról lásd a [DESIGN.md](../../DESIGN.md), a biztonsági modellről pedig a [THREAT-MODEL.md](../../THREAT-MODEL.md) fájlt.

## Gyors kezdés

Fordítsd le és telepítsd egy olyan gépen, amely be van jelentkezve a Grok Bot asztali alkalmazásba:

```powershell
go build -o bin/grokbot.exe .
# Vagy telepítsd a $GOPATH/bin könyvtárba
go install .
```

Ellenőrizd a munkamenetet és a proxybeállításokat, majd hozz létre egy ideiglenes botot egy feladat elküldéséhez, végül töröld:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Ideiglenes ellenőrzés"
grokbot send --agent TmpCheck --wait --timeout 180 "Ellenőrizd az aktuális felhőbeli munkakönyvtárat és jelentsd az eredményt"
grokbot delete --agent TmpCheck
```

Az alapértelmezett `release` buildek a `warn` naplózási szintet használják, és csak visszalépési útvonalak, hiányzó tartalom, token-visszaírási hibák, HTTP 403 feltöltési visszalépés vagy várakozási időtúllépések/hibák esetén írnak figyelmeztetést a `stderr`-re. Alapértelmezésben `debug` naplózást használó bináris fordításához:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Parancsok

| Kategória | Parancs | Leírás |
| --- | --- | --- |
| Fiók és konfiguráció | `grokbot whoami` | A bejelentkezett e-mail-cím, a csapat-azonosító és a hozzáférési token lejáratának megjelenítése (nem ébreszti fel a felhőbeli gazdagépet). |
| | `grokbot config [init [--force] \| path]` | Az aktív konfiguráció, a megjelenítési nyelv, a naplózási beállítások és a feloldott proxyk megjelenítése; alapértelmezett konfigurációs fájl létrehozása vagy útvonalának kiírása. |
| Gazdagép állapota | `grokbot box` | Az alapértelmezett felhőbeli gazdagép felébresztése, valamint az átjáró gépnevének, futási állapotának és klaszterinformációinak lekérdezése. |
| | `grokbot health` | Az átjáró `/health` végpontjának ellenőrzése (felébreszti a felhőbeli gazdagépet; hibás állapot esetén `1` kilépési kóddal lép ki). |
| Munkamenetek | `grokbot agents` (alias: `list`) | Az aktuális fiók összes egyéni botjának listázása (`*` jelöli az asztali alkalmazásban utoljára kiválasztott munkamenetet). |
| | `grokbot create <név> [leírás]` (alias: `new`) | Új bot létrehozása (a Temporal-munkameneteket részesíti előnyben, ha a backend képességei támogatják). |
| | `grokbot delete --agent <név-vagy-id>` | A megadott bot törlése (Temporal-munkameneteknél törli a backend-bejegyzéseket; box-munkameneteknél a backend- és az átjáró-bejegyzéseket is törli). |
| Üzenetküldés és várakozás | `grokbot send [--agent <név-vagy-id>] [--attach <fájlútvonal>]... [--reply-to <bejegyzés-id> [--quote <idézet>]] [--wait] [--timeout <másodperc>] [<üzenet>]` | Üzenet vagy helyi mellékletek küldése; a `--from <küldő-bot>` (és `--to <címzett-bot>`) kapcsolóval botok között is küldhető (a `--attach` és a `--quote` nem támogatott botok közötti küldésnél). |
| | `grokbot agent-send --from <küldő-bot> --to <címzett-bot> [--reply-to <bejegyzés-id>] [--wait] [--timeout <másodperc>] <üzenet>` | Üzenet közvetlen küldése egyik bottól a másiknak. |
| | `grokbot wait [--agent <név-vagy-id>] [--nonce <nonce>] [--timeout <másodperc>]` | Várakozás a `<nonce>` értékhez vagy a legutóbbi felhasználói üzenethez tartozó válaszra. |
| | `grokbot tail [--agent <név-vagy-id>] [--limit <darab>]` | A legutóbbi átiratbejegyzések megjelenítése (alapértelmezett: `20`). |
| | `grokbot stop [--agent <név-vagy-id>]` | A célbot aktuálisan futó körének megszakítása. |
| Jóváhagyások és widgetek | `grokbot pending [--agent <név-vagy-id>]` | A függőben lévő opciós widgetek vagy jóváhagyási kártyák listázása. |
| | `grokbot reply [--agent <név-vagy-id>] [--entry <bejegyzés-id>] [--wait] [--timeout <másodperc>] <opció-vagy-szöveg>` | Válaszadás függőben lévő opciós widgetre (1-től induló sorszámmal, címkével vagy egyéni szöveggel, ha engedélyezett). |
| | `grokbot allow [--agent <név-vagy-id>] [--entry <bejegyzés-id>] [--always] [--wait] [--timeout <másodperc>]` | Függőben lévő helyieszköz-jogosultsági vagy automatikus ellenőrzési kártya jóváhagyása (alapértelmezés szerint egyszeri; a `--always` tartósan engedélyezi a hasonló műveleteket). |
| | `grokbot deny [--agent <név-vagy-id>] [--entry <bejegyzés-id>] [--wait] [--timeout <másodperc>]` | Függőben lévő jóváhagyási kérés elutasítása. |
| Nyers hívások | `grokbot call [--backend] <parancs> [--body <JSON>] [--unsafe]` | A sandbox-átjáró egy parancsának vagy a backend `GrokBotService` RPC-jének meghívása (az írási és magas kockázatú metódusokhoz `--unsafe` szükséges). |

Minden parancs elfogadja a globális `--config <útvonal>`, `--proxy <proxy>`, `--lang <nyelv>`, `--debug`, `--log-level <silent|warn|debug>` és `--json` kapcsolókat a pozicionális argumentumokhoz képest tetszőleges helyen; a `-` jellel kezdődő üzenetek előtt használj `--` elválasztót. A `--agent` rövidíthető `-a` alakban. Ha nincs megadva, a CLI az asztali alkalmazásban utoljára kiválasztott botot (vagy az egyetlen botot, ha csak egy létezik) választja ki; egyébként találgatás helyett hibával kilép.

## Megjelenítési nyelv (i18n)

A CLI-súgó, a kimeneti szövegek, az asztali alkalmazásból tükrözött jóváhagyási kártyák címei és összefoglalói, a hibaüzenetek és a `config init` megjegyzései 32 nyelvet támogatnak: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Nyelvfeloldási sorrend:

1. `--lang <nyelv>`
2. `GROKBOT_LANG` környezeti változó
3. A `config.toml` fájl `lang` mezője
4. Az operációs rendszer megjelenítési nyelve (minden platformon ellenőrzi az `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` POSIX környezeti változókat; Windowson lekérdezi a `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName` értékeket is, ha nem bírálja felül az `LC_ALL=C` vagy a `POSIX`)
5. Visszaállás `en` nyelvre

Megjegyzések:
- Az `"auto"` megadása a `--lang`, a `GROKBOT_LANG` vagy a `config.toml` beállításban átugorja a többi explicit felülbírálást, és az OS-észlelésre támaszkodik (illetve `en`-re, ha az OS nyelve nem szerepel a 32 támogatott nyelv között).
- A `--lang`, a `GROKBOT_LANG` vagy a `config.toml` érvénytelen explicit nyelvi értéke néma visszaállás helyett azonnal hibát ad vissza.
- A Grok Bot asztali alkalmazásból tükrözött jóváhagyási kártyák szövegezése minden nyelven szó szerint megegyezik az asztali alkalmazás szövegeivel.
- Futásidőben csak az `en` és az aktív nyelv katalógusa töltődik be; a `grokbot config --json` a `"language"` mezőben jelzi az aktív nyelvet és annak forrását.
- A `--json` mezőnevei és gépi tokenjei soha nem változnak a nyelvek között, míg az emberi olvasásra szánt összefoglaló mezők, például a `pending --json` `.cards[].detail` mezője és a hibaszövegek az aktív megjelenítési nyelvet használják.

## Proxy és konfiguráció

A `grokbot config init` létrehozza a `~/.grokbot/config.toml` fájlt az aktív megjelenítési nyelvű megjegyzésekkel (lásd a [config.example.toml](../../config.example.toml) és a [config.example.zh-CN.toml](../../config.example.zh-CN.toml) fájlokat). A konfigurációs fájlok keresési sorrendje: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> a futtatható fájl melletti `grokbot.toml`. Az ismeretlen TOML-kulcsok ellenőrzése azonnal hibát eredményez.

A `[proxy]` támogatja az `auto` (alapértelmezett), `fixed`, `system`, `env` és `direct` módokat, valamint opcionális célonkénti felülbírálást a `proxy.backend` (`api2.cursor.sh`) és `proxy.gateway` (az `EnsureSandBox` által visszaadott sandbox-átjáró) beállításokkal. Az alapértelmezett `auto` mód ellenőrzi a `proxy.url` értékét, majd a `HTTP(S)_PROXY` / `ALL_PROXY` változókat, ezután a Windows rendszerproxyt, végül a gyakori helyi proxyportokat (`7890`, `7897`, `10809`, `10808`), és ha egyik sem elérhető, közvetlen kapcsolatra vált. Parancsonkénti felülbíráláshoz használd a `--proxy` kapcsolót.

## Aszinkron várakozás és interaktív kártyák

Hosszabban futó feladatoknál küldd el a kérést aszinkron módon a `--json` kapcsolóval (`--wait` nélkül) a `clientNonce` lekéréséhez, majd futtasd a `grokbot wait --nonce <clientNonce>` parancsot később vagy a háttérben:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Futtasd a teszteket, és írd a jelentést a /tmp/check/report.json fájlba"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

A `--timeout` alapértelmezett értéke `180` másodperc, és a parancs teljes futási idejét korlátozza. A helyi időtúllépés vagy a helyi CLI-folyamat bezárása csak az eseményfolyamot zárja le a távoli futtatás megszakítása nélkül; a várakozás folytatható a `grokbot wait --nonce <clientNonce>` paranccsal. Csak a `grokbot stop` szakítja meg a távoli futtatást.

Ha a várakozás `state: "needs-you"` eredménnyel tér vissza, ellenőrizd a függőben lévő elemeket a `grokbot pending --agent <név-vagy-id>` paranccsal. A widgetekhez használd a `reply`, a helyi eszközök és az automatikus ellenőrzés kártyáihoz pedig az `allow` / `deny` parancsot; a titokűrlapokat, hitelesítőadat-kéréseket és megbeszéléshez kapcsolódó jóváhagyási kártyákat a Grok Bot asztali alkalmazásban kell kezelni.

## Kimenet, naplózás és kilépési kódok

A normál kimenet és a `--json` eredmények a `stdout`-ra kerülnek. A honosított, felhasználónak szóló várakozási értesítések és hibák a `stderr`-re íródnak; a diagnosztikai naplók (`obsWarn` / `obsDebug`) szintén a `stderr`-re kerülnek egyszerű szakmai angol nyelven.

- A release buildek alapértelmezése a `warn` (csak visszalépési útvonalak, hiányzó tartalom, hitelesítőadat-visszaírási hibák, HTTP 403 feltöltési visszalépés, valamint várakozási időtúllépések és hibák esetén ír ki figyelmeztetést).
- A kérések és az eseményfolyam naplózásához add meg a `--debug` vagy a `--log-level debug` kapcsolót. A `--json`, `GROKBOT_DEBUG=json` vagy `GROKBOT_LOG_FORMAT=json` használatával kombinálva JSONL rekordok íródnak a `stderr`-re.
- A diagnosztikai naplóüzenetek (`obsDebug`, `obsWarn`) minden nyelv esetén egyszerű szakmai angol nyelven maradnak, így a naplók futásidejű sablontöbblet nélkül kereshetők maradnak.

Kilépési kódok:
- `0`: A parancs sikeres volt, vagy a várakozás `"done"` vagy `"needs-you"` `state` értékkel fejeződött be (a szkripteknek ellenőrizniük kell a `"state"` mezőt a JSON-kimenetben).
- `1`: Argumentum-/konfigurációs hiba, hitelesítési vagy hálózati hiba, hibás `/health`, vagy a várakozás `"timeout"` vagy `"error"` `state` értékkel fejeződött be.
- `130`: Helyileg megszakítva `Ctrl-C`-vel vagy `SIGTERM`-mel.

## Kiegészítő skillek

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Általános skill a `grokbot` parancsot hívó AI-asszisztensekhez, a [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) és a [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md) útmutatókkal.
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Megvizsgálja a célrepót, és létrehoz egy helyi `.agents/grokbot.md` fájlt.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Teljes körű módosítási és ellenőrzési ellenőrzőlista ehhez a repozitóriumhoz.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Átvizsgálási és tisztítási munkafolyamat a [DESIGN.md](../../DESIGN.md), a [THREAT-MODEL.md](../../THREAT-MODEL.md) és az [AGENTS.md](../../AGENTS.md) alapján.

## Követelmények és konvenciók

- Go `1.27.4` vagy újabb; támogatja a Windows (DPAPI és `Local State`), a macOS (`/usr/bin/security` a `Grok Bot Safe Storage` olvasásához) és a Linux (`v10` `basic_text` vagy `v11` `secret-tool` Secret Service) rendszereket, ugyanazzal az OS-fiókkal futtatva, amely be van jelentkezve a Grok Bot asztali alkalmazásba.
- A rendszerproxy lekérdezése nem Windows-platformokon jelenleg csonk (stub); állítsd be a proxykat a `HTTP(S)_PROXY`, `ALL_PROXY` változókkal vagy a `config.toml` fájlban.
- A látható szövegekre vonatkozó szabályok, a tesztelési szabályok és a commit előtti ellenőrzések az [AGENTS.md](../../AGENTS.md) fájlban találhatók.

## Licenc és felelősségkizárás

- Ez a projekt az [MIT-licenc](../../LICENSE) alatt jelenik meg.
- A `grokbot-cli` egy független, nem hivatalos CLI-kliens, amely nem áll kapcsolatban az xAI-jal, a Grok Bottal vagy a Cursorral, és azok nem hagyják jóvá és nem szponzorálják.
- A `Grok Bot`, `xAI`, `Cursor` és az ebben a repozitóriumban említett egyéb termék- vagy szolgáltatásnevek a megfelelő tulajdonosaik védjegyei. A Grok Bot asztali alkalmazásból átvett jóváhagyási kártyák szövegezése (`asar_*` bejegyzések az `internal/i18n/locales/` könyvtárban) kizárólag a megjelenítési kompatibilitás érdekében szerepel, a megfelelő tulajdonosok tulajdona marad, és nem tartozik az MIT-licenc hatálya alá.
- Ez az eszköz a Grok Bot asztali alkalmazás helyi munkamenet-fájljaira és belső protokollokra támaszkodik, amelyek előzetes értesítés nélkül megváltozhatnak. A szoftver „ahogy van” állapotban, garancia nélkül áll rendelkezésre; az upstream szolgáltatási feltételek és a kompatibilitási kockázatok értékelése a felhasználók felelőssége.
