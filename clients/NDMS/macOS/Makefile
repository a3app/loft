SHELL := /bin/bash
VERSION := $(shell cat ../../../VERSION)
OUT := $(abspath ../../../dist/ndms/wizard)
APP := $(OUT)/Loft Keenetic.app
RES := $(APP)/Contents/Resources
FLAGS := -fobjc-arc -Wall -framework Cocoa -framework WebKit
.PHONY: all packages app test
all: packages
	$(MAKE) app
packages:
	mkdir -p "$(OUT)"
	$(MAKE) -C .. ipk-all OUTPUT="$(OUT)" VERSION=$(VERSION)
app:
	mkdir -p "$(APP)/Contents/MacOS" "$(RES)"
	for arch in aarch64 armv7 mipsel; do \
	  cp "$(OUT)/loft-ndms-$(VERSION)-$$arch.ipk"{,.sha256} "$(RES)/" || exit 1; \
	done
	python3 web-archive.py "$(RES)"/loft-ndms-$(VERSION)-*.ipk
	cp web-install.js "$(RES)/"
	bash build-helper.sh "$(OUT)"
	cp ../../macOS/Resources/loft.icns "$(RES)/"
	sed 's/__VERSION__/$(VERSION)/g' Info.plist > "$(APP)/Contents/Info.plist"
	clang $(FLAGS) -target x86_64-apple-macos10.13 main.m Discovery.m WebInstall.m -o "$(OUT)/intel"
	clang $(FLAGS) -target arm64-apple-macos11 main.m Discovery.m WebInstall.m -o "$(OUT)/apple"
	lipo -create "$(OUT)/intel" "$(OUT)/apple" -output "$(APP)/Contents/MacOS/Wizard"
	codesign --force --sign - "$(APP)"
	codesign --verify --strict "$(APP)"
test:
	mkdir -p "$(OUT)"
	clang $(FLAGS) -DTEST main.m Discovery.m WebInstall.m -o "$(OUT)/tests"
	"$(OUT)/tests"
	clang $(FLAGS) -DUI_TEST main.m Discovery.m WebInstall.m -o "$(OUT)/ui-check"
	"$(OUT)/ui-check"
	go test ./installer

.PHONY: web-test
web-test:
	node web-install.test.js
	mkdir -p "$(OUT)/WebTest.app/Contents/MacOS" "$(OUT)/WebTest.app/Contents/Resources"
	sed 's/app.loft.ndms.wizard/app.loft.ndms.wizard.test/;s/Loft Keenetic/Loft Web Test/' "$(APP)/Contents/Info.plist" > "$(OUT)/WebTest.app/Contents/Info.plist"
	cp web-install.js "$(RES)/loft-ndms-$(VERSION)-mipsel.tar.gz"{,.sha256} "$(OUT)/WebTest.app/Contents/Resources/"
	clang $(FLAGS) WebTest.m WebInstall.m Discovery.m -o "$(OUT)/WebTest.app/Contents/MacOS/Wizard"
	"$(OUT)/WebTest.app/Contents/MacOS/Wizard"
