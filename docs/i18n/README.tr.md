[English](../../README.md) | **Türkçe** | [All languages](INDEX.md)

# grokbot-cli

Oturum açılmış yerel Grok Bot masaüstü oturumunu yeniden kullanan Go CLI istemcisi.

## Genel Bakış

`grokbot`, oturum açılmış bir Grok Bot masaüstü kurulumundan yerel kimlik bilgilerini okuyarak bulut bot oturumlarını uçbirimden yönetmenizi sağlar: botları listeleme, oturum oluşturma veya silme, ekli mesaj gönderme, yanıtları eşzamansız bekleme, seçenek veya onay kartlarını inceleyip yanıtlama ve backend Connect RPC ya da sandbox ağ geçidi uç noktalarını çağırma.

Görevler, Grok Bot tarafından sağlanan kalıcı Debian 13 bulut ana makinesinde çalışır. Mimari sınırlar için [DESIGN.md](../../DESIGN.md), güvenlik modeli için [THREAT-MODEL.md](../../THREAT-MODEL.md) dosyasına bakın.

## Hızlı Başlangıç

Grok Bot masaüstü uygulamasında oturum açılmış bir makinede derleyin ve kurun:

```powershell
go build -o bin/grokbot.exe .
# Veya $GOPATH/bin dizinine kurun
go install .
```

Oturum ve proxy ayarlarını doğrulayın, ardından bir görev göndermek için geçici bir bot oluşturun ve sonrasında silin:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Geçici kontrol"
grokbot send --agent TmpCheck --wait --timeout 180 "Geçerli bulut çalışma alanı dizinini doğrulayın ve sonucu bildirin"
grokbot delete --agent TmpCheck
```

Varsayılan `release` derlemeleri `warn` günlük düzeyini kullanır ve yalnızca geri dönüş yolları, eksik içerik, token geri yazma hataları, HTTP 403 yükleme geri dönüşü veya bekleme zaman aşımları/hataları için `stderr` çıktısına uyarı yazar. Varsayılan olarak `debug` günlüklemesi kullanan bir ikili dosya derlemek için:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Komutlar

| Kategori | Komut | Açıklama |
| --- | --- | --- |
| Hesap ve Yapılandırma | `grokbot whoami` | Oturum açılmış e-posta adresini, ekip ID'sini ve erişim token'ı bitiş süresini göster (bulut ana makinesini uyandırmaz). |
| | `grokbot config [init [--force] \| path]` | Etkin yapılandırmayı, görüntüleme dilini, günlük ayarlarını ve çözümlenen proxy'leri göster; varsayılan bir yapılandırma dosyası oluştur veya yolunu yazdır. |
| Ana Makine Durumu | `grokbot box` | Varsayılan bulut ana makinesini uyandır ve ağ geçidi ana makine adını, çalışma durumunu ve küme bilgilerini incele. |
| | `grokbot health` | Ağ geçidi `/health` uç noktasını kontrol et (bulut ana makinesini uyandırır; sağlıksızsa `1` koduyla çıkar). |
| Oturumlar | `grokbot agents` (takma ad `list`) | Geçerli hesaptaki tüm tekil botları listele (`*`, masaüstü uygulamasında en son seçilen oturumu işaretler). |
| | `grokbot create <ad> [açıklama]` (takma ad `new`) | Yeni bir bot oluştur (backend yetenekleri desteklediğinde Temporal oturumlarını tercih eder). |
| | `grokbot delete --agent <ad-veya-id>` | Belirtilen botu sil (Temporal oturumları için backend kayıtlarını temizler; box oturumları için hem backend hem de ağ geçidi kayıtlarını temizler). |
| Mesajlaşma ve Bekleme | `grokbot send [--agent <ad-veya-id>] [--attach <dosya-yolu>]... [--reply-to <girdi-id> [--quote <alıntı>]] [--wait] [--timeout <saniye>] [<mesaj>]` | Mesaj veya yerel ekler gönder; botlar arası gönderim için `--from <gönderen-bot>` (ve `--to <alıcı-bot>`) ekle (botlar arası gönderimlerde `--attach` ve `--quote` desteklenmez). |
| | `grokbot agent-send --from <gönderen-bot> --to <alıcı-bot> [--reply-to <girdi-id>] [--wait] [--timeout <saniye>] <mesaj>` | Bir bottan diğerine doğrudan mesaj gönder. |
| | `grokbot wait [--agent <ad-veya-id>] [--nonce <nonce>] [--timeout <saniye>]` | `<nonce>` değerine veya en son kullanıcı mesajına karşılık gelen yanıtı bekle. |
| | `grokbot tail [--agent <ad-veya-id>] [--limit <sayı>]` | Son döküm girdilerini göster (varsayılan `20`). |
| | `grokbot stop [--agent <ad-veya-id>]` | Hedef bot için o anda çalışan turu kes. |
| Onaylar ve Bileşenler | `grokbot pending [--agent <ad-veya-id>]` | Bekleyen seçenek bileşenlerini veya onay kartlarını listele. |
| | `grokbot reply [--agent <ad-veya-id>] [--entry <girdi-id>] [--wait] [--timeout <saniye>] <seçenek-veya-metin>` | Bekleyen bir seçenek bileşenini yanıtla (1 tabanlı dizin, etiket veya izin veriliyorsa özel metin ile). |
| | `grokbot allow [--agent <ad-veya-id>] [--entry <girdi-id>] [--always] [--wait] [--timeout <saniye>]` | Bekleyen bir yerel araç izni veya otomatik inceleme kartını onayla (varsayılan olarak tek seferliktir; `--always` benzer işlemleri kalıcı olarak onaylar). |
| | `grokbot deny [--agent <ad-veya-id>] [--entry <girdi-id>] [--wait] [--timeout <saniye>]` | Bekleyen bir onay isteğini reddet. |
| Ham Çağrılar | `grokbot call [--backend] <komut> [--body <JSON>] [--unsafe]` | Bir sandbox ağ geçidi komutu veya backend `GrokBotService` RPC'si çağır (yazma işlemleri ve yüksek riskli yöntemler `--unsafe` gerektirir). |

Tüm komutlar `--config <yol>`, `--proxy <proxy>`, `--lang <dil>`, `--debug`, `--log-level <silent|warn|debug>` ve `--json` genel seçeneklerini konumsal argümanlara göre herhangi bir konumda kabul eder; `-` ile başlayan mesajlardan önce `--` kullanın. `--agent`, `-a` olarak kısaltılabilir. Belirtilmediğinde CLI, masaüstü uygulamasında en son seçilen botu (veya yalnızca bir bot varsa o tek botu) seçer; aksi takdirde tahmin etmek yerine hatayla çıkar.

## Görüntüleme Dili (i18n)

CLI yardımı, çıktı metinleri, masaüstünden yansıtılan onay kartı başlıkları/özetleri, hata mesajları ve `config init` yorumları 32 dili destekler: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Dil çözümleme önceliği:

1. `--lang <dil>`
2. `GROKBOT_LANG` ortam değişkeni
3. `config.toml` içindeki `lang` alanı
4. İşletim sistemi görüntüleme dili (tüm platformlarda `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` POSIX yerel ayar ortam değişkenlerini kontrol eder; Windows'ta `LC_ALL=C` veya `POSIX` ile geçersiz kılınmadıkça `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName` işlevlerini de sorgular)
5. `en` diline geri dönüş

Notlar:
- `--lang`, `GROKBOT_LANG` veya `config.toml` içinde `"auto"` geçilmesi kalan açık geçersiz kılmaları atlar ve işletim sistemi algılamasına (işletim sistemi yerel ayarı desteklenen 32 dil arasında değilse `en` diline) döner.
- `--lang`, `GROKBOT_LANG` veya `config.toml` içinde geçersiz bir açık yerel ayar değeri sessizce geri dönmek yerine hemen hata döndürür.
- Grok Bot masaüstünden yansıtılan onay kartı metinleri her dil için masaüstü dizeleriyle birebir eşleşir.
- Çalışma zamanında yalnızca `en` ve etkin yerel ayar kataloğu yüklenir; `grokbot config --json` etkin yerel ayarı ve kaynağını `"language"` altında bildirir.
- `--json` alan adları ve makine belirteçleri diller arasında hiçbir zaman değişmez; `pending --json` içindeki `.cards[].detail` ve hata dizeleri gibi insan tarafından okunabilir özet alanları ise etkin görüntüleme dilini kullanır.

## Proxy ve Yapılandırma

`grokbot config init`, etkin görüntüleme dilinde yorumlar içeren `~/.grokbot/config.toml` dosyasını oluşturur (bkz. [config.example.toml](../../config.example.toml) ve [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Yapılandırma dosyaları şu sırayla aranır: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> yürütülebilir dosyanın yanındaki `grokbot.toml`. Bilinmeyen TOML anahtarları doğrulamayı hemen başarısız kılar.

`[proxy]`, `auto` (varsayılan), `fixed`, `system`, `env` ve `direct` modlarını destekler; `proxy.backend` (`api2.cursor.sh`) ve `proxy.gateway` (`EnsureSandBox` tarafından döndürülen sandbox ağ geçidi) üzerinden isteğe bağlı hedef bazlı geçersiz kılmalar sunar. Varsayılan `auto` modu `proxy.url` değerini, ardından `HTTP(S)_PROXY` / `ALL_PROXY` değişkenlerini, ardından Windows sistem proxy'sini kontrol eder ve son olarak yaygın yerel proxy bağlantı noktalarını (`7890`, `7897`, `10809`, `10808`) yoklar; hiçbiri kullanılamıyorsa doğrudan bağlantıya geri döner. Komut bazlı geçersiz kılmalar için `--proxy` kullanın.

## Eşzamansız Bekleme ve Etkileşimli Kartlar

Uzun süren görevler için `clientNonce` almak üzere `--json` ile (`--wait` olmadan) eşzamansız gönderin, ardından daha sonra veya arka planda `grokbot wait --nonce <clientNonce>` çalıştırın:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Testleri çalıştırın ve raporu /tmp/check/report.json dosyasına yazın"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` varsayılan olarak `180` saniyedir ve toplam komut yürütme süresini sınırlar. Yerel zaman aşımları veya yerel CLI işleminin kapatılması, uzak çalıştırmayı kesmeden yalnızca olay akışını kapatır; `grokbot wait --nonce <clientNonce>` ile beklemeyi sürdürebilirsiniz. Yalnızca `grokbot stop` uzak çalıştırmayı iptal eder.

Bekleme `state: "needs-you"` döndürdüğünde bekleyen öğeleri `grokbot pending --agent <ad-veya-id>` ile inceleyin. Seçenek bileşenleri için `reply`, yerel araç ve otomatik inceleme kartları için `allow` / `deny` kullanın; gizli anahtar formları, kimlik bilgisi istemleri ve toplantı onay kartları Grok Bot masaüstü uygulamasında işlenir.

## Çıktı, Günlükleme ve Çıkış Kodları

Normal çıktı ve `--json` sonuçları `stdout` üzerine yazılır. Yerelleştirilmiş kullanıcıya yönelik bekleme bildirimleri ve hatalar `stderr` üzerine yazılır; tanılama günlükleri (`obsWarn` / `obsDebug`) de sade teknik İngilizce olarak `stderr` üzerine yazılır.

- Release derlemeleri varsayılan olarak `warn` düzeyindedir (yalnızca geri dönüş yolları, eksik içerik, kimlik bilgisi geri yazma hataları, HTTP 403 yükleme geri dönüşü ve bekleme zaman aşımları/hataları için uyarı yazdırır).
- İstek ve olay akışı günlükleri için `--debug` veya `--log-level debug` geçin. `--json`, `GROKBOT_DEBUG=json` veya `GROKBOT_LOG_FORMAT=json` ile birleştirildiğinde `stderr` üzerine JSONL kayıtları yazılır.
- Tanılama günlük mesajları (`obsDebug`, `obsWarn`), çalışma zamanı şablon yükü olmadan günlüklerin aranabilir kalması için tüm dillerde sade teknik İngilizce olarak kalır.

Çıkış kodları:
- `0`: Komut başarılı oldu veya bekleme `state` `"done"` ya da `"needs-you"` ile tamamlandı (betikler JSON çıktısındaki `"state"` alanını kontrol etmelidir).
- `1`: Argüman/yapılandırma hatası, kimlik doğrulama veya ağ başarısızlığı, sağlıksız `/health` ya da beklemenin `state` `"timeout"` veya `"error"` ile tamamlanması.
- `130`: `Ctrl-C` veya `SIGTERM` ile yerel olarak kesildi.

## Yardımcı Skills

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): `grokbot` çağıran yapay zekâ yardımcıları için genel beceri belgesi; [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) ve [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md) belgeleriyle birlikte.
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Hedef bir depoyu inceleyin ve depo içi `.agents/grokbot.md` oluşturun.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Bu depo için uçtan uca değişiklik ve doğrulama kontrol listesi.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) ve [AGENTS.md](../../AGENTS.md) ile uyumlu inceleme ve sadeleştirme iş akışı.

## Gereksinimler ve Kurallar

- Go `1.27.4` veya üzeri; Windows (DPAPI ve `Local State`), macOS (`Grok Bot Safe Storage` okuyan `/usr/bin/security`) ve Linux (`v10` `basic_text` veya `v11` `secret-tool` Secret Service) desteklenir ve Grok Bot masaüstü uygulamasında oturum açmış aynı işletim sistemi hesabıyla çalıştırılır.
- Windows dışındaki platformlarda sistem proxy araması şu anda bir yer tutucu (stub) uygulamadır; proxy'leri `HTTP(S)_PROXY`, `ALL_PROXY` veya `config.toml` üzerinden yapılandırın.
- Görünür metin kuralları, test kuralları ve commit öncesi kontroller [AGENTS.md](../../AGENTS.md) içinde belgelenmiştir.

## Lisans ve Sorumluluk Reddi

- Bu proje [MIT Lisansı](../../LICENSE) altında yayımlanmıştır.
- `grokbot-cli` bağımsız ve resmi olmayan bir CLI istemcisidir; xAI, Grok Bot veya Cursor ile bağlantılı değildir, bunlar tarafından onaylanmaz veya desteklenmez.
- Bu depoda adı geçen `Grok Bot`, `xAI`, `Cursor` ve diğer ürün veya hizmet adları ilgili sahiplerinin ticari markalarıdır. Grok Bot masaüstü uygulamasından yansıtılan onay kartı metinleri (`internal/i18n/locales/` içindeki `asar_*` girdileri) yalnızca görüntüleme uyumluluğu amacıyla tutulur, ilgili sahiplerinin mülkiyetinde kalır ve MIT Lisansı kapsamında değildir.
- Bu araç, önceden bildirim olmaksızın değişebilecek yerel Grok Bot masaüstü oturum dosyalarına ve dahili protokollere dayanır. Herhangi bir garanti verilmeksizin olduğu gibi sunulur; üst akış hizmet koşullarını ve uyumluluk risklerini değerlendirmek kullanıcıların sorumluluğundadır.
