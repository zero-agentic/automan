module github.com/zero-agentic/automan

go 1.27.4

require (
	filippo.io/edwards25519 v1.2.0
	github.com/Eyevinn/mp4ff v0.64.0
	github.com/Microsoft/go-winio v0.6.4
	github.com/danielpaulus/go-ios v1.3.3-0.20261103131045-6910f3b585ad
	github.com/ebitengine/purego v0.11.3
	github.com/egoist/mygo v1.0.0-beta.12.0.20261213075447-749db3f6b9a6
	github.com/google/jsonschema-go v0.4.4
	github.com/google/uuid v1.6.0
	github.com/modelcontextprotocol/go-sdk v1.9.1
	github.com/pelletier/go-toml/v2 v2.4.3
	github.com/tadglines/go-pkgs v0.0.0-20210623144937-b983b20f54f9
	github.com/xuri/excelize/v2 v2.11.1
	github.com/zero-agentic/harness v0.1.0
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/crypto v0.61.0
	golang.org/x/image v0.49.0
	golang.org/x/net v0.65.0
	golang.org/x/sys v0.51.0
	golang.org/x/text v0.45.0
	gvisor.dev/gvisor v0.0.0-20261210112928-aa02f55851e0
	howett.net/plist v1.0.1
	modernc.org/sqlite v1.64.0
	rsc.io/qr v0.2.0
)

require (
	github.com/Masterminds/semver v1.5.0 // indirect
	github.com/ProtonMail/go-crypto v1.4.1 // indirect
	github.com/cenkalti/backoff v2.2.1+incompatible // indirect
	github.com/cloudflare/circl v1.6.2 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/google/btree v1.1.3 // indirect
	github.com/grandcat/zeroconf v1.0.0 // indirect
	github.com/klauspost/compress v1.18.6 // indirect
	github.com/kr/pretty v0.3.1 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/miekg/dns v1.1.74 // indirect
	github.com/ncruces/go-strftime v1.2.0 // indirect
	github.com/pierrec/lz4 v2.6.1+incompatible // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/richardlehane/mscfb v1.0.10 // indirect
	github.com/richardlehane/msoleps v1.0.6 // indirect
	github.com/segmentio/asm v1.2.1 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/tiendc/go-deepcopy v1.7.2 // indirect
	github.com/ulikunitz/xz v0.5.15 // indirect
	github.com/xuri/efp v0.0.3-0.20260924042702-217b81952dec // indirect
	github.com/xuri/nfp v0.0.2-0.20250530014748-2ddeb826f9a9 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	go.digitalxero.dev/rpm v0.3.4 // indirect
	go.mozilla.org/pkcs7 v0.10.0 // indirect
	golang.org/x/exp v0.0.0-20261206190424-7640f1e0f9bf // indirect
	golang.org/x/oauth2 v0.38.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	golang.org/x/tools v0.54.0 // indirect
	modernc.org/libc v1.83.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.13.1 // indirect
	software.sslmate.com/src/go-pkcs12 v0.8.0 // indirect
)

tool github.com/egoist/mygo/cmd/mygo

// go-ios's main (6910f3b) plus one commit that pins the phone's TLS certificate to the
// pair record (branch pin-device-certificate of github.com/DIYgod/go-ios). Drop it once
// go-ios has the change; see "go-ios from main" in docs/notes/ios.md.
replace github.com/danielpaulus/go-ios => github.com/DIYgod/go-ios v0.0.0-20261108182015-53a1fc8154fc
