package wm

import "fmt"

const buttonSize = 8 // Legacy checkerboard cell size.

const maxFrameSize = 32767 // Drawing coordinates are signed X11 INT16 values.

type ConfigAppearance struct {
	Theme          string                 `json:"theme"`
	TitlebarHeight *int                   `json:"titlebar_height,omitempty"`
	Colors         ConfigAppearanceColors `json:"colors,omitempty"`
}

type ConfigAppearanceColors struct {
	Face          string `json:"face,omitempty"`
	Highlight     string `json:"highlight,omitempty"`
	Shadow        string `json:"shadow,omitempty"`
	Outline       string `json:"outline,omitempty"`
	TitleActive   string `json:"title_active,omitempty"`
	TitleInactive string `json:"title_inactive,omitempty"`
	TextActive    string `json:"text_active,omitempty"`
	TextInactive  string `json:"text_inactive,omitempty"`
}

type themePalette struct {
	Face, Highlight, Shadow, Outline                     uint32
	TitleActive, TitleInactive, TextActive, TextInactive uint32
}

type frameExtents struct{ Left, Right, Top, Bottom int }
type Theme struct {
	Name          string
	CaptionHeight int
	Extents       frameExtents
	Palette       themePalette
}

func resolveTheme(cfg Config) (Theme, error) {
	name := cfg.Appearance.Theme
	if name == "" {
		name = "win31"
	}
	t := Theme{Name: name}
	switch name {
	case "papyr":
		t.Extents = frameExtents{8, 8, 8, 8}
		if h := cfg.Appearance.TitlebarHeight; h != nil && *h != 0 {
			return Theme{}, fmt.Errorf("appearance.titlebar_height must be 0 for papyr")
		}
	case "win31":
		t.CaptionHeight = 22
		if h := cfg.Appearance.TitlebarHeight; h != nil {
			t.CaptionHeight = *h
		}
		if t.CaptionHeight < 18 || t.CaptionHeight > 40 {
			return Theme{}, fmt.Errorf("appearance.titlebar_height must be in [18, 40] for win31")
		}
		t.Extents = frameExtents{4, 4, t.CaptionHeight + 4, t.CaptionHeight + 4}
	default:
		return Theme{}, fmt.Errorf("unsupported appearance.theme %q (supported: win31, papyr)", name)
	}
	roles := []struct {
		name, override, fallback string
		dest                     *uint32
	}{
		{"face", cfg.Appearance.Colors.Face, "C0C0C0", &t.Palette.Face},
		{"highlight", cfg.Appearance.Colors.Highlight, "FFFFFF", &t.Palette.Highlight},
		{"shadow", cfg.Appearance.Colors.Shadow, "808080", &t.Palette.Shadow},
		{"outline", cfg.Appearance.Colors.Outline, "000000", &t.Palette.Outline},
		{"title_active", cfg.Appearance.Colors.TitleActive, "000080", &t.Palette.TitleActive},
		{"title_inactive", cfg.Appearance.Colors.TitleInactive, "808080", &t.Palette.TitleInactive},
		{"text_active", cfg.Appearance.Colors.TextActive, "FFFFFF", &t.Palette.TextActive},
		{"text_inactive", cfg.Appearance.Colors.TextInactive, "C0C0C0", &t.Palette.TextInactive},
	}
	for _, r := range roles {
		s := r.override
		if s == "" {
			s = r.fallback
		}
		v, err := parseHexColour(s)
		if err != nil {
			return Theme{}, fmt.Errorf("appearance.colors.%s: %w", r.name, err)
		}
		*r.dest = v
	}
	return t, nil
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
	if t.Name == "papyr" {
		return 32
	}
	return 2*t.CaptionHeight + t.Extents.Left + t.Extents.Right
}
func (t Theme) outerSize(w, h int) (int, int) {
	e := t.Extents
	return min(maxFrameSize, max(t.minWidth(), w+e.Left+e.Right)), min(maxFrameSize, max(e.Top+e.Bottom+1, h+e.Top+e.Bottom))
}
func (t Theme) layout(w, h int, minimized bool) decorationLayout {
	e := t.Extents
	l := decorationLayout{Client: frameRect{e.Left, e.Top, max(1, w-e.Left-e.Right), max(1, h-e.Top-e.Bottom)}}
	if t.Name == "papyr" {
		l.Buttons = [4]frameButton{
			{frameRect{0, 0, 8, 8}, collapseAction}, {frameRect{w - 8, 0, 8, 8}, closeAction},
			{frameRect{0, h - 8, 8, 8}, leftAction}, {frameRect{w - 8, h - 8, 8, 8}, rightAction},
		}
		return l
	}
	c := t.CaptionHeight
	l.Caption = frameRect{e.Left, 3, max(0, w-e.Left-e.Right), c}
	l.Title = frameRect{e.Left + c + 2, 3, max(0, w-e.Left-e.Right-2*c-4), c}
	if minimized {
		l.Title.W = 0
	}
	s := c - 4
	l.Buttons = [4]frameButton{
		{frameRect{e.Left + 2, 5, s, s}, collapseAction}, {frameRect{w - e.Right - c + 2, 5, s, s}, closeAction},
		{frameRect{e.Left + 2, h - c - 1, s, s}, leftAction}, {frameRect{w - e.Right - c + 2, h - c - 1, s, s}, rightAction},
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
