# Screego Launcher — macOS + Windows build orchestration.
#
# Wails' own Taskfiles are intentionally not used: all project workflows
# (bindings, frontend, dev, build, package) are driven from this Makefile.

SHELL := /bin/sh

APP_NAME       := Screego Launcher
BIN_DIR        := bin
FRONTEND_DIR   := frontend
VITE_PORT      := 9245
MACOS_MIN      := 12.0
MACOS_ARCH     ?= $(shell go env GOARCH)
WIN_ARCH       ?= amd64

# Launcher version baked into the binary (-X main.version). CI overrides it
# with the pushed tag; local builds use the nearest tag.
APP_VERSION    ?= $(shell git describe --tags --abbrev=0 2>/dev/null || echo dev)
VERSION_LDFLAG := -X main.version=$(APP_VERSION)

HOST_OS        := $(shell go env GOOS)
HOST_ARCH      := $(shell go env GOARCH)
NPM            := npm --prefix $(FRONTEND_DIR)

MACOS_BIN      := $(BIN_DIR)/$(APP_NAME)
MACOS_APP      := $(BIN_DIR)/$(APP_NAME).app
MACOS_DEV_APP  := $(BIN_DIR)/$(APP_NAME).dev.app
WINDOWS_BIN    := $(BIN_DIR)/$(APP_NAME).exe
ICON_MACOS     := build/darwin/icons.icns
ICON_WINDOWS   := build/windows/icon.ico

ifeq ($(HOST_OS),darwin)
HOST_BUILD       := build-macos
HOST_PACKAGE     := package-macos
HOST_DEV_BUILD   := dev-build-macos
HOST_DEV_RUN     := dev-run-macos
else ifeq ($(HOST_OS),windows)
HOST_BUILD       := build-windows
HOST_PACKAGE     := package-windows
HOST_DEV_BUILD   := dev-build-windows
HOST_DEV_RUN     := dev-run-windows
else
HOST_BUILD       := unsupported-host
HOST_PACKAGE     := unsupported-host
HOST_DEV_BUILD   := unsupported-host
HOST_DEV_RUN     := unsupported-host
endif

.DEFAULT_GOAL := help

.PHONY: help deps bindings frontend frontend-dev icons tidy typecheck test \
        build build-macos build-windows package package-macos package-windows \
        dev dev-build dev-build-macos dev-build-windows dev-frontend \
        dev-run dev-run-macos dev-run-windows pack-core clean distclean \
        unsupported-host

help:
	@echo "Screego Launcher ($(HOST_OS)/$(HOST_ARCH))"
	@echo ""
	@echo "  make dev                 Wails dev mode (Vite HMR + Go rebuild)"
	@echo "  make build               Build for the host OS ($(HOST_OS))"
	@echo "  make package             Package for the host OS"
	@echo ""
	@echo "  make build-macos         macOS binary"
	@echo "  make package-macos       macOS .app + .dmg"
	@echo "  make build-windows       Windows .exe (cross-compiles from macOS)"
	@echo "  make package-windows     Windows .exe + .zip"
	@echo ""
	@echo "  make deps                Install frontend dependencies"
	@echo "  make bindings            Regenerate Wails TypeScript bindings"
	@echo "  make frontend            Build the frontend"
	@echo "  make icons               Regenerate macOS/Windows icons"
	@echo "  make typecheck           TypeScript typecheck"
	@echo "  make test                go vet + TypeScript typecheck"
	@echo "  make pack-core           Download the bundled screego kernel"
	@echo "  make clean               Remove build output"
	@echo "  make distclean           clean + remove frontend/node_modules"

# ---- dependencies ---------------------------------------------------------

deps: $(FRONTEND_DIR)/node_modules

$(FRONTEND_DIR)/node_modules: $(FRONTEND_DIR)/package.json $(FRONTEND_DIR)/package-lock.json
	@echo "==> npm ci"
	$(NPM) ci

# ---- generated sources ----------------------------------------------------

bindings:
	@echo "==> Wails bindings"
	wails3 generate bindings -ts -i -clean=true

icons:
	@echo "==> icons"
	wails3 generate icons -input build/appicon.png -macfilename $(ICON_MACOS) -windowsfilename $(ICON_WINDOWS)

frontend: deps bindings
	@echo "==> frontend build"
	$(NPM) run build

frontend-dev: deps bindings
	@echo "==> frontend dev build"
	$(NPM) run build:dev

tidy:
	go mod tidy

typecheck: deps bindings
	$(NPM) run typecheck

test: typecheck
	go vet ./...
	go test ./...

# ---- host dispatch --------------------------------------------------------

build: $(HOST_BUILD)
package: $(HOST_PACKAGE)
dev-build: $(HOST_DEV_BUILD)
dev-run: $(HOST_DEV_RUN)

unsupported-host:
	@echo "Unsupported host OS '$(HOST_OS)': only macOS and Windows are supported." >&2
	@exit 1

# ---- macOS ----------------------------------------------------------------

build-macos: tidy deps bindings frontend icons
	@if [ "$(HOST_OS)" != "darwin" ]; then echo "build-macos must run on macOS." >&2; exit 1; fi
	@mkdir -p "$(BIN_DIR)"
	wails3 tool prepare-macos-output --dir "$(BIN_DIR)"
	CGO_ENABLED=1 GOOS=darwin GOARCH="$(MACOS_ARCH)" \
		CGO_CFLAGS="-mmacosx-version-min=$(MACOS_MIN)" \
		CGO_LDFLAGS="-mmacosx-version-min=$(MACOS_MIN)" \
		MACOSX_DEPLOYMENT_TARGET="$(MACOS_MIN)" \
		go build -tags production -trimpath -buildvcs=false \
			-ldflags="-w -s $(VERSION_LDFLAG)" -o "$(MACOS_BIN)"

package-macos: build-macos
	@echo "==> macOS .app"
	rm -rf "$(MACOS_APP)"
	mkdir -p "$(MACOS_APP)/Contents/MacOS" "$(MACOS_APP)/Contents/Resources"
	cp $(ICON_MACOS) "$(MACOS_APP)/Contents/Resources"
	cp "$(MACOS_BIN)" "$(MACOS_APP)/Contents/MacOS"
	cp build/darwin/Info.plist "$(MACOS_APP)/Contents"
	xattr -cr "$(MACOS_APP)"
	codesign --force --deep --sign - "$(MACOS_APP)"
	codesign --verify --deep --strict "$(MACOS_APP)"
	@echo "==> macOS .dmg"
	wails3 tool package --format dmg --name "$(APP_NAME)" --out "$(BIN_DIR)" \
		--background build/darwin/dmg-background.png \
		--volume-icon $(ICON_MACOS) \
		--file-icon $(ICON_MACOS) \
		--window-width 540 --window-height 380

dev-build-macos: tidy deps bindings frontend-dev icons
	@if [ "$(HOST_OS)" != "darwin" ]; then echo "dev-build-macos must run on macOS." >&2; exit 1; fi
	@mkdir -p "$(BIN_DIR)"
	wails3 tool prepare-macos-output --dir "$(BIN_DIR)"
	CGO_ENABLED=1 GOOS=darwin GOARCH="$(MACOS_ARCH)" \
		CGO_CFLAGS="-mmacosx-version-min=$(MACOS_MIN)" \
		CGO_LDFLAGS="-mmacosx-version-min=$(MACOS_MIN)" \
		MACOSX_DEPLOYMENT_TARGET="$(MACOS_MIN)" \
		go build -buildvcs=false -gcflags=all="-l" \
			-ldflags="$(VERSION_LDFLAG)" -o "$(MACOS_BIN)"

dev-run-macos:
	@test -x "$(MACOS_BIN)" || { echo "missing $(MACOS_BIN); run make dev-build first." >&2; exit 1; }
	rm -rf "$(MACOS_DEV_APP)"
	mkdir -p "$(MACOS_DEV_APP)/Contents/MacOS" "$(MACOS_DEV_APP)/Contents/Resources"
	cp $(ICON_MACOS) "$(MACOS_DEV_APP)/Contents/Resources"
	cp "$(MACOS_BIN)" "$(MACOS_DEV_APP)/Contents/MacOS"
	cp build/darwin/Info.dev.plist "$(MACOS_DEV_APP)/Contents/Info.plist"
	xattr -cr "$(MACOS_DEV_APP)"
	codesign --force --deep --sign - "$(MACOS_DEV_APP)"
	codesign --verify --deep --strict "$(MACOS_DEV_APP)"
	"$(MACOS_DEV_APP)/Contents/MacOS/$(APP_NAME)"

# ---- Windows --------------------------------------------------------------

build-windows: tidy deps bindings frontend icons
	@mkdir -p "$(BIN_DIR)"
	wails3 generate syso -arch "$(WIN_ARCH)" -icon $(ICON_WINDOWS) \
		-manifest build/windows/wails.exe.manifest \
		-info build/windows/info.json \
		-out wails_windows_$(WIN_ARCH).syso
	GOOS=windows GOARCH="$(WIN_ARCH)" CGO_ENABLED=0 \
		go build -tags production -trimpath -buildvcs=false \
			-ldflags="-w -s -H windowsgui $(VERSION_LDFLAG)" -o "$(WINDOWS_BIN)"
	@rm -f wails_windows_$(WIN_ARCH).syso

package-windows: build-windows
	@echo "==> Windows .zip"
	@if command -v zip >/dev/null 2>&1; then \
		(cd "$(BIN_DIR)" && zip -q -j "$(APP_NAME)-windows-$(WIN_ARCH).zip" "$(APP_NAME).exe"); \
	elif command -v powershell >/dev/null 2>&1; then \
		powershell -NoProfile -Command "Compress-Archive -Force -Path '$(BIN_DIR)/$(APP_NAME).exe' -DestinationPath '$(BIN_DIR)/$(APP_NAME)-windows-$(WIN_ARCH).zip'"; \
	else \
		echo "zip or PowerShell is required for package-windows." >&2; exit 1; \
	fi

dev-build-windows: tidy deps bindings frontend-dev icons
	@mkdir -p "$(BIN_DIR)"
	wails3 generate syso -arch "$(WIN_ARCH)" -icon $(ICON_WINDOWS) \
		-manifest build/windows/wails.exe.manifest \
		-info build/windows/info.json \
		-out wails_windows_$(WIN_ARCH).syso
	GOOS=windows GOARCH="$(WIN_ARCH)" CGO_ENABLED=0 \
		go build -buildvcs=false -gcflags=all="-l" \
			-ldflags="$(VERSION_LDFLAG)" -o "$(WINDOWS_BIN)"
	@rm -f wails_windows_$(WIN_ARCH).syso

dev-run-windows:
	@test -f "$(WINDOWS_BIN)" || { echo "missing $(WINDOWS_BIN); run make dev-build first." >&2; exit 1; }
	"$(WINDOWS_BIN)"

# ---- dev / utilities ------------------------------------------------------

dev:
	@echo "==> wails dev (Vite port $(VITE_PORT))"
	wails3 dev -config build/config.yml -port $(VITE_PORT)

dev-frontend: deps
	$(NPM) run dev -- --port $(VITE_PORT) --strictPort

pack-core:
	node scripts/pack-core.mjs

clean:
	rm -rf "$(BIN_DIR)" "$(FRONTEND_DIR)/dist"
	rm -f wails_windows_*.syso

distclean: clean
	rm -rf "$(FRONTEND_DIR)/node_modules"
