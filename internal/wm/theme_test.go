package wm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"

	builtinthemes "papyrwm/theme"
)

// TestMain keeps theme lookups hermetic: the developer's ~/.config/papyrwm/theme
// must never leak into tests.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "papyrwm-themes-")
	if err != nil {
		panic(err)
	}
	userThemeDir = func() string { return dir }
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func withUserThemes(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := userThemeDir
	userThemeDir = func() string { return dir }
	t.Cleanup(func() { userThemeDir = old })
}

func TestBuiltinThemeFilesComplete(t *testing.T) {
	entries, err := builtinthemes.Files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".json")
		seen[name] = true
		tf, err := builtinThemeFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if (tf.Style != stylePapyr && tf.Style != styleWin31 && tf.Style != styleWindowMaker && tf.Style != styleFastTracker) || tf.TitlebarHeight == nil {
			t.Fatalf("%s: style %q height %v", name, tf.Style, tf.TitlebarHeight)
		}
		for _, r := range colorRoles(&tf.Colors) {
			if *r.val == "" {
				t.Fatalf("%s: missing colors.%s", name, r.name)
			}
		}
		if _, err := resolveTheme(Config{Appearance: ConfigAppearance{Theme: name}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"papyr", "win31", "windowmaker", "fasttracker"} {
		if !seen[want] {
			t.Fatalf("missing built-in theme %s", want)
		}
	}
	legacy := mustBuiltinTheme("papyr").Palette
	if legacy.Background != 0xff000000 || legacy.BorderActive != 0xffffd700 || legacy.BorderInactive != 0xff996515 {
		t.Fatalf("papyr colours changed: %+v", legacy)
	}
}

func TestWindowMakerTheme(t *testing.T) {
	cfg, err := parseConfig([]byte(`{"appearance":{"theme":"windowmaker"}}`))
	if err != nil {
		t.Fatal(err)
	}
	theme, err := resolveTheme(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if theme.Style != "windowmaker" || theme.CaptionHeight != 20 || theme.Extents != (frameExtents{1, 1, 22, 8}) {
		t.Fatalf("windowmaker metrics %+v", theme)
	}
	p := theme.Palette
	if p.Background != 0xff505075 || p.TitleActive != 0xff000000 || p.TextActive != 0xffffffff || p.TitleInactive != 0xffbebebe {
		t.Fatalf("windowmaker palette %+v", p)
	}
	w, h := theme.outerSize(400, 300)
	l := theme.layout(w, h, false)
	// Window Maker keeps every control in the title bar: [min][<] title [>][x].
	order := []frameAction{collapseAction, leftAction, rightAction, closeAction}
	for i, b := range l.Buttons {
		if b.Action != order[i] || b.Rect.Y+b.Rect.H > theme.Extents.Top {
			t.Fatalf("button %d %+v", i, b)
		}
		if i > 0 && b.Rect.X <= l.Buttons[i-1].Rect.X {
			t.Fatal("buttons out of order")
		}
	}
	if l.Title.X < l.Buttons[1].Rect.X+l.Buttons[1].Rect.W || l.Title.X+l.Title.W > l.Buttons[2].Rect.X {
		t.Fatalf("title overlaps controls %+v", l)
	}
	cl := theme.layout(theme.minWidth(), h, true)
	if cl.Title.W != 0 || cl.Buttons[2].Rect.X < cl.Buttons[1].Rect.X+cl.Buttons[1].Rect.W {
		t.Fatalf("collapsed layout %+v", cl)
	}
}

func TestFastTrackerTheme(t *testing.T) {
	cfg, err := parseConfig([]byte(`{"appearance":{"theme":"fasttracker"}}`))
	if err != nil {
		t.Fatal(err)
	}
	theme, err := resolveTheme(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if theme.Style != styleFastTracker || theme.CaptionHeight != 20 || theme.Extents != (frameExtents{4, 4, 26, 6}) {
		t.Fatalf("fasttracker metrics %+v", theme)
	}
	p := theme.Palette
	if p.Background != 0xff0a1014 || p.BorderActive != 0xff8adbf3 || p.BorderInactive != 0xff18282d ||
		p.Face != 0xff497582 || p.Highlight != 0xff8adbf3 || p.Shadow != 0xff18282d ||
		p.Outline != 0xff000000 || p.TitleActive != 0xff000000 || p.TitleInactive != 0xff282828 ||
		p.TextActive != 0xffffff82 || p.TextInactive != 0xffffffff ||
		p.ButtonFace != 0xff9e9e9e || p.ButtonHighlight != 0xffffffff ||
		p.ButtonShadow != 0xff3d3d3d || p.ButtonText != 0xff000000 {
		t.Fatalf("fasttracker palette %+v", p)
	}
	w, h := theme.outerSize(400, 300)
	l := theme.layout(w, h, false)
	order := []frameAction{collapseAction, leftAction, rightAction, closeAction}
	for i, b := range l.Buttons {
		if b.Action != order[i] || b.Rect.Y+b.Rect.H > theme.Extents.Top {
			t.Fatalf("button %d %+v", i, b)
		}
		if i > 0 && b.Rect.X <= l.Buttons[i-1].Rect.X {
			t.Fatal("buttons out of order")
		}
	}
	if l.Caption.X <= l.Buttons[1].Rect.X+l.Buttons[1].Rect.W || l.Caption.X+l.Caption.W >= l.Buttons[2].Rect.X {
		t.Fatalf("caption overlaps controls %+v", l)
	}
	if l.Title.X < l.Caption.X || l.Title.X+l.Title.W > l.Caption.X+l.Caption.W || l.Title.Y < l.Caption.Y || l.Title.Y+l.Title.H > l.Caption.Y+l.Caption.H {
		t.Fatalf("title outside caption %+v", l)
	}
	cl := theme.layout(theme.minWidth(), h, true)
	if cl.Title.W != 0 || cl.Buttons[2].Rect.X < cl.Buttons[1].Rect.X+cl.Buttons[1].Rect.W {
		t.Fatalf("collapsed layout %+v", cl)
	}

	// Bottom-button override grows the bottom panel extent to c + 6.
	cfg, err = parseConfig([]byte(`{"appearance":{"theme":"fasttracker","buttons":{
		"title_left":["collapse"],"title_right":["close"],"bottom_left":["left"],"bottom_right":["right"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	bottomTheme, err := resolveTheme(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if bottomTheme.Extents != (frameExtents{4, 4, 26, 26}) {
		t.Fatalf("fasttracker bottom extents %+v", bottomTheme.Extents)
	}
	bw, bh := bottomTheme.outerSize(400, 300)
	bl := bottomTheme.layout(bw, bh, false)
	for _, i := range []int{2, 3} {
		r := bl.Buttons[i].Rect
		if r.Y < bh-bottomTheme.Extents.Bottom || r.Y+r.H > bh-2 {
			t.Fatalf("bottom button %d misplaced %+v", i, r)
		}
	}

	// User theme inheritance keeps fasttracker geometry and defaults.
	withUserThemes(t, map[string]string{
		"ft2-cyan.json": `{"style":"fasttracker","colors":{"text_active":"00FFFF"}}`,
	})
	inherited, err := resolveTheme(Config{Appearance: ConfigAppearance{Theme: "ft2-cyan"}})
	if err != nil {
		t.Fatal(err)
	}
	if inherited.Style != styleFastTracker || inherited.CaptionHeight != 20 || inherited.Extents != (frameExtents{4, 4, 26, 6}) ||
		inherited.Palette.TextActive != 0xff00ffff || inherited.Palette.TitleActive != 0xff000000 ||
		inherited.Palette.ButtonFace != 0xff9e9e9e {
		t.Fatalf("fasttracker inheritance failed %+v", inherited)
	}
}

func TestThemeButtonPlacement(t *testing.T) {
	// Window Maker with the Windows 3.1 arrangement: arrows in a bottom bar.
	cfg, err := parseConfig([]byte(`{"appearance":{"theme":"windowmaker","buttons":{
		"title_left":["collapse"],"title_right":["close"],"bottom_left":["left"],"bottom_right":["right"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	theme, err := resolveTheme(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if theme.Extents != (frameExtents{1, 1, 22, 22}) {
		t.Fatalf("bottom bar must grow to hold controls: %+v", theme.Extents)
	}
	w, h := theme.outerSize(400, 300)
	l := theme.layout(w, h, false)
	want := []struct {
		action frameAction
		bottom bool
		left   bool
	}{{collapseAction, false, true}, {closeAction, false, false}, {leftAction, true, true}, {rightAction, true, false}}
	for i, b := range l.Buttons {
		r := b.Rect
		if b.Action != want[i].action {
			t.Fatalf("button %d action %v", i, b.Action)
		}
		inBottom := r.Y >= h-theme.Extents.Bottom && r.Y+r.H <= h
		inTop := r.Y+r.H <= theme.Extents.Top
		if (want[i].bottom && !inBottom) || (!want[i].bottom && !inTop) || (want[i].left != (r.X < w/2)) {
			t.Fatalf("button %d misplaced %+v", i, r)
		}
	}
	if l.Title.X < l.Buttons[0].Rect.X+l.Buttons[0].Rect.W || l.Title.X+l.Title.W > l.Buttons[1].Rect.X {
		t.Fatalf("title overlaps controls %+v", l)
	}

	// win31 with every control in the caption drops the bottom bar.
	cfg, _ = parseConfig([]byte(`{"appearance":{"theme":"win31","buttons":{
		"title_left":["collapse","left"],"title_right":["right","close"]}}}`))
	theme, err = resolveTheme(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if theme.Extents.Bottom != 4 || theme.minWidth() != 4*theme.CaptionHeight+8 {
		t.Fatalf("win31 single-row metrics %+v min %d", theme.Extents, theme.minWidth())
	}
	cl := theme.layout(theme.minWidth(), 100, true)
	for i := 1; i < 4; i++ {
		if cl.Buttons[i].Rect.X < cl.Buttons[i-1].Rect.X+cl.Buttons[i-1].Rect.W {
			t.Fatalf("collapsed controls overlap %+v", cl.Buttons)
		}
	}

	for _, bad := range []string{
		`{"title_left":["collapse","close","left"]}`,
		`{"title_left":["collapse","close","left","right","close"]}`,
		`{"title_left":["collapse","close","left","maximize"]}`,
	} {
		cfg, err := parseConfig([]byte(`{"appearance":{"theme":"win31","buttons":` + bad + `}}`))
		if err == nil {
			_, err = resolveTheme(cfg)
		}
		if err == nil {
			t.Fatalf("buttons %s accepted", bad)
		}
	}
}

func TestUserThemeFiles(t *testing.T) {
	withUserThemes(t, map[string]string{
		"hotdog.json":   `{"style":"win31","colors":{"title_active":"FF0000","background":"FFFF00"}}`,
		"win31.json":    `{"colors":{"background":"123456"}}`,
		"tall.json":     `{"style":"windowmaker","titlebar_height":30}`,
		"broken.json":   `{"style":"win31",`,
		"typo.json":     `{"style":"win31","colours":{}}`,
		"alien.json":    `{"style":"beos"}`,
		"badcolor.json": `{"style":"win31","colors":{"face":"nope"}}`,
	})
	resolve := func(name string) (Theme, error) {
		return resolveTheme(Config{Appearance: ConfigAppearance{Theme: name}})
	}
	hotdog, err := resolve("hotdog")
	if err != nil {
		t.Fatal(err)
	}
	if hotdog.Style != "win31" || hotdog.CaptionHeight != 22 || hotdog.Palette.TitleActive != 0xffff0000 || hotdog.Palette.Background != 0xffffff00 || hotdog.Palette.Face != 0xffc0c0c0 {
		t.Fatalf("custom theme did not inherit its style %+v", hotdog)
	}
	win31, err := resolve("win31")
	if err != nil || win31.Palette.Background != 0xff123456 || win31.Palette.TitleActive != 0xff000080 {
		t.Fatalf("user override of built-in: %+v %v", win31, err)
	}
	if tall, err := resolve("tall"); err != nil || tall.CaptionHeight != 30 || tall.Extents.Top != 32 {
		t.Fatalf("custom height: %+v %v", tall, err)
	}
	for _, name := range []string{"broken", "typo", "alien", "badcolor", "missing", "../win31", "Bad"} {
		if _, err := resolve(name); err == nil || !strings.Contains(err.Error(), "appearance.") {
			t.Fatalf("%s accepted or unclear error: %v", name, err)
		}
	}
	if fallback := mustBuiltinTheme("win31"); fallback.Palette.Background != 0xff008080 {
		t.Fatal("builtin fallback read user file")
	}
}

func TestDefaultConfigHasNoColours(t *testing.T) {
	data, err := json.Marshal(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"colors"`) {
		t.Fatalf("default config still embeds colours: %s", data)
	}
	theme, err := resolveTheme(DefaultConfig())
	if err != nil || theme.Name != styleFastTracker || theme.Palette.Background != 0xff0a1014 {
		t.Fatalf("default theme palette %+v %v", theme, err)
	}
}

func TestThemeConfig(t *testing.T) {
	for _, input := range []string{`{}`, `{"appearance":{}}`, `{"appearance":{"theme":""}}`, `{"appearance":{"theme":"fasttracker"}}`} {
		cfg, err := parseConfig([]byte(input))
		if err != nil {
			t.Fatal(err)
		}
		theme, err := resolveTheme(cfg)
		if err != nil || theme.Name != styleFastTracker || theme.CaptionHeight != 20 {
			t.Fatalf("default %s: %+v, %v", input, theme, err)
		}
	}
	for _, input := range []string{
		`{"appearance":{"theme":"Unknown!"}}`, `{"appearance":{"theme":"unknown"}}`,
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
	cfg, err = parseConfig([]byte(`{"appearance":{"titlebar_height":30,"colors":{"face":"#123456","border_inactive":"010101"}},"colors":{"border_active":"ABCDEF","border_inactive":"FEFEFE"}}`))
	if err != nil {
		t.Fatal(err)
	}
	theme, _ := resolveTheme(cfg)
	p := theme.Palette
	if p.Face != 0xff123456 || p.TitleActive != 0xff000000 || theme.CaptionHeight != 30 || p.BorderActive != 0xffabcdef || p.BorderInactive != 0xff010101 || p.Background != 0xff0a1014 {
		t.Fatalf("override precedence: %+v", theme)
	}
	if _, err := parseConfig([]byte(`{"colors":{"background":"zz"}}`)); err == nil {
		t.Fatal("invalid legacy colour accepted")
	}
}

func TestThemeLayout(t *testing.T) {
	for _, name := range []string{"papyr", "win31", "windowmaker", "fasttracker"} {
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
	if wm.Theme.Name != styleFastTracker || wm.windowHeight() != 656 {
		t.Fatalf("new default geometry %+v height=%d", wm.Theme, wm.windowHeight())
	}
	if wm.windowScreenX(1)+wm.windowOuterWidth(1)/2 != 640 {
		t.Fatal("focused outer frame not centered")
	}
	wm.Frames[1].Minimized = true
	if wm.windowOuterWidth(0) != 84 || wm.windowStripWidth(0) != 100 {
		t.Fatalf("collapsed padding counted twice: outer=%d strip=%d", wm.windowOuterWidth(0), wm.windowStripWidth(0))
	}
}

func TestThemeRejectedReloadPreservesState(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	old := wm.Cfg
	theme := wm.Theme
	for _, name := range []string{"nonexistent", "Bad Name"} {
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
