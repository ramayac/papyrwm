//go:build integration
// +build integration

package wm

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/xwindow"

	builtinthemes "papyrwm/theme"
)

// TestIntegration_ThemeScreenshots renders a small ribbon for every built-in
// theme/*.json (new files are picked up automatically) and always saves:
//
//	theme-<name>-screenshot.png  full screen: focused frame between two unfocused
//	theme-<name>-frame.png       close-up of the focused frame and its neighbours' edges
//	theme-<name>-collapsed.png   the same ribbon with the focused window collapsed
//
// Key pixels of the screenshot are checked against the theme file's palette.
// Run `make theme-snapshots` to collect them in test-artifacts/themes/.
func TestIntegration_ThemeScreenshots(t *testing.T) {
	entries, err := builtinthemes.Files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".json")
		t.Run(name, func(t *testing.T) {
			display, cleanup := startXvfb(t)
			defer cleanup()
			X, err := xgbutil.NewConnDisplay(display)
			if err != nil {
				t.Fatal(err)
			}
			defer X.Conn().Close()
			client, err := xgbutil.NewConnDisplay(display)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Conn().Close()

			cfg := DefaultConfig()
			cfg.Appearance.Theme = name
			cfg.AnimationDurationMs = 0
			wm := newWM(X, cfg, 1280, 720)
			if wm.Theme.Name != name {
				t.Fatalf("theme %s not loaded (got %s)", name, wm.Theme.Name)
			}
			wm.internAtoms()
			wm.initStipple()
			defer wm.releaseDecorationResources()
			wm.setupRootBackground()

			fills := []uint32{0xffcc3333, 0xff33aa33, 0xff3366cc}
			for i, fill := range fills {
				win, err := xwindow.Create(client, client.RootWin())
				if err != nil {
					t.Fatal(err)
				}
				if err := xproto.ChangeWindowAttributesChecked(client.Conn(), win.Id, xproto.CwBackPixel, []uint32{fill}).Check(); err != nil {
					t.Fatal(err)
				}
				if err := ewmh.WmNameSet(client, win.Id, fmt.Sprintf("%s window %d", name, i)); err != nil {
					t.Fatal(err)
				}
				wm.manageWindow(win.Id, false)
			}
			wm.FocusIdx = 1
			wm.Relayout()
			themePump(t, X)

			img := captureRoot(t, X)
			path, err := writeArtifactPNG(img, "theme-"+name+"-screenshot.png")
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("screenshot saved: %s", path)
			logLayoutMetadata(t, X, wm, "theme-"+name+"-screenshot", "screenshot", path, nil)
			assertLayoutClean(t, X, wm)

			pal := wm.Theme.Palette
			pixel := func(x, y int) uint32 {
				r, g, b, _ := img.At(x, y).RGBA()
				return (r>>8)<<16 | (g>>8)<<8 | b>>8
			}
			expect := func(what string, x, y int, want uint32) {
				t.Helper()
				if got := pixel(x, y); got != want&0xffffff {
					t.Fatalf("%s at %d,%d: %06x want %06x", what, x, y, got, want&0xffffff)
				}
			}

			focusX, y := wm.windowScreenX(1), wm.windowScreenY()
			f := wm.Frames[wm.Windows[1]]
			l := wm.Theme.layout(f.W, f.H, false)
			expect("desktop background", focusX-wm.Cfg.Gap/2, y+f.H/2, pal.Background)
			expect("client area", focusX+l.Client.X+l.Client.W/2, y+l.Client.Y+l.Client.H/2, fills[1])
			switch wm.Theme.Style {
			case "papyr":
				// Checkerboard border: every pixel is background or the active border colour.
				for x := focusX; x < focusX+16; x++ {
					if got := pixel(x, y+3); got != pal.Background&0xffffff && got != pal.BorderActive&0xffffff {
						t.Fatalf("papyr border pixel %06x", got)
					}
				}
			default:
				expect("active title", focusX+l.Title.X+l.Title.W-3, y+l.Title.Y+l.Title.H/2, pal.TitleActive)
				inactive := wm.Frames[wm.Windows[2]]
				il := wm.Theme.layout(inactive.W, inactive.H, false)
				if ix := wm.windowScreenX(2) + il.Title.X + il.Title.W - 3; ix < 1280 {
					expect("inactive title", ix, y+il.Title.Y+il.Title.H/2, pal.TitleInactive)
				}
				b := l.Buttons[0].Rect
				expect("button face", focusX+b.X+b.W-3, y+b.Y+b.H-3, pal.Face)
			}

			// Close-up: the focused frame plus a sliver of desktop and neighbours.
			pad := wm.Cfg.Gap + 24
			crop := image.Rect(focusX-pad, y-pad, focusX+f.W+pad, y+f.H+pad).Intersect(img.Bounds())
			if sub, ok := img.(interface {
				SubImage(image.Rectangle) image.Image
			}); ok && !crop.Empty() {
				path, err := writeArtifactPNG(sub.SubImage(crop), "theme-"+name+"-frame.png")
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("frame close-up saved: %s", path)
			}

			wm.toggleMinimize(f)
			themePump(t, X)
			path, err = writeArtifactPNG(captureRoot(t, X), "theme-"+name+"-collapsed.png")
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("collapsed screenshot saved: %s", path)
			logLayoutMetadata(t, X, wm, "theme-"+name+"-collapsed", "screenshot", path, nil)
		})
	}
}

func captureRoot(t *testing.T, X *xgbutil.XUtil) image.Image {
	t.Helper()
	geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(X.RootWin())).Reply()
	if err != nil {
		t.Fatal(err)
	}
	reply, err := xproto.GetImage(X.Conn(), xproto.ImageFormatZPixmap, xproto.Drawable(X.RootWin()), 0, 0, geom.Width, geom.Height, 0xffffffff).Reply()
	if err != nil {
		t.Fatal(err)
	}
	img, err := zPixmapToImage(reply.Data, int(geom.Width), int(geom.Height))
	if err != nil {
		t.Fatal(err)
	}
	return img
}
