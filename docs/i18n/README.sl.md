[English](../../README.md) | **Slovenščina** | [All languages](INDEX.md)

# grokbot-cli

Odjemalec CLI v jeziku Go, ki znova uporabi prijavljeno lokalno sejo namizne aplikacije Grok Bot.

## Pregled

`grokbot` bere lokalne poverilnice iz prijavljene namestitve namizne aplikacije Grok Bot, tako da lahko iz terminala upravljate seje botov v oblaku: izpisujete bote, ustvarjate ali brišete seje, pošiljate sporočila s prilogami, asinhrono čakate na odgovore, pregledujete in rešujete gradnike možnosti ali kartice za odobritev ter kličete končne točke Connect RPC zaledja ali prehoda peskovnika.

Opravila tečejo na trajnem gostitelju v oblaku z operacijskim sistemom Debian 13, ki ga zagotavlja Grok Bot. Meje arhitekture glejte v [DESIGN.md](../../DESIGN.md), varnostni model pa v [THREAT-MODEL.md](../../THREAT-MODEL.md).

## Hitri začetek

Prevedite in namestite na računalniku, ki je prijavljen v namizno aplikacijo Grok Bot:

```powershell
go build -o bin/grokbot.exe .
# Ali namestite v $GOPATH/bin
go install .
```

Preverite svojo sejo in nastavitve proxyja, nato ustvarite začasnega bota za pošiljanje opravila in ga na koncu izbrišite:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Začasno preverjanje"
grokbot send --agent TmpCheck --wait --timeout 180 "Preveri trenutni delovni imenik v oblaku in poročaj rezultat"
grokbot delete --agent TmpCheck
```

Privzete izdaje `release` uporabljajo raven beleženja `warn` in na `stderr` izpišejo opozorila le za nadomestne poti, manjkajočo vsebino, napake povratnega zapisa žetona, nadomestno nalaganje ob HTTP 403 ter poteke ali napake čakanja. Za prevajanje binarne datoteke, ki privzeto uporablja beleženje `debug`:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Ukazi

| Kategorija | Ukaz | Opis |
| --- | --- | --- |
| Račun in konfiguracija | `grokbot whoami` | Prikaže prijavljeni e-poštni naslov, ID ekipe in potek veljavnosti dostopnega žetona (ne prebudi gostitelja v oblaku). |
| | `grokbot config [init [--force] \| path]` | Prikaže aktivno konfiguracijo, jezik prikaza, nastavitve beleženja in razrešene proxyje; ustvari privzeto konfiguracijsko datoteko ali izpiše njeno pot. |
| Stanje gostitelja | `grokbot box` | Prebudi privzetega gostitelja v oblaku ter preveri ime gostitelja prehoda, stanje izvajanja in podatke o gruči. |
| | `grokbot health` | Preveri `/health` prehoda (prebudi gostitelja v oblaku; konča s kodo `1`, če ne deluje pravilno). |
| Seje | `grokbot agents` (vzdevek `list`) | Izpiše vse posamezne bote na trenutnem računu (`*` označuje sejo, ki je bila nazadnje izbrana v namizni aplikaciji). |
| | `grokbot create <ime> [opis]` (vzdevek `new`) | Ustvari novega bota (ima prednost seja Temporal, kadar to podpirajo zmožnosti zaledja). |
| | `grokbot delete --agent <ime-ali-id>` | Izbriše navedenega bota (počisti zapise zaledja za seje Temporal; počisti zapise zaledja in prehoda za seje box). |
| Sporočanje in čakanje | `grokbot send [--agent <ime-ali-id>] [--attach <pot-do-datoteke>]... [--reply-to <id-vnosa> [--quote <citat>]] [--wait] [--timeout <sekunde>] [<sporočilo>]` | Pošlje sporočilo ali lokalne priloge; dodajte `--from <bot-pošiljatelj>` (in `--to <bot-prejemnik>`) za pošiljanje med boti (`--attach` in `--quote` nista podprta pri pošiljanju med boti). |
| | `grokbot agent-send --from <bot-pošiljatelj> --to <bot-prejemnik> [--reply-to <id-vnosa>] [--wait] [--timeout <sekunde>] <sporočilo>` | Pošlje sporočilo neposredno od enega bota drugemu. |
| | `grokbot wait [--agent <ime-ali-id>] [--nonce <nonce>] [--timeout <sekunde>]` | Počaka na odgovor, ki ustreza `<nonce>`, ali na zadnje uporabniško sporočilo. |
| | `grokbot tail [--agent <ime-ali-id>] [--limit <število>]` | Prikaže nedavne vnose prepisa (privzeto `20`). |
| | `grokbot stop [--agent <ime-ali-id>]` | Prekine trenutno potekajočo potezo ciljnega bota. |
| Odobritve in gradniki | `grokbot pending [--agent <ime-ali-id>]` | Izpiše čakajoče gradnike možnosti ali kartice za odobritev. |
| | `grokbot reply [--agent <ime-ali-id>] [--entry <id-vnosa>] [--wait] [--timeout <sekunde>] <možnost-ali-besedilo>` | Odgovori na čakajoči gradnik možnosti (z indeksom od 1, oznako ali besedilom po meri, če je dovoljeno). |
| | `grokbot allow [--agent <ime-ali-id>] [--entry <id-vnosa>] [--always] [--wait] [--timeout <sekunde>]` | Odobri čakajočo kartico dovoljenja za lokalno orodje ali samodejnega pregleda (privzeto enkratno; `--always` trajno odobri podobna dejanja). |
| | `grokbot deny [--agent <ime-ali-id>] [--entry <id-vnosa>] [--wait] [--timeout <sekunde>]` | Zavrne čakajočo zahtevo za odobritev. |
| Neposredni klici | `grokbot call [--backend] <ukaz> [--body <JSON>] [--unsafe]` | Pokliče ukaz prehoda peskovnika ali RPC `GrokBotService` zaledja (pisanje in visoko tvegane metode zahtevajo `--unsafe`). |

Vsi ukazi sprejmejo globalne zastavice `--config <pot>`, `--proxy <proxy>`, `--lang <jezik>`, `--debug`, `--log-level <silent|warn|debug>` in `--json` na poljubnem mestu glede na pozicijske argumente; pred sporočili, ki se začnejo z `-`, uporabite `--`. `--agent` lahko skrajšate na `-a`. Če je izpuščena, CLI izbere bota, ki je bil nazadnje izbran v namizni aplikaciji (ali edinega bota, če obstaja le eden); sicer se konča z napako, namesto da bi ugibal.

## Jezik prikaza (i18n)

Pomoč CLI, izpisana besedila, naslovi in povzetki kartic za odobritev, zrcaljeni iz namizne aplikacije, sporočila o napakah in komentarji pri `config init` podpirajo 32 jezikov: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Prednostni vrstni red izbire jezika:

1. `--lang <jezik>`
2. Spremenljivka okolja `GROKBOT_LANG`
3. Polje `lang` v `config.toml`
4. Jezik prikaza OS (na vseh platformah preveri spremenljivke okolja POSIX `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG`; v sistemu Windows preveri tudi `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName`, razen če ju preglasi `LC_ALL=C` ali `POSIX`)
5. Privzeta možnost `en`

Opombe:
- Vrednost `"auto"` v `--lang`, `GROKBOT_LANG` ali `config.toml` preskoči preostale izrecne preglasitve in se zanaša na zaznavo OS (ter na `en`, če jezik OS ni med 32 podprtimi jeziki).
- Neveljavna izrecna vrednost jezika v `--lang`, `GROKBOT_LANG` ali `config.toml` takoj vrne napako, namesto da bi tiho prešla na privzeti jezik.
- Besedila kartic za odobritev, zrcaljena iz namizne aplikacije Grok Bot, se za vsak jezik dobesedno ujemajo z nizi namizne aplikacije.
- Med izvajanjem se naložita le `en` in katalog aktivnega jezika; `grokbot config --json` poroča o aktivnem jeziku in viru pod `"language"`.
- Imena polj `--json` in strojni žetoni se med jeziki nikoli ne spreminjajo, medtem ko berljiva polja s povzetki, kot sta `.cards[].detail` v `pending --json` in nizi napak, uporabljajo aktivni jezik prikaza.

## Proxy in konfiguracija

`grokbot config init` ustvari `~/.grokbot/config.toml` s komentarji v aktivnem jeziku prikaza (glejte [config.example.toml](../../config.example.toml) in [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Konfiguracijske datoteke se iščejo v vrstnem redu: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` ob izvedljivi datoteki. Neznani ključi TOML takoj povzročijo neuspeh preverjanja.

`[proxy]` podpira `auto` (privzeto), `fixed`, `system`, `env` in `direct`, z izbirnimi preglasitvami za posamezni cilj prek `proxy.backend` (`api2.cursor.sh`) in `proxy.gateway` (prehod peskovnika, ki ga vrne `EnsureSandBox`). Privzeti način `auto` preveri `proxy.url`, nato `HTTP(S)_PROXY` / `ALL_PROXY`, zatem sistemski proxy Windows in na koncu preizkusi pogosta lokalna vrata proxy (`7890`, `7897`, `10809`, `10808`), pri čemer preide na neposredno povezavo, če ni na voljo noben. Za preglasitev za posamezni ukaz uporabite `--proxy`.

## Asinhrono čakanje in interaktivne kartice

Pri dolgotrajnih opravilih zahtevo pošljite asinhrono z `--json` (brez `--wait`), da pridobite `clientNonce`, nato pa pozneje ali v ozadju zaženite `grokbot wait --nonce <clientNonce>`:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Zaženi teste in zapiši poročilo v /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` je privzeto `180` sekund in omejuje skupni čas izvajanja ukaza. Lokalne časovne omejitve ali zaprtje lokalnega procesa CLI zaprejo le tok dogodkov brez prekinitve oddaljenega izvajanja; čakanje lahko nadaljujete z `grokbot wait --nonce <clientNonce>`. Samo `grokbot stop` prekine oddaljeno izvajanje.

Ko čakanje vrne `state: "needs-you"`, preglejte čakajoče elemente z `grokbot pending --agent <ime-ali-id>`. Uporabite `reply` za gradnike ter `allow` / `deny` za kartice lokalnih orodij in samodejnega pregleda; obrazci za skrivnosti, pozivi za poverilnice in kartice soglasja za sestanek se obravnavajo v namizni aplikaciji Grok Bot.

## Izhod, beleženje in izhodne kode

Običajni izhod in rezultati `--json` gredo na `stdout`. Lokalizirana uporabniška obvestila o čakanju in napake gredo na `stderr`; diagnostični dnevniki (`obsWarn` / `obsDebug`) prav tako gredo na `stderr` v preprosti tehnični angleščini.

- Izdaje release privzeto uporabljajo `warn` (opozorila izpišejo le za nadomestne poti, manjkajočo vsebino, napake povratnega zapisa poverilnic, nadomestno nalaganje ob HTTP 403 ter poteke in napake čakanja).
- Dodajte `--debug` ali `--log-level debug` za dnevnike zahtev in toka dogodkov. V kombinaciji z `--json`, `GROKBOT_DEBUG=json` ali `GROKBOT_LOG_FORMAT=json` se zapisi JSONL zapišejo na `stderr`.
- Diagnostična sporočila dnevnikov (`obsDebug`, `obsWarn`) v vseh jezikih ostajajo v preprosti tehnični angleščini, tako da so dnevniki iskalni brez dodatne obremenitve predlog med izvajanjem.

Izhodne kode:
- `0`: Ukaz je uspel ali pa se je čakanje končalo s stanjem `state` `"done"` ali `"needs-you"` (skripte naj preverijo `"state"` v izhodu JSON).
- `1`: Napaka argumenta/konfiguracije, napaka overjanja ali omrežja, nedelujoč `/health` ali pa se je čakanje končalo s stanjem `state` `"timeout"` ali `"error"`.
- `130`: Lokalno prekinjeno s `Ctrl-C` ali `SIGTERM`.

## Spremljevalne veščine

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Splošna veščina za pomočnike AI, ki kličejo `grokbot`, z [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) in [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Pregleda ciljni repozitorij in ustvari lokalno datoteko `.agents/grokbot.md` v repozitoriju.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Celoten kontrolni seznam za spremembe in preverjanje v tem repozitoriju.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Potek pregleda in čiščenja v skladu z [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) in [AGENTS.md](../../AGENTS.md).

## Zahteve in dogovori

- Go `1.27.4` ali novejši; podpira Windows (DPAPI in `Local State`), macOS (`/usr/bin/security`, ki bere `Grok Bot Safe Storage`) in Linux (`v10` `basic_text` ali `v11` `secret-tool` Secret Service), zagnan pod istim računom OS, ki je prijavljen v namizno aplikacijo Grok Bot.
- Poizvedba po sistemskem proxyju na platformah, ki niso Windows, je trenutno nadomestek (stub); proxyje nastavite z `HTTP(S)_PROXY`, `ALL_PROXY` ali `config.toml`.
- Pravila za vidna besedila, pravila testiranja in preverjanja pred oddajo so dokumentirana v [AGENTS.md](../../AGENTS.md).

## Licenca in omejitev odgovornosti

- Ta projekt je izdan pod [licenco MIT](../../LICENSE).
- `grokbot-cli` je neodvisen, neuraden odjemalec CLI in ni povezan z xAI, Grok Bot ali Cursor ter ga ti ne podpirajo in ne sponzorirajo.
- `Grok Bot`, `xAI`, `Cursor` in druga imena izdelkov ali storitev, omenjena v tem repozitoriju, so blagovne znamke njihovih lastnikov. Besedilo kartic za odobritev, prevzeto iz namizne aplikacije Grok Bot (vnosi `asar_*` v `internal/i18n/locales/`), je ohranjeno izključno zaradi združljivosti prikaza, ostaja last ustreznih lastnikov in ni zajeto v licenci MIT.
- To orodje se zanaša na lokalne datoteke sej namizne aplikacije Grok Bot in notranje protokole, ki se lahko spremenijo brez predhodnega obvestila. Zagotovljeno je takšno, kot je, brez kakršnega koli jamstva; uporabniki so sami odgovorni za oceno pogojev uporabe izvornih storitev in tveganj glede združljivosti.
