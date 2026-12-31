package wm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	builtinthemes "papyrwm/theme"
)

const buttonSize = 8 // Legacy checkerboard cell size.

const maxFrameSize = 32767 // Drawing coordinates are signed X11 INT16 values.

// Window Maker frame: 1px outline, title bar, separator, and a bottom resize bar.
const wmResizebarHeight = 8

type ConfigAppearance struct {
	Theme          string                 `json:"theme"`
	TitlebarHeight *int                   `json:"titlebar_height,omitempty"`
	Buttons        *ConfigButtons         `json:"buttons,omitempty"`
	Font           *ConfigFont            `json:"font,omitempty"`
	Colors         ConfigAppearanceColors `json:"colors,omitzero"`
}

// ConfigButtons places each frame control (collapse, close, left, right) in one
// of four zones, listed left to right. Every control must appear exactly once.
type ConfigButtons struct {
	TitleLeft   []string `json:"title_left"`
	TitleRight  []string `json:"title_right"`
	BottomLeft  []string `json:"bottom_left"`
	BottomRight []string `json:"bottom_right"`
}

// ConfigAppearanceColors lists every colour role. Theme files define the 11
// core roles (and optional button_* roles for two-surface styles such as
// fasttracker); config.json's appearance.colors may override any subset.
type ConfigAppearanceColors struct {
	Background      string `json:"background,omitempty"`
	BorderActive    string `json:"border_active,omitempty"`
	BorderInactive  string `json:"border_inactive,omitempty"`
	Face            string `json:"face,omitempty"`
	Highlight       string `json:"highlight,omitempty"`
	Shadow          string `json:"shadow,omitempty"`
	Outline         string `json:"outline,omitempty"`
	TitleActive     string `json:"title_active,omitempty"`
	TitleInactive   string `json:"title_inactive,omitempty"`
	TextActive      string `json:"text_active,omitempty"`
	TextInactive    string `json:"text_inactive,omitempty"`
	ButtonFace      string `json:"button_face,omitempty"`
	ButtonHighlight string `json:"button_highlight,omitempty"`
	ButtonShadow    string `json:"button_shadow,omitempty"`
	ButtonText      string `json:"button_text,omitempty"`
}

type themePalette struct {
	Background, BorderActive, BorderInactive              uint32
	Face, Highlight, Shadow, Outline                      uint32
	TitleActive, TitleInactive, TextActive, TextInactive  uint32
	ButtonFace, ButtonHighlight, ButtonShadow, ButtonText uint32
}

// Decoration styles (renderer + geometry family) a theme file can select.
const (
	stylePapyr       = "papyr"
	styleWin31       = "win31"
	styleWindowMaker = "windowmaker"
	styleFastTracker = "fasttracker"
)

// defaultThemeName is used when appearance.theme is omitted.
const defaultThemeName = styleFastTracker

type frameExtents struct{ Left, Right, Top, Bottom int }
type Theme struct {
	Name          string
	Style         string
	CaptionHeight int
	Extents       frameExtents
	Buttons       buttonZones
	Palette       themePalette
	Font          fontSpec
}

const (
	zoneTitleLeft = iota
	zoneTitleRight
	zoneBottomLeft
	zoneBottomRight
)

// buttonZones holds the controls of each zone in left-to-right order, padded
// with noAction. A fixed array keeps Theme comparable.
type buttonZones [4][4]frameAction

var buttonActionNames = map[string]frameAction{
	"collapse": collapseAction, "close": closeAction, "left": leftAction, "right": rightAction,
}

func defaultButtons(style string) *ConfigButtons {
	if style == styleWindowMaker || style == styleFastTracker {
		return &ConfigButtons{TitleLeft: []string{"collapse", "left"}, TitleRight: []string{"right", "close"}}
	}
	return &ConfigButtons{TitleLeft: []string{"collapse"}, TitleRight: []string{"close"}, BottomLeft: []string{"left"}, BottomRight: []string{"right"}}
}

func parseButtons(b *ConfigButtons) (buttonZones, error) {
	var z buttonZones
	seen := map[string]bool{}
	for zone, list := range [4][]string{b.TitleLeft, b.TitleRight, b.BottomLeft, b.BottomRight} {
		for i, name := range list {
			a, ok := buttonActionNames[name]
			if !ok {
				return z, fmt.Errorf("appearance.buttons: unknown control %q (use collapse, close, left, right)", name)
			}
			if seen[name] {
				return z, fmt.Errorf("appearance.buttons: control %q placed twice", name)
			}
			seen[name] = true
			z[zone][i] = a
		}
	}
	for _, name := range []string{"collapse", "close", "left", "right"} {
		if !seen[name] {
			return z, fmt.Errorf("appearance.buttons: control %q is missing (each of collapse, close, left, right must appear once)", name)
		}
	}
	return z, nil
}

func (z buttonZones) count(zone int) int {
	n := 0
	for _, a := range z[zone] {
		if a != noAction {
			n++
		}
	}
	return n
}

func (z buttonZones) hasBottom() bool { return z.count(zoneBottomLeft)+z.count(zoneBottomRight) > 0 }

// widestRow is the largest number of controls sharing the title or bottom row.
func (z buttonZones) widestRow() int {
	return max(z.count(zoneTitleLeft)+z.count(zoneTitleRight), z.count(zoneBottomLeft)+z.count(zoneBottomRight))
}

// themeFile is the on-disk schema of theme/<name>.json.
type themeFile struct {
	Style          string                 `json:"style"`
	TitlebarHeight *int                   `json:"titlebar_height,omitempty"`
	Buttons        *ConfigButtons         `json:"buttons,omitempty"`
	Font           *ConfigFont            `json:"font,omitempty"`
	Colors         ConfigAppearanceColors `json:"colors"`
}

var themeNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// userThemeDir returns the directory searched for user theme files; tests replace it.
var userThemeDir = func() string {
	if p := os.Getenv("PAPYRWM_CONFIG_PATH"); p != "" {
		return filepath.Join(filepath.Dir(p), "theme")
	}
	if d := userConfigDir(); d != "" {
		return filepath.Join(d, "theme")
	}
	return ""
}

func decodeThemeFile(data []byte) (themeFile, error) {
	var tf themeFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&tf); err != nil {
		return themeFile{}, err
	}
	return tf, nil
}

func builtinThemeFile(name string) (themeFile, error) {
	data, err := builtinthemes.Files.ReadFile(name + ".json")
	if err != nil {
		return themeFile{}, fmt.Errorf("unsupported appearance.theme %q (built-in: dark-plus, fasttracker, motif, papyr, win31, windowmaker; custom themes go in %s/<name>.json)", name, userThemeDir())
	}
	tf, err := decodeThemeFile(data)
	if err != nil {
		return themeFile{}, fmt.Errorf("appearance.theme %q: built-in theme: %w", name, err)
	}
	return tf, nil
}

// loadThemeFile returns the user theme file when present, with missing values
// inherited from the built-in theme of the same name or style.
func loadThemeFile(name string) (themeFile, error) {
	if !themeNamePattern.MatchString(name) {
		return themeFile{}, fmt.Errorf("invalid appearance.theme %q (use lowercase letters, digits, '-' or '_')", name)
	}
	dir := userThemeDir()
	if dir == "" {
		return builtinThemeFile(name)
	}
	path := filepath.Join(dir, name+".json")
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return builtinThemeFile(name)
	}
	if err != nil {
		return themeFile{}, fmt.Errorf("appearance.theme %q: %w", name, err)
	}
	tf, err := decodeThemeFile(data)
	if err != nil {
		return themeFile{}, fmt.Errorf("appearance.theme %q: %s: %w", name, path, err)
	}
	baseName := tf.Style
	if baseName == "" {
		baseName = name
	}
	base, err := builtinThemeFile(baseName)
	if err != nil {
		return themeFile{}, fmt.Errorf("appearance.theme %q: %s: style must be papyr, win31, windowmaker or fasttracker", name, path)
	}
	if tf.Style == "" {
		tf.Style = base.Style
	}
	if tf.Style == base.Style {
		if tf.TitlebarHeight == nil {
			tf.TitlebarHeight = base.TitlebarHeight
		}
		if tf.Buttons == nil {
			tf.Buttons = base.Buttons
		}
	}
	if tf.Font == nil {
		tf.Font = base.Font
	}
	tf.Colors = mergeColors(tf.Colors, base.Colors)
	return tf, nil
}

func colorRoles(c *ConfigAppearanceColors) []struct {
	name string
	val  *string
} {
	return []struct {
		name string
		val  *string
	}{
		{"background", &c.Background}, {"border_active", &c.BorderActive}, {"border_inactive", &c.BorderInactive},
		{"face", &c.Face}, {"highlight", &c.Highlight}, {"shadow", &c.Shadow}, {"outline", &c.Outline},
		{"title_active", &c.TitleActive}, {"title_inactive", &c.TitleInactive},
		{"text_active", &c.TextActive}, {"text_inactive", &c.TextInactive},
	}
}

func optionalButtonRoles(c *ConfigAppearanceColors) []struct {
	name string
	val  *string
} {
	return []struct {
		name string
		val  *string
	}{
		{"button_face", &c.ButtonFace},
		{"button_highlight", &c.ButtonHighlight},
		{"button_shadow", &c.ButtonShadow},
		{"button_text", &c.ButtonText},
	}
}

// mergeColors fills empty roles in top with values from base.
func mergeColors(top, base ConfigAppearanceColors) ConfigAppearanceColors {
	b := colorRoles(&base)
	for i, r := range colorRoles(&top) {
		if *r.val == "" {
			*r.val = *b[i].val
		}
	}
	ob := optionalButtonRoles(&base)
	for i, r := range optionalButtonRoles(&top) {
		if *r.val == "" {
			*r.val = *ob[i].val
		}
	}
	return top
}

func resolveTheme(cfg Config) (Theme, error) { return resolveThemeWith(cfg, loadThemeFile) }

// mustBuiltinTheme resolves an embedded theme, ignoring user files; used as a
// last-resort fallback so a broken user theme cannot prevent startup.
func mustBuiltinTheme(name string) Theme {
	t, err := resolveThemeWith(Config{Appearance: ConfigAppearance{Theme: name}}, builtinThemeFile)
	if err != nil {
		panic("invalid built-in theme " + name + ": " + err.Error())
	}
	return t
}

func resolveThemeWith(cfg Config, load func(string) (themeFile, error)) (Theme, error) {
	name := cfg.Appearance.Theme
	if name == "" {
		name = defaultThemeName
	}
	tf, err := load(name)
	if err != nil {
		return Theme{}, err
	}
	t := Theme{Name: name, Style: tf.Style}
	if t.Font, err = resolveFont(tf.Font, cfg.Appearance.Font); err != nil {
		return Theme{}, fmt.Errorf("appearance.theme %q: %w", name, err)
	}
	buttons := tf.Buttons
	if cfg.Appearance.Buttons != nil {
		buttons = cfg.Appearance.Buttons
	}
	if buttons == nil {
		buttons = defaultButtons(tf.Style)
	}
	if t.Buttons, err = parseButtons(buttons); err != nil {
		return Theme{}, err
	}
	height := tf.TitlebarHeight
	if cfg.Appearance.TitlebarHeight != nil {
		height = cfg.Appearance.TitlebarHeight
	}
	switch tf.Style {
	case stylePapyr:
		t.Extents = frameExtents{8, 8, 8, 8}
		if height != nil && *height != 0 {
			return Theme{}, fmt.Errorf("appearance.titlebar_height must be 0 for papyr")
		}
	case styleWin31, styleWindowMaker, styleFastTracker:
		t.CaptionHeight = 22
		if tf.Style == styleWindowMaker || tf.Style == styleFastTracker {
			t.CaptionHeight = 20
		}
		if height != nil {
			t.CaptionHeight = *height
		}
		if t.CaptionHeight < 18 || t.CaptionHeight > 40 {
			return Theme{}, fmt.Errorf("appearance.titlebar_height must be in [18, 40] for %s", tf.Style)
		}
		c := t.CaptionHeight
		// The bottom bar only grows to caption height when it holds controls.
		switch tf.Style {
		case styleWindowMaker:
			t.Extents = frameExtents{1, 1, c + 2, wmResizebarHeight}
			if t.Buttons.hasBottom() {
				t.Extents.Bottom = c + 2
			}
		case styleFastTracker:
			t.Extents = frameExtents{4, 4, c + 6, 6}
			if t.Buttons.hasBottom() {
				t.Extents.Bottom = c + 6
			}
		default:
			t.Extents = frameExtents{4, 4, c + 4, 4}
			if t.Buttons.hasBottom() {
				t.Extents.Bottom = c + 4
			}
		}
	default:
		return Theme{}, fmt.Errorf("appearance.theme %q: unsupported style %q (supported: papyr, win31, windowmaker, fasttracker)", name, tf.Style)
	}
	// Precedence: appearance.colors > legacy top-level colors > theme file.
	legacy := ConfigAppearanceColors{Background: cfg.Colors.Background, BorderActive: cfg.Colors.BorderActive, BorderInactive: cfg.Colors.BorderInactive}
	colors := mergeColors(mergeColors(cfg.Appearance.Colors, legacy), tf.Colors)
	p := &t.Palette
	dests := []*uint32{
		&p.Background, &p.BorderActive, &p.BorderInactive, &p.Face, &p.Highlight, &p.Shadow, &p.Outline,
		&p.TitleActive, &p.TitleInactive, &p.TextActive, &p.TextInactive,
	}
	for i, r := range colorRoles(&colors) {
		if *r.val == "" {
			return Theme{}, fmt.Errorf("appearance.theme %q: missing colors.%s", name, r.name)
		}
		v, err := parseHexColour(*r.val)
		if err != nil {
			return Theme{}, fmt.Errorf("appearance.colors.%s: %w", r.name, err)
		}
		*dests[i] = v
	}
	p.ButtonFace = p.Face
	p.ButtonHighlight = p.Highlight
	p.ButtonShadow = p.Shadow
	p.ButtonText = p.Outline
	btnDests := []*uint32{&p.ButtonFace, &p.ButtonHighlight, &p.ButtonShadow, &p.ButtonText}
	for i, r := range optionalButtonRoles(&colors) {
		if *r.val == "" {
			continue
		}
		v, err := parseHexColour(*r.val)
		if err != nil {
			return Theme{}, fmt.Errorf("appearance.colors.%s: %w", r.name, err)
		}
		*btnDests[i] = v
	}
	return t, nil
}

// setTheme commits a resolved theme.
func (wm *PapyrWM) setTheme(t Theme) {
	wm.Theme = t
}

func (wm *PapyrWM) decorationTheme() Theme {
	if wm.Theme.Name != "" {
		return wm.Theme
	}
	// Hand-built test states use the same default as an omitted appearance.
	t, err := resolveTheme(wm.Cfg)
	if err != nil {
		panic("invalid appearance in uninitialized WM: " + err.Error())
	}
	return t
}

type frameRect struct{ X, Y, W, H int }

func (r frameRect) contains(x, y int) bool {
	return r.W > 0 && r.H > 0 && x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

type frameAction uint8

const (
	noAction frameAction = iota
	collapseAction
	closeAction
	leftAction
	rightAction
)

type frameButton struct {
	Rect   frameRect
	Action frameAction
}
type decorationLayout struct {
	Client, Title, Caption frameRect
	Buttons                [4]frameButton
}

func (t Theme) minWidth() int {
	switch t.Style {
	case stylePapyr:
		return 32
	case styleWindowMaker:
		// The widest button row, its spacing and the side outlines; no title space.
		return max(t.Extents.Left+t.Extents.Right+1, 4+t.Buttons.widestRow()*(t.CaptionHeight-2))
	case styleFastTracker:
		// The widest button row, its spacing and the side panels; no title space.
		return max(t.Extents.Left+t.Extents.Right+1, t.Extents.Left+t.Extents.Right+4+t.Buttons.widestRow()*(t.CaptionHeight-2))
	}
	return max(t.Extents.Left+t.Extents.Right+1, t.Buttons.widestRow()*t.CaptionHeight+t.Extents.Left+t.Extents.Right)
}
func (t Theme) outerSize(w, h int) (int, int) {
	e := t.Extents
	return min(maxFrameSize, max(t.minWidth(), w+e.Left+e.Right)), min(maxFrameSize, max(e.Top+e.Bottom+1, h+e.Top+e.Bottom))
}
func (t Theme) layout(w, h int, minimized bool) decorationLayout {
	e := t.Extents
	c := t.CaptionHeight
	l := decorationLayout{Client: frameRect{e.Left, e.Top, max(1, w-e.Left-e.Right), max(1, h-e.Top-e.Bottom)}}
	nl, nr := t.Buttons.count(zoneTitleLeft), t.Buttons.count(zoneTitleRight)
	// Per-style button size, pitch, row origins and first left/right slots.
	var size, step, xl, xr, top, bottom int
	switch t.Style {
	case stylePapyr:
		size, step, xl, xr, top, bottom = buttonSize, buttonSize, 0, w-buttonSize, 0, h-buttonSize
	case styleWindowMaker:
		// [min][<]  centered title  [>][x] by default.
		size = c - 4
		step, xl, xr, top, bottom = size+2, 3, w-3-size, 3, h-c+1
		l.Caption = frameRect{1, 1, max(0, w-2), c}
		l.Title = frameRect{3 + nl*step, 1, max(0, w-6-(nl+nr)*step), c}
	case styleFastTracker:
		// [min][<]  [LCD title readout]  [>][x] in a chiseled tracker panel.
		size = c - 4
		step, xl, xr, top, bottom = size+2, e.Left+2, w-e.Right-2-size, 5, h-c-1
		capLeft := e.Left + 3 + nl*step
		capRight := w - e.Right - 3 - nr*step
		l.Caption = frameRect{capLeft, 4, max(0, capRight-capLeft), c - 2}
		l.Title = frameRect{capLeft + 4, 4, max(0, capRight-capLeft-8), c - 2}
	default:
		size = c - 4
		step, xl, xr, top, bottom = c, e.Left+2, w-e.Right-c+2, 5, h-c-1
		l.Caption = frameRect{e.Left, 3, max(0, w-e.Left-e.Right), c}
		l.Title = frameRect{e.Left + nl*c + 2, 3, max(0, w-e.Left-e.Right-(nl+nr)*c-4), c}
	}
	if minimized {
		l.Title.W = 0
	}
	k := 0
	for zone := range t.Buttons {
		n := t.Buttons.count(zone)
		y := top
		if zone >= zoneBottomLeft {
			y = bottom
		}
		for i := 0; i < n; i++ {
			x := xl + i*step
			if zone == zoneTitleRight || zone == zoneBottomRight {
				x = xr - (n-1-i)*step
			}
			l.Buttons[k] = frameButton{frameRect{x, y, size, size}, t.Buttons[zone][i]}
			k++
		}
	}
	return l
}
func (l decorationLayout) hit(x, y int) frameAction {
	for _, b := range l.Buttons {
		if b.Rect.contains(x, y) {
			return b.Action
		}
	}
	return noAction
}

func xPosition(v int) int { return min(32767, max(-32768, v)) }
