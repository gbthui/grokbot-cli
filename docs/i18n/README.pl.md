[English](../../README.md) | **Polski** | [All languages](INDEX.md)

# grokbot-cli

Klient CLI w Go korzystający z zalogowanej lokalnej sesji aplikacji desktopowej Grok Bot.

## Przegląd

`grokbot` odczytuje lokalne dane uwierzytelniające z zalogowanej instalacji desktopowej Grok Bot, co pozwala zarządzać sesjami botów w chmurze z poziomu terminala: wyświetlać listę botów, tworzyć i usuwać sesje, wysyłać wiadomości z załącznikami, asynchronicznie czekać na odpowiedzi, sprawdzać i rozstrzygać widżety opcji lub karty zatwierdzenia oraz wywoływać punkty końcowe Connect RPC backendu lub bramy sandboxa.

Zadania są wykonywane na trwałym hoście w chmurze z systemem Debian 13 udostępnianym przez Grok Bot. Granice architektury opisuje [DESIGN.md](../../DESIGN.md), a model bezpieczeństwa [THREAT-MODEL.md](../../THREAT-MODEL.md).

## Szybki start

Zbuduj i zainstaluj na maszynie zalogowanej do aplikacji desktopowej Grok Bot:

```powershell
go build -o bin/grokbot.exe .
# Lub zainstaluj w $GOPATH/bin
go install .
```

Zweryfikuj sesję i ustawienia proxy, a następnie utwórz tymczasowego bota, wyślij zadanie i usuń go po zakończeniu:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Tymczasowa kontrola"
grokbot send --agent TmpCheck --wait --timeout 180 "Sprawdź bieżący katalog roboczy w chmurze i podaj wynik"
grokbot delete --agent TmpCheck
```

Domyślne kompilacje `release` używają poziomu logowania `warn` i wypisują ostrzeżenia na `stderr` wyłącznie dla ścieżek zastępczych, brakującej treści, błędów zapisu zwrotnego tokenu, awaryjnego przesyłania po HTTP 403 oraz przekroczeń limitu czasu lub błędów oczekiwania. Aby zbudować plik binarny z domyślnym logowaniem `debug`:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Polecenia

| Kategoria | Polecenie | Opis |
| --- | --- | --- |
| Konto i konfiguracja | `grokbot whoami` | Wyświetla zalogowany adres e-mail, ID zespołu i czas wygaśnięcia tokenu dostępu (nie wybudza hosta w chmurze). |
| | `grokbot config [init [--force] \| path]` | Wyświetla aktywną konfigurację, język interfejsu, ustawienia logowania i ustalone proxy; generuje domyślny plik konfiguracyjny lub wypisuje jego ścieżkę. |
| Stan hosta | `grokbot box` | Wybudza domyślnego hosta w chmurze oraz sprawdza nazwę hosta bramy, stan działania i informacje o klastrze. |
| | `grokbot health` | Sprawdza `/health` bramy (wybudza hosta w chmurze; kończy działanie z kodem `1`, jeśli brama nie działa prawidłowo). |
| Sesje | `grokbot agents` (alias `list`) | Wyświetla wszystkie pojedyncze boty na bieżącym koncie (`*` oznacza sesję ostatnio wybraną w aplikacji desktopowej). |
| | `grokbot create <nazwa> [opis]` (alias `new`) | Tworzy nowego bota (preferuje sesje Temporal, jeśli obsługują to możliwości backendu). |
| | `grokbot delete --agent <nazwa-lub-id>` | Usuwa wskazanego bota (czyści wpisy w backendzie dla sesji Temporal; czyści wpisy w backendzie i bramie dla sesji box). |
| Wiadomości i oczekiwanie | `grokbot send [--agent <nazwa-lub-id>] [--attach <ścieżka-pliku>]... [--reply-to <id-wpisu> [--quote <cytat>]] [--wait] [--timeout <sekundy>] [<wiadomość>]` | Wysyła wiadomość lub lokalne załączniki; dodaj `--from <bot-nadawca>` (oraz `--to <bot-odbiorca>`), aby wysyłać między botami (`--attach` i `--quote` nie są obsługiwane w wiadomościach między botami). |
| | `grokbot agent-send --from <bot-nadawca> --to <bot-odbiorca> [--reply-to <id-wpisu>] [--wait] [--timeout <sekundy>] <wiadomość>` | Wysyła wiadomość bezpośrednio od jednego bota do drugiego. |
| | `grokbot wait [--agent <nazwa-lub-id>] [--nonce <nonce>] [--timeout <sekundy>]` | Czeka na odpowiedź pasującą do `<nonce>` lub do najnowszej wiadomości użytkownika. |
| | `grokbot tail [--agent <nazwa-lub-id>] [--limit <liczba>]` | Wyświetla ostatnie wpisy transkrypcji (domyślnie `20`). |
| | `grokbot stop [--agent <nazwa-lub-id>]` | Przerywa bieżącą turę docelowego bota. |
| Zatwierdzenia i widżety | `grokbot pending [--agent <nazwa-lub-id>]` | Wyświetla oczekujące widżety opcji lub karty zatwierdzenia. |
| | `grokbot reply [--agent <nazwa-lub-id>] [--entry <id-wpisu>] [--wait] [--timeout <sekundy>] <opcja-lub-tekst>` | Odpowiada na oczekujący widżet opcji (przez indeks liczony od 1, etykietę lub własny tekst, jeśli jest dozwolony). |
| | `grokbot allow [--agent <nazwa-lub-id>] [--entry <id-wpisu>] [--always] [--wait] [--timeout <sekundy>]` | Zatwierdza oczekującą kartę uprawnień lokalnego narzędzia lub automatycznego sprawdzania (domyślnie jednorazowo; `--always` zezwala na podobne akcje na stałe). |
| | `grokbot deny [--agent <nazwa-lub-id>] [--entry <id-wpisu>] [--wait] [--timeout <sekundy>]` | Odrzuca oczekujące żądanie zatwierdzenia. |
| Wywołania bezpośrednie | `grokbot call [--backend] <polecenie> [--body <JSON>] [--unsafe]` | Wywołuje polecenie bramy sandboxa lub RPC `GrokBotService` backendu (zapisy i metody wysokiego ryzyka wymagają `--unsafe`). |

Wszystkie polecenia akceptują globalne flagi `--config <ścieżka>`, `--proxy <proxy>`, `--lang <język>`, `--debug`, `--log-level <silent|warn|debug>` oraz `--json` w dowolnej pozycji względem argumentów pozycyjnych; przed wiadomościami zaczynającymi się od `-` użyj `--`. `--agent` można skrócić do `-a`. W przypadku pominięcia flagi CLI wybiera bota ostatnio zaznaczonego w aplikacji desktopowej (lub jedynego bota, jeśli istnieje tylko jeden); w przeciwnym razie kończy działanie błędem zamiast zgadywać.

## Język interfejsu (i18n)

Pomoc CLI, komunikaty wyjściowe, tytuły i podsumowania kart zatwierdzenia odwzorowane z aplikacji desktopowej, komunikaty o błędach oraz komentarze generowane przez `config init` obsługują 32 języki: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Kolejność ustalania języka:

1. `--lang <język>`
2. Zmienna środowiskowa `GROKBOT_LANG`
3. Pole `lang` w pliku `config.toml`
4. Język interfejsu systemu operacyjnego (na wszystkich platformach sprawdza zmienne środowiskowe POSIX `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG`; w systemie Windows odpytuje także `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName`, o ile nie nadpisano przez `LC_ALL=C` lub `POSIX`)
5. Wartość zapasowa `en`

Uwagi:
- Podanie `"auto"` w `--lang`, `GROKBOT_LANG` lub `config.toml` pomija pozostałe jawne nadpisania i przechodzi do wykrywania języka systemu (oraz `en`, jeśli język systemu nie należy do 32 obsługiwanych języków).
- Nieprawidłowa jawna wartość języka w `--lang`, `GROKBOT_LANG` lub `config.toml` natychmiast zwraca błąd zamiast cichego przejścia na wartość zapasową.
- Treści kart zatwierdzenia odwzorowane z aplikacji desktopowej Grok Bot odpowiadają dokładnie napisom z aplikacji desktopowej dla każdego języka.
- W czasie działania ładowane są wyłącznie `en` oraz katalog aktywnego języka; `grokbot config --json` podaje aktywny język i jego źródło w polu `"language"`.
- Nazwy pól `--json` i tokeny maszynowe nigdy nie zmieniają się między językami, natomiast pola podsumowań czytelne dla człowieka, takie jak `.cards[].detail` w `pending --json` oraz komunikaty o błędach, używają aktywnego języka interfejsu.

## Proxy i konfiguracja

`grokbot config init` tworzy plik `~/.grokbot/config.toml` z komentarzami w aktywnym języku interfejsu (zobacz [config.example.toml](../../config.example.toml) oraz [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Pliki konfiguracyjne są wyszukiwane w kolejności: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` obok pliku wykonywalnego. Nieznane klucze TOML powodują natychmiastowy błąd walidacji.

`[proxy]` obsługuje tryby `auto` (domyślny), `fixed`, `system`, `env` i `direct`, z opcjonalnymi nadpisaniami dla poszczególnych celów przez `proxy.backend` (`api2.cursor.sh`) oraz `proxy.gateway` (brama sandboxa zwrócona przez `EnsureSandBox`). Domyślny tryb `auto` sprawdza kolejno `proxy.url`, zmienne `HTTP(S)_PROXY` / `ALL_PROXY`, systemowe proxy Windows, a na końcu typowe lokalne porty proxy (`7890`, `7897`, `10809`, `10808`), przechodząc na połączenie bezpośrednie, jeśli żaden nie jest dostępny. Aby nadpisać ustawienie dla pojedynczego polecenia, użyj `--proxy`.

## Oczekiwanie asynchroniczne i karty interaktywne

W przypadku długotrwałych zadań wyślij je asynchronicznie z `--json` (bez `--wait`), aby uzyskać `clientNonce`, a następnie uruchom `grokbot wait --nonce <clientNonce>` później lub w tle:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Uruchom testy i zapisz raport w /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` ma domyślną wartość `180` sekund i ogranicza całkowity czas wykonania polecenia. Lokalny limit czasu lub zamknięcie lokalnego procesu CLI zamyka tylko strumień zdarzeń bez przerywania zdalnego wykonania; oczekiwanie można wznowić za pomocą `grokbot wait --nonce <clientNonce>`. Tylko `grokbot stop` przerywa zdalne wykonanie.

Gdy oczekiwanie zwróci `state: "needs-you"`, sprawdź oczekujące pozycje przez `grokbot pending --agent <nazwa-lub-id>`. Użyj `reply` dla widżetów oraz `allow` / `deny` dla kart lokalnych narzędzi i automatycznego sprawdzania; formularze sekretów, prośby o dane uwierzytelniające oraz karty zgody na spotkanie obsługuje się w aplikacji desktopowej Grok Bot.

## Wyjście, logowanie i kody wyjścia

Standardowe wyjście i wyniki `--json` trafiają na `stdout`. Zlokalizowane komunikaty oczekiwania dla użytkownika oraz błędy trafiają na `stderr`; logi diagnostyczne (`obsWarn` / `obsDebug`) również trafiają na `stderr` w zwięzłym technicznym języku angielskim.

- Kompilacje release domyślnie używają poziomu `warn` (wypisując ostrzeżenia wyłącznie dla ścieżek zastępczych, brakującej treści, błędów zapisu zwrotnego danych uwierzytelniających, awaryjnego przesyłania po HTTP 403 oraz przekroczeń limitu czasu lub błędów oczekiwania).
- Dodaj `--debug` lub `--log-level debug`, aby uzyskać logi żądań i strumienia zdarzeń. Połączenie z `--json`, `GROKBOT_DEBUG=json` lub `GROKBOT_LOG_FORMAT=json` zapisuje rekordy JSONL na `stderr`.
- Komunikaty logów diagnostycznych (`obsDebug`, `obsWarn`) pozostają w zwięzłym technicznym języku angielskim we wszystkich wersjach językowych, aby logi pozostały przeszukiwalne bez narzutu szablonów w czasie wykonania.

Kody wyjścia:
- `0`: Polecenie zakończyło się powodzeniem lub oczekiwanie zakończyło się ze stanem `state` równym `"done"` albo `"needs-you"` (skrypty powinny sprawdzać pole `"state"` w wyjściu JSON).
- `1`: Błąd argumentu/konfiguracji, błąd uwierzytelniania lub sieci, niesprawny `/health` albo oczekiwanie zakończone ze stanem `state` równym `"timeout"` lub `"error"`.
- `130`: Przerwano lokalnie przez `Ctrl-C` lub `SIGTERM`.

## Powiązane skille

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Ogólny skill dla asystentów AI wywołujących `grokbot`, wraz z [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) oraz [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Analizuje docelowe repozytorium i generuje lokalny plik `.agents/grokbot.md`.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Pełna lista kontrolna zmian i weryfikacji dla tego repozytorium.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Przegląd i porządkowanie kodu zgodne z [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) oraz [AGENTS.md](../../AGENTS.md).

## Wymagania i konwencje

- Go `1.27.4` lub nowszy; obsługuje Windows (DPAPI i `Local State`), macOS (`/usr/bin/security` odczytujące `Grok Bot Safe Storage`) oraz Linux (`v10` `basic_text` lub `v11` `secret-tool` Secret Service), uruchamiany na tym samym koncie systemu operacyjnego, które jest zalogowane do aplikacji desktopowej Grok Bot.
- Odczyt systemowego proxy na platformach innych niż Windows jest obecnie zaślepką (stub); konfiguruj proxy przez `HTTP(S)_PROXY`, `ALL_PROXY` lub `config.toml`.
- Zasady dotyczące widocznych tekstów, zasady testowania oraz kontrole przed commitem są opisane w [AGENTS.md](../../AGENTS.md).

## Licencja i wyłączenie odpowiedzialności

- Ten projekt jest udostępniany na [licencji MIT](../../LICENSE).
- `grokbot-cli` jest niezależnym, nieoficjalnym klientem CLI i nie jest powiązany z xAI, Grok Bot ani Cursor, ani przez nie zatwierdzony lub sponsorowany.
- `Grok Bot`, `xAI`, `Cursor` oraz inne nazwy produktów lub usług wymienione w tym repozytorium są znakami towarowymi ich odpowiednich właścicieli. Treści kart zatwierdzania odwzorowane z aplikacji desktopowej Grok Bot (wpisy `asar_*` w `internal/i18n/locales/`) są zachowywane wyłącznie dla zgodności wyświetlania, pozostają własnością ich odpowiednich właścicieli i nie są objęte licencją MIT.
- To narzędzie polega na lokalnych plikach sesji aplikacji desktopowej Grok Bot oraz wewnętrznych protokołach, które mogą ulec zmianie bez uprzedzenia. Jest dostarczane w stanie takim, w jakim się znajduje, bez żadnej gwarancji; użytkownicy ponoszą odpowiedzialność za ocenę warunków świadczenia usług dostawcy oraz ryzyka związanego ze zgodnością.
