package wm

import (
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/xevent"
)

// Exact FastTracker II (8bitbubsy/ft2-clone) widget dimensions:
//   - checkboxGfxBMP:    13x12 raised 3D silver-grey box with 2px diagonal checkmark
//   - radiobuttonGfxBMP: 11x11 chiseled 3D diamond carved into PAL_DESKTOP panel
const (
	uiCheckboxW = 13
	uiCheckboxH = 12
	uiRadioW    = 11
	uiRadioH    = 11
	uiHexGutter = 30
	uiScrollW   = 18
)

type groupedRowControl uint8

const (
	rowControlNone groupedRowControl = iota
	rowControlCheckbox
	rowControlRadio
)

type arrowDir uint8

const (
	arrowUp arrowDir = iota
	arrowDown
	arrowLeft
	arrowRight
)

type scrollHit uint8

const (
	scrollHitNone scrollHit = iota
	scrollHitPrev
	scrollHitNext
	scrollHitTrack
)

// radioLEDColor returns the glowing 5x5 center diamond colour for a checked
// FT2 radio button (PAL_FORGRND #FFFFFF in styleFastTracker, TextActive otherwise).
func radioLEDColor(t Theme) uint32 {
	if t.Style == styleFastTracker {
		return t.Palette.TextInactive
	}
	return t.Palette.TextActive
}

// fillRects batches multiple solid rectangles of the same colour into a single
// ChangeGC + PolyFillRectangle X11 request.
func (s *overlaySurface) fillRects(wm *PapyrWM, color uint32, rects ...frameRect) {
	if s == nil || s.window == 0 || s.gc == 0 || wm.X == nil || wm.xDead.Load() || len(rects) == 0 {
		return
	}
	var stack [32]xproto.Rectangle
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
	avail := max(0, r.X+r.W-x-2)
	if avail <= 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	fitted := s.font.fit(normalizeTitle(text), avail)
	if fitted == "" {
		return
	}
	wm.drawText(s.font, wm.rootTextTarget(xproto.Drawable(s.window)), s.gc, r, x, fitted, fg, bg)
}

// drawPanelTextAt renders a label on a PAL_DESKTOP / Face panel: in fasttracker
// style it uses FT2's textOutShadow (white PAL_FORGRND with (+1,+1) PAL_DSKTOP2
// drop shadow); in other styles it renders high-contrast Outline text on Face.
func (s *overlaySurface) drawPanelTextAt(wm *PapyrWM, text string, r frameRect, x int) {
	if s == nil || s.font == nil || s.window == 0 || s.gc == 0 || wm.X == nil || wm.xDead.Load() {
		return
	}
	avail := max(0, r.X+r.W-x-3)
	if avail <= 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	fitted := s.font.fit(normalizeTitle(text), avail)
	if fitted == "" {
		return
	}
	t := wm.decorationTheme()
	pal := t.Palette
	target := wm.rootTextTarget(xproto.Drawable(s.window))
	if t.Style == styleFastTracker {
		wm.drawTextShadow(s.font, target, s.gc, r, x, fitted, pal.TextInactive, pal.Shadow, pal.Face)
		return
	}
	wm.drawText(s.font, target, s.gc, r, x, fitted, pal.Outline, pal.Face)
}

// drawFramework paints an authentic FT2 FRAMEWORK_TYPE1 chiseled panel
// (ft2_gui.c drawFramework): 1px Highlight top/left, 1px Shadow bottom/right,
// Face interior. Adjacent tiles placed edge-to-edge form a crisp 2px seam.
func (s *overlaySurface) drawFramework(wm *PapyrWM, r frameRect) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	pal := wm.decorationTheme().Palette
	s.fill(wm, r.X+1, r.Y+1, r.W-2, r.H-2, pal.Face)
	s.fillRects(wm, pal.Highlight,
		frameRect{r.X, r.Y, r.W - 1, 1},
		frameRect{r.X, r.Y + 1, 1, r.H - 2},
	)
	s.fillRects(wm, pal.Shadow,
		frameRect{r.X, r.Y + r.H - 1, r.W, 1},
		frameRect{r.X + r.W - 1, r.Y, 1, r.H},
	)
}

// drawSunkenWell paints an FT2 FRAMEWORK_TYPE2 sunken readout/list/scope well
// (1px Shadow top/left, 1px Highlight bottom/right, bg interior).
func (s *overlaySurface) drawSunkenWell(wm *PapyrWM, r frameRect, bg uint32) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	pal := wm.decorationTheme().Palette
	s.fill(wm, r.X+1, r.Y+1, r.W-2, r.H-2, bg)
	s.fillRects(wm, pal.Shadow,
		frameRect{r.X, r.Y, r.W, 1},
		frameRect{r.X, r.Y + 1, 1, r.H - 1},
	)
	s.fillRects(wm, pal.Highlight,
		frameRect{r.X + 1, r.Y + r.H - 1, r.W - 1, 1},
		frameRect{r.X + r.W - 1, r.Y + 1, 1, r.H - 1},
	)
}

// drawCheckbox renders an exact 13x12 FastTracker II checkbox (ft2-clone
// checkboxGfxBMP states 0..3: PAL_BUTTONS face, PAL_BUTTON1/PAL_BUTTON2 inner
// bevel, PAL_BCKGRND border, and 2px diagonal checkmark).
func (s *overlaySurface) drawCheckbox(wm *PapyrWM, x, y int, checked, pressed bool) {
	pal := wm.decorationTheme().Palette
	s.fill(wm, x+1, y+1, uiCheckboxW-2, uiCheckboxH-2, pal.ButtonFace)
	s.strokeRect(wm, frameRect{x, y, uiCheckboxW, uiCheckboxH}, 1, pal.Outline)

	if pressed {
		s.fillRects(wm, pal.ButtonShadow,
			frameRect{x + 1, y + 1, 11, 1},
			frameRect{x + 1, y + 2, 1, 9},
		)
	} else {
		s.fillRects(wm, pal.ButtonHighlight,
			frameRect{x + 1, y + 1, 10, 1},
			frameRect{x + 1, y + 2, 1, 8},
		)
		s.fillRects(wm, pal.ButtonShadow,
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
	s.fillRects(wm, pal.ButtonText,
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
// 8bitbubsy/ft2-clone (src/gfxdata/ft2_bmp_gui.c radiobuttonGfxBMP, LUT:
// BCKGRND, FORGRND, DSKTOP2, DESKTOP, DSKTOP1).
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
// carved into the PAL_DESKTOP / Face surface with a glowing 5x5 center diamond.
func (s *overlaySurface) drawRadioButton(wm *PapyrWM, x, y int, checked, pressed bool) {
	t := wm.decorationTheme()
	pal := t.Palette
	grid := &ft2RadioUnchecked
	interiorCol := pal.Face
	if pressed {
		grid = &ft2RadioPressed
	} else if checked {
		grid = &ft2RadioChecked
		if t.Style != styleFastTracker {
			interiorCol = pal.TitleActive
		}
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
		s.fillRects(wm, radioLEDColor(t), led...)
	}
}

func (s *overlaySurface) drawButtonShell(wm *PapyrWM, r frameRect, pressed, focused bool) {
	pal := wm.decorationTheme().Palette
	s.fill(wm, r.X+1, r.Y+1, r.W-2, r.H-2, pal.ButtonFace)
	s.strokeRect(wm, r, 1, pal.Outline)
	if pressed {
		s.fillRects(wm, pal.ButtonShadow,
			frameRect{r.X + 1, r.Y + 1, r.W - 2, 1},
			frameRect{r.X + 1, r.Y + 2, 1, r.H - 3},
		)
	} else {
		s.fillRects(wm, pal.ButtonHighlight,
			frameRect{r.X + 1, r.Y + 1, r.W - 3, 1},
			frameRect{r.X + 1, r.Y + 2, 1, r.H - 4},
		)
		s.fillRects(wm, pal.ButtonShadow,
			frameRect{r.X + 1, r.Y + r.H - 2, r.W - 2, 1},
			frameRect{r.X + r.W - 2, r.Y + 1, 1, r.H - 3},
		)
	}
	if focused && r.W > 8 && r.H > 8 {
		s.strokeRect(wm, frameRect{r.X + 2, r.Y + 2, r.W - 4, r.H - 4}, 1, pal.Highlight)
	}
}

// drawPushButton renders a FastTracker II 3D silver-grey pushbutton
// (ft2_pushbuttons.c drawPushButton: PAL_BUTTONS face, PAL_BCKGRND border,
// PAL_BUTTON1/PAL_BUTTON2 inner bevel, and PAL_BTNTEXT caption).
func (s *overlaySurface) drawPushButton(wm *PapyrWM, r frameRect, label string, pressed, focused bool) {
	if r.W <= 4 || r.H <= 4 {
		return
	}
	s.drawButtonShell(wm, r, pressed, focused)
	if s.font == nil || label == "" {
		return
	}
	pal := wm.decorationTheme().Palette
	inner := frameRect{r.X + 3, r.Y + 1, max(0, r.W-6), max(0, r.H-2)}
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
	wm.drawText(s.font, wm.rootTextTarget(xproto.Drawable(s.window)), s.gc, textRect, tx, fitted, pal.ButtonText, pal.ButtonFace)
}

// drawArrowButton renders an FT2 3D stepper/scrollbar arrow pushbutton using
// crisp pixel-art scanline triangles so it never depends on Unicode font glyphs.
func (s *overlaySurface) drawArrowButton(wm *PapyrWM, r frameRect, dir arrowDir, pressed, focused bool) {
	if r.W <= 4 || r.H <= 4 {
		return
	}
	s.drawButtonShell(wm, r, pressed, focused)
	pal := wm.decorationTheme().Palette
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	if pressed {
		cx++
		cy++
	}
	switch dir {
	case arrowUp:
		s.fillRects(wm, pal.ButtonText,
			frameRect{cx, cy - 2, 1, 1},
			frameRect{cx - 1, cy - 1, 3, 1},
			frameRect{cx - 2, cy, 5, 1},
			frameRect{cx - 3, cy + 1, 7, 1},
		)
	case arrowDown:
		s.fillRects(wm, pal.ButtonText,
			frameRect{cx - 3, cy - 2, 7, 1},
			frameRect{cx - 2, cy - 1, 5, 1},
			frameRect{cx - 1, cy, 3, 1},
			frameRect{cx, cy + 1, 1, 1},
		)
	case arrowLeft:
		s.fillRects(wm, pal.ButtonText,
			frameRect{cx - 2, cy, 1, 1},
			frameRect{cx - 1, cy - 1, 1, 3},
			frameRect{cx, cy - 2, 1, 5},
			frameRect{cx + 1, cy - 3, 1, 7},
		)
	case arrowRight:
		s.fillRects(wm, pal.ButtonText,
			frameRect{cx - 1, cy - 3, 1, 7},
			frameRect{cx, cy - 2, 1, 5},
			frameRect{cx + 1, cy - 1, 1, 3},
			frameRect{cx + 2, cy, 1, 1},
		)
	}
}

func vScrollParts(r frameRect) (upBtn, track, downBtn frameRect) {
	btnH := min(max(12, r.W-2), max(4, r.H/3))
	upBtn = frameRect{r.X, r.Y, r.W, btnH}
	downBtn = frameRect{r.X, r.Y + r.H - btnH, r.W, btnH}
	track = frameRect{r.X, r.Y + btnH, r.W, max(0, r.H-2*btnH)}
	return upBtn, track, downBtn
}

func hitVScrollBar(r frameRect, x, y int) scrollHit {
	if !r.contains(x, y) {
		return scrollHitNone
	}
	upBtn, track, downBtn := vScrollParts(r)
	if upBtn.contains(x, y) {
		return scrollHitPrev
	}
	if downBtn.contains(x, y) {
		return scrollHitNext
	}
	if track.contains(x, y) {
		return scrollHitTrack
	}
	return scrollHitNone
}

// drawVScrollBar renders an authentic FT2 vertical scrollbar (ft2_scrollbars.c):
// [▲] and [▼] 3D pushbuttons flanking a pitch-black TitleActive track with a
// glowing TextActive (#FFFF82 yellow in fasttracker) proportional thumb.
func (s *overlaySurface) drawVScrollBar(wm *PapyrWM, r frameRect, first, visRows, totalRows int, upPressed, downPressed bool) {
	if r.W <= 4 || r.H <= 12 {
		return
	}
	pal := wm.decorationTheme().Palette
	upBtn, track, downBtn := vScrollParts(r)
	s.drawArrowButton(wm, upBtn, arrowUp, upPressed, false)
	s.drawArrowButton(wm, downBtn, arrowDown, downPressed, false)
	if track.H <= 2 {
		return
	}
	s.drawSunkenWell(wm, track, pal.TitleActive)
	innerH := max(1, track.H-2)
	thumbH := innerH
	thumbY := track.Y + 1
	if totalRows > visRows && totalRows > 0 {
		thumbH = max(6, innerH*max(1, visRows)/totalRows)
		maxFirst := max(1, totalRows-visRows)
		clampedFirst := max(0, min(first, maxFirst))
		thumbY = track.Y + 1 + (innerH-thumbH)*clampedFirst/maxFirst
	}
	s.fill(wm, track.X+2, thumbY, max(1, track.W-4), thumbH, pal.TextActive)
}

func hScrollParts(r frameRect) (leftBtn, track, rightBtn frameRect) {
	btnW := min(max(14, r.H+2), max(4, r.W/3))
	leftBtn = frameRect{r.X, r.Y, btnW, r.H}
	rightBtn = frameRect{r.X + r.W - btnW, r.Y, btnW, r.H}
	track = frameRect{r.X + btnW, r.Y, max(0, r.W-2*btnW), r.H}
	return leftBtn, track, rightBtn
}

// drawHScrollBar renders an authentic FT2 horizontal scrollbar (like the bottom
// sample waveform scrollbar in ft2-clone-4.png): [◄] and [►] 3D arrow buttons
// flanking a pitch-black track with a glowing TextActive (#FFFF82) thumb.
func (s *overlaySurface) drawHScrollBar(wm *PapyrWM, r frameRect, startPermille, spanPermille int, leftPressed, rightPressed bool) {
	if r.W <= 16 || r.H <= 4 {
		return
	}
	pal := wm.decorationTheme().Palette
	leftBtn, track, rightBtn := hScrollParts(r)
	s.drawArrowButton(wm, leftBtn, arrowLeft, leftPressed, false)
	s.drawArrowButton(wm, rightBtn, arrowRight, rightPressed, false)
	if track.W <= 2 {
		return
	}
	s.drawSunkenWell(wm, track, pal.TitleActive)
	innerW := max(1, track.W-2)
	spanPermille = max(50, min(1000, spanPermille))
	startPermille = max(0, min(1000-spanPermille, startPermille))
	thumbW := max(8, innerW*spanPermille/1000)
	thumbX := track.X + 1
	if 1000-spanPermille > 0 {
		thumbX += (innerW - thumbW) * startPermille / (1000 - spanPermille)
	}
	s.fill(wm, thumbX, track.Y+2, thumbW, max(1, track.H-4), pal.TextActive)
}

func (s *overlaySurface) listLayoutRects(visRows int) (gutter, rowsBox, scrollBar, footer frameRect) {
	listTop := 5 + s.rowH
	listH := max(1, visRows) * s.rowH
	footerY := listTop + listH
	footerH := max(0, s.height-footerY-2)
	footer = frameRect{2, footerY, max(0, s.width-4), footerH}
	if s.width >= 260 {
		gutter = frameRect{2, listTop, uiHexGutter, listH}
		scrollBar = frameRect{s.width - 2 - uiScrollW, listTop, uiScrollW, listH}
		rowsBox = frameRect{gutter.X + gutter.W, listTop, max(0, scrollBar.X-(gutter.X+gutter.W)), listH}
		return gutter, rowsBox, scrollBar, footer
	}
	rowsBox = frameRect{2, listTop, max(0, s.width-4), listH}
	return frameRect{}, rowsBox, frameRect{}, footer
}

// listRowAt maps window-local pointer coordinates (x, y) to a row index in
// [0, totalRows), or -1 if outside the visible list rows (excluding scrollbar).
func (s *overlaySurface) listRowAt(x, y, visRows, first, totalRows int) int {
	if s == nil || s.rowH <= 0 {
		return -1
	}
	gutter, rowsBox, _, _ := s.listLayoutRects(visRows)
	leftX := rowsBox.X
	if gutter.W > 0 {
		leftX = gutter.X
	}
	if x < leftX || x >= rowsBox.X+rowsBox.W || y < rowsBox.Y || y >= rowsBox.Y+rowsBox.H {
		return -1
	}
	vis := (y - rowsBox.Y) / s.rowH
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
