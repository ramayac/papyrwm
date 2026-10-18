//go:build integration
// +build integration

package wm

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

			data, err := os.ReadFile(repoRootPath(t, tc.configFile))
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

			cfg := loadConfig()
			wm := newWM(X, cfg, 1280, 720)
			wm.internAtoms()
			wm.setupRootBackground()
			defer screenshotOnExit(t, X, wm, "config-matrix-"+tc.name)()
			defer panoramaOnExit(t, X, wm, "config-matrix-"+tc.name)()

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
			assertLayoutClean(t, X, wm)

			firstGeom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(wm.Windows[0])).Reply()
			if err != nil {
				t.Fatalf("get first geometry: %v", err)
			}
			expectedW := wm.windowWidth(0)
			expectedH := wm.windowClientHeight(0)
			if int(firstGeom.Width) != expectedW {
				t.Fatalf("unexpected width for %s: got %d want %d", tc.name, firstGeom.Width, expectedW)
			}
			if int(firstGeom.Height) != expectedH {
				t.Fatalf("unexpected height for %s: got %d want %d", tc.name, firstGeom.Height, expectedH)
			}
		})
	}
}

func TestIntegration_FourWindowsSmallestWidth(t *testing.T) {
	display, cleanup := startXvfb(t)
	defer cleanup()
	X, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatalf("connect display %s: %v", display, err)
	}
	defer X.Conn().Close()

	cfg := DefaultConfig()
	cfg.WidthRatios = []float64{0.25}
	wm := newWM(X, cfg, 1280, 720)
	wm.internAtoms()
	wm.setupRootBackground()
	defer screenshotOnExit(t, X, wm, "smallest-width-4-windows")()
	defer panoramaOnExit(t, X, wm, "smallest-width-4-windows")()

	names := []string{"red", "green", "blue", "yellow"}
	for _, n := range names {
		spawnMock(t, n)
	}
	time.Sleep(250 * time.Millisecond)
	wm.Windows = orderedMockWindows(t, X, names)
	wm.Relayout()
	time.Sleep(120 * time.Millisecond)

	assertRibbonOrder(t, X, names...)
	expectedW := wm.windowWidth(0)
	if float64(expectedW) > 0.30*float64(wm.ScreenWidth) {
		t.Fatalf("unexpected smallest width: %d", expectedW)
	}
	for i, winID := range wm.Windows {
		geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(winID)).Reply()
		if err != nil {
			t.Fatalf("geometry for window %d: %v", i, err)
		}
		if int(geom.Width) != expectedW {
			t.Fatalf("window %d width mismatch: got %d want %d", i, geom.Width, expectedW)
		}
	}
}

func TestIntegration_FourWindowsLargestWidth(t *testing.T) {
	display, cleanup := startXvfb(t)
	defer cleanup()
	X, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatalf("connect display %s: %v", display, err)
	}
	defer X.Conn().Close()

	cfg := DefaultConfig()
	cfg.WidthRatios = []float64{0.75}
	wm := newWM(X, cfg, 1280, 720)
	wm.internAtoms()
	wm.setupRootBackground()
	defer screenshotOnExit(t, X, wm, "largest-width-4-windows")()
	defer panoramaOnExit(t, X, wm, "largest-width-4-windows")()

	names := []string{"red", "green", "blue", "yellow"}
	for _, n := range names {
		spawnMock(t, n)
	}
	time.Sleep(250 * time.Millisecond)
	wm.Windows = orderedMockWindows(t, X, names)
	wm.Relayout()
	time.Sleep(120 * time.Millisecond)

	assertRibbonOrder(t, X, names...)
	expectedW := wm.windowWidth(0)
	if float64(expectedW) < 0.70*float64(wm.ScreenWidth) {
		t.Fatalf("unexpected largest width: %d", expectedW)
	}
	for i, winID := range wm.Windows {
		geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(winID)).Reply()
		if err != nil {
			t.Fatalf("geometry for window %d: %v", i, err)
		}
		if int(geom.Width) != expectedW {
			t.Fatalf("window %d width mismatch: got %d want %d", i, geom.Width, expectedW)
		}
	}
}

func TestIntegration_RainbowShuffleThenOrder(t *testing.T) {
	display, cleanup := startXvfb(t)
	defer cleanup()
	X, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatalf("connect display %s: %v", display, err)
	}
	defer X.Conn().Close()

	cfg := DefaultConfig()
	wm := newWM(X, cfg, 1280, 720)
	wm.internAtoms()
	wm.setupRootBackground()
	defer screenshotOnExit(t, X, wm, "rainbow-shuffle-ordered")()
	defer panoramaOnExit(t, X, wm, "rainbow-shuffle-ordered")()

	shuffled := []string{"green", "violet", "orange", "blue", "red", "indigo", "yellow"}
	rainbow := []string{"red", "orange", "yellow", "green", "blue", "indigo", "violet"}

	for _, n := range shuffled {
		spawnMock(t, n)
	}
	time.Sleep(300 * time.Millisecond)

	wm.Windows = orderedMockWindows(t, X, shuffled)
	wm.Relayout()
	time.Sleep(120 * time.Millisecond)

	// Reorder in-place to rainbow sequence using WM swap operation.
	for targetIdx, colorName := range rainbow {
		curIdx := indexOfWindowByName(t, X, wm.Windows, colorName)
		for curIdx > targetIdx {
			wm.swapWindows(curIdx, curIdx-1)
			curIdx--
		}
	}
	wm.Relayout()
	time.Sleep(150 * time.Millisecond)

	assertRibbonOrder(t, X, rainbow...)
	assertLayoutClean(t, X, wm)
}

func TestIntegration_RainbowCloseAllKeepGreen(t *testing.T) {
	display, cleanup := startXvfb(t)
	defer cleanup()
	X, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatalf("connect display %s: %v", display, err)
	}
	defer X.Conn().Close()

	cfg := DefaultConfig()
	wm := newWM(X, cfg, 1280, 720)
	wm.internAtoms()
	wm.setupRootBackground()
	defer screenshotOnExit(t, X, wm, "rainbow-close-keep-green")()
	defer panoramaOnExit(t, X, wm, "rainbow-close-keep-green")()

	rainbow := []string{"red", "orange", "yellow", "green", "blue", "indigo", "violet"}
	for _, n := range rainbow {
		spawnMock(t, n)
	}
	time.Sleep(300 * time.Millisecond)

	wm.Windows = orderedMockWindows(t, X, rainbow)
	wm.Relayout()
	time.Sleep(120 * time.Millisecond)
	assertRibbonOrder(t, X, rainbow...)

	for _, colorName := range rainbow {
		if colorName == "green" {
			continue
		}
		idx := indexOfWindowByName(t, X, wm.Windows, colorName)
		winID := wm.Windows[idx]
		if err := xproto.DestroyWindowChecked(X.Conn(), winID).Check(); err != nil {
			t.Fatalf("destroy %s: %v", colorName, err)
		}
		wm.removeWindow(winID)
	}
	wm.Relayout()
	time.Sleep(150 * time.Millisecond)

	if len(wm.Windows) != 1 {
		t.Fatalf("expected 1 window after close sequence, got %d", len(wm.Windows))
	}
	name, _ := icccm.WmNameGet(X, wm.Windows[0])
	if name != "green" {
		t.Fatalf("expected remaining window to be green, got %q", name)
	}
	assertRibbonOrder(t, X, "green")
	assertLayoutClean(t, X, wm)
}

func indexOfWindowByName(t *testing.T, X *xgbutil.XUtil, wins []xproto.Window, want string) int {
	t.Helper()
	for i, w := range wins {
		name, _ := icccm.WmNameGet(X, w)
		if name == want {
			return i
		}
	}
	t.Fatalf("window %q not found", want)
	return -1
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
