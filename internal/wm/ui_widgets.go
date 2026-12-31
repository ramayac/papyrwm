package wm

import (
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/xevent"
)

// Exact FastTracker II (8bitbubsy/ft2-clone) widget dimensions:
//   - checkboxGfxBMP:    13x12 raised 3D box with 2px diagonal checkmark
//   - radiobuttonGfxBMP: 11x11 chiseled 3D diamond (raised when off, sunken + 5x5 diamond LED when on)
const (
	uiCheckboxW = 13
	uiCheckboxH = 12
	uiRadioW    = 11
	uiRadioH    = 11
)

type groupedRowControl uint8

const (
	rowControlNone groupedRowControl = iota
	rowControlCheckbox
	rowControlRadio
)

// fillRects batches multiple solid rectangles of the same colour into a single
// ChangeGC + PolyFillRectangle X11 request.
func (s *overlaySurface) fillRects(wm *PapyrWM, color uint32, rects ...frameRect) {
	if s == nil || s.window == 0 || s.gc == 0 || wm.X == nil || wm.xDead.Load() || len(rects) == 0 {
		return
	}
	var stack [24]xproto.Rectangle
	out := stack[:0]
	if len(rects) > len(stack) {
		out = make([]xproto.Rectangle, 0, len(rects))
	}
	for _, r := range rects {
		if r.W > 0 && r.H > 0 {
			out = append(out, xproto.Rectangle{
				X:      int16(r.X),
				Y:      int16(r.Y),
				Width:  uint16(r.W),
				Height: uint16(r.H),
			})
		}
	}
	if len(out) == 0 {
		return
	}
	xproto.ChangeGC(wm.X.Conn(), s.gc, xproto.GcForeground, []uint32{color})
	xproto.PolyFillRectangle(wm.X.Conn(), xproto.Drawable(s.window), s.gc, out)
}

// drawTextAt renders fitted text clipped to r starting at pixel offset x.
func (s *overlaySurface) drawTextAt(wm *PapyrWM, text string, r frameRect, x int, fg, bg uint32) {
	if s == nil || s.font == nil || s.window == 0 || s.gc == 0 || wm.X == nil || wm.xDead.Load() {
		return
	}
	avail := max(0, r.X+r.W-x-4)
	if avail <= 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	fitted := s.font.fit(normalizeTitle(text), avail)
	if fitted == "" {
		return
	}
	wm.drawText(s.font, wm.rootTextTarget(xproto.Drawable(s.window)), s.gc, r, x, fitted, fg, bg)
}

// drawSectionCard paints a chiseled FT2 sub-panel with a 1px Outline seam,
// raised inner bevel, and a recessed header strip when title is non-empty.
func (s *overlaySurface) drawSectionCard(wm *PapyrWM, r frameRect, title string) {
	if r.W <= 4 || r.H <= 4 {
		return
	}
	pal := wm.decorationTheme().Palette
	s.fill(wm, r.X, r.Y, r.W, r.H, pal.Face)
	s.strokeRect(wm, r, 1, pal.Outline)
	s.bevelRect(wm, frameRect{r.X + 1, r.Y + 1, r.W - 2, r.H - 2}, 1, pal.Highlight, pal.Shadow)
	if title != "" && r.H > s.rowH+4 {
		hdrH := max(16, s.rowH-2)
		hdr := frameRect{r.X + 3, r.Y + 3, r.W - 6, hdrH}
		s.fill(wm, hdr.X, hdr.Y, hdr.W, hdr.H, pal.TitleInactive)
		s.bevelRect(wm, hdr, 1, pal.Shadow, pal.Highlight)
		inner := frameRect{hdr.X + 1, hdr.Y + 1, max(0, hdr.W-2), max(0, hdr.H-2)}
		s.drawTextAt(wm, title, inner, inner.X+6, pal.TextInactive, pal.TitleInactive)
	}
}

// drawSunkenWell paints an FT2 FRAMEWORK_TYPE2 sunken readout/list box
// (1px Shadow top/left, 1px Highlight bottom/right, bg interior).
func (s *overlaySurface) drawSunkenWell(wm *PapyrWM, r frameRect, bg uint32) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	pal := wm.decorationTheme().Palette
	s.fill(wm, r.X+1, r.Y+1, r.W-2, r.H-2, bg)
	s.bevelRect(wm, r, 1, pal.Shadow, pal.Highlight)
}

// drawCheckbox renders an exact 13x12 FastTracker II checkbox (ft2-clone
// checkboxGfxBMP states 0..3) using the active theme palette.
func (s *overlaySurface) drawCheckbox(wm *PapyrWM, x, y int, checked, pressed bool) {
	pal := wm.decorationTheme().Palette
	s.fill(wm, x+1, y+1, uiCheckboxW-2, uiCheckboxH-2, pal.Face)
	s.strokeRect(wm, frameRect{x, y, uiCheckboxW, uiCheckboxH}, 1, pal.Outline)

	if pressed {
		// Depressed inner top/left shadow (checkboxGfxBMP states 1 & 3).
		s.fillRects(wm, pal.Shadow,
			frameRect{x + 1, y + 1, 11, 1},
			frameRect{x + 1, y + 2, 1, 9},
		)
	} else {
		// Raised inner highlight/shadow bevel (checkboxGfxBMP states 0 & 2).
		s.fillRects(wm, pal.Highlight,
			frameRect{x + 1, y + 1, 10, 1},
			frameRect{x + 1, y + 2, 1, 8},
		)
		s.fillRects(wm, pal.Shadow,
			frameRect{x + 1, y + 10, 11, 1},
			frameRect{x + 11, y + 1, 1, 9},
		)
	}

	if !checked {
		return
	}
	cx, cy := x, y
	if pressed {
		cx++
		cy++
	}
	// Exact 2px-thick diagonal FT2 checkmark scanlines (checkboxGfxBMP state 2/3).
	s.fillRects(wm, pal.Outline,
		frameRect{cx + 10, cy + 3, 1, 1},
		frameRect{cx + 9, cy + 4, 2, 1},
		frameRect{cx + 8, cy + 5, 2, 1},
		frameRect{cx + 2, cy + 6, 2, 1},
		frameRect{cx + 7, cy + 6, 2, 1},
		frameRect{cx + 3, cy + 7, 2, 1},
		frameRect{cx + 6, cy + 7, 2, 1},
		frameRect{cx + 4, cy + 8, 3, 1},
		frameRect{cx + 5, cy + 9, 1, 1},
	)
}

// Exact 11x11 FastTracker II 3D diamond radio button templates from
// 8bitbubsy/ft2-clone (src/gfxdata/ft2_bmp_gui.c radiobuttonGfxBMP):
//
//	'.' = transparent corner (preserves row/panel background)
//	'I' = diamond interior well (Face when raised/pressed, TitleActive when checked)
//	'H' = Highlight bevel
//	'S' = Shadow bevel
//	'O' = Outline crease
//	'L' = Lit 5x5 center diamond LED (TextActive)
var (
	ft2RadioUnchecked = [uiRadioH]string{
		"....HH.....",
		"...HHSH....",
		"..HHSISH...",
		".HHSIIISH..",
		"HHSIIIIISH.",
		"SSIIIIIIISS",
		".SOIIIIIOSS",
		"..SOIIIOSS.",
		"...SOIOSS..",
		"....SOSS...",
		".....SS....",
	}
	ft2RadioChecked = [uiRadioH]string{
		"....SS.....",
		"...SSOS....",
		"..SSOIOS...",
		".SSOILIOS..",
		"SSOILLLIOS.",
		"SOILLLLLISS",
		".HSILLLISSH",
		"..HSILISSH.",
		"...HSISSH..",
		"....HSHH...",
		".....HH....",
	}
	ft2RadioPressed = [uiRadioH]string{
		"....SS.....",
		"...SSOS....",
		"..SSOIOS...",
		".SSOIIIOS..",
		"SSOIIIIIOS.",
		"SSIIIIIIISS",
		".HSIIIIISSH",
		"..HSIIISSH.",
		"...HSISSH..",
		"....HSHH...",
		".....HH....",
	}
)

// drawRadioButton renders an exact 11x11 FastTracker II 3D diamond radio button
// (raised 3D diamond when unchecked, depressed 3D diamond with glowing 5x5
// diamond LED when checked), batched per colour role.
func (s *overlaySurface) drawRadioButton(wm *PapyrWM, x, y int, checked, pressed bool) {
	pal := wm.decorationTheme().Palette
	grid := &ft2RadioUnchecked
	interiorCol := pal.Face
	if pressed {
		grid = &ft2RadioPressed
	} else if checked {
		grid = &ft2RadioChecked
		interiorCol = pal.TitleActive
	}

	var interior, hi, sh, out, led []frameRect
	appendRuns := func(dst *[]frameRect, target byte) {
		for ry := 0; ry < uiRadioH; ry++ {
			row := grid[ry]
			rx := 0
			for rx < uiRadioW {
				if row[rx] != target {
					rx++
					continue
				}
				start := rx
				for rx < uiRadioW && row[rx] == target {
					rx++
				}
				*dst = append(*dst, frameRect{x + start, y + ry, rx - start, 1})
			}
		}
	}
	appendRuns(&interior, 'I')
	appendRuns(&hi, 'H')
	appendRuns(&sh, 'S')
	appendRuns(&out, 'O')
	if checked && !pressed {
		appendRuns(&led, 'L')
	}

	s.fillRects(wm, interiorCol, interior...)
	s.fillRects(wm, pal.Highlight, hi...)
	s.fillRects(wm, pal.Shadow, sh...)
	s.fillRects(wm, pal.Outline, out...)
	if len(led) > 0 {
		s.fillRects(wm, pal.TextActive, led...)
	}
}

// drawPushButton renders a FastTracker II 3D pushbutton (ft2_pushbuttons.c
// drawPushButton): 1px Outline border, Face fill, 1px Highlight/Shadow inner
// bevel when unpressed, 1px top/left Shadow + (+1,+1) caption shift when pressed,
// and an inner focus marker when keyboard-focused.
func (s *overlaySurface) drawPushButton(wm *PapyrWM, r frameRect, label string, pressed, focused bool) {
	if r.W <= 4 || r.H <= 4 {
		return
	}
	pal := wm.decorationTheme().Palette
	s.fill(wm, r.X+1, r.Y+1, r.W-2, r.H-2, pal.Face)
	s.strokeRect(wm, r, 1, pal.Outline)
	if pressed {
		s.fillRects(wm, pal.Shadow,
			frameRect{r.X + 1, r.Y + 1, r.W - 2, 1},
			frameRect{r.X + 1, r.Y + 2, 1, r.H - 3},
		)
	} else {
		s.fillRects(wm, pal.Highlight,
			frameRect{r.X + 1, r.Y + 1, r.W - 3, 1},
			frameRect{r.X + 1, r.Y + 2, 1, r.H - 4},
		)
		s.fillRects(wm, pal.Shadow,
			frameRect{r.X + 1, r.Y + r.H - 2, r.W - 2, 1},
			frameRect{r.X + r.W - 2, r.Y + 1, 1, r.H - 3},
		)
	}
	if focused && r.W > 8 && r.H > 8 {
		s.strokeRect(wm, frameRect{r.X + 3, r.Y + 3, r.W - 6, r.H - 6}, 1, pal.TitleActive)
	}
	if s.font == nil || label == "" {
		return
	}
	inner := frameRect{r.X + 3, r.Y + 2, max(0, r.W-6), max(0, r.H-4)}
	fitted := s.font.fit(normalizeTitle(label), inner.W)
	if fitted == "" {
		return
	}
	tx := inner.X + max(0, (inner.W-s.font.measure(fitted))/2)
	textRect := inner
	if pressed {
		tx++
		textRect.Y++
	}
	wm.drawText(s.font, wm.rootTextTarget(xproto.Drawable(s.window)), s.gc, textRect, tx, fitted, pal.Outline, pal.Face)
}

// listRowAt maps window-local pointer coordinates (x, y) to a row index in
// [0, totalRows), or -1 if outside the visible list area.
func (s *overlaySurface) listRowAt(x, y, visRows, first, totalRows int) int {
	listTop := 4 + s.rowH
	if s == nil || x < 6 || x >= s.width-6 || y < listTop || s.rowH <= 0 {
		return -1
	}
	vis := (y - listTop) / s.rowH
	if vis < 0 || vis >= visRows {
		return -1
	}
	idx := first + vis
	if idx < 0 || idx >= totalRows {
		return -1
	}
	return idx
}

// connectMousePressRelease wires primary-button press, drag-inside/outside motion,
// and release callbacks on s.window for FT2 press-and-release controls.
func (s *overlaySurface) connectMousePressRelease(
	wm *PapyrWM,
	active func() bool,
	onPress func(x, y int),
	onMotion func(x, y int),
	onRelease func(x, y int),
) {
	win := s.window
	xevent.ButtonPressFun(func(_ *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		if active() && s.window == win && e.Detail == 1 && onPress != nil {
			onPress(int(e.EventX), int(e.EventY))
		}
	}).Connect(wm.X, win)
	xevent.MotionNotifyFun(func(_ *xgbutil.XUtil, e xevent.MotionNotifyEvent) {
		if active() && s.window == win && onMotion != nil {
			onMotion(int(e.EventX), int(e.EventY))
		}
	}).Connect(wm.X, win)
	xevent.ButtonReleaseFun(func(_ *xgbutil.XUtil, e xevent.ButtonReleaseEvent) {
		if active() && s.window == win && e.Detail == 1 && onRelease != nil {
			onRelease(int(e.EventX), int(e.EventY))
		}
	}).Connect(wm.X, win)
}
