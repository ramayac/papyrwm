# PapyrWM Makefile
# ======================================================================
# A minimalist X11 paper-style window manager written in Go.
# ======================================================================

.PHONY: all build run run-debug test-xephyr dev dev-debug clean install install-dev uninstall test coverage cover-html test-integration cover-integration verify race

BINARY       := bin/papyrwm
MODULE       := papyrwm
PKG          := .
TARGET_DISP  := :1
HOST_DISP    := $(or $(DISPLAY),:0)
XEPHYR_RES   := 1280x720
XSESSION_DIR := /usr/share/xsessions
INSTALL_DIR  := /usr/local/bin
COVER_FILE   := coverage.out
INTEG_COVER  := coverage_integration.out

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
	@echo "==> Building $(BINARY)..."
	@mkdir -p bin
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) $(PKG)
	@echo "==> Build complete: $(BINARY) ($(VERSION))"

# ----------------------------------------------------------------------
# Test targets
# ----------------------------------------------------------------------

test:
	@echo "==> Running tests..."
	go test -v -count=1 -race ./...

race:
	@echo "==> Running race detector..."
	go test -v -count=1 -race ./...

verify:
	@echo "==> Verifying Go module integrity..."
	go mod verify
	@echo "==> Module integrity OK."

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
	@echo "==> Running integration tests (requires Xvfb + xdotool)..."
	go test -v -count=1 -tags=integration -timeout=60s ./...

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
	@echo "==> Creating XSession desktop entry..."
	@install -d $(XSESSION_DIR)
	@printf '[Desktop Entry]\nName=PapyrWM\nComment=Minimalist X11 paper-style window manager\nExec=%s/papyrwm\nType=XSession\n' \
		$(INSTALL_DIR) > $(XSESSION_DIR)/papyrwm.desktop
	@echo "==> Installation complete ($(VERSION))."

install-dev: build
	@echo "==> Installing $(BINARY) to $(INSTALL_DIR) (debug mode)..."
	install -m 755 $(BINARY) $(INSTALL_DIR)/papyrwm
	@echo "==> Creating XSession desktop entry (--debug)..."
	@install -d $(XSESSION_DIR)
	@printf '[Desktop Entry]\nName=PapyrWM (debug)\nComment=Minimalist X11 paper-style window manager [debug mode]\nExec=%s/papyrwm --debug\nType=XSession\n' \
		$(INSTALL_DIR) > $(XSESSION_DIR)/papyrwm-debug.desktop
	@echo "==> Dev installation complete. Debug log → ~/.config/papyrwm/debug.log"

uninstall:
	@echo "==> Uninstalling PapyrWM..."
	@rm -f $(INSTALL_DIR)/papyrwm
	@rm -f $(XSESSION_DIR)/papyrwm.desktop
	@rm -f $(XSESSION_DIR)/papyrwm-debug.desktop
	@echo "==> Uninstall complete."
