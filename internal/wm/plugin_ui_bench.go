package wm

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"slices"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/xevent"
)

const pluginIDUITestWindow = "ui_test_window"

var (
	uiTestCheckboxLabels = [4]string{
		"Snap pan",
		"Bevel edge",
		"Auto-hide",
		"Scope grid",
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
	uiTestSampleNames = [4]string{
		"Synth Lead.xi",
		"Kick 909.wav",
		"Acid Saw.raw",
		"Amen Brk.smp",
	}
)

// Interactive control indices inside uiTestLayout.controls:
//
//	0..3   : 4 13x12 FT2 checkboxes
//	4..6   : 3 11x11 FT2 diamond radios (No loop, Forward, Pingpong)
//	7..8   : 2 11x11 FT2 diamond radios (8-bit, 16-bit)
//	9..12  : All On, Clear, Theme, Exit 3D pushbuttons
//	13     : Wave 3D pushbutton (cycles sample waveform 0..3)
//	14..15 : BPM [▲] / [▼] 3D arrow stepper buttons
//	16..17 : Spd [▲] / [▼] 3D arrow stepper buttons
//	18..19 : Sample scrollbar [◄] / [►] 3D arrow buttons
//	20..23 : Sample bank rows 00..03
const (
	ctrlIdxAllOn     = 9
	ctrlIdxClear     = 10
	ctrlIdxTheme     = 11
	ctrlIdxExit      = 12
	ctrlIdxWave      = 13
	ctrlIdxBPMUp     = 14
	ctrlIdxBPMDown   = 15
	ctrlIdxSpdUp     = 16
	ctrlIdxSpdDown   = 17
	ctrlIdxScrollL   = 18
	ctrlIdxScrollR   = 19
	ctrlIdxSlot0     = 20
	uiTestTotalCtrls = 24
)

type uiTestLayout struct {
	// Top tracker deck (3 edge-to-edge FRAMEWORK_TYPE1 tiles)
	topTransport frameRect
	topScopes    frameRect
	topBank      frameRect
	scopeBoxes   [4]frameRect
	bankGutter   frameRect
	bankList     frameRect

	// Center pitch-black sample waveform editor + horizontal FT2 scrollbar
	waveWell   frameRect
	waveScroll frameRect
	hScrollBar frameRect

	// Bottom sampler control deck (4 edge-to-edge FRAMEWORK_TYPE1 tiles)
	botChecks  frameRect
	botButtons frameRect
	botLoop    frameRect
	botRight   frameRect

	controls [uiTestTotalCtrls]frameRect
}

type uiTestPopup struct {
	overlaySurface
	checks      [4]bool
	loopMode    int // 0=No loop, 1=Forward, 2=Pingpong
	depthMode   int // 0=8-bit, 1=16-bit
	sampleIdx   int // 0..3
	bpm         int // 32..255
	speed       int // 1..31
	scrollPerm  int // 0..600 (permille start of 400-permille viewport)
	focusCtrl   int // 0..uiTestTotalCtrls-1
	pressedCtrl int // -1 when none
	pressInside bool
	layout      uiTestLayout
}

func newDefaultUITestPopup() *uiTestPopup {
	return &uiTestPopup{
		checks:      [4]bool{true, true, false, true},
		loopMode:    2, // Pingpong (matches ft2-clone-4.png!)
		depthMode:   1, // 16-bit (matches ft2-clone-4.png!)
		sampleIdx:   0,
		bpm:         127,
		speed:       3,
		scrollPerm:  120,
		pressedCtrl: -1,
	}
}

func (u *uiTestPopup) resetDefaults() {
	u.checks = [4]bool{true, true, false, true}
	u.loopMode = 2
	u.depthMode = 1
	u.sampleIdx = 0
	u.bpm = 127
	u.speed = 3
	u.scrollPerm = 120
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
	innerX := 2
	innerW := max(240, w-4)
	topY := 5 + rowH

	topH := max(68, min(82, (h-topY)*22/100))
	botH := max(96, min(116, (h-topY)*31/100))
	scrollH := 18
	waveH := max(48, h-topY-topH-botH-scrollH-2)
	// Adjust botY so tiles meet edge-to-edge down to h-2.
	waveY := topY + topH
	scrollY := waveY + waveH
	botY := scrollY + scrollH
	botH = max(84, h-2-botY)

	var l uiTestLayout

	// 1. Top tracker deck: Transport | 4-Ch Scopes | Sample Bank 00..03
	transW := max(136, innerW*28/100)
	scopesW := max(120, innerW*36/100)
	bankW := max(96, innerW-transW-scopesW)
	l.topTransport = frameRect{innerX, topY, transW, topH}
	l.topScopes = frameRect{innerX + transW, topY, scopesW, topH}
	l.topBank = frameRect{innerX + transW + scopesW, topY, bankW, topH}

	// BPM [▲][▼] and Spd [▲][▼] stepper buttons inside topTransport
	stepW, stepH := 17, max(14, (topH-16)/2)
	bx1 := l.topTransport.X + l.topTransport.W - 6 - 2*stepW - 2
	bx2 := bx1 + stepW + 2
	by1 := l.topTransport.Y + 5
	by2 := by1 + stepH + 4
	l.controls[ctrlIdxBPMUp] = frameRect{bx1, by1, stepW, stepH}
	l.controls[ctrlIdxBPMDown] = frameRect{bx2, by1, stepW, stepH}
	l.controls[ctrlIdxSpdUp] = frameRect{bx1, by2, stepW, stepH}
	l.controls[ctrlIdxSpdDown] = frameRect{bx2, by2, stepW, stepH}

	// 4 mini channel oscilloscope wells inside topScopes
	scPad := 3
	scAvailW := max(32, l.topScopes.W-2*scPad)
	scW := scAvailW / 4
	for i := 0; i < 4; i++ {
		sx := l.topScopes.X + scPad + i*scW
		sw := scW - 1
		if i == 3 {
			sw = max(8, l.topScopes.X+l.topScopes.W-scPad-sx)
		}
		l.scopeBoxes[i] = frameRect{sx, l.topScopes.Y + 3, max(8, sw), max(12, l.topScopes.H-6)}
	}

	// Sample bank 00..03 inside topBank
	gutW := min(26, max(18, l.topBank.W/5))
	l.bankGutter = frameRect{l.topBank.X + 2, l.topBank.Y + 2, gutW, max(16, l.topBank.H-4)}
	l.bankList = frameRect{l.bankGutter.X + gutW + 1, l.topBank.Y + 2, max(24, l.topBank.W-gutW-5), max(16, l.topBank.H-4)}
	slotH := max(12, (l.bankList.H-2)/4)
	for i := 0; i < 4; i++ {
		l.controls[ctrlIdxSlot0+i] = frameRect{
			X: l.bankList.X + 1,
			Y: l.bankList.Y + 1 + i*slotH,
			W: max(12, l.bankList.W-2),
			H: max(10, slotH),
		}
	}

	// 2. Center sample waveform display + horizontal FT2 scrollbar
	l.waveWell = frameRect{innerX, waveY, innerW, waveH}
	l.waveScroll = frameRect{innerX, scrollY, innerW, scrollH}
	l.hScrollBar = frameRect{innerX + 2, scrollY + 2, max(36, innerW-4), max(10, scrollH-4)}
	sLeft, _, sRight := hScrollParts(l.hScrollBar)
	l.controls[ctrlIdxScrollL] = sLeft
	l.controls[ctrlIdxScrollR] = sRight

	// 3. Bottom sampler deck (4 edge-to-edge FRAMEWORK_TYPE1 tiles):
	//    Tile 1: 4 Checkboxes | Tile 2: 4 Stacked Pushbuttons | Tile 3: 3 Loop Radios | Tile 4: Exit + Depth Radios + Hex Readouts
	cbW := max(116, innerW*26/100)
	btnColW := max(72, innerW*16/100)
	loopW := max(96, innerW*20/100)
	rightW := max(120, innerW-cbW-btnColW-loopW)

	l.botChecks = frameRect{innerX, botY, cbW, botH}
	l.botButtons = frameRect{l.botChecks.X + cbW, botY, btnColW, botH}
	l.botLoop = frameRect{l.botButtons.X + btnColW, botY, loopW, botH}
	l.botRight = frameRect{l.botLoop.X + loopW, botY, rightW, botH}

	cbStep := max(14, (botH-8)/4)
	for i := 0; i < 4; i++ {
		l.controls[i] = frameRect{
			X: l.botChecks.X + 4,
			Y: l.botChecks.Y + 4 + i*cbStep,
			W: max(20, l.botChecks.W-8),
			H: max(12, cbStep-1),
		}
	}

	// Stacked 3D pushbuttons: Wave (13), All On (9), Clear (10), Theme (11)
	btnStackOrder := [4]int{ctrlIdxWave, ctrlIdxAllOn, ctrlIdxClear, ctrlIdxTheme}
	bStep := max(14, (botH-8)/4)
	for i, cIdx := range btnStackOrder {
		l.controls[cIdx] = frameRect{
			X: l.botButtons.X + 4,
			Y: l.botButtons.Y + 4 + i*bStep,
			W: max(20, l.botButtons.W-8),
			H: max(13, bStep-2),
		}
	}

	// Sample Loop diamond radio group (4..6)
	loopStep := max(16, (botH-10)/3)
	for i := 0; i < 3; i++ {
		l.controls[4+i] = frameRect{
			X: l.botLoop.X + 5,
			Y: l.botLoop.Y + 6 + i*loopStep,
			W: max(20, l.botLoop.W-10),
			H: max(13, loopStep-2),
		}
	}

	// Tile 4 left column: Exit 3D pushbutton (12) on top + 8-bit (7) & 16-bit (8) diamond radios below
	leftSubW := min(76, max(54, l.botRight.W*36/100))
	exitH := max(18, (botH-12)/3)
	l.controls[ctrlIdxExit] = frameRect{
		X: l.botRight.X + 4,
		Y: l.botRight.Y + 5,
		W: leftSubW,
		H: exitH,
	}
	depthTop := l.controls[ctrlIdxExit].Y + exitH + 5
	depthStep := max(15, (l.botRight.Y+botH-4-depthTop)/2)
	for i := 0; i < 2; i++ {
		l.controls[7+i] = frameRect{
			X: l.botRight.X + 4,
			Y: depthTop + i*depthStep,
			W: leftSubW,
			H: max(13, depthStep-1),
		}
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

// sampleAmplitude synthesizes deterministic tracker waveforms in [-1, 1] for
// each sample slot so toggling Wave, 8-bit/16-bit, and scroll produces live
// visual feedback in the pitch-black sample editor display.
func sampleAmplitude(sampleIdx int, phase float64, eightBit bool) float64 {
	var v float64
	switch sampleIdx & 3 {
	case 0: // Synth Lead.xi — resonant FM envelope + harmonics (resembles ft2-clone-4.png!)
		env := math.Exp(-2.3 * phase)
		if phase < 0.08 {
			env = phase / 0.08
		}
		v = env * (0.62*math.Sin(2*math.Pi*19*phase) + 0.30*math.Sin(2*math.Pi*47*phase+0.7) + 0.18*math.Cos(2*math.Pi*83*phase))
	case 1: // Kick 909.wav — pitch-dropping punchy drum transient
		env := math.Exp(-3.4 * phase)
		v = env * math.Sin(2*math.Pi*(26*math.Pow(phase+0.02, 0.55)))
	case 2: // Acid Saw.raw — TB-303 squelchy sawtooth + resonant ripple
		saw := 2*(phase*11-math.Floor(phase*11)) - 1
		v = (0.72*saw + 0.28*math.Sin(2*math.Pi*44*phase)) * (1.0 - 0.45*phase)
	default: // Amen Brk.smp — multi-hit breakbeat transient envelope
		beat := math.Mod(phase*4, 1.0)
		env := math.Exp(-5.0 * beat)
		v = env * (0.55*math.Sin(2*math.Pi*37*phase) + 0.45*math.Cos(2*math.Pi*91*phase))
	}
	v = max(-1.0, min(1.0, v))
	if eightBit {
		// Coarse 4-level/stepped quantization so 8-bit vs 16-bit is visually unmistakable.
		v = math.Round(v*5.0) / 5.0
	}
	return v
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
					"sample":     uiTestSampleNames[p.popup.sampleIdx],
					"bpm":        p.popup.bpm,
					"speed":      p.popup.speed,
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
			u.focusCtrl = (u.focusCtrl + 1) % uiTestTotalCtrls
			p.drawPopup(wm)
		case "Up", "k", "Left", "h":
			u.focusCtrl = (u.focusCtrl - 1 + uiTestTotalCtrls) % uiTestTotalCtrls
			p.drawPopup(wm)
		case "Tab", "ISO_Left_Tab":
			if e.State&xproto.ModMaskShift != 0 {
				u.focusCtrl = (u.focusCtrl - 1 + uiTestTotalCtrls) % uiTestTotalCtrls
			} else {
				u.focusCtrl = (u.focusCtrl + 1) % uiTestTotalCtrls
			}
			p.drawPopup(wm)
		case " ", "space":
			p.activateControl(wm, u.focusCtrl)
		case "r", "R":
			u.resetDefaults()
			p.drawPopup(wm)
		case "Return", "KP_Enter":
			if u.focusCtrl >= ctrlIdxAllOn {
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
	case idx == ctrlIdxAllOn:
		u.checks = [4]bool{true, true, true, true}
		p.drawPopup(wm)
	case idx == ctrlIdxClear:
		u.checks = [4]bool{}
		p.drawPopup(wm)
	case idx == ctrlIdxTheme:
		names, err := availableThemes()
		if err == nil && len(names) > 0 {
			cur := slices.Index(names, wm.decorationTheme().Name)
			next := names[(cur+1)%len(names)]
			_ = wm.selectTheme(next)
		}
		if p.popup == u {
			p.drawPopup(wm)
		}
	case idx == ctrlIdxExit:
		p.closePopup(wm, true)
	case idx == ctrlIdxWave:
		u.sampleIdx = (u.sampleIdx + 1) % len(uiTestSampleNames)
		p.drawPopup(wm)
	case idx == ctrlIdxBPMUp:
		u.bpm = min(255, u.bpm+1)
		p.drawPopup(wm)
	case idx == ctrlIdxBPMDown:
		u.bpm = max(32, u.bpm-1)
		p.drawPopup(wm)
	case idx == ctrlIdxSpdUp:
		u.speed = min(31, u.speed+1)
		p.drawPopup(wm)
	case idx == ctrlIdxSpdDown:
		u.speed = max(1, u.speed-1)
		p.drawPopup(wm)
	case idx == ctrlIdxScrollL:
		u.scrollPerm = max(0, u.scrollPerm-80)
		p.drawPopup(wm)
	case idx == ctrlIdxScrollR:
		u.scrollPerm = min(600, u.scrollPerm+80)
		p.drawPopup(wm)
	case idx >= ctrlIdxSlot0 && idx < ctrlIdxSlot0+4:
		u.sampleIdx = idx - ctrlIdxSlot0
		p.drawPopup(wm)
	}
}

func (p *uiTestWindowPlugin) positionPopup(wm *PapyrWM) {
	u := p.popup
	if u == nil || u.window == 0 {
		return
	}
	wantW := min(600, max(240, wm.ScreenWidth-16))
	wantH := min(max(388, 17*u.rowH), max(200, wm.ScreenHeight-16))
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

func (p *uiTestWindowPlugin) drawWaveformScope(wm *PapyrWM) {
	u := p.popup
	pal := wm.decorationTheme().Palette
	well := u.layout.waveWell
	u.drawSunkenWell(wm, well, pal.TitleActive)
	ix, iy := well.X+1, well.Y+1
	iw, ih := max(1, well.W-2), max(1, well.H-2)
	midY := iy + ih/2

	// Shaded loop/selection band in the middle when Forward or Pingpong loop is active
	// (matches the shaded grey range + cyan loop pin flag in ft2-clone-4.png!).
	loopX0 := ix + iw*34/100
	loopX1 := ix + iw*68/100
	if u.loopMode > 0 && loopX1 > loopX0 {
		u.fill(wm, loopX0, iy, loopX1-loopX0, ih, pal.TitleInactive)
	}

	// Optional pixel scope grid controlled live by checkbox 3 ("Scope grid").
	if u.checks[3] && iw > 16 && ih > 16 {
		var grid []frameRect
		for gx := ix + 24; gx < ix+iw-4; gx += 24 {
			for gy := iy + 8; gy < iy+ih-4; gy += 8 {
				grid = append(grid, frameRect{gx, gy, 1, 1})
			}
		}
		u.fillRects(wm, pal.Shadow, grid...)
	}

	// 1px zero-crossing center line.
	u.fill(wm, ix, midY, iw, 1, pal.TextInactive)

	// Synthesize and batch vertical waveform bars (yellow outside selection, white inside shaded loop range, just like ft2-clone-4.png!).
	eightBit := u.depthMode == 0
	ampScale := float64(max(4, ih/2-5))
	var mainBars, loopBars []frameRect
	span := 0.62
	startPhase := float64(u.scrollPerm) / 1000.0 * (1.0 - span)
	for px := 0; px < iw; px++ {
		phase := startPhase + (float64(px)/float64(max(1, iw-1)))*span
		amp := sampleAmplitude(u.sampleIdx, phase, eightBit)
		barHalf := int(math.Round(math.Abs(amp) * ampScale))
		if barHalf < 1 {
			continue
		}
		x := ix + px
		bar := frameRect{x, midY - barHalf, 1, 2*barHalf + 1}
		if u.loopMode > 0 && x >= loopX0 && x < loopX1 {
			loopBars = append(loopBars, bar)
		} else {
			mainBars = append(mainBars, bar)
		}
	}
	u.fillRects(wm, pal.TextActive, mainBars...)
	u.fillRects(wm, pal.TextInactive, loopBars...)

	// Ice-cyan FT2 loop pins (vertical lines + top triangular pin heads) when loop is enabled.
	if u.loopMode > 0 && ih > 12 {
		u.fillRects(wm, pal.Highlight,
			frameRect{loopX0, iy, 1, ih},
			frameRect{loopX0, iy, 6, 1},
			frameRect{loopX0, iy + 1, 5, 1},
			frameRect{loopX0, iy + 2, 4, 1},
			frameRect{loopX0, iy + 3, 3, 1},
			frameRect{loopX0, iy + 4, 2, 1},
			frameRect{loopX1, iy, 1, ih},
			frameRect{loopX1 - 5, iy, 6, 1},
			frameRect{loopX1 - 4, iy + 1, 5, 1},
			frameRect{loopX1 - 3, iy + 2, 4, 1},
			frameRect{loopX1 - 2, iy + 3, 3, 1},
			frameRect{loopX1 - 1, iy + 4, 2, 1},
		)
	}
}

func (p *uiTestWindowPlugin) drawMiniScopes(wm *PapyrWM) {
	u := p.popup
	pal := wm.decorationTheme().Palette
	for ch, box := range u.layout.scopeBoxes {
		u.drawSunkenWell(wm, box, pal.TitleActive)
		ix, iy := box.X+1, box.Y+1
		iw, ih := max(1, box.W-2), max(1, box.H-2)
		midY := iy + ih/2
		var wave []frameRect
		for px := 1; px < iw-1; px++ {
			t := float64(px)/float64(max(1, iw-1)) + float64(u.scrollPerm)/1000.0
			var v float64
			switch ch {
			case 0:
				v = 0.7 * math.Sin(2*math.Pi*2.5*t)
			case 1:
				if math.Sin(2*math.Pi*3*t) >= 0 {
					v = 0.55
				} else {
					v = -0.55
				}
			case 2:
				v = 0.65 * (2*(t*2-math.Floor(t*2)) - 1)
			default:
				v = 0.5 * math.Sin(2*math.Pi*5*t) * math.Cos(2*math.Pi*1.5*t)
			}
			wy := midY - int(math.Round(v*float64(max(2, ih/3))))
			wave = append(wave, frameRect{ix + px, wy, 1, 1})
		}
		u.fillRects(wm, pal.TextActive, wave...)
		if u.font != nil && iw > 12 && ih > u.font.height() {
			num := fmt.Sprintf("%d", ch+1)
			nr := frameRect{ix + 2, iy + 1, min(14, iw-2), min(ih-2, u.font.height()+2)}
			u.drawTextAt(wm, num, nr, ix+2, pal.TextInactive, pal.TitleActive)
		}
	}
}

func (p *uiTestWindowPlugin) drawPopup(wm *PapyrWM) {
	u := p.popup
	if u == nil || u.window == 0 || u.gc == 0 || wm.xDead.Load() {
		return
	}
	t := wm.decorationTheme()
	pal := t.Palette
	hdr := fmt.Sprintf("FT2 UI Component Test   [%02X: %s]", u.sampleIdx, uiTestSampleNames[u.sampleIdx])
	u.drawBevelPanel(wm, hdr)

	l := u.layout
	isPressed := func(idx int) bool { return u.pressedCtrl == idx && u.pressInside }
	isFocused := func(idx int) bool { return u.focusCtrl == idx }

	// 1. Top tracker deck (edge-to-edge FRAMEWORK_TYPE1 tiles)
	u.drawFramework(wm, l.topTransport)
	u.drawFramework(wm, l.topScopes)
	u.drawFramework(wm, l.topBank)

	bpmUp := l.controls[ctrlIdxBPMUp]
	spdUp := l.controls[ctrlIdxSpdUp]
	lblW := max(20, bpmUp.X-l.topTransport.X-8)
	u.drawPanelTextAt(wm, fmt.Sprintf("BPM %3d", u.bpm), frameRect{l.topTransport.X + 5, bpmUp.Y, lblW, bpmUp.H}, l.topTransport.X+6)
	u.drawPanelTextAt(wm, fmt.Sprintf("Spd. %02d", u.speed), frameRect{l.topTransport.X + 5, spdUp.Y, lblW, spdUp.H}, l.topTransport.X+6)
	botInfoY := spdUp.Y + spdUp.H + 2
	if botInfoY+12 < l.topTransport.Y+l.topTransport.H {
		u.drawPanelTextAt(wm, fmt.Sprintf("Theme: %s", t.Name),
			frameRect{l.topTransport.X + 5, botInfoY, l.topTransport.W - 10, l.topTransport.Y + l.topTransport.H - botInfoY - 1},
			l.topTransport.X+6)
	}
	u.drawArrowButton(wm, l.controls[ctrlIdxBPMUp], arrowUp, isPressed(ctrlIdxBPMUp), isFocused(ctrlIdxBPMUp))
	u.drawArrowButton(wm, l.controls[ctrlIdxBPMDown], arrowDown, isPressed(ctrlIdxBPMDown), isFocused(ctrlIdxBPMDown))
	u.drawArrowButton(wm, l.controls[ctrlIdxSpdUp], arrowUp, isPressed(ctrlIdxSpdUp), isFocused(ctrlIdxSpdUp))
	u.drawArrowButton(wm, l.controls[ctrlIdxSpdDown], arrowDown, isPressed(ctrlIdxSpdDown), isFocused(ctrlIdxSpdDown))

	p.drawMiniScopes(wm)

	// Top-right sample bank 00..03
	u.drawSunkenWell(wm, l.bankGutter, pal.TitleActive)
	u.drawSunkenWell(wm, l.bankList, pal.TitleActive)
	for i := 0; i < 4; i++ {
		sr := l.controls[ctrlIdxSlot0+i]
		gr := frameRect{l.bankGutter.X + 1, sr.Y, max(0, l.bankGutter.W-2), sr.H}
		hexIdx := fmt.Sprintf("%02X", i)
		gx := gr.X + max(1, (gr.W-u.font.measure(hexIdx))/2)
		u.drawTextAt(wm, hexIdx, gr, gx, pal.TextActive, pal.TitleActive)

		bg, fg := pal.TitleActive, pal.TextInactive
		if i == u.sampleIdx {
			bg, fg = pal.ButtonFace, pal.ButtonText
			u.fill(wm, sr.X, sr.Y, sr.W, sr.H, bg)
		}
		if isFocused(ctrlIdxSlot0 + i) {
			u.strokeRect(wm, sr, 1, pal.Highlight)
		}
		u.drawTextAt(wm, uiTestSampleNames[i], frameRect{sr.X + 3, sr.Y, max(0, sr.W-6), sr.H}, sr.X+4, fg, bg)
	}

	// 2. Center pitch-black waveform display + horizontal FT2 scrollbar
	p.drawWaveformScope(wm)
	u.drawFramework(wm, l.waveScroll)
	u.drawHScrollBar(wm, l.hScrollBar, u.scrollPerm, 400, isPressed(ctrlIdxScrollL), isPressed(ctrlIdxScrollR))

	// 3. Bottom edge-to-edge FT2 sampler control deck
	u.drawFramework(wm, l.botChecks)
	u.drawFramework(wm, l.botButtons)
	u.drawFramework(wm, l.botLoop)
	u.drawFramework(wm, l.botRight)

	drawCheckOrRadio := func(ctrlIdx int, isRadio, checked bool, label string) {
		r := l.controls[ctrlIdx]
		focused := isFocused(ctrlIdx)
		pressed := isPressed(ctrlIdx)
		if focused {
			u.drawSunkenWell(wm, r, pal.TitleActive)
		}
		var textX int
		if isRadio {
			ry := r.Y + max(0, (r.H-uiRadioH)/2)
			u.drawRadioButton(wm, r.X+2, ry, checked, pressed)
			textX = r.X + 2 + uiRadioW + 5
		} else {
			cy := r.Y + max(0, (r.H-uiCheckboxH)/2)
			u.drawCheckbox(wm, r.X+2, cy, checked, pressed)
			textX = r.X + 2 + uiCheckboxW + 5
		}
		tr := frameRect{textX, r.Y, max(0, r.X+r.W-textX-1), r.H}
		if focused {
			u.drawTextAt(wm, label, tr, textX, pal.TextActive, pal.TitleActive)
		} else {
			u.drawPanelTextAt(wm, label, tr, textX)
		}
	}

	for i := 0; i < 4; i++ {
		drawCheckOrRadio(i, false, u.checks[i], uiTestCheckboxLabels[i])
	}
	for i := 0; i < 3; i++ {
		drawCheckOrRadio(4+i, true, u.loopMode == i, uiTestLoopLabels[i])
	}
	for i := 0; i < 2; i++ {
		drawCheckOrRadio(7+i, true, u.depthMode == i, uiTestDepthLabels[i])
	}

	// Stacked 3D pushbuttons + Exit button
	u.drawPushButton(wm, l.controls[ctrlIdxWave], "Wave", isPressed(ctrlIdxWave), isFocused(ctrlIdxWave))
	u.drawPushButton(wm, l.controls[ctrlIdxAllOn], "All On", isPressed(ctrlIdxAllOn), isFocused(ctrlIdxAllOn))
	u.drawPushButton(wm, l.controls[ctrlIdxClear], "Clear", isPressed(ctrlIdxClear), isFocused(ctrlIdxClear))
	u.drawPushButton(wm, l.controls[ctrlIdxTheme], "Theme", isPressed(ctrlIdxTheme), isFocused(ctrlIdxTheme))
	u.drawPushButton(wm, l.controls[ctrlIdxExit], "Exit", isPressed(ctrlIdxExit), isFocused(ctrlIdxExit))

	// Right sub-column of Tile 4: FT2 8-digit hex readouts (Display, Length, Repeat, Mask)
	readoutX := l.controls[ctrlIdxExit].X + l.controls[ctrlIdxExit].W + 8
	readoutW := max(0, l.botRight.X+l.botRight.W-readoutX-4)
	if readoutW > 40 {
		dispHex := 0x00004000 + u.scrollPerm*8
		lenHex := 0x00008B5A
		repHex := 0
		if u.loopMode > 0 {
			repHex = 0x00002EA0
		}
		lines := [4]string{
			fmt.Sprintf("Display %08X", dispHex),
			fmt.Sprintf("Length  %08X", lenHex),
			fmt.Sprintf("Repeat  %08X", repHex),
			fmt.Sprintf("Mask    %08X", u.checkMask()),
		}
		lineStep := max(14, (l.botRight.H-8)/4)
		for i, line := range lines {
			lr := frameRect{readoutX, l.botRight.Y + 4 + i*lineStep, readoutW, lineStep}
			u.drawPanelTextAt(wm, line, lr, readoutX)
		}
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
