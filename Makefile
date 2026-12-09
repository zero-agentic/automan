# The version of apps/desktop/cmd/automan/mygo.json: 0.0.0-dev in the source, and the
# release's version in the checkout a release builds, which writes it there
# (docs/RELEASING.md).
VERSION := $(shell sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' apps/desktop/cmd/automan/mygo.json)
UNAME := $(shell uname -s)
GOARCH := $(shell go env GOARCH)

# FFmpeg's libraries for Automan.app (make ffmpeg).
FFMPEG := build/ffmpeg
# Automan's own adb for Automan.app (make adb), which make app builds when
# CMake is installed.
ADB := build/adb
# The companion APK that make app puts in the app (make companion).
COMPANION_APK ?= apps/android/companion/app/build/outputs/apk/debug/app-debug.apk
# The identity that signs Automan.app: macos.signingIdentity in
# apps/desktop/cmd/automan/mygo.json, else "-", ad hoc, for this Mac only. A Developer ID
# ("Developer ID Application: …") signs for other Macs.
MACOS_SIGN ?= $(or $(shell sed -n 's/.*"signingIdentity": *"\([^"]*\)".*/\1/p' apps/desktop/cmd/automan/mygo.json),-)
# A release: Automan.app signed with this Developer ID and notarized with the
# notarytool profile NOTARY_PROFILE, which `xcrun notarytool
# store-credentials` keeps in the login keychain.
RELEASE_SIGN ?= Developer ID Application: Zero Agentic LLC (KK746V9873)
NOTARY_PROFILE ?= automan-notary
DMG := build/automan/darwin-$(GOARCH)/automan-$(VERSION)-$(GOARCH).dmg

.PHONY: build test vet check app windows-dev e2e companion companion-release ffmpeg adb release notarize dist

build:
	CGO_ENABLED=0 go build ./...

test:
	go test ./...

vet:
	go vet ./...

check: build vet test

# A minimal LGPL build of FFmpeg 9 (shared libraries, H.264 and HEVC with
# VideoToolbox) in build/ffmpeg; see scripts/ffmpeg.sh.
ffmpeg:
	scripts/ffmpeg.sh $(FFMPEG)

$(FFMPEG)/BUILD.txt: scripts/ffmpeg.sh
	scripts/ffmpeg.sh $(FFMPEG)

# adb for this Mac, from AOSP's source (needs CMake: brew install cmake),
# in build/adb; see scripts/adb.sh.
adb:
	scripts/adb.sh $(ADB)

$(ADB)/BUILD.txt: scripts/adb.sh scripts/adb/CMakeLists.txt
	scripts/adb.sh $(ADB)

# Automan.app and its .dmg in build/automan/<os>-<arch>/. The companion APK
# (when built) goes in through MyGo's resources, so every platform's build
# and the .dmg carry it. On macOS the app also gets FFmpeg's libraries in
# Contents/Frameworks and, with CMake installed, its own adb in
# Contents/Helpers, building them the first time, and the .dmg is made
# again from the finished app.
ifeq ($(UNAME),Darwin)
app: $(FFMPEG)/BUILD.txt $(if $(shell command -v cmake),$(ADB)/BUILD.txt)
endif
app:
	@rm -f apps/desktop/cmd/automan/resources/automan-android.apk
	@if [ -f "$(COMPANION_APK)" ]; then \
		mkdir -p apps/desktop/cmd/automan/resources && \
		cp "$(COMPANION_APK)" apps/desktop/cmd/automan/resources/automan-android.apk && \
		echo "adding the companion APK ($(COMPANION_APK))"; \
	else \
		echo "no companion APK at $(COMPANION_APK) (make companion); the app will not offer to install it"; \
	fi
	MYGO_LDFLAGS="-X main.version=$(VERSION)" go tool mygo build -sign "$(MACOS_SIGN)" -skip-notarize apps/desktop/cmd/automan
	@rm -f apps/desktop/cmd/automan/resources/automan-android.apk
	@rmdir apps/desktop/cmd/automan/resources 2>/dev/null || true
ifeq ($(UNAME),Darwin)
	ADB="$(if $(wildcard $(ADB)/BUILD.txt),$(ADB))" SIGN="$(MACOS_SIGN)" scripts/macapp.sh build/automan/darwin-$(GOARCH)/Automan.app $(FFMPEG) build/automan/darwin-$(GOARCH)/automan-$(VERSION)-$(GOARCH).dmg
endif

# Local Windows development: build Automan.exe with MyGo. When
# build/ffmpeg-windows/bin holds the LGPL FFmpeg 9 DLLs
# (scripts/ffmpeg.sh build/ffmpeg-windows windows-amd64 makes them), the
# script stages them through MyGo's resources so the build carries them
# beside Automan.exe, then removes the temporary resources. Released packages
# use scripts/dist.sh and its separately built LGPL FFmpeg instead.
windows-dev:
	sh scripts/windows-dev.sh

# Automan.app and its .dmg for this Mac's processor, signed with the
# Developer ID and notarized, to try on other Macs. Releases are made by
# scripts/release.sh and the release workflow instead (docs/RELEASING.md).
release:
	$(MAKE) app MACOS_SIGN="$(RELEASE_SIGN)"
	$(MAKE) notarize

# Submits the .dmg to Apple's notary service, waits for the answer and
# staples the ticket to the .dmg, so Gatekeeper accepts it offline too.
notarize:
	xcrun notarytool submit "$(DMG)" --keychain-profile "$(NOTARY_PROFILE)" --wait
	xcrun stapler staple "$(DMG)"
	spctl -a -vv -t open --context context:primary-signature "$(DMG)"

# A dry run of a release: what the release workflow builds, from HEAD, in
# dist/<version>/, published nowhere (NOTARIZE=1 notarizes it too).
dist:
	scripts/release.sh build

# A automan binary with MyGo's automation socket, for end-to-end checks.
e2e:
	go build -tags e2e -o build/automan-e2e ./apps/desktop/cmd/automan

# The Android companion APK (needs the Android SDK and a JDK, as Android
# Studio installs them).
ANDROID_HOME ?= $(HOME)/Library/Android/sdk
JAVA_HOME ?= /Applications/Android Studio.app/Contents/jbr/Contents/Home
export ANDROID_HOME JAVA_HOME

companion:
	cd apps/android/companion && ./gradlew --quiet assembleDebug

# The companion's release build, signed with Automan's release key
# (AUTOMAN_COMPANION_KEYSTORE and AUTOMAN_COMPANION_KEYSTORE_PASSWORD, which only
# the release workflow has); scripts/dist.sh companion runs it.
# It carries Automan's core, so it needs the Android NDK too
# (scripts/androidcore.sh).
companion-release:
	scripts/androidcore.sh core
	cd apps/android/companion && ./gradlew --quiet assembleRelease
