package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"os"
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

	// quitting is set true during graceful shutdown to suppress
	// Relayout and animation while windows are closing.
	quitting bool

	// Exec is the command executor for launching child processes.
	// Defaults to OSExecutor; replaced with mock in tests.
	Exec Executor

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

	// IPC (inter-process communication)
	ipcCommandAtom xproto.Atom                 // PAPYRWM_IPC_COMMAND custom atom
	ipcServer      *IPCServer                  // Unix socket server for papyrwm-ctl
	ipcSnap        atomic.Pointer[ipcSnapshot] // atomic snapshot published by event loop
	ipcNextID      atomic.Uint32               // sequence for IPC request correlation
	ipcPending     sync.Map                    // map[uint32]chan ipcResult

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

// ensureWinWidthMap initializes the per-window width ratio map if nil.
// Safe to call multiple times — only allocates once.
func (wm *PapyrWM) ensureWinWidthMap() {
	if wm.winWidthRatioIdx == nil {
		wm.winWidthRatioIdx = make(map[xproto.Window]int)
	}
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

	wm = newWM(X, cfg, int(X.Setup().Roots[0].WidthInPixels), int(X.Setup().Roots[0].HeightInPixels))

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
	wm.internAtoms()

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

	// Listen for IPC command client messages (papyrwm-ctl).
	xevent.ClientMessageFun(func(X *xgbutil.XUtil, e xevent.ClientMessageEvent) {
		if e.Type == wm.ipcCommandAtom {
			wm.handleIPCCommand(e)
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
		wm.ensureWinWidthMap()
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
				wm.removeWindow(ev.Window)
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
				wm.removeWindow(ev.Window)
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
			if err := wm.Exec.Exec(term); err == nil {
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
			if err := wm.Exec.Exec(parts[0], parts[1:]...); err == nil {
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
		if err := wm.SaveSession(); err != nil {
			log.Printf("SaveSession FAILED: %v", err)
		}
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
		wm.debugf("Key: CloseWindow (%s)", cfg.Keys.CloseWindow)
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
	// 4c. Background scroll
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

	// Start IPC server for papyrwm-ctl.
	ipcPath := ipcSocketPath()
	if s, err := StartIPC(wm, ipcPath); err != nil {
		wm.debugf("IPC: failed to start: %v", err)
		log.Printf("WARNING: IPC server unavailable: %v", err)
	} else {
		wm.ipcServer = s
	}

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

// handleIPCCommand decodes a PAPYRWM_IPC_COMMAND ClientMessage and dispatches
// the mutating command on the main event loop thread. data32[0] contains the
// request ID for response correlation, and data32[1..4] contain the command name.
func (wm *PapyrWM) handleIPCCommand(e xevent.ClientMessageEvent) {
	reqID := e.Data.Data32[0]

	// Decode command name from data32[1..4] bytes.
	cmdBytes := make([]byte, 0, 16)
	for i := 1; i < 5; i++ {
		v := e.Data.Data32[i]
		for shift := 0; shift < 32; shift += 8 {
			b := byte(v >> shift)
			if b == 0 {
				break
			}
			cmdBytes = append(cmdBytes, b)
		}
	}
	cmd := string(cmdBytes)
	wm.debugf("IPC command: %s (reqID=%d)", cmd, reqID)

	var cmdErr error
	switch cmd {
	case "focus-left":
		wm.ScrollLeft()
	case "focus-right":
		wm.ScrollRight()
	case "cycle-width":
		wm.CycleWidth()
	case "close-window":
		wm.CloseFocusedWindow()
	case "quit":
		wm.Quit()
	case "reload":
		newCfg := loadConfig()
		if err := wm.applyConfig(newCfg); err != nil {
			log.Printf("Config reload FAILED: %v — keeping old config", err)
			cmdErr = err
		}
	case "save-session":
		if err := wm.SaveSession(); err != nil {
			cmdErr = err
		}
	case "clear-session":
		wm.ClearSession()
	default:
		wm.debugf("IPC: unknown command: %s", cmd)
		cmdErr = fmt.Errorf("unknown command: %s", cmd)
	}

	if reqID != 0 {
		if chVal, ok := wm.ipcPending.Load(reqID); ok {
			if ch, ok := chVal.(chan ipcResult); ok {
				if cmdErr != nil {
					ch <- ipcResult{ok: false, err: cmdErr.Error()}
				} else {
					ch <- ipcResult{ok: true}
				}
			}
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
		if err := wm.Exec.Exec(parts[0], parts[1:]...); err != nil {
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
			// During graceful shutdown, skip animation to avoid
			// unnecessary X traffic while windows are closing.
			if !wm.quitting {
				if len(wm.Windows) > 0 {
					wm.animateTo(wm.FocusIdx)
				} else {
					wm.Relayout()
				}
			}
			return true
		}
	}
	return false
}

// newWM constructs a PapyrWM instance with default values and standard OS executor.
func newWM(X *xgbutil.XUtil, cfg Config, sw, sh int) *PapyrWM {
	var bg, ba, bi uint32
	if b, err := parseHexColour(cfg.Colors.Background); err == nil {
		bg = b
	}
	if b, err := parseHexColour(cfg.Colors.BorderActive); err == nil {
		ba = b
	}
	if b, err := parseHexColour(cfg.Colors.BorderInactive); err == nil {
		bi = b
	}

	wm := &PapyrWM{
		X:                X,
		Cfg:              cfg,
		Exec:             OSExecutor{},
		ScreenWidth:      sw,
		ScreenHeight:     sh,
		BgColor:          bg,
		BorderActive:     ba,
		BorderInactive:   bi,
		widthRatioIdx:    defaultWidthRatioIdx, // start at 50%
		winWidthRatioIdx: make(map[xproto.Window]int),
		Frames:           make(map[xproto.Window]*Frame),
		frameToClient:    make(map[xproto.Window]xproto.Window),
	}
	wm.WinWidth = wm.computeWinWidth()
	wm.publishIPCSnapshot()
	return wm
}

type winInfo struct {
	ID         xproto.Window `json:"id"`
	Focused    bool          `json:"focused"`
	WidthRatio float64       `json:"width_ratio"`
}

type ipcSnapshot struct {
	Windows  []winInfo
	FocusIdx int
}

type ipcResult struct {
	ok  bool
	err string
}

// publishIPCSnapshot publishes an immutable snapshot of window state
// to be safely consumed by concurrent IPC reader queries without locks.
func (wm *PapyrWM) publishIPCSnapshot() {
	ratios := wm.widthRatios()
	wins := make([]winInfo, 0, len(wm.Windows))
	for i, winID := range wm.Windows {
		ratioIdx := 0
		if len(ratios) > 0 {
			ratioIdx = wm.windowRatioIdx(i) % len(ratios)
		}
		wins = append(wins, winInfo{
			ID:         winID,
			Focused:    i == wm.FocusIdx,
			WidthRatio: ratios[ratioIdx],
		})
	}
	s := &ipcSnapshot{
		Windows:  wins,
		FocusIdx: wm.FocusIdx,
	}
	wm.ipcSnap.Store(s)
}

// internAtoms interns standard ICCCM and EWMH atoms used by PapyrWM.
func (wm *PapyrWM) internAtoms() {
	if wm.X == nil {
		return
	}
	X := wm.X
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
	wm.ipcCommandAtom = internAtom(X, "PAPYRWM_IPC_COMMAND")
}
