[English](../../README.md) | **Tiếng Việt** | [All languages](INDEX.md)

# grokbot-cli

CLI client viết bằng Go dùng lại phiên đăng nhập của ứng dụng desktop Grok Bot cục bộ.

## Tổng quan

`grokbot` đọc thông tin xác thực cục bộ từ bản cài đặt Grok Bot desktop đã đăng nhập để bạn quản lý các phiên bot đám mây từ terminal: liệt kê bot, tạo hoặc xóa phiên, gửi tin nhắn kèm tệp đính kèm, chờ phản hồi bất đồng bộ, kiểm tra và xử lý thẻ tùy chọn hoặc thẻ phê duyệt, cũng như gọi các endpoint Connect RPC của backend hoặc sandbox gateway.

Các tác vụ chạy trên host đám mây Debian 13 lưu trạng thái bền vững do Grok Bot cung cấp. Xem [DESIGN.md](../../DESIGN.md) về ranh giới kiến trúc và [THREAT-MODEL.md](../../THREAT-MODEL.md) về mô hình bảo mật.

## Bắt đầu nhanh

Biên dịch và cài đặt trên máy đã đăng nhập ứng dụng desktop Grok Bot:

```powershell
go build -o bin/grokbot.exe .
# Hoặc cài đặt vào $GOPATH/bin
go install .
```

Kiểm tra phiên đăng nhập và cấu hình proxy, sau đó tạo một bot tạm để gửi tác vụ và xóa sau khi xong:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Kiểm tra tạm thời"
grokbot send --agent TmpCheck --wait --timeout 180 "Kiểm tra thư mục làm việc đám mây hiện tại và báo cáo kết quả"
grokbot delete --agent TmpCheck
```

Bản build `release` mặc định dùng mức log `warn` và chỉ in cảnh báo ra `stderr` khi chuyển sang nhánh dự phòng, thiếu nội dung, ghi lại token thất bại, chuyển sang tải lên dự phòng khi gặp HTTP 403 hoặc quá giờ/lỗi khi chờ. Để biên dịch tệp thực thi mặc định dùng log `debug`:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Các lệnh

| Nhóm | Lệnh | Mô tả |
| --- | --- | --- |
| Tài khoản & Cấu hình | `grokbot whoami` | Hiển thị email đã đăng nhập, ID nhóm và thời hạn access token (không đánh thức cloud host). |
| | `grokbot config [init [--force] \| path]` | Hiển thị cấu hình đang áp dụng, ngôn ngữ hiển thị, thiết lập log và proxy đã phân giải; tạo tệp cấu hình mặc định hoặc in đường dẫn của tệp đó. |
| Trạng thái Host | `grokbot box` | Đánh thức cloud host mặc định và kiểm tra tên host gateway, trạng thái chạy và thông tin cluster. |
| | `grokbot health` | Kiểm tra `/health` của gateway (đánh thức cloud host; thoát với mã `1` nếu không ổn định). |
| Phiên | `grokbot agents` (bí danh `list`) | Liệt kê tất cả bot riêng lẻ trên tài khoản hiện tại (`*` đánh dấu phiên được chọn gần nhất trong ứng dụng desktop). |
| | `grokbot create <tên> [mô-tả]` (bí danh `new`) | Tạo bot mới (ưu tiên phiên Temporal khi khả năng của backend hỗ trợ). |
| | `grokbot delete --agent <tên-hoặc-id>` | Xóa bot được chỉ định (xóa bản ghi backend cho phiên Temporal; xóa cả bản ghi backend và gateway cho phiên box). |
| Nhắn tin & Chờ | `grokbot send [--agent <tên-hoặc-id>] [--attach <đường-dẫn-tệp>]... [--reply-to <id-mục> [--quote <trích-dẫn>]] [--wait] [--timeout <giây>] [<tin-nhắn>]` | Gửi tin nhắn hoặc tệp đính kèm cục bộ; thêm `--from <bot-gửi>` (và `--to <bot-nhận>`) để gửi giữa các bot (`--attach` và `--quote` không được hỗ trợ khi gửi giữa các bot). |
| | `grokbot agent-send --from <bot-gửi> --to <bot-nhận> [--reply-to <id-mục>] [--wait] [--timeout <giây>] <tin-nhắn>` | Gửi tin nhắn trực tiếp từ bot này sang bot khác. |
| | `grokbot wait [--agent <tên-hoặc-id>] [--nonce <nonce>] [--timeout <giây>]` | Chờ phản hồi khớp với `<nonce>` hoặc tin nhắn người dùng gần nhất. |
| | `grokbot tail [--agent <tên-hoặc-id>] [--limit <số-lượng>]` | Hiển thị các mục lịch sử hội thoại gần đây (mặc định `20`). |
| | `grokbot stop [--agent <tên-hoặc-id>]` | Ngắt lượt đang chạy hiện tại của bot đích. |
| Phê duyệt & Widget | `grokbot pending [--agent <tên-hoặc-id>]` | Liệt kê các widget tùy chọn hoặc thẻ phê duyệt đang chờ xử lý. |
| | `grokbot reply [--agent <tên-hoặc-id>] [--entry <id-mục>] [--wait] [--timeout <giây>] <tùy-chọn-hoặc-văn-bản>` | Trả lời một widget tùy chọn đang chờ xử lý (theo chỉ số bắt đầu từ 1, nhãn hoặc văn bản tự nhập nếu được phép). |
| | `grokbot allow [--agent <tên-hoặc-id>] [--entry <id-mục>] [--always] [--wait] [--timeout <giây>]` | Phê duyệt quyền công cụ cục bộ hoặc thẻ kiểm tra tự động đang chờ xử lý (mặc định chỉ cho phép một lần; `--always` cho phép vĩnh viễn các thao tác tương tự). |
| | `grokbot deny [--agent <tên-hoặc-id>] [--entry <id-mục>] [--wait] [--timeout <giây>]` | Từ chối yêu cầu phê duyệt đang chờ xử lý. |
| Gọi trực tiếp | `grokbot call [--backend] <lệnh> [--body <JSON>] [--unsafe]` | Gọi một lệnh sandbox gateway hoặc RPC `GrokBotService` của backend (các thao tác ghi và phương thức rủi ro cao yêu cầu `--unsafe`). |

Mọi lệnh đều nhận các cờ chung `--config <đường-dẫn>`, `--proxy <proxy>`, `--lang <ngôn-ngữ>`, `--debug`, `--log-level <silent|warn|debug>` và `--json` ở bất kỳ vị trí nào so với đối số vị trí; dùng `--` trước tin nhắn bắt đầu bằng `-`. `--agent` có thể viết gọn thành `-a`. Khi bỏ qua, CLI chọn bot được chọn gần nhất trong ứng dụng desktop (hoặc bot duy nhất nếu chỉ có một); nếu không sẽ thoát kèm lỗi thay vì tự đoán.

## Ngôn ngữ hiển thị (i18n)

Trợ giúp CLI, văn bản đầu ra, tiêu đề/tóm tắt thẻ phê duyệt phản chiếu từ desktop, thông báo lỗi và chú thích của `config init` hỗ trợ 32 ngôn ngữ: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Thứ tự ưu tiên xác định ngôn ngữ:

1. `--lang <ngôn-ngữ>`
2. Biến môi trường `GROKBOT_LANG`
3. Trường `lang` trong `config.toml`
4. Ngôn ngữ hiển thị của hệ điều hành (kiểm tra các biến môi trường locale POSIX `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` trên mọi nền tảng; trên Windows còn truy vấn `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName` trừ khi bị ghi đè bởi `LC_ALL=C` hoặc `POSIX`)
5. Dự phòng về `en`

Ghi chú:
- Truyền `"auto"` vào `--lang`, `GROKBOT_LANG` hoặc `config.toml` sẽ bỏ qua các giá trị ghi đè tường minh còn lại và quay về phát hiện từ hệ điều hành (và về `en` nếu locale của hệ điều hành không nằm trong 32 ngôn ngữ được hỗ trợ).
- Giá trị locale tường minh không hợp lệ trong `--lang`, `GROKBOT_LANG` hoặc `config.toml` sẽ trả về lỗi ngay lập tức thay vì tự động quay về mặc định.
- Nội dung thẻ phê duyệt phản chiếu từ Grok Bot desktop khớp nguyên văn với chuỗi trên desktop cho từng ngôn ngữ.
- Chỉ danh mục `en` và ngôn ngữ đang hoạt động được nạp lúc chạy; `grokbot config --json` báo cáo ngôn ngữ đang hoạt động và nguồn trong `"language"`.
- Tên trường `--json` và các token máy không bao giờ thay đổi theo ngôn ngữ, trong khi các trường tóm tắt cho người đọc như `.cards[].detail` của `pending --json` và chuỗi lỗi dùng ngôn ngữ hiển thị đang hoạt động.

## Proxy và Cấu hình

`grokbot config init` tạo `~/.grokbot/config.toml` kèm chú thích bằng ngôn ngữ hiển thị đang hoạt động (xem [config.example.toml](../../config.example.toml) và [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Tệp cấu hình được tìm theo thứ tự: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` cạnh tệp thực thi. Các khóa TOML không xác định sẽ gây lỗi xác thực ngay lập tức.

`[proxy]` hỗ trợ `auto` (mặc định), `fixed`, `system`, `env` và `direct`, cùng tùy chọn ghi đè theo từng đích qua `proxy.backend` (`api2.cursor.sh`) và `proxy.gateway` (sandbox gateway do `EnsureSandBox` trả về). Chế độ `auto` mặc định kiểm tra `proxy.url`, tiếp theo là `HTTP(S)_PROXY` / `ALL_PROXY`, sau đó là proxy hệ thống Windows, và cuối cùng dò các cổng proxy cục bộ phổ biến (`7890`, `7897`, `10809`, `10808`), quay về kết nối trực tiếp khi không có cổng nào khả dụng. Dùng `--proxy` để ghi đè theo từng lệnh.

## Chờ bất đồng bộ và Thẻ tương tác

Với các tác vụ chạy lâu, hãy gửi bất đồng bộ với `--json` (không dùng `--wait`) để lấy `clientNonce`, sau đó chạy `grokbot wait --nonce <clientNonce>` sau hoặc ở chế độ nền:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Chạy kiểm thử và ghi báo cáo vào /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` mặc định là `180` giây và giới hạn tổng thời gian thực thi lệnh. Hết thời gian chờ cục bộ hoặc đóng tiến trình CLI cục bộ chỉ đóng luồng sự kiện mà không ngắt lượt chạy từ xa; bạn có thể tiếp tục chờ bằng `grokbot wait --nonce <clientNonce>`. Chỉ `grokbot stop` mới hủy lượt chạy từ xa.

Khi lệnh chờ trả về `state: "needs-you"`, hãy kiểm tra các mục đang chờ bằng `grokbot pending --agent <tên-hoặc-id>`. Dùng `reply` cho widget và `allow` / `deny` cho thẻ công cụ cục bộ và thẻ kiểm tra tự động; biểu mẫu thông tin bí mật, lời nhắc thông tin xác thực và thẻ đồng ý tham gia cuộc họp được xử lý trong ứng dụng desktop Grok Bot.

## Đầu ra, Log và Mã thoát

Đầu ra thông thường và kết quả `--json` được ghi ra `stdout`. Thông báo chờ và lỗi hướng tới người dùng đã được bản địa hóa được ghi ra `stderr`; log chẩn đoán (`obsWarn` / `obsDebug`) cũng được ghi ra `stderr` bằng tiếng Anh kỹ thuật ngắn gọn.

- Bản build release mặc định ở mức `warn` (chỉ in cảnh báo khi chuyển sang nhánh dự phòng, thiếu nội dung, ghi lại thông tin xác thực thất bại, chuyển sang tải lên dự phòng khi gặp HTTP 403 và quá giờ/lỗi khi chờ).
- Truyền `--debug` hoặc `--log-level debug` để xem log request và luồng sự kiện. Khi kết hợp với `--json`, `GROKBOT_DEBUG=json` hoặc `GROKBOT_LOG_FORMAT=json`, bản ghi JSONL sẽ được ghi ra `stderr`.
- Thông điệp log chẩn đoán (`obsDebug`, `obsWarn`) giữ nguyên tiếng Anh kỹ thuật ngắn gọn trên mọi ngôn ngữ để log luôn dễ tìm kiếm mà không tốn chi phí xử lý mẫu lúc chạy.

Mã thoát:
- `0`: Lệnh thành công, hoặc quá trình chờ kết thúc với `state` `"done"` hoặc `"needs-you"` (script cần kiểm tra `"state"` trong đầu ra JSON).
- `1`: Lỗi đối số/cấu hình, lỗi xác thực hoặc mạng, `/health` gặp sự cố, hoặc quá trình chờ kết thúc với `state` `"timeout"` hoặc `"error"`.
- `130`: Bị ngắt cục bộ bởi `Ctrl-C` hoặc `SIGTERM`.

## Skill đi kèm

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Skill chung cho trợ lý AI khi gọi `grokbot`, kèm [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) và [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Kiểm tra kho mã nguồn mục tiêu và tạo tệp `.agents/grokbot.md` cục bộ cho kho đó.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Danh sách kiểm tra thay đổi và xác minh đầu cuối cho kho mã nguồn này.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Quy trình rà soát và dọn dẹp theo [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) và [AGENTS.md](../../AGENTS.md).

## Yêu cầu và Quy ước

- Go `1.27.4` trở lên; hỗ trợ Windows (DPAPI và `Local State`), macOS (`/usr/bin/security` đọc `Grok Bot Safe Storage`) và Linux (`v10` `basic_text` hoặc `v11` `secret-tool` Secret Service), chạy dưới cùng tài khoản hệ điều hành đã đăng nhập vào Grok Bot desktop.
- Việc tra cứu proxy hệ thống trên các nền tảng ngoài Windows hiện là stub; hãy cấu hình proxy qua `HTTP(S)_PROXY`, `ALL_PROXY` hoặc `config.toml`.
- Quy tắc văn bản hiển thị, quy tắc kiểm thử và các bước kiểm tra trước khi commit được ghi trong [AGENTS.md](../../AGENTS.md).

## Giấy phép và Tuyên bố miễn trừ trách nhiệm

- Dự án này được phát hành theo [Giấy phép MIT](../../LICENSE).
- `grokbot-cli` là ứng dụng khách CLI độc lập, không chính thức và không liên kết với, không được chứng thực hay tài trợ bởi xAI, Grok Bot hoặc Cursor.
- `Grok Bot`, `xAI`, `Cursor` và các tên sản phẩm hoặc dịch vụ khác được nhắc đến trong kho mã nguồn này là nhãn hiệu thuộc sở hữu của các chủ sở hữu tương ứng. Nội dung thẻ phê duyệt được giữ giống ứng dụng Grok Bot desktop (các mục `asar_*` trong `internal/i18n/locales/`) chỉ nhằm đảm bảo tương thích hiển thị, vẫn thuộc quyền sở hữu của các chủ sở hữu tương ứng và không thuộc phạm vi của Giấy phép MIT.
- Công cụ này dựa vào các tệp phiên cục bộ của ứng dụng Grok Bot desktop và các giao thức nội bộ có thể thay đổi mà không cần thông báo trước. Công cụ được cung cấp theo nguyên trạng, không có bảo đảm; người dùng tự chịu trách nhiệm đánh giá điều khoản dịch vụ của bên cung cấp và rủi ro tương thích.
