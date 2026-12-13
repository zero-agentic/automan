<p align="center"><img src="../../assets/icon/automan-macos-1024.png" width="112" alt=""></p>
<h1 align="center">Automan</h1>
<p align="center"><b>Yapay zekâ ajanları iPhone’unuzu ya da Android telefonunuzu kullansın. Siz izleyin, onaylayın ve devralın.</b></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/blob/main/LICENSE"><img src="https://img.shields.io/github/license/zero-agentic/automan?style=flat-square&color=orange" alt="License"></a> <a href="https://github.com/zero-agentic/automan/releases/latest"><img src="https://img.shields.io/github/v/release/zero-agentic/automan?style=flat-square&color=orange" alt="Release"></a> <a href="https://github.com/zero-agentic/automan/releases"><img src="https://img.shields.io/github/downloads/zero-agentic/automan/total?style=flat-square&color=brightgreen" alt="Downloads"></a> <a href="https://github.com/zero-agentic/automan/releases/latest"><img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey?style=flat-square" alt="Platform: macOS, Windows, Linux"></a></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/releases/latest">İndir</a> · <a href="#başlarken">Başlarken</a> · <a href="#sss">SSS</a></p>
<p align="center"><a href="../../README.md">English</a> · <a href="../../README.zh-CN.md">简体中文</a> · <a href="README.ja.md">日本語</a> · Türkçe · <a href="README.vi.md">Tiếng Việt</a></p>
<p align="center"><sub>Bu README bir topluluk çevirisidir. En güncel içerik için İngilizce <a href="../../README.md">README.md</a> dosyasına bakın.</sub></p>
<p align="center"><img src="../../assets/readme/demo.gif" width="760" alt="Ask Automan bir dükkân uygulamasında kahve siparişini ödüyor; Automan, Allow’a tıklanana kadar Pay $8.50 dokunuşunu bekletiyor, ardından sipariş veriliyor"><br><sub>Uydurma bir dükkânla bir Android emülatörü. Ödeme Allow’u bekler.</sub></p>

Claude Code, Codex, Cursor ya da herhangi bir MCP ajanı, Automan üzerinden gerçek bir telefonu kullanır. Riskli adımlar onayınızı bekler; bunu ajana söylenenler değil, Automan sağlar. Ajanınız yok mu? Automan görevi seçtiğiniz bir modelle kendisi yapar.

- **Her platform.** macOS, Windows ve Linux. Android 10–17; iOS 16 ya da üstünde iPhone ve iPad.
- **Her ajan, tek tıkla.** **Settings › Agents** bilgisayarınızdaki ajanları bağlar.
- **Telefonda Automan.** Android ve iPhone’da kendi modelinizle görevler, bilgisayar gerekmez.
- **Birçok telefon.** Tek görev birçok telefonda, her birine tablonuzdan bir satır.
- **Telefon kilitli mi?** PIN’ini kaydedin ve kilidi bilgisayardan açın; Full access’te kendiliğinden. PIN, `~/.automan` içindeki bir dosyada durur; bu bilgisayardaki programlar ve ajanlar onu okuyabilir.
- **Küçük ve yerel.** 16–22 MB, [MyGo](https://github.com/egoist/mygo) ile GPU’da çizilir. Electron yok.
- **Ücretsiz ve açık kaynak.** Apache-2.0. Hesap gerekmez.

<table>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/card-approval.jpg" width="100%" alt="Automan ajanın Pay $8.50 dokunuşunu bekletiyor; mesaj kutusunun üstündeki Needs your approval kartı Deny ve Allow ile Pay: “Pay $8.50”? diye soruyor"><br><b>Önemli olanı siz onaylarsınız.</b> Ajana ne söylenirse söylensin, ödemeler sizin tıklamanızı bekler. 10 dilde tanınır.</td>
<td width="50%" valign="top"><img src="../../assets/readme/card-modes.jpg" width="100%" alt="Mesaj kutusunun Permission mode menüsü ve varsayılan mod olarak Auto’yu gösteren Settings › Safety"><br><b>Ne kadarını yapabileceğini siz seçersiniz.</b> Read only, Rules, Auto ya da Full access; sohbet başına ya da ajan başına (<a href="#izin-modları">modlar</a>). Bankacılık, cüzdan ve parola uygulamaları her modda gizli kalır.</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/card-second-screen.jpg" width="100%" alt="Claude Code arka planda kendi ekranında çalışıyor, telefonun kendi ekranı kilitli kalıyor"><br><b>Telefonunuz sizin kalır.</b> Android 13 ve sonrasında ajanlar gizli ikinci bir ekranda çalışır, telefon kilitli kalır.</td>
<td width="50%" valign="top"><img src="../../assets/readme/card-take-over.jpg" width="100%" alt="Kontrol sizde: siz Messages’ı kullanırken Automan duraklatılmış; Hand back sayfa başlığında ve sohbetin altında"><br><b>İstediğiniz an devralın.</b> Ekrana dokunun, ajan <b>Hand back</b>’e kadar duraklar. <b>Stop all</b>: ⌥⌘. (Windows ve Linux’ta Ctrl+Alt+.).</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/card-recording.jpg" width="100%" alt="Activity: biten bir görevin adımları ve ekran kaydı, izin verilen ödemede duraklatılmış"><br><b>Her çalışma kayıtta.</b> Adımlar, ekran görüntüleri ve ekran kaydı, HTML olarak dışa aktarılabilir. Bilgisayarınızda saklanır.</td>
<td width="50%" valign="top"><img src="../../assets/readme/card-ask-automan.jpg" width="100%" alt="Ask Automan bir kahve siparişini ödedi: dükkân uygulamasının Order placed ekranı, görev, adımları ve Automan’ın yanıtı"><br><b>Ya da Automan yapsın.</b> Telefonun yanına bir görev yazın. Kurallar aynı (<a href="#ask-automan">Ask Automan</a>).</td>
</tr>
</table>

**Durum:** pre-alpha. Gerçek Android telefonlarda ve iPhone’larda Claude Code ile uçtan uca test edildi.

## Başlarken

### Gerekenler

| | Gerekenler |
| --- | --- |
| **Mac** | macOS 13 ya da üstü |
| **Windows** | Windows 10 ya da 11, x64 |
| **Linux** | glibc 2.29 ya da üstü ve GTK 4.14 ya da üstüyle x86-64 (Ubuntu 24.04, Debian 13 ya da daha yenisi) |
| **Android telefon** | Android 10–17 ve bir USB kablosu. Automan kendi adb’sini getirir. Android çalıştırmayan, HarmonyOS 5 ya da sonrasındaki Huawei telefonlar olmaz |
| **iPhone ya da iPad** | iOS 16 ya da üstü ve bir USB kablosu ([iPhone](#iphone)) |
| **Ya da sanal bir telefon** | Bir iOS Simulator (Xcode yüklü bir Mac) ya da bir Android emülatörü (Android Studio) |
| **Ajan** | Herhangi bir MCP ajanı ya da hiçbiri: [Ask Automan](#ask-automan) kendi modelinizi kullanır |

### 1. Automan’ı kurun

[Son sürümden](https://github.com/zero-agentic/automan/releases/latest):

- **Mac:** `automan-<version>-arm64.dmg` (Apple silicon) ya da `automan-<version>-amd64.dmg` (Intel). Automan’ı Uygulamalar’a sürükleyin.
- **Windows:** `automan-setup-<version>-amd64.exe`, yönetici hakları gerekmez. Henüz imzalı değil: SmartScreen durdurursa **Ek bilgi**’yi, sonra **Yine de çalıştır**’ı seçin. Taşınabilir: `automan-<version>-windows-amd64.zip`.
- **Linux:** Debian ve Ubuntu’da `sudo apt install ./automan_<version>_amd64.deb`, ya da `automan-<version>-linux-amd64.tar.gz` arşivini kendine ait bir klasöre açıp `automan`’ı çalıştırın.

### 2. Telefonunuzu bağlayın

Automan’ı açın ve **Add phone**’u seçin. **Checkup** (telefonun altındaki ⋯) neyin çalıştığını ve gerisinin nasıl düzeltileceğini gösterir.

<table>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/add-android.png" width="100%" alt="Xiaomi seçiliyken Add phone › Android: Geliştirici seçenekleri ve USB hata ayıklama anahtarlarının nerede açılacağı"><br><sub>Xiaomi seçiliyken <b>Add phone › Android</b>.</sub></td>
<td width="50%" valign="top"><img src="../../assets/readme/checkup.png" width="100%" alt="Bir Redmi’nin Checkup’ı: adb, bağlantı ve hata ayıklama geçiyor; telefondaki Automan ve dokunma düzeltilmeli"><br><sub>Bir Redmi’nin <b>Checkup</b>’ı, düzeltilecek iki şeyle.</sub></td>
</tr>
</table>

#### Android

**Add phone › Android** markanızın adımlarını gösterir (Xiaomi, OPPO, vivo, HONOR, HUAWEI, Samsung, Pixel ve diğerleri):

1. Telefonda Geliştirici seçenekleri’ni ve **USB hata ayıklama**’yı açın.
2. Telefonu takın ve telefonda **İzin ver**’e dokunun. Android 11 ve sonrasında **Pair over Wi-Fi** de kullanabilirsiniz; Android 10’da telefonu takın ve **Use Wi-Fi instead…**’ı seçin.
3. Automan’ın uygulamasını telefona kurmasına izin verin: ekranlar 2 sn yerine yaklaşık 70 ms’de okunur ve her dil yazılır.

Bazı telefonlar Windows’ta üreticinin USB sürücüsüne, Linux’ta Android’in udev kurallarına (Debian ve Ubuntu’da `android-sdk-platform-tools-common`) ihtiyaç duyar. Automan hangisi olduğunu söyler.

#### iPhone

**Add phone › iPhone** size yol gösterir: takın, **Güven**’e dokunun, Geliştirici Modu’nu açın. Windows’ta Apple Devices, Linux’ta `usbmuxd` gerekir.

| iOS | Gerekenler |
| --- | --- |
| 27 ve sonrası | Telefonda hiçbir şey |
| 17.4–26 | Xcode yüklü bir Mac’ten bir kez **Install Automan on the iPhone** (ücretsiz bir Apple ID ile her 7 günde bir yeniden; Automan hatırlatır) |
| 16–17.3 | USB üzerinden WebDriverAgent, Xcode ile kurulur |

Apple’ın geliştirici disk görüntüsü Xcode ile ya da Automan’ın önerdiği üçüncü taraf bir yansıdan gelir. iOS 17.4’ten itibaren iPhone ve iPad’ler Wi-Fi üzerinden de çalışır (**Settings › Phones › Use iPhones and iPads over Wi-Fi**).

### 3. Automan uygulamasını ajanınıza ekleyin

**Settings › Agents › Connect**, Automan’ı Claude Code, Claude Desktop, Codex, Cursor, VS Code, Copilot CLI, Windsurf ya da Gemini CLI’a, ajan rehberi [SKILL.md](../SKILL.md) ile birlikte ekler.

<p align="center"><img src="../../assets/readme/agents.png" width="620" alt="Settings › Agents › Connect an agent: Claude Code bağlı; Claude Desktop, Codex, Cursor ve VS Code’un yanında Connect"></p>

Diğer ajanlar: **Add an agent by hand** komutu gösterir. Linux paketleriyle:

```json
{ "mcpServers": { "automan": { "command": "automanctl", "args": ["mcp"] } } }
```

Bir Mac’te: `/Applications/Automan.app/Contents/MacOS/Automan mcp`. Başka bir bilgisayardaki ya da bir konteynerdeki ajanlar [HTTP](../mcp.md#over-http) üzerinden bağlanır.

### 4. Deneyin

Ajanınıza şunu söyleyin: "Telefonumda Mesajlar’ı aç ve Sam’e geç kalacağımı söyle." Automan ilk seferde ajana izin verip vermeyeceğinizi ve hangi uygulamaları kullanabileceğini sorar.

Elinizde telefon yok mu? **Add phone › Virtual phone**, ya da Automan’ı iki demo telefonla başlatın: `/Applications/Automan.app/Contents/MacOS/Automan --fake` (Mac), `automanctl --fake` (Linux), `& "$env:LOCALAPPDATA\Programs\Automan\Automan.exe" --fake` (Windows).

## Automan kullanımı

### İzin modları

| Mod | Önce size ne sorulur |
| --- | --- |
| **Read only** | Ajanlar yalnızca bakar, uygulama açar ve arar; sormayı gerektiren her şey reddedilir |
| **Rules** | Ödemeler, kurulumlar, telefon ayarları, telefona dosya kopyalama ve Settings › Safety’deki sorma kurallarınız (gönderme, silme, arama…) |
| **Auto** (varsayılan) | Ödemeler, kurulumlar, telefon ayarları ve telefona dosya kopyalama |
| **Full access** | Hiçbir şey |

Sohbet başına: mesaj kutusundaki **Permission mode**. Ajan başına: **Settings › Agents**. Varsayılan: **Settings › Safety › Default mode**. Her modda engellenen uygulamalar (bankacılık, cüzdan, parola yöneticileri ve eklediğiniz her şey) gizli kalır, parola ve tek kullanımlık kod alanları kapalı kalır ve modu yalnızca siz değiştirirsiniz.

### Ask Automan

**Settings › Providers**’da bir sağlayıcı ve API anahtarını ekleyin (DeepSeek, Qwen, Kimi, Zhipu GLM, Anthropic, OpenAI, Gemini, OpenRouter, Ollama, LM Studio ve daha fazlası), **Settings › Agents**’ta bir model seçin ve telefonun yanına bir görev yazın. Modlar, onaylar ve engellenen uygulamalar aynı. Varsayılan olarak 100 adımda, 20 dakikada ya da 2 US$’da durur.

- Çalışırken **ona yazın**; biten bir görevi **Continue** ile sürdürün.
- **Hafıza:** yalnızca **Remember**’ı seçtiğinizde tuttuğu notlar.
- **Beceriler:** bir uygulama ya da bir çalışma biçimi hakkında notlar (**Settings › Agents › Skills**).
- **Zamanlanmış görevler:** belirlenen zamanlarda ya da yalnızca bir koşul gerçekleştiğinde (bilgisayar ve Android).
- **Bir ajandan ya da kabuktan:** `phone_task_run` ya da `automanctl task run "Set an alarm for 7:00"` ([ayrıntılar](../mcp.md#from-a-shell-automanctl-task)).

### Birçok telefonda görevler

- **All phones:** gruplar ve etiketlerle, her telefonun canlı duvarı.
- Yanındaki **Automan** bir tabloyu veri kümesine dönüştürür ve seçtiğiniz telefonlar için bir görev önerir. **Start**’a tıklayana kadar hiçbir şey çalışmaz.
- **Send task:** **Every phone** ya da **By data** (her birine bir satır; bir veri kümesinden, yapıştırılmış bir tablodan ya da bir CSV, TSV, JSON veya xlsx dosyasından).
- **Sonuçlar** tipli döner ve veri kümesine geri yazılabilir.
- **Needs you:** her istek tek yerde. Birçok telefondaki aynı onay tek bir karttır; **One by one**, sizden aynı şeyi bekleyen telefonlarda sizi sırayla dolaştırır.
- **Şablonlar** bir zamanlamayla, seçilen telefonlarda ya da bir grupta çalışır.

### Evden uzaktaki telefonlar

Bilgisayarda ve bir Android telefonda [Tailscale](https://tailscale.com) varsa Automan, mobil verideki ya da başka bir Wi-Fi’daki telefona ulaşır. Evde bir kez kurun: **Settings › Phones › Use away from home**.

<a id="automan-on-the-phone"></a>

### Telefonda Automan

Automan’ın uygulaması görevleri doğrudan telefonda, sizin modeliniz ve API anahtarınızla yapar. Riskli adımlar orada da size sorar.

- **Android:** Automan’da telefonun sayfasından kurun ya da telefonda [`automan-android.apk`](https://github.com/zero-agentic/automan/releases/latest/download/automan-android.apk) dosyasını açın. Siz telefonu kullanırken gizli bir ekranda çalışır (Android 13 ve sonrası), yüzen bir düğmeden ekranla ilgili soruları yanıtlar, zamanlanmış görevleri çalıştırır.
- **iPhone:** Xcode yüklü bir Mac’ten **Install Automan on the iPhone**. Ücretsiz bir Apple ID ile [LocalDevVPN](https://apps.apple.com/app/localdevvpn/id6755608044) kullanır.

### Güncellemeler

Automan, hiçbir ajan çalışmıyorken kendini ve Android uygulamasını günceller (**Settings › Advanced › Update automatically**, varsayılan olarak açık). Terminalden: `automanctl update`.

## SSS

<details>
<summary><b>Bir ajan kendi riskli adımını onaylayabilir mi?</b></summary>

Hayır. Onaylar Automan’da, ajan ile telefon arasında gerçekleşir. Siz **Allow**’a tıklayana kadar hiçbir şey olmaz; 60 saniye içinde yanıt yoksa cevap hayırdır.

</details>

<details>
<summary><b>Ajanlar neyi göremez?</b></summary>

- Engellenen uygulamalar (varsayılan olarak bankacılık, cüzdan ve parola yöneticileri; **Settings › Safety**): ekran yok, bildirim yok. Tek bir görev için birine izin verebilirsiniz.
- Tek kullanımlık kodlar: Full access dışında maskelenir. Geçmiş onları her zaman maskeler.
- Parola alanları: test hesapları için izin vermediğiniz sürece kapalı.
- Telefonun PIN’i: telefonun ekranında görünmez; kilidi açmak için onu yalnızca Automan girer. PIN, `~/.automan` içindeki bir dosyadadır; bu bilgisayarda dosya araçları olan ajanlar onu okuyabilir.

</details>

<details>
<summary><b>Telefonumun ekranı bilgisayarımdan dışarı çıkar mı?</b></summary>

Yalnızca seçtiğiniz ajana. Ekran görüntüleri, kayıtlar ve geçmiş bilgisayarınızda kalır (varsayılan olarak 30 gün). Automan anonim kullanım sayıları ve çökme raporları gönderir, asla ekran, metin ya da uygulama adı göndermez; bunları **Settings › Privacy**’de ya da `DO_NOT_TRACK=1` ile kapatın ([ne gönderilir](../TELEMETRY.md)).

</details>

<details>
<summary><b>Bankacılık uygulamaları Automan’ı fark eder mi?</b></summary>

Bazıları USB hata ayıklama ya da bir erişilebilirlik hizmeti açıkken çalışmayı reddeder. Automan’ın Android uygulaması hizmetini yalnızca bir ajan çalışırken açar; bu arada böyle bir uygulamayı kullanmak için **Take over**.

</details>

<a id="install-companion-by-hand"></a>
<details>
<summary><b>Telefon, Automan’ın uygulamasını USB üzerinden kurmasına izin vermiyor.</b></summary>

`automan-android.apk` dosyasını telefona kopyalayın ve orada açın. Telefonun sayfasındaki **Show automan-android.apk** onun klasörünü açar.

</details>

<details>
<summary><b>Komut çalıştırabilen bir ajana telefonumu vermek güvenli mi?</b></summary>

Telefona adb üzerinden ulaşıp Automan’ın kurallarını atlayabilir. Onu telefona erişimi olmayan bir sandbox’ta çalıştırın ya da [HTTP](../mcp.md#over-http) üzerinden başka bir bilgisayardaki Automan’a bağlayın.

</details>

## Kaynaktan derleme

Go 1.27.3 ya da sonrası gerekir (bir Mac’te ayrıca Xcode’un komut satırı araçları). Ekran yansıtma FFmpeg 9’un paylaşılan kitaplıklarını gerektirir; sürümler kendilerininkini getirir.

```sh
make check                                                           # derleme, vet, test
make app                                                             # macOS: FFmpeg ile Automan.app ve bir .dmg
go tool mygo build -platform windows/amd64 apps/desktop/cmd/automan  # Windows
go tool mygo build -platform linux/amd64 apps/desktop/cmd/automan    # Linux: ikili dosya, .deb, .tar.gz
go run ./apps/desktop/cmd/automan --fake                             # iki demo telefonla uygulama
```

[docs/WORKING.md](../WORKING.md) Automan üzerinde nasıl çalışılacağını, [docs/DESIGN.md](../DESIGN.md) nasıl çalıştığını, [docs/mcp.md](../mcp.md) araçlarını ve [docs/RELEASING.md](../RELEASING.md) sürüm hattını anlatır.

```text
apps/desktop/cmd/automan/  uygulama, arka plan hizmeti, MCP sunucusu ve CLI tek ikili dosyada
apps/desktop/ui/           masaüstü istemcisi (MyGo)
apps/android/, apps/ios/   telefonda Automan
internal/                  ağ geçidi, sürücüler, kurallar ve onaylar, geçmiş, MCP, güncellemeler
harness/                   Ask Automan’ın ajanı: modeller, oturumlar, beceriler
services/telemetry/        kullanım ve çökme raporlarını alan Worker
docs/                      tasarım, ajan rehberi, MCP başvurusu
```

## Geri bildirim

Hatalar ve fikirler: [GitHub issues](https://github.com/zero-agentic/automan/issues). Automan’daki **Help › Send Feedback…** tanılama bilgilerini doldurur.

## Lisans

Apache-2.0
