package wm

import (
	"encoding/binary"
	"fmt"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
	"log"
)

// Frame wraps a client window with decorations.
// Buttons are drawn directly on the frame window — no sub-windows.
type Frame struct {
	Title          string
	Pressed        frameAction
	PressInside    bool
	FrameID        xproto.Window // The outer frame window (parent)
	ClientID       xproto.Window // The original client window (reparented child)
	Minimized      bool          // True if collapsed to narrow strip
	X              int
	Y              int
	W              int
	H              int
	ignoreUnmap    int
	clientMapped   bool
	CanInput       bool
	WantsTakeFocus bool
	depth          byte // Frame depth/visual match the client (may be ARGB).
	visual         xproto.Visualid
}

// ---------------------------------------------------------------------------
// Frame lifecycle
// ---------------------------------------------------------------------------

// createFrame wraps a client window with the configured decorations.
// Buttons are drawn directly onto the frame — no sub-windows are created.
// Button hits are detected via coordinate check in the ButtonPress handler.
func (wm *PapyrWM) createFrame(clientID xproto.Window, x, y, w, h int) (*Frame, error) {
	t := wm.decorationTheme()
	font, err := wm.prepareTitleFont(t)
	if err != nil {
		return nil, err
	}
	wm.titleFont = font
	frameW, frameH := t.outerSize(w, h)
	e := t.Extents

	// Query client geometry and attributes to match depth, visual, and colormap.
	geom, err := xproto.GetGeometry(wm.X.Conn(), xproto.Drawable(clientID)).Reply()
	if err != nil {
		return nil, err
	}
	attrs, err := xproto.GetWindowAttributes(wm.X.Conn(), clientID).Reply()
	if err != nil {
		return nil, err
	}

	depth := geom.Depth
	visual := attrs.Visual
	colormap := attrs.Colormap

	// 1. Create frame window (child of root, no X11 border — we draw our own).
	// Match the preset before the first Expose to avoid legacy-color flashes.
	frameID, err := xproto.NewWindowId(wm.X.Conn())
	if err != nil {
		return nil, err
	}
	eventMask := uint32(xproto.EventMaskExposure | xproto.EventMaskButtonPress | xproto.EventMaskButtonRelease | xproto.EventMaskPointerMotion | xproto.EventMaskLeaveWindow)
	err = xproto.CreateWindowChecked(wm.X.Conn(),
		depth, frameID, wm.X.RootWin(),
		int16(xPosition(x)), int16(xPosition(y)), uint16(frameW), uint16(frameH), 0, // borderWidth=0
		xproto.WindowClassInputOutput, visual,
		xproto.CwBackPixel|xproto.CwBorderPixel|xproto.CwEventMask|xproto.CwColormap,
		[]uint32{wm.frameBackground(false), 0, eventMask, uint32(colormap)}).Check()
	if err != nil {
		return nil, err
	}

	// 2. Remove border from client window (frame itself provides the visual border).
	xproto.ConfigureWindow(wm.X.Conn(), clientID, xproto.ConfigWindowBorderWidth, []uint32{0})

	// 3. Add to save-set so client survives WM crash/exit, then reparent client into frame.
	_ = xproto.ChangeSaveSetChecked(wm.X.Conn(), xproto.SetModeInsert, clientID).Check()
	xproto.ReparentWindow(wm.X.Conn(), clientID, frameID, int16(e.Left), int16(e.Top))

	frame := &Frame{
		FrameID:      frameID,
		ClientID:     clientID,
		Minimized:    false,
		X:            xPosition(x),
		Y:            xPosition(y),
		W:            frameW,
		H:            frameH,
		CanInput:     true,
		clientMapped: attrs.MapState != xproto.MapStateUnmapped,
		depth:        depth,
		visual:       visual,
	}

	// 4. Map the frame (client is mapped separately via Relayout).
	xproto.MapWindow(wm.X.Conn(), frameID)

	f := frame
	wm.wireFrameControls(f)
	if wm.netWMNameAtom == 0 {
		wm.internAtoms()
	}
	wm.setFrameExtents(f)
	wm.refreshTitle(f)

	// 7. Expose handler — redraw decorations when frame is exposed.
	xevent.ExposeFun(func(X *xgbutil.XUtil, e xevent.ExposeEvent) {
		if e.Count == 0 {
			wm.redrawFrame(f, wm.isFrameActive(f), f.W, f.H)
		}
	}).Connect(wm.X, frameID)

	return frame, nil
}

// destroyFrame cleans up the frame window.
func (wm *PapyrWM) destroyFrame(f *Frame) {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	if wm.pressedFrame == f {
		wm.cancelFramePress()
	}
	if wm.netFrameExtentsAtom != 0 {
		if err := xproto.DeletePropertyChecked(wm.X.Conn(), f.ClientID, wm.netFrameExtentsAtom).Check(); err != nil {
			if _, gone := err.(xproto.WindowError); !gone {
				log.Printf("Remove frame extents for 0x%x: %v", f.ClientID, err)
			}
		}
	}
	// Reparent client back to root so it survives frame destruction,
	// and remove it from the save-set since the WM is deliberately releasing it.
	xproto.ReparentWindow(wm.X.Conn(), f.ClientID, wm.X.RootWin(), 0, 0)
	_ = xproto.ChangeSaveSetChecked(wm.X.Conn(), xproto.SetModeDelete, f.ClientID).Check()
	xevent.Detach(wm.X, f.FrameID)
	xevent.Detach(wm.X, f.ClientID)
	xproto.DestroyWindow(wm.X.Conn(), f.FrameID)
}

// resizeFrame moves and resizes the frame and repositions the client inside it.
func (wm *PapyrWM) resizeFrame(f *Frame, x, y, w, h int) {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	t := wm.decorationTheme()
	w, h = t.outerSize(w-t.Extents.Left-t.Extents.Right, h-t.Extents.Top-t.Extents.Bottom)
	win := xwindow.New(wm.X, f.FrameID)
	win.MoveResize(xPosition(x), xPosition(y), w, h)
	f.X, f.Y = xPosition(x), xPosition(y)
	f.W, f.H = w, h
	r := t.layout(w, h, f.Minimized).Client
	xwindow.New(wm.X, f.ClientID).MoveResize(r.X, r.Y, r.W, r.H)
	wm.setFrameExtents(f)
	wm.sendFrameConfigure(f)
}

func (wm *PapyrWM) resizeFrameFullscreen(f *Frame, w, h int) {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	w, h = min(maxFrameSize, max(1, w)), min(maxFrameSize, max(1, h))
	win := xwindow.New(wm.X, f.FrameID)
	win.MoveResize(0, 0, w, h)
	f.X, f.Y = 0, 0
	f.W = w
	f.H = h
	clientWin := xwindow.New(wm.X, f.ClientID)
	clientWin.MoveResize(0, 0, w, h)
	wm.setClientMapped(f, true)
	wm.setFrameExtents(f)
	wm.sendFrameConfigure(f)
}

// ---------------------------------------------------------------------------
// Drawing (native X11 primitives — no CopyPlane depth mismatch)
// ---------------------------------------------------------------------------

// gcSolid creates a temporary GC with the given foreground colour.
func (wm *PapyrWM) gcSolid(drawable xproto.Window, fg uint32) xproto.Gcontext {
	gc, _ := xproto.NewGcontextId(wm.X.Conn())
	xproto.CreateGC(wm.X.Conn(), gc, xproto.Drawable(drawable),
		xproto.GcForeground, []uint32{fg})
	return gc
}

// drawMinimizeIcon draws a horizontal dash (minimize) at (cx, cy) in an 8×8 cell.
func (wm *PapyrWM) drawMinimizeIcon(drawable xproto.Window, cx, cy int16, col uint32) {
	gc := wm.gcSolid(drawable, col)
	defer xproto.FreeGC(wm.X.Conn(), gc)
	// 6×2 horizontal bar centred.
	xproto.PolyFillRectangle(wm.X.Conn(), xproto.Drawable(drawable), gc, []xproto.Rectangle{
		{X: cx + 1, Y: cy + 5, Width: 6, Height: 2},
	})
}

// drawCloseIcon draws an X mark (close) at (cx, cy) in an 8×8 cell.
func (wm *PapyrWM) drawCloseIcon(drawable xproto.Window, cx, cy int16, col uint32) {
	gc := wm.gcSolid(drawable, col)
	defer xproto.FreeGC(wm.X.Conn(), gc)
	// Two diagonal lines forming an X.
	xproto.PolySegment(wm.X.Conn(), xproto.Drawable(drawable), gc, []xproto.Segment{
		{X1: cx + 1, Y1: cy + 1, X2: cx + 6, Y2: cy + 6},
		{X1: cx + 6, Y1: cy + 1, X2: cx + 1, Y2: cy + 6},
	})
}

// drawLeftIcon draws a left-pointing arrow (◄) at (cx, cy) in an 8×8 cell.
func (wm *PapyrWM) drawLeftIcon(drawable xproto.Window, cx, cy int16, col uint32) {
	gc := wm.gcSolid(drawable, col)
	defer xproto.FreeGC(wm.X.Conn(), gc)
	xproto.PolySegment(wm.X.Conn(), xproto.Drawable(drawable), gc, []xproto.Segment{
		{X1: cx + 6, Y1: cy + 2, X2: cx + 1, Y2: cy + 4}, // top diagonal
		{X1: cx + 1, Y1: cy + 4, X2: cx + 6, Y2: cy + 6}, // bottom diagonal
	})
}

// drawRightIcon draws a right-pointing arrow (►) at (cx, cy) in an 8×8 cell.
func (wm *PapyrWM) drawRightIcon(drawable xproto.Window, cx, cy int16, col uint32) {
	gc := wm.gcSolid(drawable, col)
	defer xproto.FreeGC(wm.X.Conn(), gc)
	xproto.PolySegment(wm.X.Conn(), xproto.Drawable(drawable), gc, []xproto.Segment{
		{X1: cx + 1, Y1: cy + 2, X2: cx + 6, Y2: cy + 4}, // top diagonal
		{X1: cx + 6, Y1: cy + 4, X2: cx + 1, Y2: cy + 6}, // bottom diagonal
	})
}

// framePattern is the static checkerboard pattern: each byte is one row
// of 8 pixels (MSB left). Edit this to change the frame texture.
var framePattern = [8]byte{
	0b01000100, // row 0:  █   █
	0b00010001, // row 1:    █   █
	0b01000100, // row 2:  █   █
	0b00010001, // row 3:    █   █
	0b01000100, // row 4:  █   █
	0b00010001, // row 5:    █   █
	0b01000100, // row 6:  █   █
	0b00010001, // row 7:    █   █
}

// drawCheckerboard fills a region with the checkerboard pattern using X11 stipple fill.
// This is a single X11 call per region — a massive improvement over the old
// per-pixel rectangle approach (which generated ~60K rectangles per redraw at 60fps).
func (wm *PapyrWM) drawCheckerboard(drawable xproto.Window, x, y int16, w, h uint16, col, bg uint32) {
	if wm.stipplePixmap == 0 {
		return
	}
	gc := wm.gcSolid(drawable, col)
	defer xproto.FreeGC(wm.X.Conn(), gc)

	// Set up stipple fill: foreground=col, background=bg, stipple=pattern pixmap.
	xproto.ChangeGC(wm.X.Conn(), gc,
		xproto.GcBackground|xproto.GcStipple|xproto.GcFillStyle,
		[]uint32{bg, xproto.FillStyleOpaqueStippled, uint32(wm.stipplePixmap)})

	xproto.PolyFillRectangle(wm.X.Conn(), xproto.Drawable(drawable), gc, []xproto.Rectangle{
		{X: x, Y: y, Width: w, Height: h},
	})
}

// initStipple creates a reusable depth-1 8×8 pixmap containing the
// checkerboard pattern. It is created once at startup and reused across
// all frame redraws.
func (wm *PapyrWM) initStipple() {
	stipple, err := xproto.NewPixmapId(wm.X.Conn())
	if err != nil {
		wm.debugf("initStipple: NewPixmapId failed: %v", err)
		return
	}
	xproto.CreatePixmap(wm.X.Conn(), 1, stipple, xproto.Drawable(wm.X.RootWin()), 8, 8)

	gc, _ := xproto.NewGcontextId(wm.X.Conn())
	xproto.CreateGC(wm.X.Conn(), gc, xproto.Drawable(stipple),
		xproto.GcForeground|xproto.GcBackground, []uint32{1, 0})
	defer xproto.FreeGC(wm.X.Conn(), gc)

	// Pixmaps start undefined; initialize the unset bits before drawing the pattern.
	xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground, []uint32{0})
	xproto.PolyFillRectangle(wm.X.Conn(), xproto.Drawable(stipple), gc, []xproto.Rectangle{{Width: 8, Height: 8}})
	xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground, []uint32{1})
	// Draw the 8x8 framePattern into the stipple pixmap (bit=1 where pattern is set).
	var rects []xproto.Rectangle
	for row := 0; row < 8; row++ {
		pat := framePattern[row]
		for col := 0; col < 8; col++ {
			if (pat>>(7-col))&1 == 1 {
				rects = append(rects, xproto.Rectangle{
					X: int16(col), Y: int16(row), Width: 1, Height: 1,
				})
			}
		}
	}
	if len(rects) > 0 {
		xproto.PolyFillRectangle(wm.X.Conn(), xproto.Drawable(stipple), gc, rects)
	}
	wm.stipplePixmap = stipple
	wm.debugf("initStipple: created depth-1 8×8 stipple pixmap 0x%x", stipple)
}

// redrawFrame fills the exposed frame border strips with a checkerboard
// pattern and draws the four corner button icons using native X11 primitives.
func (wm *PapyrWM) redrawFrame(f *Frame, active bool, fw, fh int) {
	if wm.xDead.Load() || wm.X == nil || f.ClientID == wm.FullscreenWin {
		return
	}
	if wm.decorationTheme().Style != stylePapyr {
		wm.redrawRetroFrame(f, active)
		return
	}
	bs := buttonSize
	var borderCol uint32
	if active {
		borderCol = wm.BorderActive
	} else {
		borderCol = wm.BorderInactive
	}

	fw16 := uint16(fw)
	fh16 := uint16(fh)
	bsI := int16(bs)
	stripH := uint16(fh - bs*2) // height of left/right strips

	// Checkerboard on all four border strips.
	wm.drawCheckerboard(f.FrameID, 0, 0, fw16, uint16(bs), wm.BgColor, borderCol)                   // top
	wm.drawCheckerboard(f.FrameID, 0, int16(fh16)-bsI, fw16, uint16(bs), wm.BgColor, borderCol)     // bottom
	wm.drawCheckerboard(f.FrameID, 0, bsI, uint16(bs), stripH, wm.BgColor, borderCol)               // left
	wm.drawCheckerboard(f.FrameID, int16(fw16)-bsI, bsI, uint16(bs), stripH, wm.BgColor, borderCol) // right

	// Fill button backgrounds with border colour so icons have a clean bg.
	gcBg := wm.gcSolid(f.FrameID, borderCol)
	xproto.PolyFillRectangle(wm.X.Conn(), xproto.Drawable(f.FrameID), gcBg, []xproto.Rectangle{
		{X: 0, Y: 0, Width: uint16(bs), Height: uint16(bs)},
		{X: int16(fw16) - bsI, Y: 0, Width: uint16(bs), Height: uint16(bs)},
		{X: 0, Y: int16(fh16) - bsI, Width: uint16(bs), Height: uint16(bs)},
		{X: int16(fw16) - bsI, Y: int16(fh16) - bsI, Width: uint16(bs), Height: uint16(bs)},
	})
	xproto.FreeGC(wm.X.Conn(), gcBg)

	// Button icons at the four corners (solid BgColor).
	wm.drawMinimizeIcon(f.FrameID, 0, 0, wm.BgColor)
	wm.drawCloseIcon(f.FrameID, int16(fw16)-bsI, 0, wm.BgColor)
	wm.drawLeftIcon(f.FrameID, 0, int16(fh16)-bsI, wm.BgColor)
	wm.drawRightIcon(f.FrameID, int16(fw16)-bsI, int16(fh16)-bsI, wm.BgColor)
}

// toggleMinimize switches the minimization state and triggers relayout.
func (wm *PapyrWM) toggleMinimize(f *Frame) {
	f.Minimized = !f.Minimized
	wm.Relayout()
}

// frameForIndex returns the Frame associated with the window at the given ribbon index, if any.
func (wm *PapyrWM) frameForIndex(idx int) *Frame {
	if idx < 0 || idx >= len(wm.Windows) {
		return nil
	}
	return wm.Frames[wm.Windows[idx]]
}

func (wm *PapyrWM) effectiveExtents(f *Frame) frameExtents {
	if f.ClientID == wm.FullscreenWin {
		return frameExtents{}
	}
	return wm.decorationTheme().Extents
}
func (wm *PapyrWM) setFrameExtents(f *Frame) {
	if wm.netFrameExtentsAtom == 0 {
		return
	}
	e := wm.effectiveExtents(f)
	data := make([]byte, 16)
	for i, v := range []int{e.Left, e.Right, e.Top, e.Bottom} {
		binary.LittleEndian.PutUint32(data[i*4:], uint32(v))
	}
	xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, f.ClientID, wm.netFrameExtentsAtom, xproto.AtomCardinal, 32, 4, data)
}
func (wm *PapyrWM) cancelFramePress() {
	if f := wm.pressedFrame; f != nil {
		f.Pressed, f.PressInside = noAction, false
		wm.pressedFrame = nil
		if wm.X != nil && !wm.xDead.Load() {
			xproto.UngrabPointer(wm.X.Conn(), xproto.TimeCurrentTime)
		}
	}
}
func (wm *PapyrWM) performFrameAction(f *Frame, a frameAction) {
	switch a {
	case collapseAction:
		wm.toggleMinimize(f)
	case closeAction:
		wm.sendDeleteWindow(f.ClientID)
	case leftAction:
		wm.slideWindowLeft(f.ClientID)
	case rightAction:
		wm.slideWindowRight(f.ClientID)
	}
}
func (wm *PapyrWM) frameHit(f *Frame, x, y int) frameAction {
	if f.ClientID == wm.FullscreenWin || x < 0 || y < 0 || x >= f.W || y >= f.H {
		return noAction
	}
	return wm.decorationTheme().layout(f.W, f.H, f.Minimized).hit(x, y)
}
func (wm *PapyrWM) pressFrame(f *Frame, x, y int, button byte, timestamp xproto.Timestamp) error {
	if wm.IsDragging {
		return nil
	}
	a := wm.frameHit(f, x, y)
	if a == noAction {
		return nil
	}
	if wm.decorationTheme().Style == stylePapyr {
		wm.performFrameAction(f, a)
		return nil
	}
	if button != 1 {
		return nil
	}
	wm.cancelFramePress()
	r, err := xproto.GrabPointer(wm.X.Conn(), false, f.FrameID, uint16(xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion|xproto.EventMaskLeaveWindow), xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, timestamp).Reply()
	if err != nil {
		return fmt.Errorf("grab decoration pointer: %w", err)
	}
	if r.Status != xproto.GrabStatusSuccess {
		return fmt.Errorf("grab decoration pointer: status %d", r.Status)
	}
	f.Pressed, f.PressInside = a, true
	wm.pressedFrame = f
	wm.redrawFrame(f, wm.isFrameActive(f), f.W, f.H)
	return nil
}
func (wm *PapyrWM) releaseFrame(f *Frame, x, y int, button byte) {
	if button != 1 || wm.pressedFrame != f {
		return
	}
	a := f.Pressed
	inside := wm.frameHit(f, x, y) == a
	wm.cancelFramePress()
	wm.redrawFrame(f, wm.isFrameActive(f), f.W, f.H)
	if inside {
		wm.performFrameAction(f, a)
	}
}
func (wm *PapyrWM) wireFrameControls(f *Frame) {
	xevent.ButtonPressFun(func(_ *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		if err := wm.pressFrame(f, int(e.EventX), int(e.EventY), byte(e.Detail), e.Time); err != nil {
			log.Printf("Frame 0x%x: %v", f.ClientID, err)
		}
	}).Connect(wm.X, f.FrameID)
	xevent.ButtonReleaseFun(func(_ *xgbutil.XUtil, e xevent.ButtonReleaseEvent) {
		wm.releaseFrame(f, int(e.EventX), int(e.EventY), byte(e.Detail))
	}).Connect(wm.X, f.FrameID)
	xevent.MotionNotifyFun(func(_ *xgbutil.XUtil, e xevent.MotionNotifyEvent) {
		if wm.pressedFrame != f {
			return
		}
		inside := wm.frameHit(f, int(e.EventX), int(e.EventY)) == f.Pressed
		if inside != f.PressInside {
			f.PressInside = inside
			wm.redrawFrame(f, wm.isFrameActive(f), f.W, f.H)
		}
	}).Connect(wm.X, f.FrameID)
	xevent.LeaveNotifyFun(func(_ *xgbutil.XUtil, _ xevent.LeaveNotifyEvent) {
		if wm.pressedFrame == f {
			f.PressInside = false
			wm.redrawFrame(f, wm.isFrameActive(f), f.W, f.H)
		}
	}).Connect(wm.X, f.FrameID)
}

func (wm *PapyrWM) setClientMapped(f *Frame, mapped bool) {
	if f.clientMapped == mapped {
		return
	}
	f.clientMapped = mapped
	if mapped {
		xproto.MapWindow(wm.X.Conn(), f.ClientID)
	} else {
		f.ignoreUnmap++
		xproto.UnmapWindow(wm.X.Conn(), f.ClientID)
	}
}
