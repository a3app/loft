# Loft Windows client. x86 and x86-64: Windows 7 SP1 and later.
# arm64: Windows 10 on ARM / Windows 11 ARM. Built with llvm-mingw when present.
# Artifacts: ../../dist/clients/Windows/  (same tree as macOS, iOS, Android).
#
#   make                         x86 and x64; arm64 too if LLVM_MINGW or clang is set
#   make portable                GitHub portable zips and SHA256SUMS
#   make release                 portable zips, setup exes, Store layout
#   make test                    host parser and maintenance transaction tests
#
# Dist passes VER from the repository VERSION so the GitHub build matches the
# release tag. A local make keeps clients/Windows/VERSION.
#   make core GO_WIN7=/path/to/go-win7/bin/go GOROOT=/path/to/go-win7
#   make core-arm64             loft-core.exe for arm64 with official Go
#
# GO_WIN7 is a patched Go (XTLS/go-win7). Official Go 1.21+ cannot target Windows 7.
# arm64 core uses stock Go (GOOS=windows GOARCH=arm64). With GO_WIN7 unset,
# x86/x64 loft-core.exe is skipped. wintun.dll is not in git.
#
# Manual downloads end in -portable.zip. Published updaters require the
# original loft-windows-$(VER)-{amd64,386,arm64}.zip with a flat layout.
# Build dirs stay x64 / x86 / arm64.

ROOT := $(abspath ../..)
DIST := $(ROOT)/dist/clients/Windows
VER  := $(shell cat VERSION)
CC64 := x86_64-w64-mingw32-gcc
CC86 := i686-w64-mingw32-gcc
WR64 := x86_64-w64-mingw32-windres
WR86 := i686-w64-mingw32-windres
LLVM_MINGW ?=
ifneq ($(strip $(LLVM_MINGW)),)
CCARM := $(LLVM_MINGW)/bin/aarch64-w64-mingw32-clang
WRARM := $(LLVM_MINGW)/bin/aarch64-w64-mingw32-windres
else
CCARM := $(shell command -v aarch64-w64-mingw32-clang 2>/dev/null)
WRARM := $(shell command -v aarch64-w64-mingw32-windres 2>/dev/null)
endif

CFLAGS := -std=c11 -Wall -Wextra -O2 -DUNICODE -D_UNICODE \
	-D_WIN32_WINNT=0x0601 -DWINVER=0x0601 \
	-DLOFT_VERSION=\"$(VER)\" \
	-mwindows -static -municode -Isrc -Isrc/win

UPDATE_KEY ?= res/update-key.pub
UPDATE_COMMON := src/win/portable.c src/win/update_pipe.c src/win/update_zip.c src/win/puff.c
UPDATE_GUI := service/verify.c src/win/update_manifest.c src/win/upd.c src/win/update_client.c src/win/resume.c $(UPDATE_COMMON)
SERVICE_SRC := service/loft-service.c service/adapter.c service/network.c service/hold.c src/tunnel.c service/update.c service/verify.c src/win/update_manifest.c \
	src/win/layout.c src/win/service_control.c $(UPDATE_COMMON)
INSTALL_SRC := src/win/layout.c src/win/service_control.c src/win/registration.c src/win/install.c src/win/transaction.c
INSTALL_HDR := src/win/layout.h src/win/service_control.h src/win/registration.h src/win/install.h
GUI_SRC := src/update_view.c src/tunnel.c src/util.c src/json.c src/l10n.c src/profile.c src/share.c src/routes.c \
	src/win/utf.c src/win/key.c src/win/service_client.c src/win/assoc.c \
	$(INSTALL_SRC) src/win/store_tx.c src/win/store.c src/win/app.c src/win/session.c src/win/core_process.c src/win/net.c \
	src/win/draw.c src/win/native.c src/win/chrome.c src/win/tray.c src/win/journal.c src/win/ui.c $(UPDATE_GUI) src/win/main.c
HDR := src/win/store_tx.h src/update_view.h src/win/session.h src/tunnel.h src/util.h src/json.h src/l10n.h src/profile.h src/share.h src/routes.h src/win/common.h src/win/native.h src/win/update.h $(INSTALL_HDR)

GUI_LIBS := -lgdiplus -lws2_32 -lcrypt32 -lwinhttp -lshell32 -lcomdlg32 -lcomctl32 -lole32 -luuid -lgdi32 -luser32 -ladvapi32 -luserenv -lbcrypt
SERVICE_LIBS := -lfwpuclnt -liphlpapi -ladvapi32 -lws2_32 -luser32 -lshell32 -lole32 -lcrypt32 -lbcrypt

.PHONY: all test core core-arm64 front front-arm64 assets clean release github portable store payload

ARM_OK := $(if $(and $(CCARM),$(WRARM)),1,)
ARCHES := x64 x86 $(if $(ARM_OK),arm64)
LANGS := fr de it pt ru vi zh ja ko
LANG_FILES := $(addsuffix .lang,$(LANGS))
TRAY := $(ROOT)/docs/brand/tray
TRAY_FILES := $(foreach state,tray tray-off tray-err tray-light tray-light-off tray-light-err,\
    $(foreach px,16 20 24 32,$(TRAY)/loft-$(state)-$(px).png))

all: $(DIST)/x64/loft.exe $(DIST)/x86/loft.exe $(DIST)/x64/bin/loft-service.exe $(DIST)/x86/bin/loft-service.exe assets core
ifeq ($(ARM_OK),1)
all: $(DIST)/arm64/loft.exe $(DIST)/arm64/bin/loft-service.exe
endif

ICONS := $(ROOT)/docs/brand/windows
MARKS := $(ROOT)/docs/brand/png
APP_RES := $(DIST)/obj/loft-trust.pem res/app.rc res/app.manifest $(ICONS)/loft.ico $(ICONS)/loft-file.ico \
    $(MARKS)/loft-mark-1024.png $(MARKS)/loft-mark-on-dark-1024.png \
    $(TRAY_FILES) ../macOS/lang/en.lang design/lang/win.lang
APP_INCLUDES := -I $(DIST)/obj -I res -I $(ICONS) -I $(MARKS) -I $(TRAY) -I ../macOS/lang -I design/lang

$(DIST)/obj/x64/app.res: $(APP_RES) $(DIST)/obj/x64/loft-setup-stub.exe
	mkdir -p $(@D)
	$(WR64) -O coff $(APP_INCLUDES) -I $(@D) -DLOFT_SETUP_RESOURCE=1 -o $@ res/app.rc

$(DIST)/obj/x86/app.res: $(APP_RES) $(DIST)/obj/x86/loft-setup-stub.exe
	mkdir -p $(@D)
	$(WR86) -O coff $(APP_INCLUDES) -I $(@D) -DLOFT_SETUP_RESOURCE=1 -o $@ res/app.rc

$(DIST)/obj/x64/setup.res: res/setup.rc res/app.manifest $(ICONS)/loft-setup.ico
	mkdir -p $(@D)
	$(WR64) -O coff -I $(ICONS) -o $@ res/setup.rc

$(DIST)/obj/x86/setup.res: res/setup.rc res/app.manifest $(ICONS)/loft-setup.ico
	mkdir -p $(@D)
	$(WR86) -O coff -I $(ICONS) -o $@ res/setup.rc

$(DIST)/x64/loft.exe: $(GUI_SRC) $(HDR) $(DIST)/obj/version $(DIST)/obj/x64/app.res VERSION
	mkdir -p $(@D)
	$(CC64) $(CFLAGS) -o $@ $(GUI_SRC) $(DIST)/obj/x64/app.res $(GUI_LIBS)

$(DIST)/x86/loft.exe: $(GUI_SRC) $(HDR) $(DIST)/obj/version $(DIST)/obj/x86/app.res VERSION
	mkdir -p $(@D)
	$(CC86) $(CFLAGS) -o $@ $(GUI_SRC) $(DIST)/obj/x86/app.res $(GUI_LIBS)

# Track command-line VER and UPDATE_KEY changes in incremental builds.
.PHONY: FORCE
FORCE:
$(DIST)/obj/loft-trust.pem: FORCE $(UPDATE_KEY)
	@mkdir -p $(@D)
	@openssl pkey -in "$(UPDATE_KEY)" -pubin -pubout -out "$@.tmp"
	@if cmp -s "$@.tmp" "$@"; then rm -f "$@.tmp"; else mv -f "$@.tmp" "$@"; fi

$(DIST)/obj/version: FORCE
	@mkdir -p $(@D)
	@printf '%s\n' "$(VER)" > "$@.tmp"
	@if cmp -s "$@.tmp" "$@"; then rm -f "$@.tmp"; else mv -f "$@.tmp" "$@"; fi

$(DIST)/obj/x64/service.res: $(DIST)/obj/loft-trust.pem res/service.rc res/app.manifest $(ROOT)/docs/brand/windows/loft-service.ico
	mkdir -p $(@D)
	$(WR64) -O coff -I $(ROOT)/docs/brand/windows -I $(DIST)/obj -o $@ res/service.rc

$(DIST)/obj/x86/service.res: $(DIST)/obj/loft-trust.pem res/service.rc res/app.manifest $(ROOT)/docs/brand/windows/loft-service.ico
	mkdir -p $(@D)
	$(WR86) -O coff -I $(ROOT)/docs/brand/windows -I $(DIST)/obj -o $@ res/service.rc

$(DIST)/x64/bin/loft-service.exe: $(SERVICE_SRC) service/adapter.h service/network.h service/readiness.h service/hold.h src/tunnel.h $(INSTALL_HDR) src/win/update.h $(DIST)/obj/version $(DIST)/obj/x64/service.res
	mkdir -p $(@D)
	$(CC64) $(CFLAGS) -o $@ $(SERVICE_SRC) $(DIST)/obj/x64/service.res $(SERVICE_LIBS)

# These Win32 tests run on a disposable Windows runner, outside the release.
.PHONY: test-service test-tray test-hold test-portable
.PHONY: test-routing
test-routing:
	mkdir -p $(DIST)/obj/x64
	$(CC64) -std=c11 -Wall -Wextra -O2 -Isrc -o $(DIST)/obj/x64/test-routes.exe tests/test_core.c \
		src/util.c src/json.c src/l10n.c src/profile.c src/share.c src/routes.c src/tunnel.c src/update_view.c
	$(CC64) -std=c11 -Wall -Wextra -O2 -Isrc -o $(DIST)/obj/x64/test-tunnel.exe tests/test_tunnel.c src/tunnel.c
	$(CC64) -std=c11 -Wall -Wextra -O2 -Isrc -Isrc/win -o $(DIST)/obj/x64/test-session.exe tests/test_session.c \
		src/tunnel.c src/routes.c src/profile.c src/share.c src/util.c src/json.c

test-hold: $(DIST)/obj/x64/test-hold.exe

$(DIST)/obj/x64/test-hold.exe: tests/test_hold.c service/hold.c service/hold.h src/tunnel.h
	mkdir -p $(@D)
	$(CC64) $(CFLAGS) -mconsole -o $@ tests/test_hold.c -lfwpuclnt -lole32 -liphlpapi -lws2_32

test-tray: $(DIST)/obj/x64/test-tray.exe $(DIST)/obj/x86/test-tray.exe

$(DIST)/obj/x64/test-tray.exe: tests/test_tray.c $(GUI_SRC) $(HDR) $(DIST)/obj/version $(DIST)/obj/x64/app.res
	$(CC64) $(CFLAGS) -DLOFT_UI_TEST -mconsole -o $@ tests/test_tray.c $(filter-out src/win/assoc.c,$(GUI_SRC)) $(DIST)/obj/x64/app.res $(GUI_LIBS)

$(DIST)/obj/x86/test-tray.exe: tests/test_tray.c $(GUI_SRC) $(HDR) $(DIST)/obj/version $(DIST)/obj/x86/app.res
	$(CC86) $(CFLAGS) -DLOFT_UI_TEST -mconsole -o $@ tests/test_tray.c $(filter-out src/win/assoc.c,$(GUI_SRC)) $(DIST)/obj/x86/app.res $(GUI_LIBS)

test-portable: $(DIST)/obj/x64/app.res
	$(CC64) $(CFLAGS) -mconsole -ULOFT_VERSION -DLOFT_VERSION=\"0.0.0\" -o $(DIST)/obj/x64/test-portable.exe \
		tests/test_portable.c service/verify.c src/win/update_manifest.c $(UPDATE_COMMON) $(INSTALL_SRC) $< $(GUI_LIBS)

# The previous service also exercises the Win7 registry DNS path on modern Windows.
test-service: $(DIST)/obj/x64/service.res
	$(CC64) $(CFLAGS) -DLOFT_PREVIOUS_FIXTURE -DLOFT_TEST_REGISTRY_DNS -ULOFT_VERSION -DLOFT_VERSION=\"0.0.0\" -o $(DIST)/obj/x64/previous-service.exe \
		$(SERVICE_SRC) $< $(SERVICE_LIBS)

$(DIST)/x86/bin/loft-service.exe: $(SERVICE_SRC) service/adapter.h service/network.h service/readiness.h service/hold.h src/tunnel.h $(INSTALL_HDR) src/win/update.h $(DIST)/obj/version $(DIST)/obj/x86/service.res
	mkdir -p $(@D)
	$(CC86) $(CFLAGS) -o $@ $(SERVICE_SRC) $(DIST)/obj/x86/service.res $(SERVICE_LIBS)

$(DIST)/obj/arm64/app.res: $(APP_RES)
	mkdir -p $(@D)
	$(WRARM) -O coff $(APP_INCLUDES) -o $@ res/app.rc

$(DIST)/obj/arm64/service.res: $(DIST)/obj/loft-trust.pem res/service.rc res/app.manifest $(ROOT)/docs/brand/windows/loft-service.ico
	mkdir -p $(@D)
	$(WRARM) -O coff -I $(ROOT)/docs/brand/windows -I $(DIST)/obj -o $@ res/service.rc

$(DIST)/arm64/loft.exe: $(GUI_SRC) $(HDR) $(DIST)/obj/version $(DIST)/obj/arm64/app.res VERSION
	mkdir -p $(@D)
	$(CCARM) $(CFLAGS) -o $@ $(GUI_SRC) $(DIST)/obj/arm64/app.res $(GUI_LIBS)

$(DIST)/arm64/bin/loft-service.exe: $(SERVICE_SRC) service/adapter.h service/network.h service/readiness.h service/hold.h src/tunnel.h $(INSTALL_HDR) src/win/update.h $(DIST)/obj/version $(DIST)/obj/arm64/service.res
	mkdir -p $(@D)
	$(CCARM) $(CFLAGS) -o $@ $(SERVICE_SRC) $(DIST)/obj/arm64/service.res $(SERVICE_LIBS)

assets:
	@set -e; \
	for a in $(ARCHES); do \
	  mkdir -p $(DIST)/$$a/lang $(DIST)/$$a/bin; \
	  cp $(addprefix ../macOS/lang/,$(LANG_FILES)) $(DIST)/$$a/lang/; \
	  cp wintun-check/dist/$$a/wintun.dll $(DIST)/$$a/bin/wintun.dll; \
	done

# Compatibility with existing Windows build scripts.
front: core
front-arm64: core-arm64

core:
ifeq ($(strip $(GO_WIN7)),)
	@echo "skip loft-core.exe (set GO_WIN7 to a patched go-win7)"
else
	@set -e; \
	trap 'rm -f "$(CURDIR)/res/rsrc_windows_amd64.syso" "$(CURDIR)/res/rsrc_windows_386.syso"' EXIT; \
	mkdir -p $(DIST)/x64/bin $(DIST)/x86/bin; \
	$(WR64) -O coff -I $(ICONS) -o res/rsrc_windows_amd64.syso res/core.rc; \
	$(WR86) -O coff -I $(ICONS) -o res/rsrc_windows_386.syso res/core.rc; \
	cd $(ROOT) && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 GOTOOLCHAIN=local \
		$(if $(GOROOT),GOROOT=$(GOROOT),) \
		$(GO_WIN7) build -trimpath -ldflags="-s -w" \
		-o $(DIST)/x64/bin/loft-core.exe ./clients/go/cmd/loft-core; \
	cd $(ROOT) && GOOS=windows GOARCH=386 CGO_ENABLED=0 GOTOOLCHAIN=local \
		$(if $(GOROOT),GOROOT=$(GOROOT),) \
		$(GO_WIN7) build -trimpath -ldflags="-s -w" \
		-o $(DIST)/x86/bin/loft-core.exe ./clients/go/cmd/loft-core
endif

# Official Go. Dist runs this before overwriting GOROOT with go-win7.
core-arm64:
ifeq ($(ARM_OK),1)
	@set -e; \
	trap 'rm -f "$(CURDIR)/res/rsrc_windows_arm64.syso"' EXIT; \
	mkdir -p $(DIST)/arm64/bin; \
	$(WRARM) -O coff -I $(ICONS) -o res/rsrc_windows_arm64.syso res/core.rc; \
	cd $(ROOT) && GOOS=windows GOARCH=arm64 CGO_ENABLED=0 \
		go build -trimpath -ldflags="-s -w" \
		-o $(DIST)/arm64/bin/loft-core.exe ./clients/go/cmd/loft-core
else
	@echo "skip arm64 loft-core.exe (set LLVM_MINGW or aarch64-w64-mingw32-clang)"
endif

test:
	clang -std=c11 -Wall -Wextra -Itests/mock -Isrc -Isrc/win -o /tmp/loft-store-test tests/test_store_tx.c
	/tmp/loft-store-test
	clang -std=c11 -Wall -Wextra -Isrc -o /tmp/loft-core-test tests/test_core.c \
		src/util.c src/json.c src/l10n.c src/profile.c src/share.c src/routes.c src/tunnel.c src/update_view.c
	/tmp/loft-core-test
	clang -std=c11 -Wall -Wextra -Itests/mock -Isrc/win -o /tmp/loft-install-test tests/test_install.c \
		src/win/layout.c src/win/service_control.c src/win/transaction.c
	/tmp/loft-install-test
	clang -std=c11 -Wall -Wextra -Isrc/win -o /tmp/loft-update-test tests/test_update.c src/win/update_manifest.c
	/tmp/loft-update-test
	clang -std=c11 -Wall -Wextra -Isrc -o /tmp/loft-tunnel-test tests/test_tunnel.c src/tunnel.c
	/tmp/loft-tunnel-test
	clang -std=c11 -Wall -Wextra -Isrc -Isrc/win -o /tmp/loft-session-test tests/test_session.c \
		src/tunnel.c src/routes.c src/profile.c src/share.c src/util.c src/json.c
	/tmp/loft-session-test

clean:
	rm -rf $(DIST)

# release: GitHub portable zips, GitHub installers, and the Store layout.
# The Store layout is not an installable MSIX. makeappx and signing run on Windows.
# Logos carry scale-/targetsize- qualifiers (docs/brand/windows/store), so build
# resources.pri with makepri before makeappx.

release: github store

ZIP_TAG_x64 := amd64
ZIP_TAG_x86 := 386
ZIP_TAG_arm64 := arm64
ZIP_PREFIX := loft-windows-$(VER)
PORTABLE_ZIPS := $(foreach a,$(ARCHES),$(ZIP_PREFIX)-$(ZIP_TAG_$(a))-portable.zip)
UPDATE_ZIPS := $(foreach a,$(ARCHES),$(ZIP_PREFIX)-$(ZIP_TAG_$(a)).zip)

portable: payload
	@set -e; \
	mkdir -p $(DIST)/github; \
	rm -f $(addprefix $(DIST)/github/,$(PORTABLE_ZIPS)) $(DIST)/github/$(ZIP_PREFIX)-update.sig; \
	$(foreach a,$(ARCHES),( cd $(DIST)/payload/$(a) && COPYFILE_DISABLE=1 zip -9 -X -qr \
	  "$(DIST)/github/$(ZIP_PREFIX)-$(ZIP_TAG_$(a))-portable.zip" loft-portable -x '*/.*' );) \
	cd $(DIST)/github && \
	( command -v sha256sum >/dev/null && sha256sum $(PORTABLE_ZIPS) || shasum -a 256 $(PORTABLE_ZIPS) ) \
	  > $(ZIP_PREFIX)-SHA256SUMS.txt

SETUP_FILES := loft-windows-$(VER)-x64-setup.exe loft-windows-$(VER)-x86-setup.exe
github: portable $(addprefix $(DIST)/github/,$(SETUP_FILES))
	@set -e; \
	rm -f $(addprefix $(DIST)/github/,$(UPDATE_ZIPS)); \
	$(foreach a,$(ARCHES),( cd $(DIST)/payload/$(a)/loft-portable && COPYFILE_DISABLE=1 zip -9 -X -qr \
	  "$(DIST)/github/$(ZIP_PREFIX)-$(ZIP_TAG_$(a)).zip" . -x '.*' -x '*/.*' );) \
	cd $(DIST)/github && \
	( command -v sha256sum >/dev/null && sha256sum $(UPDATE_ZIPS) $(SETUP_FILES) || shasum -a 256 $(UPDATE_ZIPS) $(SETUP_FILES) ) \
	  >> $(ZIP_PREFIX)-SHA256SUMS.txt

payload: $(DIST)/x64/loft.exe $(DIST)/x86/loft.exe $(DIST)/x64/bin/loft-service.exe $(DIST)/x86/bin/loft-service.exe assets
ifeq ($(ARM_OK),1)
payload: $(DIST)/arm64/loft.exe $(DIST)/arm64/bin/loft-service.exe
endif
	@set -e; \
	for a in $(ARCHES); do \
	  src=$(DIST)/$$a; dst=$(DIST)/payload/$$a; \
	  test -s "$$src/bin/loft-core.exe" || { echo "Missing $$a/bin/loft-core.exe (build core or core-arm64 first)" >&2; exit 1; }; \
	  rm -rf "$$dst"; \
	  dst="$$dst/loft-portable"; \
	  mkdir -p "$$dst/bin" "$$dst/lang"; \
	  cp "$$src/loft.exe" "$$dst/"; \
	  cp "$$src/bin/loft-core.exe" "$$src/bin/loft-service.exe" "$$src/bin/wintun.dll" "$$dst/bin/"; \
	  for f in $(LANG_FILES); do cp "$$src/lang/$$f" "$$dst/lang/"; done; \
	done

$(DIST)/obj/x64/loft-setup-stub.exe: setup/loft-setup.c $(INSTALL_SRC) $(INSTALL_HDR) VERSION $(DIST)/obj/version $(DIST)/obj/x64/setup.res
	$(CC64) $(CFLAGS) -o $@ setup/loft-setup.c $(INSTALL_SRC) $(DIST)/obj/x64/setup.res -luser32 -lgdi32 -lshell32 -lole32 -luuid -ladvapi32 -luserenv

$(DIST)/obj/x86/loft-setup-stub.exe: setup/loft-setup.c $(INSTALL_SRC) $(INSTALL_HDR) VERSION $(DIST)/obj/version $(DIST)/obj/x86/setup.res
	$(CC86) $(CFLAGS) -o $@ setup/loft-setup.c $(INSTALL_SRC) $(DIST)/obj/x86/setup.res -luser32 -lgdi32 -lshell32 -lole32 -luuid -ladvapi32 -luserenv

$(DIST)/github/loft-windows-$(VER)-%-setup.exe: $(DIST)/obj/%/loft-setup-stub.exe payload setup/pack_setup.py
	mkdir -p $(@D)
	python3 setup/pack_setup.py $(DIST)/payload/$*/loft-portable $< $@

# Store gets its updates from Windows. Do not embed the GitHub uninstaller.
$(DIST)/obj/x64/store.res: $(APP_RES)
	mkdir -p $(@D)
	$(WR64) -O coff $(APP_INCLUDES) -o $@ res/app.rc

STORE_SRC := $(filter-out $(UPDATE_GUI),$(GUI_SRC))
$(DIST)/store/x64/loft.exe: $(STORE_SRC) $(HDR) $(DIST)/obj/version $(DIST)/obj/x64/store.res VERSION
	mkdir -p $(@D)
	$(CC64) $(CFLAGS) -DLOFT_STORE=1 -o $@ $(STORE_SRC) $(DIST)/obj/x64/store.res $(GUI_LIBS)

store: $(DIST)/store/x64/loft.exe
	@set -e; \
	dst=$(DIST)/store/x64; \
	test -s $(DIST)/x64/bin/loft-core.exe || { echo "Build the x64 core first" >&2; exit 1; }; \
	rm -rf "$$dst/lang" "$$dst/tray"; \
	rm -f "$$dst/loft-front.exe" "$$dst/bin/loft-front.exe"; \
	mkdir -p "$$dst/lang" "$$dst/bin"; \
	cp $(addprefix ../macOS/lang/,$(LANG_FILES)) "$$dst/lang/"; \
	cp $(DIST)/x64/bin/loft-core.exe "$$dst/bin/"; \
	rm -rf $(DIST)/store/x64/assets; mkdir -p $(DIST)/store/x64/assets; \
	cp $(ICONS)/store/*.png $(DIST)/store/x64/assets/; \
	ver=$$(python3 -c 'v="$(VER)".split("."); v += ["0"]*(4-len(v)); print(".".join(v[:4]))'); \
	printf '%s\n' \
	'<?xml version="1.0" encoding="utf-8"?>' \
	'<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10" xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10" xmlns:rescap="http://schemas.microsoft.com/appx/manifest/foundation/windows10/restrictedcapabilities" IgnorableNamespaces="uap rescap">' \
	"  <Identity Name=\"a3app.Loft\" Publisher=\"CN=a3app\" Version=\"$$ver\" ProcessorArchitecture=\"x64\"/>" \
	'  <Properties><DisplayName>Loft</DisplayName><PublisherDisplayName>a3app</PublisherDisplayName><Logo>assets\StoreLogo.png</Logo></Properties>' \
	'  <Dependencies><TargetDeviceFamily Name="Windows.Desktop" MinVersion="10.0.17763.0" MaxVersionTested="10.0.26100.0"/></Dependencies>' \
	'  <Resources><Resource Language="en-us"/><Resource Language="ru-ru"/><Resource Language="zh-cn"/></Resources>' \
	'  <Capabilities><rescap:Capability Name="runFullTrust"/><Capability Name="internetClient"/></Capabilities>' \
	'  <Applications><Application Id="Loft" Executable="loft.exe" EntryPoint="Windows.FullTrustApplication">' \
	'    <uap:VisualElements DisplayName="Loft" Description="Loft" BackgroundColor="#1A1714" Square150x150Logo="assets\Square150x150Logo.png" Square44x44Logo="assets\Square44x44Logo.png">' \
	'      <uap:DefaultTile Wide310x150Logo="assets\Wide310x150Logo.png" Square71x71Logo="assets\Square71x71Logo.png" Square310x310Logo="assets\Square310x310Logo.png"/>' \
	'      <uap:SplashScreen Image="assets\SplashScreen.png" BackgroundColor="#1A1714"/>' \
	'    </uap:VisualElements>' \
	'    <Extensions>' \
	'      <uap:Extension Category="windows.protocol"><uap:Protocol Name="loft"/></uap:Extension>' \
	'      <uap:Extension Category="windows.fileTypeAssociation"><uap:FileTypeAssociation Name="loft"><uap:SupportedFileTypes><uap:FileType>.loft</uap:FileType></uap:SupportedFileTypes></uap:FileTypeAssociation></uap:Extension>' \
	'    </Extensions>' \
	'  </Application></Applications>' \
	'</Package>' \
	> $(DIST)/store/x64/AppxManifest.xml
