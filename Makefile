# The version of cmd/pinky/mygo.json: 0.0.0-dev in the source, and the
# release's version in the checkout a release builds, which writes it there
# (docs/RELEASING.md). A source version of 0.0.0-dev, or none, becomes the
# pack time in Asia/Taipei, YYYY.MMDD.HHMM, for the app that make app builds.
# The source file is not rewritten.
SRC_VERSION := $(shell sed -n 's/^[[:space:]]*"version": *"\([^"]*\)".*/\1/p' cmd/pinky/mygo.json)
VERSION := $(SRC_VERSION)
ifeq ($(strip $(VERSION)),)
VERSION := $(shell TZ=Asia/Taipei date +%Y.%m%d.%H%M)
endif
ifeq ($(VERSION),0.0.0-dev)
VERSION := $(shell TZ=Asia/Taipei date +%Y.%m%d.%H%M)
endif
# name in mygo.json is the .app and the executable (OhoPinky.app).
APP_NAME := $(shell sed -n 's/^[[:space:]]*"name": *"\([^"]*\)".*/\1/p' cmd/pinky/mygo.json)
UNAME := $(shell uname -s)
GOARCH := $(shell go env GOARCH)
APP := build/pinky/darwin-$(GOARCH)/$(APP_NAME).app

# FFmpeg's libraries for Pinky.app (make ffmpeg).
FFMPEG := build/ffmpeg
# Pinky's own adb for Pinky.app (make adb), which make app builds when
# CMake is installed.
ADB := build/adb
# The companion APK that make app puts in the app (make companion).
COMPANION_APK ?= android/companion/app/build/outputs/apk/debug/app-debug.apk
# The identity that signs Pinky.app. Nothing is hardcoded: set
# PINKY_SIGN_IDENTITY or CODESIGN_IDENTITY, or pass MACOS_SIGN, or put
# macos.signingIdentity in cmd/pinky/mygo.json. "-" is an ad-hoc signature
# for this Mac only. A Developer ID ("Developer ID Application: …") or an
# Apple Development certificate signs for other Macs.
#   make app MACOS_SIGN="Apple Development: Your Name (TEAMID)"
#   PINKY_SIGN_IDENTITY="Developer ID Application: Your Name (TEAMID)" make release
MACOS_SIGN ?= $(or $(PINKY_SIGN_IDENTITY),$(CODESIGN_IDENTITY),$(shell sed -n 's/.*"signingIdentity": *"\([^"]*\)".*/\1/p' cmd/pinky/mygo.json),-)
# make release signs with MACOS_SIGN_IDENTITY when that is set, otherwise
# with MACOS_SIGN, then notarizes with NOTARY_PROFILE.
RELEASE_SIGN ?= $(or $(MACOS_SIGN_IDENTITY),$(MACOS_SIGN))
NOTARY_PROFILE ?= pinky-notary
DMG := build/pinky/darwin-$(GOARCH)/pinky-$(VERSION)-$(GOARCH).dmg
SRC_DMG := build/pinky/darwin-$(GOARCH)/pinky-$(SRC_VERSION)-$(GOARCH).dmg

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

# Pinky.app and its .dmg in build/pinky/<os>-<arch>/. The companion APK
# (when built) goes in through MyGo's resources, so every platform's build
# and the .dmg carry it. On macOS the app also gets FFmpeg's libraries in
# Contents/Frameworks and, with CMake installed, its own adb in
# Contents/Helpers, building them the first time, and the .dmg is made
# again from the finished app.
ifeq ($(UNAME),Darwin)
app: $(FFMPEG)/BUILD.txt $(if $(shell command -v cmake),$(ADB)/BUILD.txt)
endif
app:
	@rm -f cmd/pinky/resources/pinky-android.apk
	@if [ -f "$(COMPANION_APK)" ]; then \
		mkdir -p cmd/pinky/resources && \
		cp "$(COMPANION_APK)" cmd/pinky/resources/pinky-android.apk && \
		echo "adding the companion APK ($(COMPANION_APK))"; \
	else \
		echo "no companion APK at $(COMPANION_APK) (make companion); the app will not offer to install it"; \
	fi
	MYGO_LDFLAGS="-X main.version=$(VERSION)" go tool mygo build -sign "$(MACOS_SIGN)" -skip-notarize cmd/pinky
	@rm -f cmd/pinky/resources/pinky-android.apk
	@rmdir cmd/pinky/resources 2>/dev/null || true
ifeq ($(UNAME),Darwin)
	/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $(VERSION)" -c "Set :CFBundleVersion $(VERSION)" "$(APP)/Contents/Info.plist"
	ADB="$(if $(wildcard $(ADB)/BUILD.txt),$(ADB))" SIGN="$(MACOS_SIGN)" scripts/macapp.sh "$(APP)" $(FFMPEG) "$(SRC_DMG)"
	@if [ "$(SRC_DMG)" != "$(DMG)" ]; then mv -f "$(SRC_DMG)" "$(DMG)"; fi
endif

# Local Windows development: build Pinky.exe with MyGo. When
# build/ffmpeg-windows/bin holds the LGPL FFmpeg 9 DLLs
# (scripts/ffmpeg.sh build/ffmpeg-windows windows-amd64 makes them), the
# script stages them through MyGo's resources so the build carries them
# beside Pinky.exe, then removes the temporary resources. Released packages
# use scripts/dist.sh and its separately built LGPL FFmpeg instead.
windows-dev:
	sh scripts/windows-dev.sh

# Pinky.app and its .dmg for this Mac's processor, signed with the
# Developer ID and notarized, to try on other Macs. Releases are made by
# scripts/release.sh and the release workflow instead (docs/RELEASING.md).
release:
	@test "$(RELEASE_SIGN)" != "-" || { echo "set PINKY_SIGN_IDENTITY or MACOS_SIGN to your Apple Developer certificate"; exit 1; }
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

# A pinky binary with MyGo's automation socket, for end-to-end checks.
e2e:
	go build -tags e2e -o build/pinky-e2e ./cmd/pinky

# The Android companion APK (needs the Android SDK and a JDK, as Android
# Studio installs them).
ANDROID_HOME ?= $(HOME)/Library/Android/sdk
JAVA_HOME ?= /Applications/Android Studio.app/Contents/jbr/Contents/Home
export ANDROID_HOME JAVA_HOME

companion:
	cd android/companion && ./gradlew --quiet assembleDebug

# The companion's release build, signed with Pinky's release key
# (PINKY_COMPANION_KEYSTORE and PINKY_COMPANION_KEYSTORE_PASSWORD, which only
# the release workflow has); scripts/dist.sh companion runs it.
# It carries Pinky's core, so it needs the Android NDK too
# (scripts/androidcore.sh).
companion-release:
	scripts/androidcore.sh core
	cd android/companion && ./gradlew --quiet assembleRelease
