package wm

import (
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/xevent"
)

const pluginIDUITestWindow = "ui_test_window"

var (
	uiTestCheckboxLabels = [4]string{
		"Snap camera pan",
		"Chiseled frame bevels",
		"Auto-hide minimap",
		"Pixel grid overlay",
	}
	uiTestLoopLabels = [3]string{
		"No loop",
		"Forward",
		"Pingpong",
	}
	uiTestDepthLabels = [2]string{
		"8-bit",
		"16-bit",
	}
	uiTestButtonLabels = [4]string{
		"All On",
		"Clear",
		"Theme",
		"Exit",
	}
)

const (
	uiTestTotalControls = 4 + 3 + 2 + 4 // 4 checkboxes + 3 loop radios + 2 depth radios + 4 pushbuttons
)

type uiTestLayout struct {
	cbCard    frameRect
	loopCard  frameRect
	lcdCard   frameRect
	depthCard frameRect
	btnCard   frameRect
	lcdWell1  frameRect
	lcdWell2  frameRect
	controls  [uiTestTotalControls]frameRect
}

type uiTestPopup struct {
	overlaySurface
	checks      [4]bool
	loopMode    int // 0=No loop, 1=Forward, 2=Pingpong
	depthMode   int // 0=8-bit, 1=16-bit
	focusCtrl   int // 0..uiTestTotalControls-1
	pressedCtrl int // -1 when none
	pressInside bool
	layout      uiTestLayout
}

func newDefaultUITestPopup() *uiTestPopup {
	return &uiTestPopup{
		checks:      [4]bool{true, true, false, true},
		loopMode:    2, // Pingpong (matches ft2-clone-4.png!)
		depthMode:   1, // 16-bit (matches ft2-clone-4.png!)
		pressedCtrl: -1,
	}
}

func (u *uiTestPopup) resetDefaults() {
	u.checks = [4]bool{true, true, false, true}
	u.loopMode = 2
	u.depthMode = 1
}

func (u *uiTestPopup) checkMask() int {
	mask := 0
	for i, on := range u.checks {
		if on {
			mask |= 1 << i
		}
	}
	return mask
}

func computeUITestLayout(w, h, rowH int) uiTestLayout {
	rowH = max(18, rowH)
	hdrBottom := 4 + rowH + 6
	pad := 6
	btnCardH := rowH + 22
	bodyH := max(80, h-hdrBottom-btnCardH-2*pad)

	leftW := max(120, (w-3*pad)*56/100)
	rightW := max(100, w-3*pad-leftW)
	leftX := pad
	rightX := leftX + leftW + pad

	cbH := max(60, bodyH*60/100)
	lcdH := max(40, bodyH-cbH-pad)
	loopH := max(56, bodyH*56/100)
	depthH := max(40, bodyH-loopH-pad)

	var l uiTestLayout
	l.cbCard = frameRect{leftX, hdrBottom, leftW, cbH}
	l.lcdCard = frameRect{leftX, hdrBottom + cbH + pad, leftW, lcdH}
	l.loopCard = frameRect{rightX, hdrBottom, rightW, loopH}
	l.depthCard = frameRect{rightX, hdrBottom + loopH + pad, rightW, depthH}
	l.btnCard = frameRect{pad, h - btnCardH - pad, max(80, w-2*pad), btnCardH}

	cardHdr := max(16, rowH-2) + 8
	cbStep := max(16, (l.cbCard.H-cardHdr-6)/4)
	for i := 0; i < 4; i++ {
		l.controls[i] = frameRect{
			X: l.cbCard.X + 8,
			Y: l.cbCard.Y + cardHdr + i*cbStep,
			W: max(24, l.cbCard.W-16),
			H: max(14, cbStep-1),
		}
	}

	loopStep := max(16, (l.loopCard.H-cardHdr-6)/3)
	for i := 0; i < 3; i++ {
		l.controls[4+i] = frameRect{
			X: l.loopCard.X + 8,
			Y: l.loopCard.Y + cardHdr + i*loopStep,
			W: max(24, l.loopCard.W-16),
			H: max(14, loopStep-1),
		}
	}

	depthStep := max(16, (l.depthCard.H-cardHdr-6)/2)
	for i := 0; i < 2; i++ {
		l.controls[7+i] = frameRect{
			X: l.depthCard.X + 8,
			Y: l.depthCard.Y + cardHdr + i*depthStep,
			W: max(24, l.depthCard.W-16),
			H: max(14, depthStep-1),
		}
	}

	wellAreaTop := l.lcdCard.Y + cardHdr
	wellAreaH := max(24, l.lcdCard.H-cardHdr-6)
	wellH := max(16, (wellAreaH-4)/2)
	l.lcdWell1 = frameRect{l.lcdCard.X + 8, wellAreaTop, max(20, l.lcdCard.W-16), wellH}
	l.lcdWell2 = frameRect{l.lcdCard.X + 8, wellAreaTop + wellH + 4, max(20, l.lcdCard.W-16), wellH}

	btnGap := 8
	btnW := max(36, (l.btnCard.W-16-3*btnGap)/4)
	btnH := max(18, l.btnCard.H-12)
	btnY := l.btnCard.Y + (l.btnCard.H-btnH)/2
	for i := 0; i < 4; i++ {
		bx := l.btnCard.X + 8 + i*(btnW+btnGap)
		if i == 3 {
			bx = l.btnCard.X + l.btnCard.W - 8 - btnW
		}
		l.controls[9+i] = frameRect{bx, btnY, btnW, btnH}
	}
	return l
}

func (u *uiTestPopup) hitControl(x, y int) int {
	for i, r := range u.layout.controls {
		if r.contains(x, y) {
			return i
		}
	}
	return -1
}

type uiTestWindowPlugin struct {
	popup *uiTestPopup
}

func newUITestWindowPlugin() Plugin { return &uiTestWindowPlugin{} }

func (p *uiTestWindowPlugin) ID() string              { return pluginIDUITestWindow }
func (p *uiTestWindowPlugin) Title() string           { return "UI Component Test" }
func (p *uiTestWindowPlugin) Group() string           { return pluginGroupDebug }
func (p *uiTestWindowPlugin) DefaultEnabled() bool    { return false }
func (p *uiTestWindowPlugin) OnEnable(*PapyrWM) error { return nil }
func (p *uiTestWindowPlugin) OnDisable(wm *PapyrWM)   { p.closePopup(wm, true) }

func (p *uiTestWindowPlugin) KeyBindings(wm *PapyrWM) []PluginKeyBinding {
	return []PluginKeyBinding{
		{
			Name: "UITestWindow",
			Key:  wm.Cfg.Keys.UITestWindow,
			Run: func() {
				if err := p.openPopup(wm); err != nil {
					log.Printf("UI test window: %v", err)
				}
			},
		},
	}
}

func (p *uiTestWindowPlugin) IPCCommands() []PluginIPCCommand {
	return []PluginIPCCommand{
		{
			Name:     "ui-test",
			ReadOnly: false,
			Run: func(wm *PapyrWM, _ ipcRequest) (json.RawMessage, error) {
				if err := p.openPopup(wm); err != nil {
					return nil, err
				}
				return json.Marshal(map[string]any{
					"open":       p.popup != nil,
					"check_mask": p.popup.checkMask(),
					"loop":       uiTestLoopLabels[p.popup.loopMode],
					"depth":      uiTestDepthLabels[p.popup.depthMode],
				})
			},
		},
	}
}

func (p *uiTestWindowPlugin) OnRelayout(wm *PapyrWM) {
	if p.popup != nil {
		p.refreshPopup(wm)
	}
}
func (p *uiTestWindowPlugin) OnWorkspaceChange(_ *PapyrWM, _, _ int) {}
func (p *uiTestWindowPlugin) OnFullscreenChange(_ *PapyrWM, _ bool)  {}

func (p *uiTestWindowPlugin) OwnsWindow(win xproto.Window) bool {
	return p.popup != nil && p.popup.window == win
}
func (p *uiTestWindowPlugin) HasModalOpen() bool { return p.popup != nil }
func (p *uiTestWindowPlugin) CloseModal(wm *PapyrWM, restoreFocus bool) {
	p.closePopup(wm, restoreFocus)
}
func (p *uiTestWindowPlugin) RaiseOverlay(wm *PapyrWM, modalTier bool) {
	if modalTier && p.popup != nil {
		p.popup.raise(wm)
	}
}
func (p *uiTestWindowPlugin) PrepareFont(wm *PapyrWM, spec fontSpec) (*titleFont, error) {
	if p.popup == nil {
		return nil, nil
	}
	return p.popup.prepareFont(wm, spec)
}
func (p *uiTestWindowPlugin) CommitFont(wm *PapyrWM, font *titleFont) {
	if p.popup == nil {
		wm.closeTextFont(font)
		return
	}
	p.popup.commitFont(wm, font)
}
func (p *uiTestWindowPlugin) ReleaseResources(wm *PapyrWM) {
	p.closePopup(wm, false)
}
func (p *uiTestWindowPlugin) CleanErr() error {
	if p.popup != nil {
		return fmt.Errorf("ui_test_window popup still open")
	}
	return nil
}

func (p *uiTestWindowPlugin) openPopup(wm *PapyrWM) error {
	if p.popup != nil {
		p.refreshPopup(wm)
		return nil
	}
	if wm.quitting || wm.X == nil || wm.xDead.Load() {
		return fmt.Errorf("window manager is not available")
	}

	u := newDefaultUITestPopup()
	if err := u.open(wm, "PapyrWM UI Component Test", true, 0); err != nil {
		return fmt.Errorf("create UI component test window: %w", err)
	}

	wm.closeModalsExcept(pluginIDUITestWindow, false)
	p.popup = u
	ok := false
	defer func() {
		if !ok {
			p.closePopup(wm, true)
		}
	}()

	u.connectExposeAndDestroy(
		wm,
		"UI component test",
		func() bool { return p.popup == u },
		func() { p.drawPopup(wm) },
		func() { p.closePopup(wm, true) },
	)

	u.connectMousePressRelease(
		wm,
		func() bool { return p.popup == u },
		func(x, y int) {
			idx := u.hitControl(x, y)
			if idx < 0 {
				return
			}
			u.focusCtrl = idx
			u.pressedCtrl = idx
			u.pressInside = true
			p.drawPopup(wm)
		},
		func(x, y int) {
			if u.pressedCtrl < 0 {
				return
			}
			inside := u.hitControl(x, y) == u.pressedCtrl
			if inside != u.pressInside {
				u.pressInside = inside
				p.drawPopup(wm)
			}
		},
		func(x, y int) {
			if u.pressedCtrl < 0 {
				return
			}
			act := u.pressedCtrl
			inside := u.hitControl(x, y) == act
			u.pressedCtrl = -1
			u.pressInside = false
			if !inside {
				p.drawPopup(wm)
				return
			}
			p.activateControl(wm, act)
		},
	)

	xevent.KeyPressFun(func(_ *xgbutil.XUtil, e xevent.KeyPressEvent) {
		if p.popup != u {
			return
		}
		sym := keybind.LookupString(wm.X, 0, e.Detail)
		switch sym {
		case "Down", "j", "Right", "l":
			u.focusCtrl = (u.focusCtrl + 1) % uiTestTotalControls
			p.drawPopup(wm)
		case "Up", "k", "Left", "h":
			u.focusCtrl = (u.focusCtrl - 1 + uiTestTotalControls) % uiTestTotalControls
			p.drawPopup(wm)
		case "Tab", "ISO_Left_Tab":
			if e.State&xproto.ModMaskShift != 0 {
				u.focusCtrl = (u.focusCtrl - 1 + uiTestTotalControls) % uiTestTotalControls
			} else {
				u.focusCtrl = (u.focusCtrl + 1) % uiTestTotalControls
			}
			p.drawPopup(wm)
		case " ", "space":
			p.activateControl(wm, u.focusCtrl)
		case "r", "R":
			u.resetDefaults()
			p.drawPopup(wm)
		case "Return", "KP_Enter":
			if u.focusCtrl >= 9 {
				p.activateControl(wm, u.focusCtrl)
			} else {
				p.closePopup(wm, true)
			}
		case "Escape":
			p.closePopup(wm, true)
		}
	}).Connect(wm.X, u.window)

	p.positionPopup(wm)
	if err := u.mapAndActivate(wm, "UI component test"); err != nil {
		return err
	}
	p.drawPopup(wm)
	ok = true
	return nil
}

func (p *uiTestWindowPlugin) activateControl(wm *PapyrWM, idx int) {
	u := p.popup
	if u == nil {
		return
	}
	switch {
	case idx >= 0 && idx < 4:
		u.checks[idx] = !u.checks[idx]
		p.drawPopup(wm)
	case idx >= 4 && idx < 7:
		u.loopMode = idx - 4
		p.drawPopup(wm)
	case idx >= 7 && idx < 9:
		u.depthMode = idx - 7
		p.drawPopup(wm)
	case idx == 9: // All On
		u.checks = [4]bool{true, true, true, true}
		p.drawPopup(wm)
	case idx == 10: // Clear
		u.checks = [4]bool{}
		p.drawPopup(wm)
	case idx == 11: // Cycle Theme
		names, err := availableThemes()
		if err == nil && len(names) > 0 {
			cur := slices.Index(names, wm.decorationTheme().Name)
			next := names[(cur+1)%len(names)]
			_ = wm.selectTheme(next)
		}
		if p.popup == u {
			p.drawPopup(wm)
		}
	case idx == 12: // Exit
		p.closePopup(wm, true)
	}
}

func (p *uiTestWindowPlugin) positionPopup(wm *PapyrWM) {
	u := p.popup
	if u == nil || u.window == 0 {
		return
	}
	wantW := min(560, max(200, wm.ScreenWidth-16))
	wantH := min(max(348, 15*u.rowH), max(160, wm.ScreenHeight-16))
	x := max(0, (wm.ScreenWidth-wantW)/2)
	y := max(0, (wm.ScreenHeight-wantH)/2)
	u.configure(wm, x, y, wantW, wantH)
	u.layout = computeUITestLayout(u.width, u.height, u.rowH)
}

func (p *uiTestWindowPlugin) refreshPopup(wm *PapyrWM) {
	u := p.popup
	if u == nil || wm.xDead.Load() {
		return
	}
	p.positionPopup(wm)
	u.raise(wm)
	u.refocusIfGrabbed(wm, "UI component test")
	p.drawPopup(wm)
}

func (p *uiTestWindowPlugin) drawPopup(wm *PapyrWM) {
	u := p.popup
	if u == nil || u.window == 0 || u.gc == 0 || wm.xDead.Load() {
		return
	}
	t := wm.decorationTheme()
	pal := t.Palette
	u.drawBevelPanel(wm, "FT2 UI Component Test Bench")

	l := u.layout
	u.drawSectionCard(wm, l.cbCard, "Checkboxes (13x12)")
	u.drawSectionCard(wm, l.loopCard, "Sample Loop (Radio)")
	u.drawSectionCard(wm, l.lcdCard, "Telemetry Readout")
	u.drawSectionCard(wm, l.depthCard, "Bit Depth (Radio)")
	u.drawSectionCard(wm, l.btnCard, "")

	drawControlRow := func(ctrlIdx int, isRadio, checked bool, label string) {
		r := l.controls[ctrlIdx]
		focused := u.focusCtrl == ctrlIdx
		pressed := u.pressedCtrl == ctrlIdx && u.pressInside
		fg, bg := pal.Outline, pal.Face
		if focused {
			fg, bg = pal.TextActive, pal.TitleActive
			u.fill(wm, r.X, r.Y, r.W, r.H, bg)
			u.bevelRect(wm, r, 1, pal.Shadow, pal.Highlight)
		}
		var textX int
		if isRadio {
			ry := r.Y + max(0, (r.H-uiRadioH)/2)
			u.drawRadioButton(wm, r.X+4, ry, checked, pressed)
			textX = r.X + 4 + uiRadioW + 8
		} else {
			cy := r.Y + max(0, (r.H-uiCheckboxH)/2)
			u.drawCheckbox(wm, r.X+4, cy, checked, pressed)
			textX = r.X + 4 + uiCheckboxW + 7
		}
		tr := frameRect{textX, r.Y, max(0, r.X+r.W-textX-2), r.H}
		u.drawTextAt(wm, label, tr, textX, fg, bg)
	}

	for i := 0; i < 4; i++ {
		drawControlRow(i, false, u.checks[i], uiTestCheckboxLabels[i])
	}
	for i := 0; i < 3; i++ {
		drawControlRow(4+i, true, u.loopMode == i, uiTestLoopLabels[i])
	}
	for i := 0; i < 2; i++ {
		drawControlRow(7+i, true, u.depthMode == i, uiTestDepthLabels[i])
	}

	// Sunken FT2 Type-2 LCD telemetry wells.
	u.drawSunkenWell(wm, l.lcdWell1, pal.TitleActive)
	u.drawSunkenWell(wm, l.lcdWell2, pal.TitleActive)
	lcdLine1 := fmt.Sprintf("MASK %04X   THEME %s", u.checkMask(), strings.ToUpper(t.Name))
	lcdLine2 := fmt.Sprintf("LOOP %-8s   DEPTH %s", strings.ToUpper(uiTestLoopLabels[u.loopMode]), strings.ToUpper(uiTestDepthLabels[u.depthMode]))
	w1Inner := frameRect{l.lcdWell1.X + 2, l.lcdWell1.Y + 1, max(0, l.lcdWell1.W-4), max(0, l.lcdWell1.H-2)}
	w2Inner := frameRect{l.lcdWell2.X + 2, l.lcdWell2.Y + 1, max(0, l.lcdWell2.W-4), max(0, l.lcdWell2.H-2)}
	u.drawTextAt(wm, lcdLine1, w1Inner, w1Inner.X+6, pal.TextActive, pal.TitleActive)
	u.drawTextAt(wm, lcdLine2, w2Inner, w2Inner.X+6, pal.TextActive, pal.TitleActive)

	for i := 0; i < 4; i++ {
		ctrlIdx := 9 + i
		pressed := u.pressedCtrl == ctrlIdx && u.pressInside
		focused := u.focusCtrl == ctrlIdx
		u.drawPushButton(wm, l.controls[ctrlIdx], uiTestButtonLabels[i], pressed, focused)
	}
}

func (p *uiTestWindowPlugin) closePopup(wm *PapyrWM, restoreFocus bool) {
	u := p.popup
	if u == nil {
		return
	}
	p.popup = nil
	u.close(wm, restoreFocus)
}
