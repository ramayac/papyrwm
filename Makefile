# PapyrWM Makefile
# ======================================================================
# A minimalist X11 paper-style window manager written in Go.
# ======================================================================

.PHONY: all build run run-debug test-xephyr dev dev-debug clean install install-dev uninstall test check coverage cover-html test-integration test-integration-race test-matrix test-matrix-ci test-matrix-artifacts theme-snapshots cover-integration verify vuln race lint lint-local fuzz-smoke ci-local install-hooks mock docker-build docker-run docker-run-vnc docker-test

BINARY       := bin/papyrwm
MODULE       := papyrwm
PKG          := ./cmd/papyrwm
GOLANGCI_LINT_VERSION := v2.15.0
TARGET_DISP  := :1
HOST_DISP    := $(or $(DISPLAY),:0)
XEPHYR_RES   := 1280x720
XSESSION_DIR := /usr/share/xsessions
INSTALL_DIR  := /usr/local/bin
DOC_DIR      := /usr/local/share/doc/papyrwm
COVER_FILE   := coverage.out
INTEG_COVER  := coverage_integration.out
MATRIX_TESTS := TestIntegration_(ThemePicker|ThemeMatrix|ThemeScreenshots|ThemeDestroyCleanup|TrueType|ConfigMatrix|FourWindowsWidth|RainbowShuffleThenOrder|RainbowCloseAllKeepGreen|FloatingDialogScreenshots|PluginDrawerTextBackends|WindowOverviewFilterJumpAndTextBackends|MinimapHUDClicksFullscreenAutoHideAndBackends|FastTrackerWithPluginsShowcase|FT2UIComponentTestBenchAndUpgradedOverlays)

# Version info injected at build time.
VERSION  ?= dev
COMMIT   ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_TIME ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo unknown)
LDFLAGS  := -X main.Version=$(VERSION) -X main.Commit=$(COMMIT) -X main.BuildTime=$(BUILD_TIME)

# ----------------------------------------------------------------------
# Build targets
# ----------------------------------------------------------------------

all: build

build:
	@echo "==> Building $(BINARY) (CGO_ENABLED=0)..."
	@mkdir -p bin
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o $(BINARY) $(PKG)
	@echo "==> Build complete: $(BINARY) ($(VERSION))"

mock:
	@echo "==> Building bin/papyr-mock (CGO_ENABLED=0)..."
	@mkdir -p bin
	CGO_ENABLED=0 go build -o bin/papyr-mock ./cmd/papyr-mock
	@echo "==> Build complete: bin/papyr-mock"

# ----------------------------------------------------------------------
# Test targets
# ----------------------------------------------------------------------

test:
	@echo "==> Running tests..."
	go test -v -count=1 -race ./...

race:
	@echo "==> Running race detector..."
	go test -v -count=1 -race ./...

check: verify
	@echo "==> Running local guardrail suite (gofmt, vet, CGO_ENABLED=0 build, race tests, wiki lint)..."
	@unformatted=$$(gofmt -l .); if [ -n "$$unformatted" ]; then echo "gofmt needed: $$unformatted"; exit 1; fi
	sh -n papyrwm-ctl docker/*.sh .githooks/pre-push
	go vet ./...
	CGO_ENABLED=0 go build ./...
	go test -count=1 -race ./...
	@if command -v wiki-engine >/dev/null 2>&1; then wiki-engine lint --skip=stale-content; else echo "wiki-engine not installed; skipping wiki lint"; fi
	@echo "==> All local guardrails passed."

lint-local:
	@echo "==> Running local golangci-lint (v2), shell checks, and govulncheck..."
	@if ! command -v golangci-lint >/dev/null 2>&1; then \
		echo "ERROR: golangci-lint not found. Install CI version with:"; \
		echo "  go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)"; \
		exit 1; \
	fi
	@if ! golangci-lint version 2>/dev/null | grep -Eq 'version v?2\.'; then \
		echo "ERROR: golangci-lint v2 required (CI uses $(GOLANGCI_LINT_VERSION)). Current:"; \
		golangci-lint version; \
		echo "Upgrade with: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)"; \
		exit 1; \
	fi
	golangci-lint run
	sh -n papyrwm-ctl docker/*.sh .githooks/pre-push
	@if command -v govulncheck >/dev/null 2>&1; then \
		PATH="$$(go env GOROOT)/bin:$$PATH" govulncheck ./...; \
	else \
		echo "WARNING: govulncheck not installed (install: go install golang.org/x/vuln/cmd/govulncheck@latest)"; \
	fi
	@echo "==> Local lint checks passed."

fuzz-smoke:
	@echo "==> Running CI fuzz smoke tests (5s each)..."
	go test -fuzz=FuzzWorkspaceStateMachine -fuzztime=5s ./internal/wm
	go test -fuzz=FuzzImageTiles -fuzztime=5s ./internal/wm
	go test -fuzz=FuzzMinimapGeometry -fuzztime=5s ./internal/wm

ci-local:
	@echo "==> Running full local CI parity suite..."
	$(MAKE) check
	$(MAKE) lint-local
	$(MAKE) fuzz-smoke
	@if [ "$${SKIP_INTEGRATION:-0}" = "1" ]; then \
		echo "==> Skipping Xvfb integration & matrix tests (SKIP_INTEGRATION=1)"; \
	else \
		$(MAKE) test-integration-race; \
		$(MAKE) test-matrix-artifacts; \
	fi
	$(MAKE) build mock
	@echo "==> Full local CI parity suite passed."

install-hooks:
	chmod +x .githooks/pre-push
	git config core.hooksPath .githooks
	@echo "==> Installed git pre-push hook (.githooks/pre-push -> make ci-local)."

lint:
	@echo "==> Running golangci-lint (Docker test image, v2)..."
	docker build --target test -t papyrwm:test .
	docker run --rm -v $(CURDIR):/src -w /src papyrwm:test golangci-lint run

verify:
	@echo "==> Verifying Go module integrity..."
	go mod verify
	@echo "==> Module integrity OK."

vuln:
	@echo "==> Running govulncheck..."
	@if command -v govulncheck >/dev/null 2>&1; then \
		PATH="$$(go env GOROOT)/bin:$$PATH" govulncheck ./...; \
	else \
		go run golang.org/x/vuln/cmd/govulncheck@latest ./...; \
	fi

coverage:
	@echo "==> Running tests with coverage..."
	go test -v -count=1 -coverprofile=$(COVER_FILE) ./...
	@echo ""
	@echo "==> Coverage summary:"
	go tool cover -func=$(COVER_FILE) | tail -1
	@echo ""
	@echo "==> Full coverage report:"
	go tool cover -func=$(COVER_FILE)

cover-html: coverage
	@echo "==> Opening coverage report in browser..."
	go tool cover -html=$(COVER_FILE)

test-integration:
	@echo "==> Running integration tests (requires Xvfb)..."
	go test -v -count=1 -tags=integration -timeout=120s ./...

test-integration-race:
	@echo "==> Running integration tests with race detector (requires Xvfb)..."
	go test -v -count=1 -race -tags=integration -timeout=300s ./...

test-matrix:
	@echo "==> Running config matrix + ribbon scenario integration tests..."
	go test -v -count=1 -tags=integration -run '$(MATRIX_TESTS)' -timeout=60s ./...

test-matrix-ci:
	@echo "==> Running reduced config matrix tests for CI..."
	go test -v -count=1 -tags=integration -run 'TestIntegration_ConfigMatrix/(default-baseline|wide-gap-fast-anim)' -timeout=60s ./...

test-matrix-artifacts:
	@echo "==> Running config matrix + ribbon scenarios with screenshot artifacts..."
	PAPYRWM_TEST_DUMP_SCREENSHOTS=1 PAPYRWM_TEST_DUMP_PANORAMA=1 PAPYRWM_TEST_ARTIFACT_DIR=test-artifacts/screenshots go test -v -count=1 -tags=integration -run '$(MATRIX_TESTS)' -timeout=180s ./...

.PHONY: theme-picker-snapshots
theme-picker-snapshots:
	@echo "==> Snapshotting the theme picker in each built-in theme with TrueType off and on..."
	go test -v -count=1 -tags=integration -run '^TestIntegration_ThemePickerScreenshots$$' -timeout=180s ./internal/wm/

theme-snapshots:
	@echo "==> Snapshotting every theme/*.json into test-artifacts/themes/ (requires Xvfb)..."
	PAPYRWM_TEST_ARTIFACT_DIR=$(CURDIR)/test-artifacts/themes go test -v -count=1 -tags=integration -run 'TestIntegration_ThemeScreenshots' -timeout=120s ./internal/wm/
	@ls -1 $(CURDIR)/test-artifacts/themes/

cover-integration:
	@echo "==> Running all tests with coverage (unit + integration)..."
	go test -v -count=1 -tags=integration -coverprofile=$(INTEG_COVER) -timeout=60s ./...
	@echo ""
	@echo "==> Combined coverage summary:"
	go tool cover -func=$(INTEG_COVER) | tail -1
	@echo ""
	go tool cover -func=$(INTEG_COVER)

# ----------------------------------------------------------------------
# Run targets
# ----------------------------------------------------------------------

run:
	@echo "==> Launching PapyrWM on display $(TARGET_DISP)..."
	DISPLAY=$(TARGET_DISP) ./$(BINARY)

run-debug:
	@echo "==> Launching PapyrWM (--debug) on display $(TARGET_DISP)..."
	@echo "    Debug log → ~/.config/papyrwm/debug.log"
	DISPLAY=$(TARGET_DISP) ./$(BINARY) --debug

# ----------------------------------------------------------------------
# Xephyr (nested X11 server) targets
# ----------------------------------------------------------------------

test-xephyr:
	@echo "==> Starting Xephyr on display $(TARGET_DISP) at $(XEPHYR_RES)..."
	@echo "    (host display: $(HOST_DISP))"
	@if pgrep -x Xephyr > /dev/null; then \
		echo "Xephyr is already running."; \
	else \
		DISPLAY=$(HOST_DISP) Xephyr -ac -br -noreset -screen $(XEPHYR_RES) $(TARGET_DISP) & \
		sleep 1; \
		echo "Xephyr started."; \
	fi

dev: build test-xephyr run

dev-debug: build test-xephyr run-debug

# ----------------------------------------------------------------------
# Docker targets
# ----------------------------------------------------------------------

docker-build:
	@echo "==> Building Docker images (novnc, vnc, test targets)..."
	docker build --target novnc -t papyrwm:novnc --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_TIME=$(BUILD_TIME) .
	docker build --target vnc -t papyrwm:vnc --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_TIME=$(BUILD_TIME) .
	docker build --target test -t papyrwm:test --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_TIME=$(BUILD_TIME) .
	@echo "==> Docker images built successfully."

docker-run:
	@echo "==> Running PapyrWM desktop (noVNC at http://127.0.0.1:6080/vnc.html)..."
	docker run --rm -it -p 127.0.0.1:6080:6080 -p 127.0.0.1:5900:5900 --name papyrwm-novnc papyrwm:novnc

docker-run-vnc:
	@echo "==> Running PapyrWM desktop (plain VNC at 127.0.0.1:5900)..."
	docker run --rm -it -p 127.0.0.1:5900:5900 --name papyrwm-vnc papyrwm:vnc

docker-test:
	@echo "==> Running tests in Docker container..."
	docker build --target test -t papyrwm:test .
	docker run --rm -v $(CURDIR):/src -w /src papyrwm:test sh -c "go test -v -count=1 -race ./... && go test -v -count=1 -race -tags=integration ./... && golangci-lint run"

# ----------------------------------------------------------------------
# Housekeeping
# ----------------------------------------------------------------------

clean:
	@echo "==> Cleaning build artifacts..."
	@rm -rf bin
	@echo "==> Clean complete."

# ----------------------------------------------------------------------
# Install / Uninstall
# ----------------------------------------------------------------------

install: build
	@echo "==> Installing $(BINARY) to $(INSTALL_DIR)..."
	install -m 755 $(BINARY) $(INSTALL_DIR)/papyrwm
	install -m 755 papyrwm-ctl $(INSTALL_DIR)/papyrwm-ctl
	install -d $(DOC_DIR)
	install -m 644 LICENSE THIRD_PARTY_NOTICES $(DOC_DIR)/
	@echo "==> Creating XSession desktop entry..."
	@install -d $(XSESSION_DIR)
	@printf '[Desktop Entry]\nName=PapyrWM\nComment=Minimalist X11 paper-style window manager\nExec=%s/papyrwm\nType=XSession\n' \
		$(INSTALL_DIR) > $(XSESSION_DIR)/papyrwm.desktop
	@echo "==> Installation complete ($(VERSION))."

install-dev: build
	@echo "==> Installing $(BINARY) to $(INSTALL_DIR) (debug mode)..."
	install -m 755 $(BINARY) $(INSTALL_DIR)/papyrwm
	install -m 755 papyrwm-ctl $(INSTALL_DIR)/papyrwm-ctl
	install -d $(DOC_DIR)
	install -m 644 LICENSE THIRD_PARTY_NOTICES $(DOC_DIR)/
	@echo "==> Creating XSession desktop entry (--debug)..."
	@install -d $(XSESSION_DIR)
	@printf '[Desktop Entry]\nName=PapyrWM (debug)\nComment=Minimalist X11 paper-style window manager [debug mode]\nExec=%s/papyrwm --debug\nType=XSession\n' \
		$(INSTALL_DIR) > $(XSESSION_DIR)/papyrwm-debug.desktop
	@echo "==> Dev installation complete. Debug log → ~/.config/papyrwm/debug.log"

uninstall:
	@echo "==> Uninstalling PapyrWM..."
	@rm -f $(INSTALL_DIR)/papyrwm
	@rm -f $(INSTALL_DIR)/papyrwm-ctl
	@rm -rf $(DOC_DIR)
	@rm -f $(XSESSION_DIR)/papyrwm.desktop
	@rm -f $(XSESSION_DIR)/papyrwm-debug.desktop
	@echo "==> Uninstall complete."
