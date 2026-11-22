//go:build integration
// +build integration

package wm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
)

// layoutMetadata is written next to every screenshot/panorama as
// <image>.json (same base name as the PNG) so layout problems can be diagnosed without measuring pixels.
type layoutMetadata struct {
	Label         string          `json:"label"`
	Kind          string          `json:"kind"`
	Image         string          `json:"image"`
	Screen        layoutSize      `json:"screen"`
	Theme         layoutTheme     `json:"theme"`
	Gap           int             `json:"gap"`
	BorderWidth   int             `json:"border_width"`
	WidthRatios   []float64       `json:"width_ratios"`
	CameraX       int             `json:"camera_x"`
	FocusIdx      int             `json:"focus_idx"`
	FullscreenWin uint32          `json:"fullscreen_win,omitempty"`
	Windows       []layoutWindow  `json:"windows"`
	Dialogs       []layoutDialog  `json:"dialogs,omitempty"`
	Picker        *layoutRect     `json:"theme_picker,omitempty"`
	Strips        []panoramaStrip `json:"panorama_strips,omitempty"`
	Warnings      []string        `json:"warnings,omitempty"`
}

type layoutSize struct {
	W int `json:"w"`
	H int `json:"h"`
}

type layoutTheme struct {
	Name    string        `json:"name"`
	Style   string        `json:"style"`
	Extents layoutMargins `json:"extents"`
	Font    layoutFont    `json:"font"`
}

// layoutFont records the effective text backend; custom files are reduced to their base name.
type layoutFont struct {
	Backend string  `json:"backend"`
	Source  string  `json:"source,omitempty"`
	File    string  `json:"file,omitempty"`
	SizePx  float64 `json:"size_px,omitempty"`
	Ascent  int     `json:"ascent,omitempty"`
	Descent int     `json:"descent,omitempty"`
}

func describeFont(spec fontSpec, f *titleFont) layoutFont {
	lf := layoutFont{Backend: spec.backend(), Source: spec.Source, SizePx: spec.SizePx}
	if spec.File != "" {
		lf.File = filepath.Base(spec.File)
	}
	if f != nil {
		lf.Ascent, lf.Descent = f.Ascent, f.Descent
	}
	return lf
}

type layoutRect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

type layoutMargins struct {
	Top    int `json:"top"`
	Bottom int `json:"bottom"`
	Left   int `json:"left"`
	Right  int `json:"right"`
}

type layoutWindow struct {
	Index      int     `json:"index"`
	Client     uint32  `json:"client"`
	Frame      uint32  `json:"frame,omitempty"`
	Name       string  `json:"name"`
	Framed     bool    `json:"framed"`
	Focused    bool    `json:"focused"`
	Minimized  bool    `json:"minimized"`
	Fullscreen bool    `json:"fullscreen"`
	Mapped     bool    `json:"mapped"`
	OnScreen   bool    `json:"on_screen"`
	RatioIdx   int     `json:"ratio_idx"`
	WidthRatio float64 `json:"width_ratio"`
	// Outer rects include frame decorations or the X border of unframed windows.
	ExpectedOuter layoutRect    `json:"expected_outer"`
	ActualOuter   *layoutRect   `json:"actual_outer,omitempty"`
	ActualClient  *layoutRect   `json:"actual_client,omitempty"`
	Margins       layoutMargins `json:"screen_margins"`
	GapToNext     *int          `json:"gap_to_next,omitempty"`
}

type layoutDialog struct {
	Window    uint32      `json:"window"`
	Parent    uint32      `json:"parent,omitempty"`
	Workspace int         `json:"workspace"`
	Mapped    bool        `json:"mapped"`
	Rect      *layoutRect `json:"rect,omitempty"`
}

type panoramaStrip struct {
	Index     int `json:"index"`
	CameraX   int `json:"camera_x"`
	SourceX   int `json:"source_x"`
	PanoramaX int `json:"panorama_x"`
	Width     int `json:"width"`
}

func (wm *PapyrWM) expectedOuterRect(idx int) layoutRect {
	if wm.Windows[idx] == wm.FullscreenWin && wm.FullscreenWin != 0 {
		return layoutRect{0, 0, wm.ScreenWidth, wm.ScreenHeight}
	}
	r := layoutRect{X: wm.windowScreenX(idx), Y: wm.windowScreenY(), W: wm.windowOuterWidth(idx)}
	if wm.frameForIndex(idx) != nil {
		_, r.H = wm.decorationTheme().outerSize(wm.windowWidth(idx), wm.windowClientHeight(idx))
	} else {
		r.H = wm.windowClientHeight(idx) + 2*wm.Cfg.BorderWidth
	}
	return r
}

// actualRects queries X for the real outer (frame or bordered client) and client rects in root coordinates.
func actualRects(X *xgbutil.XUtil, client xproto.Window, f *Frame) (outer, inner *layoutRect, mapped bool) {
	root := X.RootWin()
	outerWin := client
	if f != nil {
		outerWin = f.FrameID
	}
	if g, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(outerWin)).Reply(); err == nil {
		bw := int(g.BorderWidth)
		tr, err := xproto.TranslateCoordinates(X.Conn(), outerWin, root, 0, 0).Reply()
		if err == nil {
			// TranslateCoordinates reports the inside origin; the outer edge starts at the border.
			outer = &layoutRect{int(tr.DstX) - bw, int(tr.DstY) - bw, int(g.Width) + 2*bw, int(g.Height) + 2*bw}
		}
	}
	if g, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(client)).Reply(); err == nil {
		if tr, err := xproto.TranslateCoordinates(X.Conn(), client, root, 0, 0).Reply(); err == nil {
			inner = &layoutRect{int(tr.DstX), int(tr.DstY), int(g.Width), int(g.Height)}
		}
	}
	if a, err := xproto.GetWindowAttributes(X.Conn(), outerWin).Reply(); err == nil {
		mapped = a.MapState == xproto.MapStateViewable
	}
	return outer, inner, mapped
}

func windowTitle(X *xgbutil.XUtil, win xproto.Window) string {
	if name, err := ewmh.WmNameGet(X, win); err == nil && name != "" {
		return name
	}
	name, _ := icccm.WmNameGet(X, win)
	return name
}

func collectLayoutMetadata(X *xgbutil.XUtil, wm *PapyrWM, label, kind, image string) layoutMetadata {
	t := wm.decorationTheme()
	ratios := wm.widthRatios()
	m := layoutMetadata{
		Label: label, Kind: kind, Image: image,
		Screen:        layoutSize{wm.ScreenWidth, wm.ScreenHeight},
		Theme:         layoutTheme{Name: t.Name, Style: t.Style, Extents: layoutMargins{Top: t.Extents.Top, Bottom: t.Extents.Bottom, Left: t.Extents.Left, Right: t.Extents.Right}},
		Gap:           wm.Cfg.Gap,
		BorderWidth:   wm.Cfg.BorderWidth,
		WidthRatios:   ratios,
		CameraX:       wm.cameraX(),
		FocusIdx:      wm.FocusIdx,
		FullscreenWin: uint32(wm.FullscreenWin),
	}
	font := wm.titleFont
	if wm.picker != nil {
		font = wm.picker.font
		if g, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(wm.picker.window)).Reply(); err == nil {
			m.Picker = &layoutRect{int(g.X), int(g.Y), int(g.Width), int(g.Height)}
		}
	}
	m.Theme.Font = describeFont(t.Font, font)
	for i, client := range wm.Windows {
		f := wm.frameForIndex(i)
		ratioIdx := wm.windowRatioIdx(i) % len(ratios)
		w := layoutWindow{
			Index: i, Client: uint32(client), Name: windowTitle(X, client),
			Framed: f != nil, Focused: i == wm.FocusIdx,
			Fullscreen: client == wm.FullscreenWin && client != 0,
			RatioIdx:   ratioIdx, WidthRatio: ratios[ratioIdx],
			ExpectedOuter: wm.expectedOuterRect(i),
		}
		if f != nil {
			w.Frame, w.Minimized = uint32(f.FrameID), f.Minimized
		}
		w.ActualOuter, w.ActualClient, w.Mapped = actualRects(X, client, f)
		r := w.ExpectedOuter
		if w.ActualOuter != nil {
			r = *w.ActualOuter
		}
		w.Margins = layoutMargins{Top: r.Y, Bottom: wm.ScreenHeight - (r.Y + r.H), Left: r.X, Right: wm.ScreenWidth - (r.X + r.W)}
		w.OnScreen = r.X < wm.ScreenWidth && r.X+r.W > 0 && r.Y < wm.ScreenHeight && r.Y+r.H > 0
		m.Windows = append(m.Windows, w)
	}
	for i := range m.Windows {
		w := &m.Windows[i]
		if i+1 < len(m.Windows) {
			gap := m.Windows[i+1].Margins.Left - (w.Margins.Left + outerOf(*w).W)
			w.GapToNext = &gap
		}
		if m.FullscreenWin != 0 || !w.OnScreen {
			continue
		}
		if w.ActualOuter != nil && *w.ActualOuter != w.ExpectedOuter {
			m.Warnings = append(m.Warnings, fmt.Sprintf("window %d (%s): actual outer %+v != expected %+v", i, w.Name, *w.ActualOuter, w.ExpectedOuter))
		}
		if w.Margins.Top != w.Margins.Bottom {
			m.Warnings = append(m.Warnings, fmt.Sprintf("window %d (%s): vertical margins asymmetric (top=%d bottom=%d)", i, w.Name, w.Margins.Top, w.Margins.Bottom))
		}
		if w.GapToNext != nil && *w.GapToNext != m.Gap {
			m.Warnings = append(m.Warnings, fmt.Sprintf("window %d (%s): gap to next %d != configured gap %d", i, w.Name, *w.GapToNext, m.Gap))
		}
	}
	if len(wm.dialogs) > 0 {
		ids := make([]xproto.Window, 0, len(wm.dialogs))
		for id := range wm.dialogs {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			dlg := wm.dialogs[id]
			ld := layoutDialog{
				Window:    uint32(dlg.WinID),
				Parent:    uint32(dlg.Parent),
				Workspace: dlg.Workspace,
			}
			ld.Rect, _, ld.Mapped = actualRects(X, dlg.WinID, nil)
			m.Dialogs = append(m.Dialogs, ld)
		}
	}
	return m
}

func outerOf(w layoutWindow) layoutRect {
	if w.ActualOuter != nil {
		return *w.ActualOuter
	}
	return w.ExpectedOuter
}

// writeLayoutMetadata writes <imagePath minus .png>.json next to the image.
func writeLayoutMetadata(m layoutMetadata, imagePath string) (string, error) {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", err
	}
	path := strings.TrimSuffix(imagePath, filepath.Ext(imagePath)) + ".json"
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	return path, nil
}

// assertLayoutClean fails the test when the live X geometry has layout
// warnings: asymmetric margins, unexpected gaps or geometry drift.
func assertLayoutClean(t *testing.T, X *xgbutil.XUtil, wm *PapyrWM) {
	t.Helper()
	for _, w := range collectLayoutMetadata(X, wm, "", "assert", "").Warnings {
		t.Error(w)
	}
}
