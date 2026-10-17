package wm

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestThemeConfig(t *testing.T) {
	for _, input := range []string{`{}`, `{"appearance":{}}`, `{"appearance":{"theme":""}}`, `{"appearance":{"theme":"win31"}}`} {
		cfg, err := parseConfig([]byte(input))
		if err != nil {
			t.Fatal(err)
		}
		theme, err := resolveTheme(cfg)
		if err != nil || theme.Name != "win31" || theme.CaptionHeight != 22 {
			t.Fatalf("default %s: %+v, %v", input, theme, err)
		}
	}
	for _, input := range []string{
		`{"appearance":{"theme":"windowmaker"}}`, `{"appearance":{"theme":"unknown"}}`,
		`{"appearance":{"titlebar_height":0}}`, `{"appearance":{"titlebar_height":17}}`, `{"appearance":{"titlebar_height":41}}`,
		`{"appearance":{"theme":"papyr","titlebar_height":22}}`, `{"appearance":{"colors":{"face":"oops"}}}`,
	} {
		if _, err := parseConfig([]byte(input)); err == nil || !strings.Contains(err.Error(), "appearance.") {
			t.Fatalf("expected appearance error for %s, got %v", input, err)
		}
	}
	cfg, err := parseConfig([]byte(`{"appearance":{"theme":"papyr","titlebar_height":0}}`))
	if err != nil {
		t.Fatal(err)
	}
	legacy, _ := resolveTheme(cfg)
	if legacy.Extents != (frameExtents{8, 8, 8, 8}) {
		t.Fatalf("legacy extents %+v", legacy.Extents)
	}
	cfg, err = parseConfig([]byte(`{"appearance":{"titlebar_height":30,"colors":{"face":"#123456"}},"colors":{"border_active":"ABCDEF"}}`))
	if err != nil {
		t.Fatal(err)
	}
	theme, _ := resolveTheme(cfg)
	if theme.Palette.Face != 0xff123456 || theme.Palette.TitleActive != 0xff000080 || theme.CaptionHeight != 30 || cfg.Colors.BorderActive != "ABCDEF" {
		t.Fatalf("override precedence: %+v", theme)
	}
}

func TestThemeLayout(t *testing.T) {
	for _, name := range []string{"papyr", "win31"} {
		cfg := DefaultConfig()
		cfg.Appearance.Theme = name
		theme, _ := resolveTheme(cfg)
		for _, size := range [][2]int{{400, 300}, {1, 1}, {-100, -20}, {100000, 100000}} {
			w, h := theme.outerSize(size[0], size[1])
			l := theme.layout(w, h, false)
			if w > 32767 || h > 32767 || l.Client.W < 1 || l.Client.H < 1 {
				t.Fatalf("unsafe geometry %s %+v", name, l)
			}
			for i, b := range l.Buttons {
				if l.hit(b.Rect.X, b.Rect.Y) != b.Action || l.hit(b.Rect.X+b.Rect.W-1, b.Rect.Y+b.Rect.H-1) != b.Action {
					t.Fatalf("button hit %+v", b)
				}
				for j, other := range l.Buttons {
					if i != j && b.Rect.contains(other.Rect.X, other.Rect.Y) {
						t.Fatalf("overlapping controls %s %+v", name, l)
					}
				}
			}
		}
		w, h := theme.outerSize(400, 300)
		l := theme.layout(w, h, false)
		if l.Client != (frameRect{theme.Extents.Left, theme.Extents.Top, 400, 300}) {
			t.Fatalf("client rectangle %s %+v", name, l.Client)
		}
		if name == "papyr" && (w != 416 || h != 316) {
			t.Fatalf("legacy changed %d,%d", w, h)
		}
		if l.hit(-1, 0) != noAction || l.hit(w, h) != noAction {
			t.Fatal("out-of-bounds hit")
		}
		if theme.layout(theme.minWidth(), h, true).Title.W != 0 {
			t.Fatal("collapsed title visible")
		}
	}
}

func TestThemeCameraAndCollapse(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Windows = []xproto.Window{1, 2}
	wm.Frames[1] = &Frame{ClientID: 1}
	wm.Frames[2] = &Frame{ClientID: 2}
	wm.FocusIdx = 1
	if wm.Theme.Name != "win31" || wm.windowHeight() != 630 {
		t.Fatalf("new default geometry %+v", wm.Theme)
	}
	if wm.windowScreenX(1)+wm.windowOuterWidth(1)/2 != 640 {
		t.Fatal("focused outer frame not centered")
	}
	wm.Frames[1].Minimized = true
	if wm.windowOuterWidth(0) != 52 || wm.windowStripWidth(0) != 68 {
		t.Fatal("collapsed padding counted twice")
	}
}

func TestThemeRejectedReloadPreservesState(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	old := wm.Cfg
	theme := wm.Theme
	for _, name := range []string{"windowmaker", "bad"} {
		candidate := old
		candidate.Appearance.Theme = name
		if err := wm.applyConfig(candidate); err == nil {
			t.Fatal("invalid theme accepted")
		}
		if !reflect.DeepEqual(wm.Cfg, old) || wm.Theme != theme {
			t.Fatal("rejected config changed live state")
		}
	}
}
