VERSION ?= $(shell cat VERSION)
LDFLAGS := -s -w -X github.com/a3app/loft/internal/version.Version=$(VERSION)
DIST := dist
CLIENTS := $(DIST)/clients
NODE := $(DIST)/node
DEBDIR := server/debian
ARCH ?= amd64

CLIENT_OSARCH := linux-amd64 linux-arm64 darwin-amd64 darwin-arm64
CLIENT_CMDS := loft loft-front loft-probe loft-bench

.PHONY: test node client front probe bench macos macos-dmg macos-dmgs android ios dist dist-node dist-clients \
	dist-clean-node dist-clean-legacy dist-debian dist-debian-amd64 dist-debian-arm64 \
	dist-one dist-deb dist-deb-amd64 dist-deb-arm64 deb \
	mobile-ios mobile-android mobile panel panel-ui panel-dev \
	dist-panel dist-panel-amd64 dist-panel-arm64 dist-panel-one

mobile-ios:
	$(MAKE) -C clients/mobile ios

mobile-android:
	$(MAKE) -C clients/mobile android

mobile: mobile-ios mobile-android

test:
	go test ./...
	sh $(DEBDIR)/install_os_test.sh
	sh server/panel/debian/install_test.sh

node:
	go build -ldflags "$(LDFLAGS)" -o loft-node ./server/cmd/loft-node

# Panel: web (no root) + root helper, Linux only for the helper.
PANEL_UI := server/panel/web/ui/index.html

panel: panel-ui
	go build -ldflags "$(LDFLAGS)" -o loft-panel ./server/cmd/loft-panel
	GOOS=linux go build -ldflags "$(LDFLAGS)" -o loft-panel-adm ./server/cmd/loft-panel-adm

# The embedded page is the design mock plus the live layer (live.js).
panel-ui:
	sed -e '/^<body>/r server/panel/web/boot.html' \
		-e '/^<script src="en\.js"><\/script>$$/d' -e '/^<script src="zh\.js"><\/script>$$/d' \
		-e 's#</title>#</title><link rel="preload" href="live.js" as="script">#' \
		-e 's#</body>#<script src="live.js"></script>\n</body>#' \
		-e 's#</head>#<style id="lp-boot">\#app,\#full{visibility:hidden!important}</style>\n</head>#' \
		server/panel/design/index.html > $(PANEL_UI)
	cp server/panel/design/en.js server/panel/design/zh.js server/panel/design/i18n.js server/panel/web/ui/

# Real panel and adm ops on a laptop: temp node files, fake systemctl.
panel-dev: panel-ui
	go run ./lab/devstand -ui server/panel/web/ui

# SUMS writes SHA256SUMS in the current directory: one "<sha256>  <file name>"
# line for every file below it that matches the find test $(1). The name is the
# bare file name, without the folder (linux-amd64/ and so on), because the
# release page lists all assets flat: then "sha256sum -c" works in the folder
# where a user downloaded them, and every updater finds its file by name.
# Names carry version and arch, so they stay unique; the last line fails the
# build if two files ever share a name.
SUMS = find . -type f \( $(1) \) -print | sort | \
	while IFS= read -r f; do \
		if command -v sha256sum >/dev/null 2>&1; then h=$$(sha256sum < "$$f"); else h=$$(shasum -a 256 < "$$f"); fi; \
		printf '%s  %s\n' "$${h%% *}" "$$(basename "$$f")"; \
	done > SHA256SUMS && \
	! awk '{print $$2}' SHA256SUMS | sort | uniq -d | grep .

# Panel tarballs (install.sh inside, loft-node bundled in node/) and .debs for amd64 and arm64.
PANEL := $(DIST)/panel
PANEL_DEB := server/panel/debian

dist-panel: panel-ui dist-panel-amd64 dist-panel-arm64
	cd $(PANEL) && $(call SUMS,-name '*.tar.gz' -o -name '*.deb')
	@echo $(PANEL)

dist-panel-amd64:
	$(MAKE) dist-panel-one GOARCH=amd64

dist-panel-arm64:
	$(MAKE) dist-panel-one GOARCH=arm64

dist-panel-one:
	@test -n "$(GOARCH)"
	DEST=$(PANEL)/linux-$(GOARCH); \
	NAME=loft-panel-$(VERSION)-linux-$(GOARCH); \
	rm -rf $$DEST; mkdir -p $$DEST/$$NAME; \
	for b in loft-panel loft-panel-adm; do \
		CGO_ENABLED=0 GOOS=linux GOARCH=$(GOARCH) go build -trimpath -ldflags "$(LDFLAGS)" \
			-o $$DEST/$$NAME/$$b ./server/cmd/$$b || exit 1; \
	done; \
	cp $(PANEL_DEB)/install.sh $(PANEL_DEB)/loft-panel.service $(PANEL_DEB)/loft-panel-adm.service $(PANEL_DEB)/loft-panel-net.service $$DEST/$$NAME/; \
	cp server/panel/README.md $$DEST/$$NAME/README.md; \
	mkdir -p $$DEST/$$NAME/node/configs $$DEST/$$NAME/node/sysctl.d; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$(GOARCH) go build -trimpath -ldflags "$(LDFLAGS)" \
		-o $$DEST/$$NAME/node/loft-node ./server/cmd/loft-node || exit 1; \
	cp $(DEBDIR)/install.sh $(DEBDIR)/loft-node.service $(DEBDIR)/README.md $$DEST/$$NAME/node/; \
	cp $(DEBDIR)/sysctl.d/99-loft.conf $$DEST/$$NAME/node/sysctl.d/; \
	cp $(DEBDIR)/configs/*.conf $$DEST/$$NAME/node/configs/; \
	cp VERSION $$DEST/$$NAME/node/VERSION; \
	chmod 0755 $$DEST/$$NAME/node/install.sh $$DEST/$$NAME/node/loft-node; \
	cp VERSION $$DEST/$$NAME/VERSION; \
	chmod 0755 $$DEST/$$NAME/install.sh; \
	tar -C $$DEST -czf $$DEST/$$NAME.tar.gz $$NAME; \
	echo $$DEST/$$NAME.tar.gz; \
	ARCH=$(GOARCH) BINDIR=$$DEST/$$NAME OUTDIR=$$DEST sh $(PANEL_DEB)/build-deb.sh

client:
	mkdir -p $(CLIENTS)/go
	go build -ldflags "$(LDFLAGS)" -o $(CLIENTS)/go/loft ./clients/go/cmd/loft

front:
	mkdir -p $(CLIENTS)/go
	go build -ldflags "$(LDFLAGS)" -o $(CLIENTS)/go/loft-front ./clients/go/cmd/loft-core

probe:
	mkdir -p $(CLIENTS)/go
	go build -ldflags "$(LDFLAGS)" -o $(CLIENTS)/go/loft-probe ./clients/go/cmd/loft-probe

bench:
	mkdir -p $(CLIENTS)/go
	go build -ldflags "$(LDFLAGS)" -o $(CLIENTS)/go/loft-bench ./clients/go/cmd/loft-bench

# BUMP is forwarded so `make macos-dmg BUMP=0` works on GNU and BSD make (CI).
# Root ARCH defaults to debian amd64; only pass it through when it is a macOS slice.
MAC_ARCH :=
ifneq ($(filter $(ARCH),arm64 x86_64),)
MAC_ARCH := ARCH=$(ARCH)
endif

macos:
	$(MAKE) -C clients/macOS app BUMP=$(BUMP) $(MAC_ARCH)

macos-dmg:
	$(MAKE) -C clients/macOS dmg BUMP=$(BUMP) $(MAC_ARCH)

macos-dmgs:
	$(MAKE) -C clients/macOS dmgs BUMP=$(BUMP)

android:
	$(MAKE) -C clients/Android

ios:
	$(MAKE) -C clients/iOS

windows:
	$(MAKE) -C clients/Windows

# Server packages + CLI archives. macOS .app/.dmg is make macos-dmg / macos-dmgs (needs Xcode).
# Android github-channel APKs: make -C clients/Android release (Dist job when the key secret is set).
dist: dist-node dist-clients

dist-node: dist-clean-legacy dist-debian dist-deb
	cp $(DEBDIR)/DIST.md $(NODE)/README.md
	cd $(NODE) && $(call SUMS,-name '*.tar.gz' -o -name '*.deb')
	@echo $(NODE)

# Cross-compiled CLI (CGO off). Windows is not a target: TUN uses unix.
# Dist names: loft-<product>-<ver>[-<os>]-<arch>.<ext>. Channel is not in the
# name. debian .deb keeps policy loft-node_<ver>_<arch>.deb.
dist-clients:
	mkdir -p $(CLIENTS)/go
	rm -f $(CLIENTS)/go/*.tar.gz $(CLIENTS)/go/SHA256SUMS
	@for pair in $(CLIENT_OSARCH); do \
		goos=$${pair%%-*}; \
		goarch=$${pair#*-}; \
		dest=$(CLIENTS)/go/$$goos-$$goarch; \
		name=loft-clients-$(VERSION)-$$goos-$$goarch; \
		rm -rf $$dest; \
		mkdir -p $$dest; \
		for b in $(CLIENT_CMDS); do \
			src=$$b; if [ "$$b" = loft-front ]; then src=loft-core; fi; \
			CGO_ENABLED=0 GOOS=$$goos GOARCH=$$goarch go build -trimpath -ldflags "$(LDFLAGS)" \
				-o $$dest/$$b ./clients/go/cmd/$$src || exit 1; \
		done; \
		tar -C $$dest -czf $(CLIENTS)/go/$$name.tar.gz $(CLIENT_CMDS); \
		echo $(CLIENTS)/go/$$name.tar.gz; \
	done
	cd $(CLIENTS)/go && $(call SUMS,-name '*.tar.gz')

dist-clean-node:
	rm -rf $(NODE)

# Drop the old flat dist/loft-node-* layout.
dist-clean-legacy:
	rm -rf $(DIST)/loft-node-[0-9]* $(DIST)/loft-node_[0-9]*.deb

dist-debian: dist-debian-amd64 dist-debian-arm64

dist-debian-amd64:
	$(MAKE) dist-one GOOS=linux GOARCH=amd64

dist-debian-arm64:
	$(MAKE) dist-one GOOS=linux GOARCH=arm64

# GOOS/GOARCH must be set.
dist-one:
	@test -n "$(GOOS)" && test -n "$(GOARCH)"
	set -e; \
	DEST=$(NODE)/$(GOOS)-$(GOARCH); \
	NAME=loft-node-$(VERSION)-$(GOOS)-$(GOARCH); \
	rm -rf $$DEST; \
	mkdir -p $$DEST/$$NAME/configs $$DEST/$$NAME/sysctl.d; \
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) go build -trimpath -ldflags "$(LDFLAGS)" \
		-o $$DEST/$$NAME/loft-node ./server/cmd/loft-node; \
	cp $(DEBDIR)/install.sh $$DEST/$$NAME/install.sh; \
	cp $(DEBDIR)/loft-node.service $$DEST/$$NAME/loft-node.service; \
	cp $(DEBDIR)/README.md $$DEST/$$NAME/README.md; \
	cp $(DEBDIR)/sysctl.d/99-loft.conf $$DEST/$$NAME/sysctl.d/99-loft.conf; \
	cp $(DEBDIR)/configs/*.conf $$DEST/$$NAME/configs/; \
	cp VERSION $$DEST/$$NAME/VERSION; \
	chmod 0755 $$DEST/$$NAME/install.sh $$DEST/$$NAME/loft-node; \
	tar -C $$DEST -czf $$DEST/$$NAME.tar.gz $$NAME; \
	echo $$DEST/$$NAME.tar.gz

dist-deb: dist-deb-amd64 dist-deb-arm64

dist-deb-amd64:
	ARCH=amd64 OUTDIR=$(NODE)/linux-amd64 sh $(DEBDIR)/build-deb.sh

dist-deb-arm64:
	ARCH=arm64 OUTDIR=$(NODE)/linux-arm64 sh $(DEBDIR)/build-deb.sh

deb:
	ARCH=$(ARCH) OUTDIR=$(NODE)/linux-$(ARCH) sh $(DEBDIR)/build-deb.sh
