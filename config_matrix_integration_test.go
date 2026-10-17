//go:build integration
// +build integration

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/icccm"
)

func TestIntegration_ConfigMatrix(t *testing.T) {
	display, cleanup := startXvfb(t)
	defer cleanup()

	cases := []struct {
		name       string
		configFile string
	}{
		{name: "default-baseline", configFile: "testdata/config-matrix/default-baseline.json"},
		{name: "wide-gap-fast-anim", configFile: "testdata/config-matrix/wide-gap-fast-anim.json"},
		{name: "narrow-gap-alt-widths", configFile: "testdata/config-matrix/narrow-gap-alt-widths.json"},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			t.Setenv("PAPYRWM_CONFIG_PATH", cfgPath)

			data, err := os.ReadFile(tc.configFile)
			if err != nil {
				t.Fatalf("read matrix config %s: %v", tc.configFile, err)
			}
			if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
				t.Fatalf("mkdir config dir: %v", err)
			}
			if err := os.WriteFile(cfgPath, data, 0o600); err != nil {
				t.Fatalf("write config: %v", err)
			}

			X, err := xgbutil.NewConnDisplay(display)
			if err != nil {
				t.Fatalf("connect display %s: %v", display, err)
			}
			defer X.Conn().Close()
			defer screenshotOnExit(t, X, "config-matrix-"+tc.name)()

			cfg := loadConfig()
			wm := newWM(X, cfg, 1280, 720)
			wm.internAtoms()

			spawnMock(t, "red")
			spawnMock(t, "green")
			spawnMock(t, "blue")
			time.Sleep(250 * time.Millisecond)

			wm.Windows = orderedMockWindows(t, X, []string{"red", "green", "blue"})
			if len(wm.Windows) != 3 {
				t.Fatalf("expected 3 managed windows, got %d", len(wm.Windows))
			}

			wm.Relayout()
			time.Sleep(120 * time.Millisecond)

			assertRibbonOrder(t, X, "red", "green", "blue")

			firstGeom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(wm.Windows[0])).Reply()
			if err != nil {
				t.Fatalf("get first geometry: %v", err)
			}
			expectedW := wm.windowWidth(0)
			expectedH := wm.windowHeight()
			if int(firstGeom.Width) != expectedW {
				t.Fatalf("unexpected width for %s: got %d want %d", tc.name, firstGeom.Width, expectedW)
			}
			if int(firstGeom.Height) != expectedH {
				t.Fatalf("unexpected height for %s: got %d want %d", tc.name, firstGeom.Height, expectedH)
			}
		})
	}
}

func orderedMockWindows(t *testing.T, X *xgbutil.XUtil, names []string) []xproto.Window {
	t.Helper()
	tree, err := xproto.QueryTree(X.Conn(), X.RootWin()).Reply()
	if err != nil {
		t.Fatalf("QueryTree failed: %v", err)
	}

	byName := make(map[string]xproto.Window, len(names))
	for _, child := range tree.Children {
		name, _ := icccm.WmNameGet(X, child)
		if name != "" {
			byName[name] = child
		}
	}

	ordered := make([]xproto.Window, 0, len(names))
	for _, name := range names {
		win, ok := byName[name]
		if !ok {
			t.Fatalf("missing mock window %q", name)
		}
		ordered = append(ordered, win)
	}
	return ordered
}
