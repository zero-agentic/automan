<p align="center"><img src="../../assets/icon/automan-macos-1024.png" width="112" alt=""></p>
<h1 align="center">Automan</h1>
<p align="center"><b>Để các AI agent dùng iPhone hoặc điện thoại Android của bạn. Bạn theo dõi, phê duyệt và tiếp quản.</b></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/blob/main/LICENSE"><img src="https://img.shields.io/github/license/zero-agentic/automan?style=flat-square&color=orange" alt="License"></a> <a href="https://github.com/zero-agentic/automan/releases/latest"><img src="https://img.shields.io/github/v/release/zero-agentic/automan?style=flat-square&color=orange" alt="Release"></a> <a href="https://github.com/zero-agentic/automan/releases"><img src="https://img.shields.io/github/downloads/zero-agentic/automan/total?style=flat-square&color=brightgreen" alt="Downloads"></a> <a href="https://github.com/zero-agentic/automan/releases/latest"><img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey?style=flat-square" alt="Platform: macOS, Windows, Linux"></a></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/releases/latest">Tải xuống</a> · <a href="#bắt-đầu">Bắt đầu</a> · <a href="#câu-hỏi-thường-gặp">Câu hỏi thường gặp</a></p>
<p align="center"><a href="../../README.md">English</a> · <a href="../../README.zh-CN.md">简体中文</a> · <a href="README.ja.md">日本語</a> · <a href="README.tr.md">Türkçe</a> · Tiếng Việt</p>
<p align="center"><sub>README này là bản dịch của cộng đồng. Nội dung mới nhất xem ở bản tiếng Anh <a href="../../README.md">README.md</a>.</sub></p>
<p align="center"><img src="../../assets/readme/demo.gif" width="760" alt="Ask Automan thanh toán một đơn cà phê trong một ứng dụng cửa hàng; Automan giữ lần chạm Pay $8.50 cho đến khi Allow được nhấp, rồi đơn hàng mới được đặt"><br><sub>Một trình giả lập Android với một cửa hàng bịa. Khoản thanh toán chờ Allow.</sub></p>

Claude Code, Codex, Cursor hoặc bất kỳ agent MCP nào điều khiển một điện thoại thật qua Automan. Các bước rủi ro chờ bạn phê duyệt, do Automan thực thi, không dựa vào những gì agent được dặn. Không có agent? Automan tự làm nhiệm vụ, với một mô hình bạn chọn.

- **Mọi nền tảng.** macOS, Windows và Linux. Android 10 đến 17; iPhone và iPad chạy iOS 16 trở lên.
- **Mọi agent, một cú nhấp.** **Settings › Agents** kết nối các agent trên máy tính của bạn.
- **Automan trên điện thoại.** Nhiệm vụ trên Android và iPhone bằng mô hình của riêng bạn, không cần máy tính.
- **Nhiều điện thoại.** Một nhiệm vụ trên nhiều điện thoại, mỗi máy một dòng trong bảng tính của bạn.
- **Điện thoại bị khóa?** Lưu mã PIN và mở khóa từ máy tính; ở Full access thì tự mở. Mã PIN nằm trong một tệp ở `~/.automan`; các chương trình và agent trên máy tính này đọc được.
- **Nhỏ gọn và native.** 16–22 MB, được [MyGo](https://github.com/egoist/mygo) vẽ trên GPU. Không Electron.
- **Miễn phí và mã nguồn mở.** Apache-2.0. Không cần tài khoản.

<table>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/card-approval.jpg" width="100%" alt="Automan giữ lần chạm Pay $8.50 của agent; thẻ Needs your approval phía trên ô tin nhắn hỏi Pay: “Pay $8.50”? với Deny và Allow"><br><b>Bạn phê duyệt những gì quan trọng.</b> Thanh toán chờ bạn nhấp, dù agent được dặn gì. Nhận ra bằng 10 ngôn ngữ.</td>
<td width="50%" valign="top"><img src="../../assets/readme/card-modes.jpg" width="100%" alt="Menu Permission mode của ô tin nhắn, và Settings › Safety với Auto là chế độ mặc định"><br><b>Bạn chọn nó được làm đến đâu.</b> Read only, Rules, Auto hoặc Full access, theo từng cuộc trò chuyện hoặc từng agent (<a href="#chế-độ-quyền">chế độ</a>). Ứng dụng ngân hàng, ví và mật khẩu bị ẩn ở mọi chế độ.</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/card-second-screen.jpg" width="100%" alt="Claude Code làm việc trên màn hình riêng của nó ở chế độ nền trong khi màn hình của điện thoại vẫn khóa"><br><b>Điện thoại vẫn là của bạn.</b> Trên Android 13 trở lên, agent làm việc trên một màn hình thứ hai ẩn trong khi điện thoại vẫn khóa.</td>
<td width="50%" valign="top"><img src="../../assets/readme/card-take-over.jpg" width="100%" alt="Bạn đang điều khiển: Automan tạm dừng trong khi bạn dùng Messages, có Hand back ở đầu trang và bên dưới cuộc trò chuyện"><br><b>Tiếp quản bất cứ lúc nào.</b> Chạm vào màn hình và agent tạm dừng cho đến khi <b>Hand back</b>. <b>Stop all</b>: ⌥⌘. (Ctrl+Alt+. trên Windows và Linux).</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/card-recording.jpg" width="100%" alt="Activity: các bước của một nhiệm vụ đã xong bên cạnh bản ghi màn hình, dừng ở khoản thanh toán đã được cho phép"><br><b>Mọi lần chạy đều được ghi lại.</b> Các bước, ảnh chụp màn hình và bản ghi màn hình, xuất được ra HTML. Lưu trên máy tính của bạn.</td>
<td width="50%" valign="top"><img src="../../assets/readme/card-ask-automan.jpg" width="100%" alt="Ask Automan đã thanh toán một đơn cà phê: màn hình Order placed của ứng dụng cửa hàng, nhiệm vụ, các bước và câu trả lời của Automan"><br><b>Hoặc để Automan làm.</b> Gõ một nhiệm vụ bên cạnh điện thoại. Cùng quy tắc (<a href="#hỏi-automan">Hỏi Automan</a>).</td>
</tr>
</table>

**Trạng thái:** pre-alpha. Đã thử nghiệm đầu cuối với Claude Code trên điện thoại Android và iPhone thật.

## Bắt đầu

### Bạn cần những gì

| | Bạn cần |
| --- | --- |
| **Mac** | macOS 13 trở lên |
| **Windows** | Windows 10 hoặc 11, x64 |
| **Linux** | x86-64 với glibc 2.29 trở lên và GTK 4.14 trở lên (Ubuntu 24.04, Debian 13 hoặc mới hơn) |
| **Điện thoại Android** | Android 10 đến 17 và một cáp USB. Automan mang theo adb của riêng nó. Không dùng được điện thoại Huawei chạy HarmonyOS 5 trở lên, vốn không chạy Android |
| **iPhone hoặc iPad** | iOS 16 trở lên và một cáp USB ([iPhone](#iphone)) |
| **Hoặc một điện thoại ảo** | Một iOS Simulator (máy Mac có Xcode) hoặc một trình giả lập Android (Android Studio) |
| **Agent** | Bất kỳ agent MCP nào, hoặc không cần: [Hỏi Automan](#hỏi-automan) dùng mô hình của riêng bạn |

### 1. Cài đặt Automan

Từ [bản phát hành mới nhất](https://github.com/zero-agentic/automan/releases/latest):

- **Mac:** `automan-<version>-arm64.dmg` (Apple silicon) hoặc `automan-<version>-amd64.dmg` (Intel). Kéo Automan vào Ứng dụng.
- **Windows:** `automan-setup-<version>-amd64.exe`, không cần quyền quản trị viên. Nó chưa được ký: nếu SmartScreen chặn, chọn **Thông tin thêm**, rồi **Vẫn chạy**. Bản portable: `automan-<version>-windows-amd64.zip`.
- **Linux:** `sudo apt install ./automan_<version>_amd64.deb` trên Debian và Ubuntu, hoặc giải nén `automan-<version>-linux-amd64.tar.gz` vào một thư mục riêng và chạy `automan`.

### 2. Kết nối điện thoại

Mở Automan và chọn **Add phone**. **Checkup** (⋯ bên dưới điện thoại) cho biết cái gì hoạt động và cách sửa phần còn lại.

<table>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/add-android.png" width="100%" alt="Add phone › Android với Xiaomi được chọn: nơi bật Tùy chọn nhà phát triển và các công tắc Gỡ lỗi USB"><br><sub><b>Add phone › Android</b>, với Xiaomi được chọn.</sub></td>
<td width="50%" valign="top"><img src="../../assets/readme/checkup.png" width="100%" alt="Checkup của một Redmi: adb, kết nối và gỡ lỗi đạt; Automan trên điện thoại và thao tác chạm cần sửa"><br><sub><b>Checkup</b> của một Redmi, với hai điều cần sửa.</sub></td>
</tr>
</table>

#### Android

**Add phone › Android** hiển thị các bước cho hãng của bạn (Xiaomi, OPPO, vivo, HONOR, HUAWEI, Samsung, Pixel và các hãng khác):

1. Bật Tùy chọn nhà phát triển và **Gỡ lỗi USB** trên điện thoại.
2. Cắm điện thoại vào và chạm **Cho phép** trên điện thoại. Trên Android 11 trở lên bạn cũng có thể **Pair over Wi-Fi**; trên Android 10, cắm vào và chọn **Use Wi-Fi instead…**.
3. Để Automan cài ứng dụng của nó lên điện thoại: màn hình được đọc trong khoảng 70 ms thay vì 2 giây, và gõ được mọi ngôn ngữ.

Một số điện thoại cần trình điều khiển USB của hãng trên Windows, hoặc udev rules của Android trên Linux (`android-sdk-platform-tools-common` trên Debian và Ubuntu). Automan sẽ nói cần cái nào.

#### iPhone

**Add phone › iPhone** hướng dẫn bạn: cắm vào, chạm **Tin cậy**, bật Chế độ nhà phát triển. Windows cần Apple Devices; Linux cần `usbmuxd`.

| iOS | Cần gì |
| --- | --- |
| 27 trở lên | Không cần gì trên điện thoại |
| 17.4 đến 26 | **Install Automan on the iPhone**, một lần, từ máy Mac có Xcode (Apple ID miễn phí cần làm lại mỗi 7 ngày; Automan nhắc bạn) |
| 16 đến 17.3 | WebDriverAgent qua USB, thiết lập bằng Xcode |

Đĩa ảnh nhà phát triển của Apple đi kèm Xcode, hoặc lấy từ một bản sao bên thứ ba mà Automan đề xuất. Từ iOS 17.4, iPhone và iPad cũng hoạt động qua Wi-Fi (**Settings › Phones › Use iPhones and iPads over Wi-Fi**).

### 3. Thêm Automan vào agent của bạn

**Settings › Agents › Connect** thêm Automan vào Claude Code, Claude Desktop, Codex, Cursor, VS Code, Copilot CLI, Windsurf hoặc Gemini CLI, kèm hướng dẫn cho agent của nó, [SKILL.md](../SKILL.md).

<p align="center"><img src="../../assets/readme/agents.png" width="620" alt="Settings › Agents › Connect an agent: Claude Code đã kết nối; Claude Desktop, Codex, Cursor và VS Code có Connect"></p>

Agent khác: **Add an agent by hand** hiển thị lệnh. Với các gói Linux:

```json
{ "mcpServers": { "automan": { "command": "automanctl", "args": ["mcp"] } } }
```

Trên máy Mac: `/Applications/Automan.app/Contents/MacOS/Automan mcp`. Agent trên máy tính khác hoặc trong container kết nối qua [HTTP](../mcp.md#over-http).

### 4. Dùng thử

Hãy nói với agent của bạn: "Mở Tin nhắn trên điện thoại của tôi và nói với Sam là tôi sẽ đến muộn." Lần đầu, Automan hỏi bạn có cho phép agent không, và nó được dùng những ứng dụng nào.

Không có điện thoại bên cạnh? **Add phone › Virtual phone**, hoặc khởi động Automan với hai điện thoại demo: `/Applications/Automan.app/Contents/MacOS/Automan --fake` (Mac), `automanctl --fake` (Linux), `& "$env:LOCALAPPDATA\Programs\Automan\Automan.exe" --fake` (Windows).

## Sử dụng Automan

### Chế độ quyền

| Chế độ | Điều gì hỏi bạn trước |
| --- | --- |
| **Read only** | Agent chỉ xem, mở ứng dụng và tìm kiếm; mọi thứ cần hỏi đều bị từ chối |
| **Rules** | Thanh toán, cài ứng dụng, cài đặt điện thoại, sao chép tệp vào điện thoại, và các quy tắc hỏi của bạn trong Settings › Safety (gửi, xóa, gọi điện…) |
| **Auto** (mặc định) | Thanh toán, cài ứng dụng, cài đặt điện thoại và sao chép tệp vào điện thoại |
| **Full access** | Không gì cả |

Theo cuộc trò chuyện: **Permission mode** trong ô tin nhắn. Theo agent: **Settings › Agents**. Mặc định: **Settings › Safety › Default mode**. Ở mọi chế độ, ứng dụng bị chặn (ngân hàng, ví, trình quản lý mật khẩu và bất kỳ ứng dụng nào bạn thêm) luôn bị ẩn, ô mật khẩu và mã một lần luôn đóng, và chỉ bạn mới đổi được chế độ.

### Hỏi Automan

Thêm một nhà cung cấp và API key của nó trong **Settings › Providers** (DeepSeek, Qwen, Kimi, Zhipu GLM, Anthropic, OpenAI, Gemini, OpenRouter, Ollama, LM Studio và nhiều hơn), chọn một mô hình trong **Settings › Agents**, và gõ một nhiệm vụ bên cạnh điện thoại. Cùng chế độ, phê duyệt và ứng dụng bị chặn. Theo mặc định dừng ở 100 bước, 20 phút hoặc 2 USD.

- **Nhắn cho nó** khi nó đang làm; **Continue** một nhiệm vụ đã kết thúc.
- **Bộ nhớ:** ghi chú nó chỉ giữ khi bạn chọn **Remember**.
- **Kỹ năng:** ghi chú về một ứng dụng hoặc một cách làm việc (**Settings › Agents › Skills**).
- **Nhiệm vụ theo lịch:** vào giờ cố định, hoặc chỉ khi một điều kiện thỏa mãn (máy tính và Android).
- **Từ một agent hoặc shell:** `phone_task_run`, hoặc `automanctl task run "Set an alarm for 7:00"` ([chi tiết](../mcp.md#from-a-shell-automanctl-task)).

### Nhiệm vụ trên nhiều điện thoại

- **All phones:** một bức tường trực tiếp của mọi điện thoại, với nhóm và thẻ.
- **Automan** bên cạnh biến một bảng tính thành một tập dữ liệu và đề xuất một nhiệm vụ cho các điện thoại bạn chọn. Không gì chạy cho đến khi bạn nhấp **Start**.
- **Send task:** **Every phone** hoặc **By data** (mỗi máy một dòng, từ một tập dữ liệu, một bảng dán vào hoặc một tệp CSV, TSV, JSON hay xlsx).
- **Kết quả** trả về có kiểu và có thể ghi lại vào tập dữ liệu.
- **Needs you:** mọi yêu cầu ở một chỗ. Cùng một phê duyệt trên nhiều điện thoại là một thẻ; **One by one** đưa bạn lần lượt qua các điện thoại cần cùng một việc từ bạn.
- **Mẫu** chạy theo lịch, trên các điện thoại đã chọn hoặc một nhóm.

### Điện thoại khi xa nhà

Với [Tailscale](https://tailscale.com) trên máy tính và một điện thoại Android, Automan tới được điện thoại khi nó dùng dữ liệu di động hoặc một Wi-Fi khác. Thiết lập một lần ở nhà: **Settings › Phones › Use away from home**.

<a id="automan-on-the-phone"></a>

### Automan trên điện thoại

Ứng dụng của Automan tự làm nhiệm vụ trên điện thoại, với mô hình và API key của bạn. Các bước rủi ro cũng hỏi bạn ở đó.

- **Android:** cài nó từ trang của điện thoại trong Automan, hoặc mở [`automan-android.apk`](https://github.com/zero-agentic/automan/releases/latest/download/automan-android.apk) trên điện thoại. Làm việc trên một màn hình ẩn trong khi bạn dùng điện thoại (Android 13 trở lên), trả lời câu hỏi về màn hình từ một nút nổi, chạy nhiệm vụ theo lịch.
- **iPhone:** **Install Automan on the iPhone** từ máy Mac có Xcode. Với Apple ID miễn phí, nó dùng [LocalDevVPN](https://apps.apple.com/app/localdevvpn/id6755608044).

### Cập nhật

Automan tự cập nhật chính nó và ứng dụng Android của nó khi không có agent nào đang làm việc (**Settings › Advanced › Update automatically**, bật theo mặc định). Từ terminal: `automanctl update`.

## Câu hỏi thường gặp

<details>
<summary><b>Một agent có thể tự phê duyệt bước rủi ro của nó không?</b></summary>

Không. Phê duyệt diễn ra trong Automan, giữa agent và điện thoại. Không gì xảy ra cho đến khi bạn nhấp **Allow**; không trả lời trong 60 giây nghĩa là không.

</details>

<details>
<summary><b>Agent không thể thấy những gì?</b></summary>

- Ứng dụng bị chặn (mặc định là ngân hàng, ví và trình quản lý mật khẩu; **Settings › Safety**): không màn hình, không thông báo. Bạn có thể cho phép một ứng dụng cho một nhiệm vụ.
- Mã một lần: bị che, trừ ở Full access. Lịch sử luôn che chúng.
- Ô mật khẩu: đóng, trừ khi bạn cho phép cho tài khoản thử nghiệm.
- Mã PIN của điện thoại: không hiện trên màn hình điện thoại; chỉ Automan nhập nó, để mở khóa. Mã PIN nằm trong một tệp ở `~/.automan`; các agent có công cụ tệp trên máy tính này đọc được.

</details>

<details>
<summary><b>Màn hình điện thoại của tôi có rời khỏi máy tính không?</b></summary>

Chỉ tới agent bạn đã chọn. Ảnh chụp màn hình, bản ghi và lịch sử ở lại trên máy tính của bạn (mặc định 30 ngày). Automan gửi số liệu sử dụng ẩn danh và báo cáo sự cố, không bao giờ gửi màn hình, văn bản hay tên ứng dụng; tắt chúng trong **Settings › Privacy** hoặc bằng `DO_NOT_TRACK=1` ([những gì được gửi](../TELEMETRY.md)).

</details>

<details>
<summary><b>Ứng dụng ngân hàng có nhận ra Automan không?</b></summary>

Một số từ chối chạy khi Gỡ lỗi USB hoặc một dịch vụ trợ năng đang bật. Ứng dụng Android của Automan chỉ bật dịch vụ của nó khi một agent đang làm việc; **Take over** để dùng ứng dụng như vậy trong lúc đó.

</details>

<a id="install-companion-by-hand"></a>
<details>
<summary><b>Điện thoại không cho Automan cài ứng dụng của nó qua USB.</b></summary>

Sao chép `automan-android.apk` vào điện thoại và mở nó ở đó. **Show automan-android.apk** trên trang của điện thoại mở thư mục chứa nó.

</details>

<details>
<summary><b>Có an toàn không khi giao điện thoại của tôi cho một agent có thể chạy lệnh?</b></summary>

Nó có thể tới điện thoại qua adb và bỏ qua quy tắc của Automan. Hãy chạy nó trong sandbox không có quyền truy cập điện thoại, hoặc kết nối nó tới Automan trên một máy tính khác qua [HTTP](../mcp.md#over-http).

</details>

## Biên dịch từ mã nguồn

Cần Go 1.27.3 trở lên (và công cụ dòng lệnh của Xcode trên máy Mac). Phần phản chiếu màn hình cần thư viện dùng chung của FFmpeg 9; các bản phát hành mang theo thư viện riêng.

```sh
make check                                                           # biên dịch, vet, kiểm thử
make app                                                             # macOS: Automan.app kèm FFmpeg, và một .dmg
go tool mygo build -platform windows/amd64 apps/desktop/cmd/automan  # Windows
go tool mygo build -platform linux/amd64 apps/desktop/cmd/automan    # Linux: tệp nhị phân, .deb, .tar.gz
go run ./apps/desktop/cmd/automan --fake                             # ứng dụng với hai điện thoại demo
```

[docs/WORKING.md](../WORKING.md) giải thích cách làm việc trên Automan, [docs/DESIGN.md](../DESIGN.md) cách nó hoạt động, [docs/mcp.md](../mcp.md) các công cụ của nó và [docs/RELEASING.md](../RELEASING.md) quy trình phát hành.

```text
apps/desktop/cmd/automan/  ứng dụng, daemon, máy chủ MCP và CLI trong một tệp nhị phân
apps/desktop/ui/           ứng dụng desktop (MyGo)
apps/android/, apps/ios/   Automan trên điện thoại
internal/                  gateway, driver, quy tắc và phê duyệt, lịch sử, MCP, cập nhật
harness/                   agent của Hỏi Automan: mô hình, phiên, kỹ năng
services/telemetry/        Worker nhận số liệu sử dụng và báo cáo sự cố
docs/                      thiết kế, hướng dẫn cho agent, tài liệu tham chiếu MCP
```

## Phản hồi

Lỗi và ý tưởng: [GitHub issues](https://github.com/zero-agentic/automan/issues). **Help › Send Feedback…** trong Automan điền sẵn thông tin chẩn đoán.

## Giấy phép

Apache-2.0
