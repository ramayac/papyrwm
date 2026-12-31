// Package mockclient implements the solid-coloured X11 test client shared by
// cmd/papyr-mock and papyrwm's built-in --internal-test-window fallback.
package mockclient

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xprop"

	"papyrwm/internal/mockcolors"
)

// Run connects to X11, maps a test client window according to args, and blocks
// on the X11 event loop until closed via WM_DELETE_WINDOW or server disconnect.
func Run(args []string) error {
	fs := flag.NewFlagSet("papyr-mock", flag.ContinueOnError)
	nameFlag := fs.String("name", "mock", "Window name and identifier")
	colorFlag := fs.String("color", "", "Window background hex colour (RRGGBB)")
	depthFlag := fs.Int("depth", 24, "Window depth (24 or 32)")
	noDeleteFlag := fs.Bool("no-delete", false, "Do not support WM_DELETE_WINDOW")
	transientForFlag := fs.String("transient-for", "", "Name of window to be transient for")
	requestSizeFlag := fs.String("request-size", "", "Request size as WxH (e.g. 300x200)")
	fullscreenFlag := fs.Bool("fullscreen", false, "Request fullscreen after map")
	noTakeFocusFlag := fs.Bool("no-take-focus", false, "Omit WM_TAKE_FOCUS from protocols")
	inputFlag := fs.Bool("input", true, "WM_HINTS input flag")
	if err := fs.Parse(args); err != nil {
		return err
	}

	name := *nameFlag
	hexCol := *colorFlag
	if hexCol == "" {
		if c, ok := mockcolors.Lookup(name); ok {
			hexCol = c
		} else {
			hexCol = mockcolors.Fallback
		}
	}
	hexCol = strings.TrimPrefix(hexCol, "#")

	val, err := strconv.ParseUint(hexCol, 16, 32)
	if err != nil {
		val = 0x888888
	}

	X, err := xgbutil.NewConn()
	if err != nil {
		return fmt.Errorf("failed to connect to X: %w", err)
	}
	defer X.Conn().Close()

	screen := X.Screen()
	depth := byte(*depthFlag)
	visual := screen.RootVisual
	colormap := screen.DefaultColormap
	bgColor := uint32(val)

	if depth == 32 {
		found := false
		for _, d := range screen.AllowedDepths {
			if d.Depth == 32 {
				for _, v := range d.Visuals {
					visual = v.VisualId
					found = true
					break
				}
				if found {
					break
				}
			}
		}
		if found {
			bgColor = 0xff000000 | uint32(val)
			if cmapID, err := xproto.NewColormapId(X.Conn()); err == nil {
				if err := xproto.CreateColormapChecked(X.Conn(), xproto.ColormapAllocNone, cmapID, screen.Root, visual).Check(); err == nil {
					colormap = cmapID
				}
			}
		} else {
			depth = screen.RootDepth
		}
	}

	win, err := xproto.NewWindowId(X.Conn())
	if err != nil {
		return fmt.Errorf("new window id: %w", err)
	}

	initW, initH := uint16(400), uint16(300)
	if *requestSizeFlag != "" {
		var rw, rh int
		if _, err := fmt.Sscanf(*requestSizeFlag, "%dx%d", &rw, &rh); err == nil && rw > 0 && rh > 0 {
			initW = uint16(rw)
			initH = uint16(rh)
		}
	}

	eventMask := uint32(xproto.EventMaskExposure |
		xproto.EventMaskStructureNotify |
		xproto.EventMaskButtonPress |
		xproto.EventMaskKeyPress)
	mask := uint32(xproto.CwBackPixel | xproto.CwBorderPixel | xproto.CwEventMask | xproto.CwColormap)
	values := []uint32{bgColor, 0, eventMask, uint32(colormap)}

	if err := xproto.CreateWindowChecked(
		X.Conn(), depth, win, screen.Root, 0, 0, initW, initH, 0,
		xproto.WindowClassInputOutput, visual, mask, values,
	).Check(); err != nil {
		return fmt.Errorf("create window failed: %w", err)
	}

	_ = icccm.WmNameSet(X, win, name)
	_ = ewmh.WmNameSet(X, win, name)
	_ = icccm.WmClassSet(X, win, &icccm.WmClass{Instance: "papyr-mock", Class: name})
	_ = ewmh.WmPidSet(X, win, uint(os.Getpid()))

	var protos []string
	if !*noDeleteFlag {
		protos = append(protos, "WM_DELETE_WINDOW")
	}
	if !*noTakeFocusFlag {
		protos = append(protos, "WM_TAKE_FOCUS")
	}
	if len(protos) > 0 {
		_ = icccm.WmProtocolsSet(X, win, protos)
	}

	inputVal := uint(1)
	if !*inputFlag {
		inputVal = 0
	}
	_ = icccm.WmHintsSet(X, win, &icccm.Hints{
		Flags: icccm.HintInput,
		Input: inputVal,
	})

	if *transientForFlag != "" {
		if tree, err := xproto.QueryTree(X.Conn(), screen.Root).Reply(); err == nil {
			for _, child := range tree.Children {
				if cName, _ := icccm.WmNameGet(X, child); cName == *transientForFlag {
					_ = icccm.WmTransientForSet(X, win, child)
					break
				}
				if cls, _ := icccm.WmClassGet(X, child); cls != nil &&
					(cls.Class == *transientForFlag || cls.Instance == *transientForFlag) {
					_ = icccm.WmTransientForSet(X, win, child)
					break
				}
			}
		}
	}

	fontID, _ := xproto.NewFontId(X.Conn())
	fontLoaded := false
	if err := xproto.OpenFontChecked(X.Conn(), fontID, uint16(len("fixed")), "fixed").Check(); err == nil {
		fontLoaded = true
	}

	textColor := uint32(0x000000)
	r := (val >> 16) & 0xff
	g := (val >> 8) & 0xff
	b := val & 0xff
	if (r*299+g*587+b*114)/1000 < 128 {
		textColor = 0xffffff
	}
	if depth == 32 {
		textColor = 0xff000000 | textColor
	}

	gcBg, _ := xproto.NewGcontextId(X.Conn())
	_ = xproto.CreateGCChecked(X.Conn(), gcBg, xproto.Drawable(win), xproto.GcForeground, []uint32{bgColor}).Check()

	var gcText xproto.Gcontext
	if fontLoaded {
		gcText, _ = xproto.NewGcontextId(X.Conn())
		_ = xproto.CreateGCChecked(X.Conn(), gcText, xproto.Drawable(win),
			xproto.GcForeground|xproto.GcBackground|xproto.GcFont,
			[]uint32{textColor, bgColor, uint32(fontID)}).Check()
	}

	curW, curH := int(initW), int(initH)
	draw := func() {
		if curW <= 0 || curH <= 0 {
			return
		}
		_ = xproto.PolyFillRectangleChecked(X.Conn(), xproto.Drawable(win), gcBg, []xproto.Rectangle{
			{X: 0, Y: 0, Width: uint16(curW), Height: uint16(curH)},
		}).Check()

		if fontLoaded {
			sizeStr := fmt.Sprintf("%dx%d", curW, curH)
			charW := 8
			lineH := 16
			nameX := max(4, (curW-len(name)*charW)/2)
			nameY := max(lineH, (curH/2)-lineH/2)
			_ = xproto.ImageText8Checked(X.Conn(), byte(min(255, len(name))), xproto.Drawable(win), gcText, int16(nameX), int16(nameY), name[:min(255, len(name))]).Check()

			sizeX := max(4, (curW-len(sizeStr)*charW)/2)
			sizeY := nameY + lineH + 4
			_ = xproto.ImageText8Checked(X.Conn(), byte(len(sizeStr)), xproto.Drawable(win), gcText, int16(sizeX), int16(sizeY), sizeStr).Check()
		}
	}

	wmProtocolsAtom, _ := xprop.Atm(X, "WM_PROTOCOLS")
	wmDeleteAtom, _ := xprop.Atm(X, "WM_DELETE_WINDOW")
	wmTakeFocusAtom, _ := xprop.Atm(X, "WM_TAKE_FOCUS")

	xevent.ConfigureNotifyFun(func(_ *xgbutil.XUtil, ev xevent.ConfigureNotifyEvent) {
		curW = int(ev.Width)
		curH = int(ev.Height)
		draw()
	}).Connect(X, win)
	xevent.ExposeFun(func(_ *xgbutil.XUtil, ev xevent.ExposeEvent) {
		if ev.Count == 0 {
			draw()
		}
	}).Connect(X, win)
	xevent.ClientMessageFun(func(_ *xgbutil.XUtil, ev xevent.ClientMessageEvent) {
		if ev.Type == wmProtocolsAtom && len(ev.Data.Data32) > 0 {
			protoAtom := xproto.Atom(ev.Data.Data32[0])
			if protoAtom == wmDeleteAtom {
				xevent.Quit(X)
				return
			}
			if protoAtom == wmTakeFocusAtom {
				ts := xproto.Timestamp(ev.Data.Data32[1])
				_ = xproto.SetInputFocusChecked(X.Conn(), xproto.InputFocusPointerRoot, win, ts).Check()
			}
		}
	}).Connect(X, win)

	_ = xproto.MapWindowChecked(X.Conn(), win).Check()

	if *fullscreenFlag {
		go func() {
			time.Sleep(100 * time.Millisecond)
			_ = ewmh.WmStateReq(X, win, ewmh.StateAdd, "_NET_WM_STATE_FULLSCREEN")
		}()
	}
	if *requestSizeFlag != "" {
		var rw, rh int
		if _, err := fmt.Sscanf(*requestSizeFlag, "%dx%d", &rw, &rh); err == nil && rw > 0 && rh > 0 {
			go func() {
				time.Sleep(50 * time.Millisecond)
				_ = xproto.ConfigureWindowChecked(X.Conn(), win,
					xproto.ConfigWindowWidth|xproto.ConfigWindowHeight,
					[]uint32{uint32(rw), uint32(rh)}).Check()
			}()
		}
	}

	xevent.Main(X)
	return nil
}
