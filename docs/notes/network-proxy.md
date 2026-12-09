# Network proxy

Settings › Advanced › Network proxy (`apps/desktop/ui/proxy.go`) chooses how Automan's requests to the internet leave the computer; `internal/egress` routes them.

## How it works

- `egress.Set(mode, url)` puts `egress.Proxy` on `http.DefaultTransport`, in place, so the Apple root that `internal/driver/ios/appleroot.go` adds to its TLS settings stays. Every internet client of Automan's uses that transport: the models (`harness/ai` through `http.DefaultClient`), the update feed and downloads (`update.NewClient`), usage statistics and crash reports, the WebDriverAgent source and the iPhone app kit, developer disk images, and Apple's TSS (Automan's and go-ios's).
- **System** (the default) is MyGo's `netproxy.Proxy`: the environment (`HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, `NO_PROXY`) when any is set, else the system's settings with PAC files. **Off** connects directly, whatever the environment says. **Custom** goes through the typed proxy (`http`, `https`, `socks5`, `socks5h`; a user name and password in the URL), with `golang.org/x/net/http/httpproxy` deciding what goes direct.
- Loopback is direct in every mode: WebDriverAgent on a Simulator, Ollama and LM Studio. A custom proxy also leaves private, shared (100.64.0.0/10, Tailscale's) and link-local addresses and `.local` names direct, which a proxy elsewhere cannot reach.
- A custom URL `egress.Parse` refuses (a hand-edited settings file) fails every request with its error rather than leaving another way. Settings refuses such a URL before saving it.
- The app applies the setting before the gateway starts and on every change; `automan daemon` reads it once at start.
- The URL is kept as typed in `settings.json` (0600), password included, as the person chose over the keychain. Settings shows it with the password as `xxxxx`; logs never hold it.

## Not covered

- What the phones send: the companion's update check, and the cores on Android and iPhone that call models from the phone. They use the phone's network.
- Programs Automan starts: `xcodebuild` talks to Apple's developer services when it installs Automan on the iPhone and follows the system's proxy.
- The traffic capture's upstream (`internal/traffic`), which goes direct on purpose.

## Tried

On a Mac with no system proxy and a SOCKS5 proxy at 127.0.0.1:10808 (2026-12-02), without proxy variables: Custom `socks5://` and `socks5h://` fetched github.com through the proxy, System and Off went direct, and an unreachable custom proxy failed the request (`proxyconnect ... connection refused`). Unit tests: `internal/egress`; the Settings flow: `TestProxySetting`.
