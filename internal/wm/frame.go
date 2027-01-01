package wm

import (
	"encoding/binary"
	"fmt"
	"log"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

type frameDrawState struct {
	valid       bool
	active      bool
	w, h        int
	title       string
	theme       Theme
	pressed     frameAction
	pressInside bool
	minimized   bool
}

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
	extents        frameExtents
	frameMapped    bool
	clientMapped   bool
	CanInput       bool
	WantsTakeFocus bool
	depth          byte // Frame depth/visual match the client (may be ARGB).
	visual         xproto.Visualid
	gc             xproto.Gcontext // Cached per-frame drawing GC (freed in destroyFrame)
	drawn          frameDrawState
}

func (f *Frame) needsRedraw(active bool, w, h int, t Theme) bool {
	if !f.drawn.valid {
		return true
	}
	return f.drawn.active != active ||
		f.drawn.w != w ||
		f.drawn.h != h ||
		f.drawn.title != f.Title ||
		f.drawn.theme != t ||
		f.drawn.pressed != f.Pressed ||
		f.drawn.pressInside != f.PressInside ||
		f.drawn.minimized != f.Minimized
}

func (f *Frame) markDrawn(active bool, w, h int, t Theme) {
	f.drawn = frameDrawState{
		valid:       true,
		active:      active,
		w:           w,
		h:           h,
		title:       f.Title,
		theme:       t,
		pressed:     f.Pressed,
		pressInside: f.PressInside,
		minimized:   f.Minimized,
	}
}

// ---------------------------------------------------------------------------
// Frame lifecycle
// ---------------------------------------------------------------------------

// createFrame wraps a client window with the configured decorations,
// optionally leaving the frame unmapped (e.g. when restoring onto an inactive workspace).
// Buttons are drawn directly onto the frame — no sub-windows are created.
// Button hits are detected via coordinate check in the ButtonPress handler.
func (wm *PapyrWM) createFrame(clientID xproto.Window, x, y, w, h int, attrs *xproto.GetWindowAttributesReply, initiallyMapped bool) (*Frame, error) {
	t := wm.decorationTheme()
	font, err := wm.prepareTitleFont(t)
	if err != nil {
		return nil, err
	}
	wm.titleFont = font
	frameW, frameH := t.outerSize(w, h)
	e := t.Extents

	// Query client geometry (and attributes if not already fetched by caller)
	// to match depth, visual, and colormap.
	geomCookie := xproto.GetGeometry(wm.X.Conn(), xproto.Drawable(clientID))
	var attrsCookie xproto.GetWindowAttributesCookie
	if attrs == nil {
		attrsCookie = xproto.GetWindowAttributes(wm.X.Conn(), clientID)
	}
	geom, err := geomCookie.Reply()
	if err != nil {
		return nil, err
	}
	if attrs == nil {
		attrs, err = attrsCookie.Reply()
		if err != nil {
			return nil, err
		}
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
	eventMask := uint32(xproto.EventMaskExposure |
		xproto.EventMaskSubstructureRedirect |
		xproto.EventMaskButtonPress |
		xproto.EventMaskButtonRelease |
		xproto.EventMaskPointerMotion |
		xproto.EventMaskLeaveWindow)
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

	// 3. Add to save-set so client survives WM crash/exit, then reparent and size client into frame.
	// Reparenting an already-mapped client (e.g. during adoptExistingWindows) emits a
	// synthetic UnmapNotify on the client; suppress it so the event loop doesn't unmanage it.
	if attrs.MapState != xproto.MapStateUnmapped {
		if wm.suppressUnmap == nil {
			wm.suppressUnmap = make(map[xproto.Window]int)
		}
		wm.suppressUnmap[clientID]++
	}
	_ = xproto.ChangeSaveSetChecked(wm.X.Conn(), xproto.SetModeInsert, clientID).Check()
	xproto.ReparentWindow(wm.X.Conn(), clientID, frameID, int16(e.Left), int16(e.Top))
	clientRect := t.layout(frameW, frameH, false).Client
	xwindow.New(wm.X, clientID).MoveResize(clientRect.X, clientRect.Y, clientRect.W, clientRect.H)

	var gc xproto.Gcontext
	if gcID, err := xproto.NewGcontextId(wm.X.Conn()); err == nil {
		xproto.CreateGC(wm.X.Conn(), gcID, xproto.Drawable(frameID), 0, nil)
		gc = gcID
	}

	frame := &Frame{
		FrameID:      frameID,
		ClientID:     clientID,
		Minimized:    false,
		X:            xPosition(x),
		Y:            xPosition(y),
		W:            frameW,
		H:            frameH,
		CanInput:     true,
		frameMapped:  initiallyMapped,
		clientMapped: attrs.MapState != xproto.MapStateUnmapped,
		depth:        depth,
		visual:       visual,
		gc:           gc,
	}

	// 4. Map the frame if it belongs to the active workspace (client is mapped via Relayout).
	if initiallyMapped {
		xproto.MapWindow(wm.X.Conn(), frameID)
	}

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
	if f.gc != 0 {
		xproto.FreeGC(wm.X.Conn(), f.gc)
		f.gc = 0
	}
	xproto.DestroyWindow(wm.X.Conn(), f.FrameID)
}

// resizeFrame moves and resizes the frame and repositions the client inside it.
// During horizontal camera panning, only (x, y) changes: we move the frame and
// send a synthetic ConfigureNotify without resizing the client or rewriting
// _NET_FRAME_EXTENTS at 60fps.
func (wm *PapyrWM) resizeFrame(f *Frame, x, y, w, h int) {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	t := wm.decorationTheme()
	e := t.Extents
	nx, ny := xPosition(x), xPosition(y)
	nw, nh := t.outerSize(w-e.Left-e.Right, h-e.Top-e.Bottom)

	moved := nx != f.X || ny != f.Y
	resized := nw != f.W || nh != f.H
	extentsChanged := f.extents != e
	if !moved && !resized && !extentsChanged {
		return
	}

	win := xwindow.New(wm.X, f.FrameID)
	f.X, f.Y = nx, ny
	if !resized && !extentsChanged {
		win.Move(nx, ny)
		wm.sendFrameConfigure(f)
		return
	}

	win.MoveResize(nx, ny, nw, nh)
	f.W, f.H = nw, nh
	r := t.layout(nw, nh, f.Minimized).Client
	xwindow.New(wm.X, f.ClientID).MoveResize(r.X, r.Y, r.W, r.H)
	wm.setFrameExtents(f)
	wm.sendFrameConfigure(f)
}

func (wm *PapyrWM) resizeFrameFullscreen(f *Frame, w, h int) {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	w, h = min(maxFrameSize, max(1, w)), min(maxFrameSize, max(1, h))
	if f.X == 0 && f.Y == 0 && f.W == w && f.H == h && f.extents == (frameExtents{}) && f.clientMapped {
		return
	}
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

	gc, err := xproto.NewGcontextId(wm.X.Conn())
	if err != nil {
		xproto.FreePixmap(wm.X.Conn(), stipple)
		wm.debugf("initStipple: NewGcontextId failed: %v", err)
		return
	}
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
	t := wm.decorationTheme()
	if t.Style != stylePapyr {
		wm.redrawRetroFrame(f, active)
		return
	}
	pal := t.Palette
	bs := uint16(buttonSize)
	bsI := int16(buttonSize)
	borderCol := pal.BorderInactive
	if active {
		borderCol = pal.BorderActive
	}

	fw16 := uint16(fw)
	fh16 := uint16(fh)
	stripH := uint16(max(0, fh-buttonSize*2))
	rx := int16(fw16) - bsI
	by := int16(fh16) - bsI

	drawable := xproto.Drawable(f.FrameID)
	gc := f.gc
	if gc == 0 {
		var err error
		gc, err = xproto.NewGcontextId(wm.X.Conn())
		if err != nil {
			return
		}
		xproto.CreateGC(wm.X.Conn(), gc, drawable, xproto.GcForeground, []uint32{pal.Background})
		defer xproto.FreeGC(wm.X.Conn(), gc)
	} else {
		xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground|xproto.GcFillStyle, []uint32{pal.Background, xproto.FillStyleSolid})
	}

	// Checkerboard on all four border strips in a single X11 stipple fill.
	if wm.stipplePixmap != 0 {
		xproto.ChangeGC(wm.X.Conn(), gc,
			xproto.GcForeground|xproto.GcBackground|xproto.GcFillStyle|xproto.GcStipple,
			[]uint32{pal.Background, borderCol, xproto.FillStyleOpaqueStippled, uint32(wm.stipplePixmap)})
		xproto.PolyFillRectangle(wm.X.Conn(), drawable, gc, []xproto.Rectangle{
			{X: 0, Y: 0, Width: fw16, Height: bs},      // top
			{X: 0, Y: by, Width: fw16, Height: bs},     // bottom
			{X: 0, Y: bsI, Width: bs, Height: stripH},  // left
			{X: rx, Y: bsI, Width: bs, Height: stripH}, // right
		})
	}

	// Fill button backgrounds with border colour so icons have a clean bg.
	xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground|xproto.GcFillStyle, []uint32{borderCol, xproto.FillStyleSolid})
	xproto.PolyFillRectangle(wm.X.Conn(), drawable, gc, []xproto.Rectangle{
		{X: 0, Y: 0, Width: bs, Height: bs},
		{X: rx, Y: 0, Width: bs, Height: bs},
		{X: 0, Y: by, Width: bs, Height: bs},
		{X: rx, Y: by, Width: bs, Height: bs},
	})

	// Button icons at the four corners (solid Background).
	xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground, []uint32{pal.Background})
	xproto.PolyFillRectangle(wm.X.Conn(), drawable, gc, []xproto.Rectangle{
		{X: 1, Y: 5, Width: 6, Height: 2}, // minimize dash (top-left)
	})
	xproto.PolySegment(wm.X.Conn(), drawable, gc, []xproto.Segment{
		{X1: rx + 1, Y1: 1, X2: rx + 6, Y2: 6},           // close X (top-right)
		{X1: rx + 6, Y1: 1, X2: rx + 1, Y2: 6},           // close X
		{X1: 6, Y1: by + 2, X2: 1, Y2: by + 4},           // left arrow (bottom-left)
		{X1: 1, Y1: by + 4, X2: 6, Y2: by + 6},           // left arrow
		{X1: rx + 1, Y1: by + 2, X2: rx + 6, Y2: by + 4}, // right arrow (bottom-right)
		{X1: rx + 6, Y1: by + 4, X2: rx + 1, Y2: by + 6}, // right arrow
	})
	f.markDrawn(active, fw, fh, t)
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
	e := wm.effectiveExtents(f)
	f.extents = e
	if wm.netFrameExtentsAtom == 0 {
		return
	}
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
	xevent.ConfigureRequestFun(func(_ *xgbutil.XUtil, e xevent.ConfigureRequestEvent) {
		if e.Window == f.ClientID {
			wm.sendFrameConfigure(f)
		}
	}).Connect(wm.X, f.FrameID)
	xevent.MapRequestFun(func(_ *xgbutil.XUtil, e xevent.MapRequestEvent) {
		if e.Window == f.ClientID {
			if f.Minimized {
				f.Minimized = false
				wm.Relayout()
			} else if wsIdx, _ := wm.findWorkspaceOf(f.ClientID); wsIdx == wm.ActiveWS {
				wm.setClientMapped(f, true)
			}
		}
	}).Connect(wm.X, f.FrameID)
}

func (wm *PapyrWM) setFrameMapped(f *Frame, mapped bool) {
	if wm.xDead.Load() || wm.X == nil || f.frameMapped == mapped {
		return
	}
	f.frameMapped = mapped
	f.drawn.valid = false
	if mapped {
		xproto.MapWindow(wm.X.Conn(), f.FrameID)
	} else {
		// Unmapping the parent frame does not emit UnmapNotify for f.ClientID.
		xproto.UnmapWindow(wm.X.Conn(), f.FrameID)
	}
}

func (wm *PapyrWM) setClientMapped(f *Frame, mapped bool) {
	if wm.xDead.Load() || wm.X == nil || f.clientMapped == mapped {
		return
	}
	f.clientMapped = mapped
	if mapped {
		xproto.MapWindow(wm.X.Conn(), f.ClientID)
	} else {
		if wm.suppressUnmap == nil {
			wm.suppressUnmap = make(map[xproto.Window]int)
		}
		wm.suppressUnmap[f.ClientID]++
		xproto.UnmapWindow(wm.X.Conn(), f.ClientID)
	}
}
