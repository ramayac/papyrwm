package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/mousebind"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"

	"papyrwm/anim"
)

// Version information injected at build time via -ldflags.
var (
	Version   = "dev"
	Commit    = "unknown"
	BuildTime = "unknown"
)

// ---------------------------------------------------------------------------
// Window manager
// ---------------------------------------------------------------------------

// PapyrWM is the core window manager state.
type PapyrWM struct {
	X                      *xgbutil.XUtil
	Cfg                    Config
	Windows                []xproto.Window
	FocusIdx               int
	ScreenWidth            int
	ScreenHeight           int
	WinWidth               int
	widthRatioIdx          int // default index into defaultWidthRatios (0=25%, 1=33%, 2=50%, 3=75%)
	winWidthRatioIdx       map[xproto.Window]int
	pendingRestoredWindows []SavedWindow
	eventHooksAttached     map[xproto.Window]bool
	Frames                 map[xproto.Window]*Frame        // clientID -> Frame
	frameToClient          map[xproto.Window]xproto.Window // frameID -> clientID

	// Fullscreen state.
	FullscreenWin xproto.Window // window currently in fullscreen (0 if none)

	// Stipple pixmap for checkerboard pattern (created once at startup).
	stipplePixmap xproto.Pixmap

	// Parsed colours (populated from Cfg on startup).
	BgColor        uint32
	BorderActive   uint32
	BorderInactive uint32

	// Drag state — only accessed from the main event-loop goroutine.
	IsDragging bool
	DragStartX int
	DragWinIdx int

	// Spawn function hook for testing/mocking.
	Spawn func(name string, args ...string) error

	// Camera animation
	animating   bool
	animCameraX float64
	animMu      sync.Mutex
	animGen     int

	// Cached atoms for ICCCM/EWMH protocols.
	wmProtocolsAtom          xproto.Atom
	wmDeleteWindowAtom       xproto.Atom
	wmTakeFocusAtom          xproto.Atom
	wmStateAtom              xproto.Atom
	netWMStateAtom           xproto.Atom
	netWMStateFullscreenAtom xproto.Atom
	netFrameExtentsAtom      xproto.Atom
	netDesktopViewportAtom   xproto.Atom
	netWorkareaAtom          xproto.Atom
	netDesktopGeometryAtom   xproto.Atom
	netCurrentDesktopAtom    xproto.Atom
	netNumberOfDesktopsAtom  xproto.Atom
	animTickAtom             xproto.Atom

	// Connection health — set atomically when the X server disconnects.
	// All X-dependent functions check this before making protocol calls.
	xDead atomic.Bool

	// Debug logging — if enabled via --debug, all WM actions are written
	// to ~/.config/papyrwm/debug.log with microsecond timestamps.
	debugFile *os.File
	debugMu   sync.Mutex
}

// debugf writes a timestamped message to the debug log if debug mode is
// enabled. Thread-safe — can be called from any goroutine.
func (wm *PapyrWM) debugf(format string, args ...interface{}) {
	if wm.debugFile == nil {
		return
	}
	wm.debugMu.Lock()
	defer wm.debugMu.Unlock()
	msg := fmt.Sprintf(format, args...)
	now := time.Now().Format("15:04:05.000000")
	fmt.Fprintf(wm.debugFile, "%s  %s\n", now, msg)
	wm.debugFile.Sync() // ensure writes hit disk (debugging crashes)
}

func main() {
	var wm *PapyrWM
	defer func() {
		if r := recover(); r != nil {
			log.Printf("FATAL PANIC: %v\n%s", r, debug.Stack())
			if wm != nil {
				wm.debugf("FATAL PANIC: %v\n%s", r, debug.Stack())
			}
		}
	}()

	debugFlag := flag.Bool("debug", false, "Log all WM actions to ~/.config/papyrwm/debug.log")
	versionFlag := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *versionFlag {
		fmt.Printf("PapyrWM %s (commit %s, built %s)\n", Version, Commit, BuildTime)
		os.Exit(0)
	}

	X, err := xgbutil.NewConn()
	if err != nil {
		log.Fatal(err)
	}
	defer X.Conn().Close()

	// Asynchronous X11 error handler — intercepts X errors without crashing or logging to stderr.
	xevent.ErrorHandlerSet(X, func(err xgb.Error) {
		if err == nil {
			return
		}
		if wm != nil {
			wm.debugf("X11 Error (asynchronous): %v", err)
		}
	})

	keybind.Initialize(X)
	mousebind.Initialize(X)

	cfg := loadConfig()

	bg, err := parseHexColour(cfg.Colors.Background)
	if err != nil {
		log.Fatalf("Invalid config colours.background: %s", cfg.Colors.Background)
	}
	ba, err := parseHexColour(cfg.Colors.BorderActive)
	if err != nil {
		log.Fatalf("Invalid config colours.border_active: %s", cfg.Colors.BorderActive)
	}
	bi, err := parseHexColour(cfg.Colors.BorderInactive)
	if err != nil {
		log.Fatalf("Invalid config colours.border_inactive: %s", cfg.Colors.BorderInactive)
	}

	wm = &PapyrWM{
		X:                X,
		Cfg:              cfg,
		ScreenWidth:      int(X.Setup().Roots[0].WidthInPixels),
		ScreenHeight:     int(X.Setup().Roots[0].HeightInPixels),
		BgColor:          bg,
		BorderActive:     ba,
		BorderInactive:   bi,
		widthRatioIdx:    defaultWidthRatioIdx, // start at 50%
		winWidthRatioIdx: make(map[xproto.Window]int),
		Frames:           make(map[xproto.Window]*Frame),
		frameToClient:    make(map[xproto.Window]xproto.Window),
	}
	wm.WinWidth = wm.computeWinWidth()

	// Open debug log if --debug was passed.
	if *debugFlag {
		debugPath := filepath.Join(configDir(), "debug.log")
		f, err := os.OpenFile(debugPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			log.Printf("WARNING: Cannot open debug log %s: %v", debugPath, err)
		} else {
			wm.debugFile = f
			defer func() {
				wm.debugf("=== Session end ===\n")
				f.Close()
			}()
			wm.debugf("=== Session start ===")
			wm.debugf("Screen: %dx%d  Gap: %d  Border: %d",
				wm.ScreenWidth, wm.ScreenHeight, wm.Cfg.Gap, wm.Cfg.BorderWidth)
			wm.debugf("Debug log: %s", debugPath)
		}
	}

	// Intern standard ICCCM/EWMH atoms.
	wm.wmProtocolsAtom = internAtom(X, "WM_PROTOCOLS")
	wm.wmDeleteWindowAtom = internAtom(X, "WM_DELETE_WINDOW")
	wm.wmTakeFocusAtom = internAtom(X, "WM_TAKE_FOCUS")
	wm.wmStateAtom = internAtom(X, "WM_STATE")
	wm.netWMStateAtom = internAtom(X, "_NET_WM_STATE")
	wm.netWMStateFullscreenAtom = internAtom(X, "_NET_WM_STATE_FULLSCREEN")
	wm.netFrameExtentsAtom = internAtom(X, "_NET_FRAME_EXTENTS")
	wm.netDesktopViewportAtom = internAtom(X, "_NET_DESKTOP_VIEWPORT")
	wm.netWorkareaAtom = internAtom(X, "_NET_WORKAREA")
	wm.netDesktopGeometryAtom = internAtom(X, "_NET_DESKTOP_GEOMETRY")
	wm.netCurrentDesktopAtom = internAtom(X, "_NET_CURRENT_DESKTOP")
	wm.netNumberOfDesktopsAtom = internAtom(X, "_NET_NUMBER_OF_DESKTOPS")
	wm.animTickAtom = internAtom(X, "PAPYRWM_ANIM_TICK")

	// Set EWMH supported atoms and window manager name.
	_ = ewmh.SupportedSet(X, []string{
		"_NET_SUPPORTED",
		"_NET_ACTIVE_WINDOW",
		"_NET_CLIENT_LIST",
		"_NET_WM_NAME",
		"_NET_WM_STATE",
		"_NET_WM_STATE_FULLSCREEN",
		"_NET_FRAME_EXTENTS",
		"_NET_DESKTOP_VIEWPORT",
		"_NET_WORKAREA",
		"_NET_DESKTOP_GEOMETRY",
		"_NET_CURRENT_DESKTOP",
		"_NET_NUMBER_OF_DESKTOPS",
	})
	_ = ewmh.WmNameSet(X, X.RootWin(), "PapyrWM")

	// Set basic desktop properties.
	_ = xproto.ChangeProperty(X.Conn(), xproto.PropModeReplace, X.RootWin(),
		wm.netNumberOfDesktopsAtom, xproto.AtomCardinal, 32, 1,
		[]byte{1, 0, 0, 0})
	_ = xproto.ChangeProperty(X.Conn(), xproto.PropModeReplace, X.RootWin(),
		wm.netCurrentDesktopAtom, xproto.AtomCardinal, 32, 1,
		[]byte{0, 0, 0, 0})

	root := xwindow.New(X, X.RootWin())

	err = root.Listen(
		xproto.EventMaskSubstructureRedirect |
			xproto.EventMaskSubstructureNotify |
			xproto.EventMaskPointerMotion |
			xproto.EventMaskButtonPress |
			xproto.EventMaskButtonRelease,
	)
	if err != nil {
		log.Fatalf("Another WM is running: %v", err)
	}

	// Listen for custom animation tick client messages on root window.
	xevent.ClientMessageFun(func(X *xgbutil.XUtil, e xevent.ClientMessageEvent) {
		if e.Type == wm.animTickAtom {
			wm.Relayout()
		}
	}).Connect(X, root.Id)

	// Listen for _NET_WM_STATE client messages (e.g. fullscreen toggle).
	xevent.ClientMessageFun(func(X *xgbutil.XUtil, e xevent.ClientMessageEvent) {
		if e.Type == wm.netWMStateAtom {
			wm.handleNetWMState(e)
		}
	}).Connect(X, root.Id)

	// Listen for RandR screen change notify events (monitor hotplug, resolution change).
	// We track resolution via root window ConfigureNotify — RandR changes trigger these.
	xevent.ConfigureNotifyFun(func(X *xgbutil.XUtil, e xevent.ConfigureNotifyEvent) {
		if e.Window == X.RootWin() {
			newW, newH := int(e.Width), int(e.Height)
			if newW > 0 && newH > 0 && (newW != wm.ScreenWidth || newH != wm.ScreenHeight) {
				wm.debugf("RandR: screen change %dx%d → %dx%d", wm.ScreenWidth, wm.ScreenHeight, newW, newH)
				wm.ScreenWidth = newW
				wm.ScreenHeight = newH
				wm.WinWidth = wm.computeWinWidth()
				wm.Relayout()
			}
		}
	}).Connect(X, root.Id)

	// -------------------------------------------------------------------
	// 1. Window Mapping / Unmapping
	// -------------------------------------------------------------------

	xevent.MapRequestFun(func(X *xgbutil.XUtil, e xevent.MapRequestEvent) {
		wm.debugf("MapRequest: window=0x%x", e.Window)
		if wm.isOverrideRedirect(e.Window) {
			wm.debugf("MapRequest: window=0x%x is override-redirect — mapping untitled", e.Window)
			xwindow.New(X, e.Window).Map()
			return
		}
		if wm.isTransient(e.Window) {
			wm.debugf("MapRequest: window=0x%x is transient/dialog — mapping floating", e.Window)
			xwindow.New(X, e.Window).Map()
			return
		}
		wm.Windows = append(wm.Windows, e.Window)
		if wm.winWidthRatioIdx == nil {
			wm.winWidthRatioIdx = make(map[xproto.Window]int)
		}
		if _, ok := wm.winWidthRatioIdx[e.Window]; !ok {
			ratioIdx := defaultWidthRatioIdx
			if len(wm.pendingRestoredWindows) > 0 {
				matchedIdx := -1
				wmClass, err := icccm.WmClassGet(X, e.Window)
				if err == nil && wmClass != nil {
					for i, p := range wm.pendingRestoredWindows {
						if strings.EqualFold(p.Class, wmClass.Class) {
							matchedIdx = i
							break
						}
					}
				}
				if matchedIdx != -1 {
					if wm.pendingRestoredWindows[matchedIdx].WidthRatioIdx != nil {
						ratioIdx = *wm.pendingRestoredWindows[matchedIdx].WidthRatioIdx
					}
					// Remove only the matched entry — never fall back to sequential pop.
					wm.pendingRestoredWindows = append(
						wm.pendingRestoredWindows[:matchedIdx],
						wm.pendingRestoredWindows[matchedIdx+1:]...)
				}
				// If no WM_CLASS match, keep default ratio and leave entry in queue
				// for a future window that does match.
			}
			wm.winWidthRatioIdx[e.Window] = ratioIdx
		}
		idx := len(wm.Windows) - 1
		frame, err := wm.createFrame(e.Window, 0, 0, wm.windowWidth(idx), wm.windowHeight())
		if err != nil {
			wm.debugf("MapRequest: createFrame failed for 0x%x, falling back: %v", e.Window, err)
			xwindow.New(X, e.Window).Map()
		} else {
			wm.Frames[e.Window] = frame
			wm.frameToClient[frame.FrameID] = e.Window
		}

		// Set WM_STATE to NormalState (ICCCM §4.1.3.1).
		if wm.wmStateAtom != 0 {
			stateData := []byte{1, 0, 0, 0, 0, 0, 0, 0} // NormalState=1, no icon window
			_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, e.Window,
				wm.wmStateAtom, wm.wmStateAtom, 32, 2, stateData)
		}

		// Ensure WM_DELETE_WINDOW is in the window's WM_PROTOCOLS.
		wm.ensureWMDeleteWindow(e.Window)

		wm.debugf("MapRequest: window=0x%x tiled at index=%d (total=%d)",
			e.Window, idx, len(wm.Windows))

		if wm.eventHooksAttached == nil {
			wm.eventHooksAttached = make(map[xproto.Window]bool)
		}
		if !wm.eventHooksAttached[e.Window] {
			wm.eventHooksAttached[e.Window] = true

			xevent.UnmapNotifyFun(func(X *xgbutil.XUtil, ev xevent.UnmapNotifyEvent) {
				wm.debugf("UnmapNotify: window=0x%x", ev.Window)
				// Clear WM_STATE (ICCCM §4.1.3.1).
				if wm.wmStateAtom != 0 {
					_ = xproto.DeleteProperty(wm.X.Conn(), ev.Window, wm.wmStateAtom)
				}
				// Clear fullscreen state if this window was fullscreen.
				if ev.Window == wm.FullscreenWin {
					wm.FullscreenWin = 0
				}
				if f, ok := wm.Frames[ev.Window]; ok {
					wm.destroyFrame(f)
					delete(wm.Frames, ev.Window)
					delete(wm.frameToClient, f.FrameID)
				}
				if wm.removeWindow(ev.Window) {
					if len(wm.Windows) > 0 {
						wm.animateTo(wm.FocusIdx)
					} else {
						wm.Relayout()
					}
				}
			}).Connect(X, e.Window)

			xevent.DestroyNotifyFun(func(X *xgbutil.XUtil, ev xevent.DestroyNotifyEvent) {
				wm.debugf("DestroyNotify: window=0x%x", ev.Window)
				// Clear fullscreen state if this window was fullscreen.
				if ev.Window == wm.FullscreenWin {
					wm.FullscreenWin = 0
				}
				if f, ok := wm.Frames[ev.Window]; ok {
					wm.destroyFrame(f)
					delete(wm.Frames, ev.Window)
					delete(wm.frameToClient, f.FrameID)
				}
				if wm.removeWindow(ev.Window) {
					if len(wm.Windows) > 0 {
						wm.animateTo(wm.FocusIdx)
					} else {
						wm.Relayout()
					}
				}
				delete(wm.eventHooksAttached, ev.Window)
			}).Connect(X, e.Window)
		}

		wm.focusAndAnimate(idx)
	}).Connect(X, root.Id)

	// -------------------------------------------------------------------
	// 2. Keybindings
	// -------------------------------------------------------------------

	// Raw key-press listener — logs every key event for debugging,
	// even those that don't match any binding.
	xevent.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("KeyPress: code=%d state=%d (raw — all keys)", e.Detail, e.State)
	}).Connect(X, root.Id)

	// Terminal
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: Terminal (%s)", cfg.Keys.Terminal)
		for _, term := range cfg.Terminals {
			if err := wm.spawn(term); err == nil {
				log.Printf("Launched terminal: %s", term)
				return
			}
			log.Printf("Terminal '%s' not available: %v", term, err)
		}
		log.Println("ERROR: No terminal found")
	}).Connect(X, root.Id, cfg.Keys.Terminal, true)

	// Runner
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: Runner (%s)", cfg.Keys.Runner)
		for _, r := range cfg.Runners {
			parts := strings.Fields(r)
			if err := wm.spawn(parts[0], parts[1:]...); err == nil {
				log.Printf("Launched runner: %s", r)
				return
			}
		}
		log.Println("No runner found — install dmenu, rofi, or wofi")
	}).Connect(X, root.Id, cfg.Keys.Runner, true)

	// Focus left / right
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: FocusLeft (%s)  focusIdx=%d/%d", cfg.Keys.FocusLeft, wm.FocusIdx, len(wm.Windows))
		wm.ScrollLeft()
	}).Connect(X, root.Id, cfg.Keys.FocusLeft, true)

	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: FocusRight (%s)  focusIdx=%d/%d", cfg.Keys.FocusRight, wm.FocusIdx, len(wm.Windows))
		wm.ScrollRight()
	}).Connect(X, root.Id, cfg.Keys.FocusRight, true)

	// Toggle wider (deprecated — kept for backward compat)
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: ToggleWider (deprecated) → CycleWidth")
		wm.CycleWidth()
	}).Connect(X, root.Id, cfg.Keys.ToggleWider, true)

	// Cycle width (PaperWM-style cyclic ratios)
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: CycleWidth (%s)  current=%.0f%%", cfg.Keys.CycleWidth, wm.currentWidthRatio()*100)
		wm.CycleWidth()
	}).Connect(X, root.Id, cfg.Keys.CycleWidth, true)

	// Save session
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: SaveSession (%s)", cfg.Keys.SaveSession)
		wm.SaveSession()
	}).Connect(X, root.Id, cfg.Keys.SaveSession, true)

	// Quit PapyrWM
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: Quit (%s)", cfg.Keys.Quit)
		wm.Quit()
	}).Connect(X, root.Id, cfg.Keys.Quit, true)

	// Clear session & close all windows
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: ClearSession (%s)", cfg.Keys.ClearSession)
		wm.ClearSession()
	}).Connect(X, root.Id, cfg.Keys.ClearSession, true)

	// Close focused window
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: CloseWindow (%s)  target=0x%x", cfg.Keys.CloseWindow,
			wm.Windows[wm.FocusIdx])
		wm.CloseFocusedWindow()
	}).Connect(X, root.Id, cfg.Keys.CloseWindow, true)

	// -------------------------------------------------------------------
	// 3. Mouse Wheel (configurable bindings)
	// -------------------------------------------------------------------

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.debugf("Mouse: ScrollRight (%s)", cfg.Mouse.ScrollRight)
		wm.ScrollRight()
	}).Connect(X, root.Id, cfg.Mouse.ScrollRight, false, true)

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.debugf("Mouse: ScrollLeft (%s)", cfg.Mouse.ScrollLeft)
		wm.ScrollLeft()
	}).Connect(X, root.Id, cfg.Mouse.ScrollLeft, false, true)

	// -------------------------------------------------------------------
	// 4. Drag-to-Reorder (configurable binding)
	// -------------------------------------------------------------------

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		clickIdx := wm.findWindowIndexAt(e.RootX)
		wm.debugf("Mouse: DragStart (%s) rootX=%d → idx=%d", cfg.Mouse.DragReorder, e.RootX, clickIdx)
		if clickIdx != -1 {
			wm.IsDragging = true
			wm.DragStartX = int(e.RootX)
			wm.DragWinIdx = clickIdx
			wm.FocusIdx = clickIdx
			wm.Relayout()
		}
	}).Connect(X, root.Id, cfg.Mouse.DragReorder, false, true)

	xevent.MotionNotifyFun(func(X *xgbutil.XUtil, e xevent.MotionNotifyEvent) {
		if !wm.IsDragging || len(wm.Windows) <= 1 {
			return
		}
		threshold := wm.stripWidth() / 2
		deltaX := int(e.RootX) - wm.DragStartX

		if deltaX > threshold && wm.DragWinIdx < len(wm.Windows)-1 {
			wm.swapWindows(wm.DragWinIdx, wm.DragWinIdx+1)
			wm.DragWinIdx++
			wm.FocusIdx = wm.DragWinIdx
			wm.DragStartX = int(e.RootX)
			wm.Relayout()
		}
		if deltaX < -threshold && wm.DragWinIdx > 0 {
			wm.swapWindows(wm.DragWinIdx, wm.DragWinIdx-1)
			wm.DragWinIdx--
			wm.FocusIdx = wm.DragWinIdx
			wm.DragStartX = int(e.RootX)
			wm.Relayout()
		}
	}).Connect(X, root.Id)

	mousebind.ButtonReleaseFun(func(X *xgbutil.XUtil, e xevent.ButtonReleaseEvent) {
		if wm.IsDragging {
			wm.debugf("Mouse: DragEnd (%s) — drag complete", cfg.Mouse.DragReorder)
		}
		wm.IsDragging = false
	}).Connect(X, root.Id, cfg.Mouse.DragReorder, false, true)

	// Safety net: clear drag state on ANY button-1 release, even if Super
	// was released first (prevents stuck pointer grab / X cursor).
	// sync=false: don't freeze the pointer — let the event through to the app.
	mousebind.ButtonReleaseFun(func(X *xgbutil.XUtil, e xevent.ButtonReleaseEvent) {
		if wm.IsDragging {
			wm.debugf("Mouse: DragEnd (safety-net bare-1)")
		}
		wm.IsDragging = false
	}).Connect(X, root.Id, "1", false, false)

	// -------------------------------------------------------------------
	// 4b. Click-to-focus (configurable binding)
	// -------------------------------------------------------------------
	// sync=true: grab synchronously and replay to ensure the app receives the click.

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		clickIdx := wm.findWindowIndexAt(e.RootX)
		if clickIdx != -1 && clickIdx != wm.FocusIdx {
			wm.debugf("Mouse: ClickToFocus (%s) rootX=%d  %d→%d", cfg.Mouse.ClickToFocus, e.RootX, wm.FocusIdx, clickIdx)
			wm.focusAndAnimate(clickIdx)
		}
		xproto.AllowEvents(X.Conn(), xproto.AllowReplayPointer, 0)
	}).Connect(X, root.Id, cfg.Mouse.ClickToFocus, true, true)

	// -------------------------------------------------------------------
	// 4b. Background scroll
	// -------------------------------------------------------------------

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.debugf("Mouse: ScrollRight (bare-5)")
		wm.ScrollRight()
	}).Connect(X, root.Id, "5", false, true)

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.debugf("Mouse: ScrollLeft (bare-4)")
		wm.ScrollLeft()
	}).Connect(X, root.Id, "4", false, true)

	// -------------------------------------------------------------------
	// 5. Startup
	// -------------------------------------------------------------------

	wm.initStipple()
	wm.setupRootBackground()
	wm.debugf("Startup: loading session")
	wm.LoadSession()
	wm.debugf("Startup: running autostart")
	wm.runAutostart()

	log.Println("PapyrWM running...")
	wm.debugf("Event loop: entering xevent.Main (blocking)")
	xevent.Main(X)

	// X connection died (server shutdown, Xephyr killed, etc.).
	// Signal all goroutines to stop making X calls.
	wm.xDead.Store(true)
	wm.debugf("Event loop: xevent.Main returned — X connection closed")
	log.Println("X connection closed — shutting down.")
}

// ---------------------------------------------------------------------------
// Navigation
// ---------------------------------------------------------------------------

func (wm *PapyrWM) ScrollRight() {
	if wm.FocusIdx < len(wm.Windows)-1 {
		wm.debugf("ScrollRight: %d→%d (of %d windows)", wm.FocusIdx, wm.FocusIdx+1, len(wm.Windows))
		wm.FocusIdx++
		wm.animateTo(wm.FocusIdx)
	} else {
		wm.debugf("ScrollRight: at right edge (idx=%d, total=%d)", wm.FocusIdx, len(wm.Windows))
	}
}

func (wm *PapyrWM) ScrollLeft() {
	if wm.FocusIdx > 0 {
		wm.debugf("ScrollLeft: %d→%d (of %d windows)", wm.FocusIdx, wm.FocusIdx-1, len(wm.Windows))
		wm.FocusIdx--
		wm.animateTo(wm.FocusIdx)
	} else {
		wm.debugf("ScrollLeft: at left edge (idx=%d, total=%d)", wm.FocusIdx, len(wm.Windows))
	}
}

func (wm *PapyrWM) focusAndAnimate(idx int) {
	if idx < 0 || idx >= len(wm.Windows) {
		return
	}
	wm.FocusIdx = idx
	wm.animateTo(idx)
}

func (wm *PapyrWM) postAnimTick() {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	cm, err := xevent.NewClientMessage(32, wm.X.RootWin(), wm.animTickAtom, 0)
	if err == nil {
		_ = xproto.SendEvent(wm.X.Conn(), false, wm.X.RootWin(), xproto.EventMaskSubstructureRedirect, string(cm.Bytes()))
	}
}

func (wm *PapyrWM) animateTo(targetIdx int) {
	wm.debugf("animateTo: target=%d  windows=%d  xDead=%v", targetIdx, len(wm.Windows), wm.xDead.Load())
	if wm.xDead.Load() || len(wm.Windows) == 0 {
		wm.debugf("animateTo: skipping (xDead or no windows)")
		wm.Relayout()
		return
	}
	if wm.X == nil {
		wm.Relayout()
		return
	}

	targetCam := float64(wm.ribbonX(targetIdx) - (wm.ScreenWidth/2 - wm.windowStripWidth(targetIdx)/2))

	wm.animMu.Lock()
	currentCam := float64(wm.cameraXLocked())
	gen := wm.animGen + 1
	wm.animGen = gen
	wm.animating = true
	wm.animCameraX = currentCam
	wm.animMu.Unlock()

	// Perform a synchronous relayout immediately on the main event thread
	// to ensure newly mapped or focused windows are placed correctly in space
	// right from the start of the camera pan sequence.
	wm.Relayout()

	go func(gen int) {
		animMs := wm.Cfg.AnimationDurationMs
		if animMs < 0 {
			animMs = 0
		}
		tw := anim.New(currentCam, targetCam, time.Duration(animMs)*time.Millisecond, anim.EaseOutCubic)
		for range tw.C {
			if wm.xDead.Load() {
				return
			}
			wm.animMu.Lock()
			if wm.animGen != gen {
				wm.animMu.Unlock()
				return
			}
			wm.animCameraX = tw.Value()
			wm.animMu.Unlock()
			wm.postAnimTick()
		}
		if wm.xDead.Load() {
			return
		}
		wm.animMu.Lock()
		if wm.animGen == gen {
			wm.animating = false
		}
		wm.animMu.Unlock()
		wm.postAnimTick()
	}(gen)
}

func (wm *PapyrWM) swapWindows(i, j int) {
	wm.Windows[i], wm.Windows[j] = wm.Windows[j], wm.Windows[i]
}

// slideWindowLeft moves the window with the given client ID one position
// to the left in the ribbon (swaps with the previous window).
func (wm *PapyrWM) slideWindowLeft(clientID xproto.Window) {
	for i, w := range wm.Windows {
		if w == clientID && i > 0 {
			wm.swapWindows(i, i-1)
			wm.FocusIdx = i - 1
			wm.animateTo(wm.FocusIdx)
			return
		}
	}
}

// slideWindowRight moves the window with the given client ID one position
// to the right in the ribbon (swaps with the next window).
func (wm *PapyrWM) slideWindowRight(clientID xproto.Window) {
	for i, w := range wm.Windows {
		if w == clientID && i < len(wm.Windows)-1 {
			wm.swapWindows(i, i+1)
			wm.FocusIdx = i + 1
			wm.animateTo(wm.FocusIdx)
			return
		}
	}
}

// ---------------------------------------------------------------------------
// Window lifecycle helpers
// ---------------------------------------------------------------------------

// isTransient returns true if the window has a WM_TRANSIENT_FOR property
// set, indicating it is a dialog or popup window that should float.
func (wm *PapyrWM) isTransient(winID xproto.Window) bool {
	if wm.X == nil {
		return false
	}
	prop, err := icccm.WmTransientForGet(wm.X, winID)
	return err == nil && prop != 0
}

// isOverrideRedirect returns true if the window has the override-redirect
// flag set (used by dmenu, rofi, tooltips, and other floating/popup windows
// that should not be tiled).
func (wm *PapyrWM) isOverrideRedirect(winID xproto.Window) bool {
	attrs, err := xproto.GetWindowAttributes(wm.X.Conn(), winID).Reply()
	if err != nil {
		wm.debugf("isOverrideRedirect: GetWindowAttributes failed for 0x%x: %v", winID, err)
		return false
	}
	if attrs.OverrideRedirect {
		wm.debugf("isOverrideRedirect: 0x%x IS override-redirect (class=%d)", winID, attrs.Class)
	}
	return attrs.OverrideRedirect
}

// CloseFocusedWindow sends a WM_DELETE_WINDOW request to the currently
// focused window, asking it to close gracefully.
func (wm *PapyrWM) CloseFocusedWindow() {
	if wm.FocusIdx < 0 || wm.FocusIdx >= len(wm.Windows) {
		wm.debugf("CloseFocusedWindow: no window focused (idx=%d, total=%d)", wm.FocusIdx, len(wm.Windows))
		return
	}
	winID := wm.Windows[wm.FocusIdx]
	wm.debugf("CloseFocusedWindow: window=0x%x", winID)
	wm.sendDeleteWindow(winID)
}

// sendDeleteWindow sends WM_DELETE_WINDOW to a single window.
func (wm *PapyrWM) sendDeleteWindow(winID xproto.Window) {
	wm.debugf("sendDeleteWindow: window=0x%x", winID)
	// Check if the window supports WM_DELETE_WINDOW.
	cookie := xproto.GetProperty(wm.X.Conn(), false, winID,
		wm.wmProtocolsAtom, xproto.AtomAtom, 0, 1024)
	reply, err := cookie.Reply()
	if err == nil && reply != nil && reply.Format == 32 {
		// Decode atoms from raw bytes (4 bytes per atom).
		for i := 0; i+4 <= len(reply.Value); i += 4 {
			atom := xproto.Atom(xgb.Get32(reply.Value[i:]))
			if atom == wm.wmDeleteWindowAtom {
				cm, err := xevent.NewClientMessage(32, winID, wm.wmProtocolsAtom, int(wm.wmDeleteWindowAtom))
				if err == nil {
					xproto.SendEvent(wm.X.Conn(), false, winID,
						xproto.EventMaskNoEvent, string(cm.Bytes()))
					wm.debugf("sendDeleteWindow: sent WM_DELETE_WINDOW to 0x%x", winID)
					log.Printf("Sent WM_DELETE_WINDOW to window %d", winID)
					return
				}
			}
		}
	}
	// Fallback: kill the client forcefully.
	wm.debugf("sendDeleteWindow: 0x%x lacks WM_DELETE_WINDOW — KillClient", winID)
	log.Printf("Window %d does not support WM_DELETE_WINDOW — killing client", winID)
	xproto.KillClient(wm.X.Conn(), uint32(winID))
}

// handleNetWMState processes _NET_WM_STATE client messages (e.g. fullscreen toggle).
func (wm *PapyrWM) handleNetWMState(e xevent.ClientMessageEvent) {
	action := int(e.Data.Data32[0])
	atom1 := xproto.Atom(e.Data.Data32[1])
	atom2 := xproto.Atom(e.Data.Data32[2])
	// source := int(e.Data.Data32[3]) // unused — reserved for future use

	if atom1 != wm.netWMStateFullscreenAtom && atom2 != wm.netWMStateFullscreenAtom {
		return
	}

	toggleWin := e.Window

	switch {
	case action == 1: // _NET_WM_STATE_ADD
		wm.setFullscreen(toggleWin, true)
	case action == 0: // _NET_WM_STATE_REMOVE
		wm.setFullscreen(toggleWin, false)
	case action == 2: // _NET_WM_STATE_TOGGLE
		wm.setFullscreen(toggleWin, toggleWin != wm.FullscreenWin)
	}
}

// setFullscreen toggles fullscreen state for a window.
func (wm *PapyrWM) setFullscreen(winID xproto.Window, enable bool) {
	if enable && wm.FullscreenWin == 0 {
		wm.debugf("Fullscreen: enabling on 0x%x", winID)
		wm.FullscreenWin = winID
		// Hide all other windows.
		for _, w := range wm.Windows {
			if w != winID {
				if f, ok := wm.Frames[w]; ok {
					xproto.UnmapWindow(wm.X.Conn(), f.FrameID)
				} else {
					xproto.UnmapWindow(wm.X.Conn(), w)
				}
			}
		}
		wm.Relayout()
	} else if !enable && wm.FullscreenWin == winID {
		wm.debugf("Fullscreen: disabling on 0x%x", winID)
		wm.FullscreenWin = 0
		// Remap all other windows.
		for _, w := range wm.Windows {
			if w != winID {
				if f, ok := wm.Frames[w]; ok {
					xproto.MapWindow(wm.X.Conn(), f.FrameID)
				}
			}
		}
		wm.Relayout()
	}
}

// ensureWMDeleteWindow adds WM_DELETE_WINDOW to the window's WM_PROTOCOLS
// if it isn't already present, so the WM can gracefully close the client.
func (wm *PapyrWM) ensureWMDeleteWindow(winID xproto.Window) {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	cookie := xproto.GetProperty(wm.X.Conn(), false, winID,
		wm.wmProtocolsAtom, xproto.AtomAtom, 0, 1024)
	reply, err := cookie.Reply()
	if err != nil || reply == nil || reply.Format != 32 {
		// No protocols set — set WM_DELETE_WINDOW.
		wm.debugf("ensureWMDeleteWindow: 0x%x has no WM_PROTOCOLS — adding WM_DELETE_WINDOW", winID)
		_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, winID,
			wm.wmProtocolsAtom, xproto.AtomAtom, 32, 1,
			[]byte{
				byte(wm.wmDeleteWindowAtom), byte(wm.wmDeleteWindowAtom >> 8),
				byte(wm.wmDeleteWindowAtom >> 16), byte(wm.wmDeleteWindowAtom >> 24),
			})
		return
	}
	// Check if WM_DELETE_WINDOW is already present.
	for i := 0; i+4 <= len(reply.Value); i += 4 {
		if xproto.Atom(xgb.Get32(reply.Value[i:])) == wm.wmDeleteWindowAtom {
			return // already present
		}
	}
	// Append WM_DELETE_WINDOW to existing protocols.
	wm.debugf("ensureWMDeleteWindow: 0x%x missing WM_DELETE_WINDOW — appending", winID)
	newData := append(reply.Value,
		byte(wm.wmDeleteWindowAtom), byte(wm.wmDeleteWindowAtom>>8),
		byte(wm.wmDeleteWindowAtom>>16), byte(wm.wmDeleteWindowAtom>>24))
	_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, winID,
		wm.wmProtocolsAtom, xproto.AtomAtom, 32, uint32(len(newData)/4), newData)
}

// Quit saves the current session, closes all managed windows gracefully
// with a timeout, and exits PapyrWM cleanly.
func (wm *PapyrWM) Quit() {
	wm.debugf("Quit: saving session then shutting down")
	// Clear fullscreen state first so all windows are remapped before close.
	if wm.FullscreenWin != 0 {
		wm.setFullscreen(wm.FullscreenWin, false)
	}
	wm.SaveSession()
	log.Println("Quitting PapyrWM…")

	// Close all managed windows gracefully first.
	wm.debugf("Quit: closing %d windows", len(wm.Windows))
	for _, winID := range wm.Windows {
		wm.sendDeleteWindow(winID)
	}

	// Wait up to 2 seconds for windows to close gracefully.
	wm.debugf("Quit: waiting for windows to close (2s timeout)")
	time.Sleep(2 * time.Second)

	wm.Windows = nil
	wm.FocusIdx = 0

	// Mark connection dead so all goroutines stop making X calls.
	wm.xDead.Store(true)

	// Attempt to kill the X server. This will destroy the Xephyr window
	// (or end the X session) if the user is running inside one.
	wm.debugf("Quit: killing X server connection")
	xproto.KillClient(wm.X.Conn(), uint32(wm.X.RootWin()))
	wm.X.Conn().Close()

	wm.debugf("Quit: exiting")
	os.Exit(0)
}

// ClearSession closes all managed windows, deletes the saved session file,
// and resets to a blank slate. Does not exit PapyrWM.
func (wm *PapyrWM) ClearSession() {
	wm.debugf("ClearSession: closing %d windows", len(wm.Windows))
	log.Println("Clearing session — closing all windows…")

	for _, winID := range wm.Windows {
		wm.sendDeleteWindow(winID)
	}
	wm.Windows = nil
	wm.FocusIdx = 0
	// Reset per-window ratio tracking so stale entries don't accumulate.
	wm.winWidthRatioIdx = make(map[xproto.Window]int)

	sessionPath := filepath.Join(configDir(), "session.json")
	if err := os.Remove(sessionPath); err == nil {
		wm.debugf("ClearSession: deleted %s", sessionPath)
		log.Printf("Deleted session file: %s", sessionPath)
	}
	wm.Relayout()
}

// ---------------------------------------------------------------------------
// Background & autostart
// ---------------------------------------------------------------------------

func (wm *PapyrWM) setupRootBackground() {
	xproto.ChangeWindowAttributes(wm.X.Conn(), wm.X.RootWin(),
		xproto.CwBackPixel, []uint32{wm.BgColor})
	xproto.ClearArea(wm.X.Conn(), false, wm.X.RootWin(), 0, 0, 0, 0)
}

func (wm *PapyrWM) runAutostart() {
	f, err := os.Open(filepath.Join(configDir(), "autostart"))
	if err != nil {
		wm.debugf("Autostart: no autostart file found")
		return
	}
	defer f.Close()

	wm.debugf("Autostart: reading autostart file")
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) == 0 {
			continue
		}
		if err := wm.spawn(parts[0], parts[1:]...); err != nil {
			wm.debugf("Autostart: FAILED '%s': %v", line, err)
			log.Printf("autostart: failed to launch '%s': %v", line, err)
		} else {
			wm.debugf("Autostart: launched '%s'", line)
			log.Printf("autostart: launched '%s'", line)
		}
	}
	if err := scanner.Err(); err != nil {
		wm.debugf("Autostart: read error: %v", err)
		log.Printf("autostart: error reading file: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

var envVarStripped = []string{
	"DISPLAY=",
	"WAYLAND_DISPLAY=",
	"WAYLAND_SOCKET=",
	"XDG_SESSION_TYPE=",
	"DBUS_SESSION_BUS_ADDRESS=",
}

func buildSpawnEnv(parentEnv []string, targetDisplay string) []string {
	env := make([]string, 0, len(parentEnv))
	for _, e := range parentEnv {
		keep := true
		for _, p := range envVarStripped {
			if strings.HasPrefix(e, p) {
				keep = false
				break
			}
		}
		if keep {
			env = append(env, e)
		}
	}
	env = append(env, "DISPLAY="+targetDisplay)
	env = append(env, "MOZ_NO_REMOTE=1")
	env = append(env, "ELECTRON_NO_ATTACH=1")
	return env
}

func (wm *PapyrWM) spawn(name string, args ...string) error {
	if wm.Spawn != nil {
		return wm.Spawn(name, args...)
	}
	return spawn(name, args...)
}

func spawn(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Env = buildSpawnEnv(os.Environ(), os.Getenv("DISPLAY"))
	return cmd.Start()
}

// internAtom interns a single X atom by name and returns its identifier.
func internAtom(X *xgbutil.XUtil, name string) xproto.Atom {
	reply, err := xproto.InternAtom(X.Conn(), false, uint16(len(name)), name).Reply()
	if err != nil {
		log.Fatalf("Failed to intern atom %q: %v", name, err)
	}
	return reply.Atom
}

// ---------------------------------------------------------------------------
// Window list
// ---------------------------------------------------------------------------

func (wm *PapyrWM) removeWindow(id xproto.Window) bool {
	if wm.winWidthRatioIdx != nil {
		delete(wm.winWidthRatioIdx, id)
	}
	// Note: Frame destruction is handled by the DestroyNotify/UnmapNotify
	// event handlers, not here — avoid double-destroy.
	for i, w := range wm.Windows {
		if w == id {
			wm.debugf("removeWindow: 0x%x at index=%d (of %d)", id, i, len(wm.Windows))
			wm.Windows = append(wm.Windows[:i], wm.Windows[i+1:]...)
			if i < wm.FocusIdx {
				wm.FocusIdx--
			} else if wm.FocusIdx >= len(wm.Windows) && wm.FocusIdx > 0 {
				wm.FocusIdx--
			}
			return true
		}
	}
	return false
}
