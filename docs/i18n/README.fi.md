[English](../../README.md) | **Suomi** | [All languages](INDEX.md)

# grokbot-cli

Go-komentoriviasiakas, joka käyttää uudelleen paikallista kirjautunutta Grok Bot -työpöytäistuntoa.

## Yleiskatsaus

`grokbot` lukee paikalliset tunnistetiedot kirjautuneesta Grok Bot -työpöytäasennuksesta, jotta voit hallita pilven bot-istuntoja päätteestä: listata botteja, luoda tai poistaa istuntoja, lähettää viestejä liitteineen, odottaa vastauksia asynkronisesti, tarkastella ja käsitellä valinta- tai hyväksyntäkortteja sekä kutsua backendin Connect RPC -päätepisteitä tai sandbox-gatewayn päätepisteitä.

Tehtävät ajetaan Grok Botin tarjoamalla pysyvällä Debian 13 -pilvi-isännällä. Katso arkkitehtuurirajat tiedostosta [DESIGN.md](../../DESIGN.md) ja tietoturvamalli tiedostosta [THREAT-MODEL.md](../../THREAT-MODEL.md).

## Pika-aloitus

Käännä ja asenna koneella, jolla on kirjauduttu Grok Bot -työpöytäsovellukseen:

```powershell
go build -o bin/grokbot.exe .
# Tai asenna hakemistoon $GOPATH/bin
go install .
```

Tarkista istunto ja välityspalvelinasetukset, luo sitten väliaikainen bot tehtävän lähettämistä varten ja poista se lopuksi:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Tilapäinen tarkistus"
grokbot send --agent TmpCheck --wait --timeout 180 "Tarkista nykyinen pilvityötilan hakemisto ja raportoi tulos"
grokbot delete --agent TmpCheck
```

Oletusarvoiset `release`-käännökset käyttävät lokitasoa `warn` ja tulostavat varoituksia `stderr`-virtaan vain varamenettelyistä, puuttuvasta sisällöstä, tokenin takaisinkirjoitusvirheistä, HTTP 403 -lähetyksen varamenettelystä sekä odotuksen aikakatkaisuista/virheistä. Näin käännät binäärin, joka käyttää oletuksena `debug`-lokitusta:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Komennot

| Luokka | Komento | Kuvaus |
| --- | --- | --- |
| Tili ja asetukset | `grokbot whoami` | Näytä kirjautunut sähköposti, tiimin tunnus ja pääsytokenin vanhenemisaika (ei herätä pilvi-isäntää). |
| | `grokbot config [init [--force] \| path]` | Näytä käytössä olevat asetukset, näyttökieli, lokiasetukset ja selvitetyt välityspalvelimet; luo oletusasetustiedosto tai tulosta sen polku. |
| Isännän tila | `grokbot box` | Herätä oletuspilvi-isäntä ja tarkastele gatewayn isäntänimeä, ajotilaa ja klusteritietoja. |
| | `grokbot health` | Tarkista gatewayn `/health` (herättää pilvi-isännän; poistuu koodilla `1`, jos gateway ei vastaa normaalisti). |
| Istunnot | `grokbot agents` (alias `list`) | Listaa kaikki nykyisen tilin yksittäiset botit (`*` merkitsee työpöytäsovelluksessa viimeksi valitun istunnon). |
| | `grokbot create <nimi> [kuvaus]` (alias `new`) | Luo uusi bot (suosii Temporal-istuntoja, kun backendin ominaisuudet tukevat niitä). |
| | `grokbot delete --agent <nimi-tai-id>` | Poista määritetty bot (tyhjentää backend-tietueet Temporal-istunnoista; tyhjentää sekä backend- että gateway-tietueet box-istunnoista). |
| Viestintä ja odotus | `grokbot send [--agent <nimi-tai-id>] [--attach <polku>]... [--reply-to <tietue-id> [--quote <lainaus>]] [--wait] [--timeout <sekuntia>] [<viesti>]` | Lähetä viesti tai paikallisia liitteitä; lisää `--from <lähettäjä-bot>` (ja `--to <vastaanottaja-bot>`) lähettääksesi bottien välillä (`--attach` ja `--quote` eivät ole tuettuja bottien välisissä lähetyksissä). |
| | `grokbot agent-send --from <lähettäjä-bot> --to <vastaanottaja-bot> [--reply-to <tietue-id>] [--wait] [--timeout <sekuntia>] <viesti>` | Lähetä viesti suoraan yhdeltä botilta toiselle. |
| | `grokbot wait [--agent <nimi-tai-id>] [--nonce <nonce>] [--timeout <sekuntia>]` | Odota kohdetta `<nonce>` tai viimeisintä käyttäjän viestiä vastaavaa vastausta. |
| | `grokbot tail [--agent <nimi-tai-id>] [--limit <määrä>]` | Näytä viimeisimmät transkription tietueet (oletus `20`). |
| | `grokbot stop [--agent <nimi-tai-id>]` | Keskeytä kohdebotin parhaillaan käynnissä oleva vuoro. |
| Hyväksynnät ja widgetit | `grokbot pending [--agent <nimi-tai-id>]` | Listaa odottavat valintawidgetit tai hyväksyntäkortit. |
| | `grokbot reply [--agent <nimi-tai-id>] [--entry <tietue-id>] [--wait] [--timeout <sekuntia>] <vaihtoehto-tai-teksti>` | Vastaa odottavaan valintawidgetiin (1-pohjaisella indeksillä, nimikkeellä tai mukautetulla tekstillä, jos sallittu). |
| | `grokbot allow [--agent <nimi-tai-id>] [--entry <tietue-id>] [--always] [--wait] [--timeout <sekuntia>]` | Hyväksy odottava paikallisen työkalun lupa tai auto-review-kortti (oletuksena kertaluonteisesti; `--always` hyväksyy vastaavat toiminnot pysyvästi). |
| | `grokbot deny [--agent <nimi-tai-id>] [--entry <tietue-id>] [--wait] [--timeout <sekuntia>]` | Hylkää odottava hyväksyntäpyyntö. |
| Suorat kutsut | `grokbot call [--backend] <komento> [--body <JSON>] [--unsafe]` | Kutsu sandbox-gatewayn komentoa tai backendin `GrokBotService` RPC:tä (kirjoitukset ja suuren riskin menetelmät vaativat valitsimen `--unsafe`). |

Kaikki komennot hyväksyvät yleiset valitsimet `--config <polku>`, `--proxy <proxy>`, `--lang <kieli>`, `--debug`, `--log-level <silent|warn|debug>` ja `--json` missä tahansa kohdassa suhteessa sijaintiparametreihin; käytä `--`-merkintää ennen `-`-merkillä alkavia viestejä. `--agent` voidaan lyhentää muotoon `-a`. Jos valitsin jätetään pois, komentorivityökalu valitsee työpöytäsovelluksessa viimeksi valitun botin (tai ainoan botin, jos vain yksi on olemassa); muutoin se päättyy virheeseen arvaamisen sijaan.

## Näyttökieli (i18n)

Komentoriviohjeet, tulostetekstit, työpöytäsovelluksesta peilatut hyväksyntäkorttien otsikot ja tiivistelmät, virheviestit ja `config init` -kommentit tukevat 32 kieltä: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Kielen valinnan etusijajärjestys:

1. `--lang <kieli>`
2. Ympäristömuuttuja `GROKBOT_LANG`
3. Tiedoston `config.toml` kenttä `lang`
4. Käyttöjärjestelmän näyttökieli (tarkistaa POSIX-ympäristömuuttujat `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` kaikilla alustoilla; Windowsissa kutsuu myös funktioita `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName`, ellei `LC_ALL=C` tai `POSIX` ohita niitä)
5. Varavaihtoehtona `en`

Huomautukset:
- Arvon `"auto"` antaminen valitsimessa `--lang`, muuttujassa `GROKBOT_LANG` tai tiedostossa `config.toml` ohittaa muut eksplisiittiset ohitukset ja palaa käyttöjärjestelmän kielen tunnistukseen (ja arvoon `en`, jos käyttöjärjestelmän kieli ei kuulu 32 tuetun kielen joukkoon).
- Virheellinen eksplisiittinen kieliarvo valitsimessa `--lang`, muuttujassa `GROKBOT_LANG` tai tiedostossa `config.toml` palauttaa virheen välittömästi ilman hiljaista varamenettelyä.
- Grok Bot -työpöytäsovelluksesta peilatut hyväksyntäkorttien sanamuodot vastaavat työpöytäsovelluksen merkkijonoja sanatarkasti kullakin kielellä.
- Ajonaikaisesti ladataan vain `en` ja aktiivisen kielen käännösluettelo; `grokbot config --json` raportoi aktiivisen kielen ja lähteen kentässä `"language"`.
- `--json`-kenttien nimet ja konekohtaiset tunnukset eivät muutu kielten välillä, kun taas ihmisen luettavat tiivistelmäkentät, kuten komennon `pending --json` kenttä `.cards[].detail` ja virhemerkkijonot, käyttävät aktiivista näyttökieltä.

## Välityspalvelin ja asetukset

`grokbot config init` luo tiedoston `~/.grokbot/config.toml` aktiivisella näyttökielellä kirjoitetuin kommentein (katso [config.example.toml](../../config.example.toml) ja [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Asetustiedostoja haetaan järjestyksessä: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` suoritettavan tiedoston vierestä. Tuntemattomat TOML-avaimet epäonnistuvat validoinnissa välittömästi.

`[proxy]` tukee arvoja `auto` (oletus), `fixed`, `system`, `env` ja `direct`, ja valinnaiset kohdekohtaiset ohitukset asetetaan kentillä `proxy.backend` (`api2.cursor.sh`) ja `proxy.gateway` (`EnsureSandBox`-kutsun palauttama sandbox-gateway). Oletustila `auto` tarkistaa kentän `proxy.url`, sitten muuttujat `HTTP(S)_PROXY` / `ALL_PROXY`, sitten Windowsin järjestelmävälityspalvelimen ja lopuksi tutkii yleiset paikalliset välityspalvelinportit (`7890`, `7897`, `10809`, `10808`) ja palaa suoraan yhteyteen, jos yhtään ei ole käytettävissä. Käytä valitsinta `--proxy` komentokohtaisiin ohituksiin.

## Asynkroninen odotus ja interaktiiviset kortit

Pitkäkestoisissa tehtävissä lähetä pyyntö asynkronisesti valitsimella `--json` (ilman `--wait`-valitsinta) saadaksesi `clientNonce`-arvon ja aja `grokbot wait --nonce <clientNonce>` myöhemmin tai taustalla:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Suorita testit ja kirjoita raportti tiedostoon /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` on oletuksena `180` sekuntia ja rajaa komennon kokonaissuoritusajan. Paikallinen aikakatkaisu tai paikallisen komentoriviprosessin sulkeminen sulkevat vain tapahtumavirran keskeyttämättä etäajoa; voit jatkaa odottamista komennolla `grokbot wait --nonce <clientNonce>`. Vain `grokbot stop` peruuttaa etäajon.

Kun odotus palauttaa tilan `state: "needs-you"`, tarkastele odottavia kohteita komennolla `grokbot pending --agent <nimi-tai-id>`. Käytä komentoa `reply` widgeteille ja komentoja `allow` / `deny` paikallisen työkalun ja auto-review-korteille; salaisuuslomakkeet, tunnistetietopyynnöt ja kokouksen suostumuskortit käsitellään Grok Bot -työpöytäsovelluksessa.

## Tuloste, lokitus ja poistumiskoodit

Normaali tuloste ja `--json`-tulokset ohjataan `stdout`-virtaan. Lokalisoidut käyttäjälle tarkoitetut odotusilmoitukset ja virheet ohjataan `stderr`-virtaan; vianetsintälokit (`obsWarn` / `obsDebug`) kirjoitetaan myös `stderr`-virtaan selkeänä teknisenä englannin kielenä.

- Release-käännöksissä oletustaso on `warn` (tulostaa varoituksia vain varamenettelyistä, puuttuvasta sisällöstä, tunnistetietojen takaisinkirjoitusvirheistä, HTTP 403 -lähetyksen varamenettelystä sekä odotuksen aikakatkaisuista/virheistä).
- Anna `--debug` tai `--log-level debug` saadaksesi pyyntö- ja tapahtumavirtalokit. Yhdistäminen arvoihin `--json`, `GROKBOT_DEBUG=json` tai `GROKBOT_LOG_FORMAT=json` kirjoittaa JSONL-tietueita `stderr`-virtaan.
- Vianetsintälokien viestit (`obsDebug`, `obsWarn`) pysyvät selkeänä teknisenä englannin kielenä kaikilla kielillä, jotta lokit pysyvät haettavina ilman ajonaikaista mallipohjakuormaa.

Poistumiskoodit:
- `0`: Komento onnistui tai odotus päättyi tilaan `state` `"done"` tai `"needs-you"` (skriptien tulee tarkistaa `"state"` JSON-tulosteesta).
- `1`: Parametri-/asetusvirhe, todennus- tai verkkovirhe, viallinen `/health` tai odotus päättyi tilaan `state` `"timeout"` tai `"error"`.
- `130`: Keskeytetty paikallisesti näppäinyhdistelmällä `Ctrl-C` tai signaalilla `SIGTERM`.

## Oheiset skillit

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Yleinen skill AI-avustajille komennon `grokbot` kutsumiseen, mukana [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) ja [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Tarkastaa kohderepositorion ja luo repositoriokohtaisen tiedoston `.agents/grokbot.md`.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Päästä päähän -muutos- ja tarkistuslista tälle repositoriolle.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Kartoitus- ja siivoustyönkulku, joka noudattaa tiedostoja [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) ja [AGENTS.md](../../AGENTS.md).

## Vaatimukset ja käytännöt

- Go `1.27.4` tai uudempi; tukee Windowsia (DPAPI ja `Local State`), macOS:ää (`/usr/bin/security` lukemassa kohdetta `Grok Bot Safe Storage`) ja Linuxia (`v10` `basic_text` tai `v11` `secret-tool` Secret Service), suoritettuna samalla käyttöjärjestelmätilillä, jolla on kirjauduttu Grok Bot -työpöytäsovellukseen.
- Järjestelmän välityspalvelimen haku muilla alustoilla kuin Windowsilla on toistaiseksi tynkätoteutus; määritä välityspalvelimet muuttujilla `HTTP(S)_PROXY`, `ALL_PROXY` tai tiedostolla `config.toml`.
- Näkyvän tekstin säännöt, testaussäännöt ja ennen committia suoritettavat tarkistukset on dokumentoitu tiedostossa [AGENTS.md](../../AGENTS.md).

## Lisenssi ja vastuuvapauslauseke

- Tämä projekti on julkaistu [MIT-lisenssillä](../../LICENSE).
- `grokbot-cli` on itsenäinen, epävirallinen CLI-asiakasohjelma, eikä se ole sidoksissa xAI:hin, Grok Botiin tai Cursoriin eikä niiden hyväksymä tai sponsoroima.
- `Grok Bot`, `xAI`, `Cursor` ja muut tässä repositoriossa mainitut tuote- tai palvelunimet ovat omistajiensa tavaramerkkejä. Grok Bot -työpöytäsovelluksesta peilattu hyväksyntäkorttien sanamuoto (`asar_*`-merkinnät hakemistossa `internal/i18n/locales/`) säilytetään ainoastaan näyttöyhteensopivuutta varten, pysyy omistajiensa omaisuutena eikä kuulu MIT-lisenssin piiriin.
- Tämä työkalu perustuu paikallisiin Grok Bot -työpöytäsovelluksen istuntotiedostoihin ja sisäisiin protokolliin, jotka voivat muuttua ilman ennakkoilmoitusta. Se toimitetaan sellaisenaan ilman takuuta; käyttäjät vastaavat itse ylävirran palveluiden käyttöehtojen ja yhteensopivuusriskien arvioinnista.
