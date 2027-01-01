package wm

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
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
	"papyrwm/internal/mockclient"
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

// PapyrWM is the core window manager state. Cohesive subsystems are grouped
// into embedded value structs to clarify ownership and lock boundaries.
type PapyrWM struct {
	X                  *xgbutil.XUtil
	Theme              Theme
	titleFont          *titleFont
	drawer             *pluginDrawer
	plugins            *PluginHost
	pressedFrame       *Frame
	bindingsRegistered bool
	Cfg                Config

	// Active workspace (promoted fields: Windows, FocusIdx, FullscreenWin, ...)
	// and full workspace list.
	*Workspace
	Workspaces   []*Workspace
	ActiveWS     int
	ScreenWidth  int
	ScreenHeight int

	// Frame & client tracking (global across all workspaces).
	Frames           map[xproto.Window]*Frame          // clientID -> Frame
	frameToClient    map[xproto.Window]xproto.Window   // frameID -> clientID
	clientMeta       map[xproto.Window]clientAppMeta   // clientID -> group/PID rule-pin metadata
	dialogs          map[xproto.Window]*floatingDialog // dialogID -> workspace-following floating dialog
	focusedDialog    xproto.Window                     // currently focused floating dialog (0 if none)
	suppressUnmap    map[xproto.Window]int
	stipplePixmap    xproto.Pixmap // 8x8 checkerboard stipple (created once at startup)
	pixelFormatCache map[pixelFormatKey]pixelFormat

	// Lifecycle & process execution.
	quitting         bool
	restartRequested bool
	restartExec      func(argv0 string, argv, envv []string) error // nil -> syscall.Exec
	quitTimer        *time.Timer
	xDead            atomic.Bool // set when X server disconnects; checked before X calls
	Exec             Executor    // defaults to OSExecutor; replaced with mock in tests

	wmRestoreState
	wmDragState
	wmAnimState
	wmAtoms
	wmIPCState

	// Debug logging (--debug → ~/.config/papyrwm/debug.log).
	debugFile *os.File
	debugMu   sync.Mutex
}

type wmRestoreState struct {
	pendingRestoredWindows  []SavedWindow
	restoreOrderByWin       map[xproto.Window]int
	restoreFocusByWS        map[int]int
	restoreFocusAppliedByWS map[int]bool
}

type wmDragState struct {
	IsDragging        bool
	DragStartX        int
	DragWinIdx        int
	lastFocusedWindow xproto.Window
	lastClientList    []xproto.Window
	lastActiveWinHint xproto.Window
	hasActiveWinHint  bool
}

type wmAnimState struct {
	animMu      sync.Mutex
	animating   bool
	animCameraX float64
	animGen     int
	activeTween *anim.Tween
}

type wmAtoms struct {
	wmProtocolsAtom                 xproto.Atom
	wmDeleteWindowAtom              xproto.Atom
	wmTakeFocusAtom                 xproto.Atom
	wmStateAtom                     xproto.Atom
	wmClientLeaderAtom              xproto.Atom
	netWMStateAtom                  xproto.Atom
	netWMStateFullscreenAtom        xproto.Atom
	netWMWindowTypeAtom             xproto.Atom
	netWMWindowTypeDesktopAtom      xproto.Atom
	netWMWindowTypeDockAtom         xproto.Atom
	netWMWindowTypeToolbarAtom      xproto.Atom
	netWMWindowTypeMenuAtom         xproto.Atom
	netWMWindowTypeUtilityAtom      xproto.Atom
	netWMWindowTypeSplashAtom       xproto.Atom
	netWMWindowTypeDialogAtom       xproto.Atom
	netWMWindowTypeDropdownMenuAtom xproto.Atom
	netWMWindowTypePopupMenuAtom    xproto.Atom
	netWMWindowTypeTooltipAtom      xproto.Atom
	netWMWindowTypeNotificationAtom xproto.Atom
	netWMWindowTypeComboAtom        xproto.Atom
	netWMWindowTypeDNDAtom          xproto.Atom
	netFrameExtentsAtom             xproto.Atom
	netWMNameAtom                   xproto.Atom
	utf8StringAtom                  xproto.Atom
	netDesktopViewportAtom          xproto.Atom
	netWorkareaAtom                 xproto.Atom
	netDesktopGeometryAtom          xproto.Atom
	netCurrentDesktopAtom           xproto.Atom
	netNumberOfDesktopsAtom         xproto.Atom
	netWMDesktopAtom                xproto.Atom
	animTickAtom                    xproto.Atom
	ipcCommandAtom                  xproto.Atom
	minimapHideAtom                 xproto.Atom
}

type wmIPCState struct {
	ipcServer  *IPCServer                  // Unix socket server for papyrwm-ctl
	ipcSnap    atomic.Pointer[ipcSnapshot] // atomic snapshot published by event loop
	ipcNextID  atomic.Uint32               // sequence for IPC request correlation
	ipcPending sync.Map                    // map[uint32]ipcCall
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
}

func Run(version, commit, buildTime string) {
	if err := run(os.Args[1:], version, commit, buildTime); err != nil {
		log.Fatal(err)
	}
}

func run(args []string, version, commit, buildTime string) error {
	if len(args) > 0 && args[0] == internalTestWindowFlag {
		return mockclient.Run(args[1:])
	}
	Version = version
	Commit = commit
	BuildTime = buildTime

	var wm *PapyrWM
	defer func() {
		if r := recover(); r != nil {
			log.Printf("FATAL PANIC: %v\n%s", r, debug.Stack())
			if wm != nil {
				wm.debugf("FATAL PANIC: %v\n%s", r, debug.Stack())
			}
		}
	}()

	fs := flag.NewFlagSet("papyrwm", flag.ContinueOnError)
	debugFlag := fs.Bool("debug", false, "Log all WM actions to ~/.config/papyrwm/debug.log")
	versionFlag := fs.Bool("version", false, "Print version and exit")
	noAutostart := fs.Bool("no-autostart", false, "Skip session restore and autostart (used during in-place restart)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *versionFlag {
		fmt.Printf("PapyrWM %s (commit %s, built %s)\n", Version, Commit, BuildTime)
		return nil
	}

	X, err := xgbutil.NewConn()
	if err != nil {
		return err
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

	wm.internAtoms()
	wm.restoreCurrentDesktopFromRoot()
	wm.initEWMH()
	wm.connectRootEvents()
	wm.initStartupTheme()
	wm.initStipple()
	wm.setupRootBackground()
	wm.adoptExistingWindows()
	if !*noAutostart {
		wm.debugf("Startup: loading session")
		wm.LoadSession()
		wm.debugf("Startup: running autostart")
		wm.runAutostart()
	}

	// Start IPC server for papyrwm-ctl.
	ipcPath := ipcSocketPath()
	if s, err := StartIPC(wm, ipcPath); err != nil {
		wm.debugf("IPC: failed to start: %v", err)
		log.Printf("WARNING: IPC server unavailable: %v", err)
	} else {
		wm.ipcServer = s
		defer s.Stop()
	}
	stopSignalHandlers := wm.installSignalShutdown()
	defer stopSignalHandlers()

	log.Println("PapyrWM running...")
	wm.debugf("Event loop: entering xevent.Main (blocking)")
	xevent.Main(X)

	// Signal all goroutines to stop making X calls.
	wm.xDead.Store(true)
	if wm.restartRequested {
		stopSignalHandlers()
		if wm.ipcServer != nil {
			wm.ipcServer.WaitStopped(250 * time.Millisecond)
		}
		if wm.debugFile != nil {
			wm.debugf("=== Restarting in-place ===\n")
			_ = wm.debugFile.Close()
			wm.debugFile = nil
		}
		X.Conn().Close()
		return wm.execRestart(args)
	}
	wm.debugf("Event loop: xevent.Main returned — X connection closed")
	log.Println("X connection closed — shutting down.")
	return nil
}

func (wm *PapyrWM) initEWMH() {
	X := wm.X
	_ = ewmh.SupportedSet(X, []string{
		"_NET_SUPPORTED",
		"_NET_ACTIVE_WINDOW",
		"_NET_CLIENT_LIST",
		"_NET_WM_NAME",
		"_NET_SUPPORTING_WM_CHECK",
		"_NET_WM_STATE",
		"_NET_WM_STATE_FULLSCREEN",
		"_NET_FRAME_EXTENTS",
		"_NET_DESKTOP_VIEWPORT",
		"_NET_WORKAREA",
		"_NET_DESKTOP_GEOMETRY",
		"_NET_CURRENT_DESKTOP",
		"_NET_NUMBER_OF_DESKTOPS",
		"_NET_WM_DESKTOP",
	})
	_ = ewmh.WmNameSet(X, X.RootWin(), "PapyrWM")
	if check, err := xwindow.Generate(X); err == nil {
		check.Create(X.RootWin(), -1, -1, 1, 1, 0)
		_ = ewmh.SupportingWmCheckSet(X, X.RootWin(), check.Id)
		_ = ewmh.SupportingWmCheckSet(X, check.Id, check.Id)
		_ = ewmh.WmNameSet(X, check.Id, "PapyrWM")
	}
	wm.setNumberOfDesktopsHint()
	wm.setCurrentDesktopHint()
	wm.setEWMHDesktopHints()
}

func (wm *PapyrWM) connectRootEvents() {
	X := wm.X
	root := xwindow.New(X, X.RootWin())

	err := root.Listen(
		xproto.EventMaskSubstructureRedirect |
			xproto.EventMaskSubstructureNotify |
			xproto.EventMaskStructureNotify |
			xproto.EventMaskPointerMotion |
			xproto.EventMaskButtonPress |
			xproto.EventMaskButtonRelease,
	)
	if err != nil {
		log.Fatalf("Another WM is running: %v", err)
	}

	// Root ClientMessages: animation ticks, papyrwm-ctl IPC and _NET_WM_STATE.
	xevent.ClientMessageFun(func(X *xgbutil.XUtil, e xevent.ClientMessageEvent) {
		switch e.Type {
		case wm.animTickAtom:
			wm.applyGeometry(false)
		case wm.ipcCommandAtom:
			if len(e.Data.Data32) > 0 && e.Data.Data32[0] == 0 && wm.quitting {
				wm.finishQuit("grace period expired — force shutdown")
				return
			}
			wm.handleIPCCommand(e)
		case wm.netWMStateAtom:
			wm.handleNetWMState(e)
		default:
			if wm.plugins != nil {
				wm.plugins.handleClientMessage(wm, e)
			}
		}
	}).Connect(X, root.Id)

	// Track screen resolution changes (RandR triggers root ConfigureNotify).
	xevent.ConfigureNotifyFun(func(X *xgbutil.XUtil, e xevent.ConfigureNotifyEvent) {
		if e.Window == X.RootWin() {
			newW, newH := int(e.Width), int(e.Height)
			if newW > 0 && newH > 0 && (newW != wm.ScreenWidth || newH != wm.ScreenHeight) {
				wm.debugf("RandR: screen change %dx%d → %dx%d", wm.ScreenWidth, wm.ScreenHeight, newW, newH)
				wm.ScreenWidth = newW
				wm.ScreenHeight = newH
				wm.setEWMHDesktopHints()
				wm.Relayout()
				wm.recenterDialogs()
			}
		}
	}).Connect(X, root.Id)

	xevent.MapRequestFun(func(X *xgbutil.XUtil, e xevent.MapRequestEvent) {
		wm.manageWindow(e.Window, true)
	}).Connect(X, root.Id)

	xevent.ConfigureRequestFun(func(X *xgbutil.XUtil, e xevent.ConfigureRequestEvent) {
		if _, managed := wm.Frames[e.Window]; managed {
			wm.sendSyntheticConfigure(e.Window)
			return
		}
		xwindow.New(X, e.Window).Configure(
			int(e.ValueMask), int(e.X), int(e.Y), int(e.Width), int(e.Height), e.Sibling, e.StackMode,
		)
		wm.raiseOverlays()
	}).Connect(X, root.Id)

	xevent.MapNotifyFun(func(_ *xgbutil.XUtil, _ xevent.MapNotifyEvent) {
		wm.raiseOverlays()
	}).Connect(X, root.Id)

	xevent.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("KeyPress: code=%d state=%d (raw — all keys)", e.Detail, e.State)
	}).Connect(X, root.Id)
	wm.registerBindings()

	xevent.MotionNotifyFun(func(X *xgbutil.XUtil, e xevent.MotionNotifyEvent) {
		if !wm.IsDragging || len(wm.Windows) <= 1 {
			return
		}
		deltaX := int(e.RootX) - wm.DragStartX
		threshold := wm.windowStripWidth(wm.DragWinIdx) / 2
		if deltaX > 0 && wm.DragWinIdx < len(wm.Windows)-1 {
			threshold = wm.windowStripWidth(wm.DragWinIdx+1) / 2
		}
		if deltaX < 0 && wm.DragWinIdx > 0 {
			threshold = wm.windowStripWidth(wm.DragWinIdx-1) / 2
		}

		step := 0
		if deltaX > threshold && wm.DragWinIdx < len(wm.Windows)-1 {
			step = 1
		} else if deltaX < -threshold && wm.DragWinIdx > 0 {
			step = -1
		}
		if step != 0 {
			wm.swapWindows(wm.DragWinIdx, wm.DragWinIdx+step)
			wm.DragWinIdx += step
			wm.FocusIdx = wm.DragWinIdx
			wm.DragStartX = int(e.RootX)
			wm.Relayout()
		}
	}).Connect(X, root.Id)

	xevent.ButtonReleaseFun(func(X *xgbutil.XUtil, e xevent.ButtonReleaseEvent) {
		if wm.IsDragging {
			wm.debugf("Mouse: DragEnd")
			wm.IsDragging = false
		}
	}).Connect(X, root.Id)

	xevent.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		// Background-only scroll: root receives this only when no child handled it.
		if e.Child != 0 {
			return
		}
		switch e.Detail {
		case 4:
			wm.ScrollLeft()
		case 5:
			wm.ScrollRight()
		}
	}).Connect(X, root.Id)
}

func (wm *PapyrWM) initStartupTheme() {
	font, err := wm.prepareTitleFont(wm.Theme)
	if err != nil && wm.Theme.Font.Enabled {
		// Keep the chosen theme usable at login; reload reports the font error again.
		log.Printf("Cannot initialize TrueType font for %s: %v; using the core fixed font", wm.Theme.Name, err)
		wm.Theme.Font = fontSpec{}
		font, err = wm.prepareTitleFont(wm.Theme)
	}
	if err != nil {
		log.Printf("Cannot initialize %s decorations: %v; using explicit papyr fallback", wm.Theme.Name, err)
		wm.Cfg.Appearance = ConfigAppearance{Theme: stylePapyr}
		theme, err := resolveTheme(wm.Cfg)
		if err != nil {
			theme = mustBuiltinTheme(stylePapyr)
		}
		wm.setTheme(theme)
	} else {
		wm.titleFont = font
	}
}

func (wm *PapyrWM) installSignalShutdown() func() {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})

	go func() {
		defer close(done)
		sig, ok := <-sigCh
		if !ok {
			return
		}
		wm.debugf("Signal: received %s, requesting graceful quit on event loop", sig)
		log.Printf("Received %s — requesting graceful shutdown", sig)
		if ok, errMsg := wm.postIPCCommand("quit"); !ok {
			wm.debugf("Signal: quit request failed: %s", errMsg)
			log.Printf("Graceful shutdown request failed: %s", errMsg)
		}
	}()

	return func() {
		signal.Stop(sigCh)
		close(sigCh)
		<-done
	}
}

// ---------------------------------------------------------------------------
// Navigation
// ---------------------------------------------------------------------------

func (wm *PapyrWM) ScrollRight() {
	if wm.FullscreenWin != 0 {
		wm.setFullscreen(wm.FullscreenWin, false)
	}
	if wm.FocusIdx < len(wm.Windows)-1 {
		wm.debugf("ScrollRight: %d→%d (of %d windows)", wm.FocusIdx, wm.FocusIdx+1, len(wm.Windows))
		wm.FocusIdx++
		wm.activeWS().AttachCamera()
		wm.animateTo(wm.FocusIdx)
	} else {
		wm.debugf("ScrollRight: at right edge (idx=%d, total=%d)", wm.FocusIdx, len(wm.Windows))
	}
}

func (wm *PapyrWM) ScrollLeft() {
	if wm.FullscreenWin != 0 {
		wm.setFullscreen(wm.FullscreenWin, false)
	}
	if wm.FocusIdx > 0 {
		wm.debugf("ScrollLeft: %d→%d (of %d windows)", wm.FocusIdx, wm.FocusIdx-1, len(wm.Windows))
		wm.FocusIdx--
		wm.activeWS().AttachCamera()
		wm.animateTo(wm.FocusIdx)
	} else {
		wm.debugf("ScrollLeft: at left edge (idx=%d, total=%d)", wm.FocusIdx, len(wm.Windows))
	}
}

// PanLeft pans the ribbon camera one slot left without moving focus.
func (wm *PapyrWM) PanLeft() {
	if wm.FullscreenWin != 0 {
		wm.setFullscreen(wm.FullscreenWin, false)
	}
	ws := wm.activeWS()
	if ws.PanLeft() {
		wm.debugf("PanLeft: camera→%d (focus=%d)", ws.EffectiveCameraIdx(), ws.FocusIdx)
		wm.animateTo(ws.EffectiveCameraIdx())
	}
}

// PanRight pans the ribbon camera one slot right without moving focus.
func (wm *PapyrWM) PanRight() {
	if wm.FullscreenWin != 0 {
		wm.setFullscreen(wm.FullscreenWin, false)
	}
	ws := wm.activeWS()
	if ws.PanRight() {
		wm.debugf("PanRight: camera→%d (focus=%d)", ws.EffectiveCameraIdx(), ws.FocusIdx)
		wm.animateTo(ws.EffectiveCameraIdx())
	}
}

// PanHome pans the ribbon camera to the first window without moving focus.
func (wm *PapyrWM) PanHome() {
	if wm.FullscreenWin != 0 {
		wm.setFullscreen(wm.FullscreenWin, false)
	}
	ws := wm.activeWS()
	if ws.PanHome() {
		wm.debugf("PanHome: camera→0 (focus=%d)", ws.FocusIdx)
		wm.animateTo(ws.EffectiveCameraIdx())
	}
}

// PanEnd pans the ribbon camera to the last window without moving focus.
func (wm *PapyrWM) PanEnd() {
	if wm.FullscreenWin != 0 {
		wm.setFullscreen(wm.FullscreenWin, false)
	}
	ws := wm.activeWS()
	if ws.PanEnd() {
		wm.debugf("PanEnd: camera→%d (focus=%d)", ws.EffectiveCameraIdx(), ws.FocusIdx)
		wm.animateTo(ws.EffectiveCameraIdx())
	}
}

// MoveFocusedLeft slides the currently focused window one slot left in the ribbon.
func (wm *PapyrWM) MoveFocusedLeft() {
	if wm.FullscreenWin != 0 {
		wm.setFullscreen(wm.FullscreenWin, false)
	}
	if wm.FocusIdx > 0 && wm.FocusIdx < len(wm.Windows) {
		wm.slideWindowLeft(wm.Windows[wm.FocusIdx])
	}
}

// MoveFocusedRight slides the currently focused window one slot right in the ribbon.
func (wm *PapyrWM) MoveFocusedRight() {
	if wm.FullscreenWin != 0 {
		wm.setFullscreen(wm.FullscreenWin, false)
	}
	if wm.FocusIdx >= 0 && wm.FocusIdx < len(wm.Windows)-1 {
		wm.slideWindowRight(wm.Windows[wm.FocusIdx])
	}
}

func (wm *PapyrWM) focusAndAnimate(idx int) {
	if idx < 0 || idx >= len(wm.Windows) {
		return
	}
	if wm.FullscreenWin != 0 {
		wm.setFullscreen(wm.FullscreenWin, false)
	}
	wm.FocusIdx = idx
	wm.activeWS().AttachCamera()
	wm.animateTo(idx)
}

// ---------------------------------------------------------------------------
// Window lifecycle helpers
// ---------------------------------------------------------------------------

func (wm *PapyrWM) manageWindow(winID xproto.Window, focus bool, adoptedWS ...int) {
	if _, existingWS := wm.findWorkspaceOf(winID); existingWS != nil {
		return
	}
	if _, isFrame := wm.frameToClient[winID]; isFrame {
		return
	}
	if wm.ownsOverlayWindow(winID) {
		return
	}
	wm.debugf("ManageWindow: window=0x%x", winID)
	attrs, attrsErr := xproto.GetWindowAttributes(wm.X.Conn(), winID).Reply()
	if attrsErr != nil {
		wm.debugf("manageWindow: GetWindowAttributes failed for 0x%x: %v", winID, attrsErr)
	}
	kind, parent, leader, winW, winH := wm.inspectWindowKind(winID, attrs)
	switch kind {
	case windowPassthrough:
		wm.debugf("manageWindow: 0x%x passthrough (OR=%v)", winID, attrs != nil && attrs.OverrideRedirect)
		if attrs == nil || attrs.Class != xproto.WindowClassInputOnly {
			xwindow.New(wm.X, winID).Map()
			wm.raiseOverlays()
		}
		return
	case windowPopup:
		// Map menus/tooltips/notifications verbatim with NO SetInputFocus and
		// NO raise so Chromium/Electron/GTK parents never dismiss on FocusOut.
		wm.debugf("manageWindow: 0x%x popup menu/tooltip (no focus steal)", winID)
		xwindow.New(wm.X, winID).Map()
		return
	case windowDialog:
		if parent == 0 && wm.plugins != nil {
			wsOverride := -1
			if cls, err := icccm.WmClassGet(wm.X, winID); err == nil && cls != nil {
				if decision, ok := wm.plugins.ResolvePlacement(wm, winID, cls.Class, cls.Instance); ok &&
					decision.HasWorkspace && decision.Workspace >= 0 && decision.Workspace < len(wm.Workspaces) {
					wsOverride = decision.Workspace
				}
			}
			if wsOverride < 0 && len(wm.clientMeta) > 0 {
				var pid uint32
				if p, err := ewmh.WmPidGet(wm.X, winID); err == nil && p > 0 {
					pid = uint32(p)
				}
				if grpWS := wm.findPinnedGroupWorkspace(leader, pid); grpWS >= 0 {
					wsOverride = grpWS
				}
			}
			if wsOverride >= 0 {
				wm.debugf("manageWindow: 0x%x floating dialog (parent=0x%x size=%dx%d wsOverride=%d)", winID, parent, winW, winH, wsOverride)
				wm.manageDialogOnWorkspace(winID, 0, wsOverride, winW, winH, attrs, focus && wsOverride == wm.ActiveWS)
				return
			}
		}
		wm.debugf("manageWindow: 0x%x floating dialog (parent=0x%x size=%dx%d)", winID, parent, winW, winH)
		wm.manageDialog(winID, parent, winW, winH, attrs, focus)
		return
	}

	wm.activeWS()
	targetWSIdx := wm.ActiveWS
	targetWS := wm.Workspaces[targetWSIdx]
	insertAt := len(targetWS.Windows)
	ratioIdx := defaultWidthRatioIdx
	restoredOrder := -1
	rulePinned := false

	var wmClass *icccm.WmClass
	if cls, err := icccm.WmClassGet(wm.X, winID); err == nil {
		wmClass = cls
	}
	matchedSession := false
	if len(adoptedWS) > 0 && adoptedWS[0] >= 0 && adoptedWS[0] < len(wm.Workspaces) {
		targetWSIdx = adoptedWS[0]
		targetWS = wm.Workspaces[targetWSIdx]
		insertAt = len(targetWS.Windows)
	} else if len(wm.pendingRestoredWindows) > 0 && wmClass != nil {
		matchedIdx := -1
		for i, p := range wm.pendingRestoredWindows {
			if strings.EqualFold(p.Class, wmClass.Class) {
				matchedIdx = i
				break
			}
		}
		if matchedIdx != -1 {
			matchedSession = true
			p := wm.pendingRestoredWindows[matchedIdx]
			if p.WidthRatioIdx != nil {
				ratioIdx = *p.WidthRatioIdx
			}
			if p.workspace >= 0 && p.workspace < len(wm.Workspaces) {
				targetWSIdx = p.workspace
				targetWS = wm.Workspaces[targetWSIdx]
			}
			restoredOrder = p.Index
			insertAt = wm.insertIndexForRestoredOrder(targetWS, restoredOrder)
			wm.pendingRestoredWindows = append(
				wm.pendingRestoredWindows[:matchedIdx],
				wm.pendingRestoredWindows[matchedIdx+1:]...,
			)
		}
	}

	var winPID uint32
	if !matchedSession && len(adoptedWS) == 0 && wm.plugins != nil {
		var clsName, instName string
		if wmClass != nil {
			clsName, instName = wmClass.Class, wmClass.Instance
		}
		if decision, ok := wm.plugins.ResolvePlacement(wm, winID, clsName, instName); ok {
			if decision.Float {
				floatWS := wm.ActiveWS
				if decision.HasWorkspace && decision.Workspace >= 0 && decision.Workspace < len(wm.Workspaces) {
					floatWS = decision.Workspace
				}
				wm.manageDialogOnWorkspace(winID, 0, floatWS, winW, winH, attrs, focus && floatWS == wm.ActiveWS)
				return
			}
			if decision.HasWorkspace && decision.Workspace >= 0 && decision.Workspace < len(wm.Workspaces) {
				targetWSIdx = decision.Workspace
				targetWS = wm.Workspaces[targetWSIdx]
				insertAt = len(targetWS.Windows)
				rulePinned = true
			}
			if decision.HasRatioIdx {
				ratioIdx = decision.RatioIdx
			}
		} else if len(wm.clientMeta) > 0 {
			if p, err := ewmh.WmPidGet(wm.X, winID); err == nil && p > 0 {
				winPID = uint32(p)
			}
			if grpWS := wm.findPinnedGroupWorkspace(leader, winPID); grpWS >= 0 {
				targetWSIdx = grpWS
				targetWS = wm.Workspaces[targetWSIdx]
				insertAt = len(targetWS.Windows)
				rulePinned = true
			}
		}
	}
	if rulePinned && winPID == 0 {
		if p, err := ewmh.WmPidGet(wm.X, winID); err == nil && p > 0 {
			winPID = uint32(p)
		}
	}
	if rulePinned || leader != 0 || winPID != 0 {
		if wm.clientMeta == nil {
			wm.clientMeta = make(map[xproto.Window]clientAppMeta)
		}
		wm.clientMeta[winID] = clientAppMeta{
			Leader:     leader,
			PID:        winPID,
			RulePinned: rulePinned,
		}
	}

	insertAt, _ = targetWS.Insert(winID, insertAt, ratioIdx)
	if restoredOrder >= 0 {
		if wm.restoreOrderByWin == nil {
			wm.restoreOrderByWin = make(map[xproto.Window]int)
		}
		wm.restoreOrderByWin[winID] = restoredOrder
	}

	initW := targetWS.WindowWidth(insertAt, wm.layoutParams())
	if frame, err := wm.createFrame(winID, 0, 0, initW, wm.windowHeight(), attrs, targetWSIdx == wm.ActiveWS); err == nil {
		if hints, err := icccm.WmHintsGet(wm.X, winID); err == nil && hints != nil && hints.Flags&icccm.HintInput != 0 {
			frame.CanInput = hints.Input != 0
		}
		frame.WantsTakeFocus = wm.supportsWMProtocol(winID, wm.wmTakeFocusAtom)
		wm.Frames[winID] = frame
		wm.frameToClient[frame.FrameID] = winID
	} else {
		log.Printf("ManageWindow: createFrame failed for 0x%x: %v", winID, err)
		if targetWSIdx == wm.ActiveWS {
			xwindow.New(wm.X, winID).Map()
		}
	}

	if attrsErr != nil {
		log.Printf("Read event selection for 0x%x: %v", winID, attrsErr)
	} else if err := xproto.ChangeWindowAttributesChecked(wm.X.Conn(), winID, xproto.CwEventMask, []uint32{
		attrs.YourEventMask | xproto.EventMaskStructureNotify | xproto.EventMaskPropertyChange,
	}).Check(); err != nil {
		log.Printf("Select client events for 0x%x: %v", winID, err)
	}
	if f := wm.Frames[winID]; f != nil {
		wm.watchTitle(f)
	}

	if wm.wmStateAtom != 0 {
		stateData := []byte{1, 0, 0, 0, 0, 0, 0, 0}
		_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, winID,
			wm.wmStateAtom, wm.wmStateAtom, 32, 2, stateData)
	}
	wm.setWindowDesktop(winID, targetWSIdx)

	xevent.UnmapNotifyFun(func(X *xgbutil.XUtil, ev xevent.UnmapNotifyEvent) {
		wm.handleUnmapNotify(ev)
	}).Connect(wm.X, winID)
	xevent.DestroyNotifyFun(func(X *xgbutil.XUtil, ev xevent.DestroyNotifyEvent) {
		wm.handleDestroyNotify(ev)
	}).Connect(wm.X, winID)

	if wantFocus, hasRestoreFocus := wm.restoreFocusByWS[targetWSIdx]; hasRestoreFocus &&
		!wm.restoreFocusAppliedByWS[targetWSIdx] && !wm.hasPendingRestoreForWS(targetWSIdx) {
		target := max(0, min(len(targetWS.Windows)-1, wantFocus))
		if wm.restoreFocusAppliedByWS == nil {
			wm.restoreFocusAppliedByWS = make(map[int]bool)
		}
		wm.restoreFocusAppliedByWS[targetWSIdx] = true
		targetWS.FocusIdx = target
		if targetWSIdx == wm.ActiveWS {
			wm.focusAndAnimate(target)
		} else {
			wm.applyState()
		}
		return
	}

	if targetWSIdx != wm.ActiveWS {
		wm.applyState()
		return
	}
	if focus {
		wm.focusAndAnimate(insertAt)
	} else {
		wm.Relayout()
	}
}

func (wm *PapyrWM) hasPendingRestoreForWS(wsIdx int) bool {
	for _, p := range wm.pendingRestoredWindows {
		if p.workspace == wsIdx {
			return true
		}
	}
	return false
}

func (wm *PapyrWM) insertIndexForRestoredOrder(ws *Workspace, restoredOrder int) int {
	for i, winID := range ws.Windows {
		if existingOrder, ok := wm.restoreOrderByWin[winID]; ok && existingOrder > restoredOrder {
			return i
		}
	}
	return len(ws.Windows)
}

func (wm *PapyrWM) handleUnmapNotify(ev xevent.UnmapNotifyEvent) {
	if count := wm.suppressUnmap[ev.Window]; count > 0 {
		wm.suppressUnmap[ev.Window] = count - 1
		return
	}
	if wm.wmStateAtom != 0 {
		_ = xproto.DeleteProperty(wm.X.Conn(), ev.Window, wm.wmStateAtom)
	}
	wm.unmanage(ev.Window)
}

func (wm *PapyrWM) handleDestroyNotify(ev xevent.DestroyNotifyEvent) {
	wm.unmanage(ev.Window)
}

// unmanage forgets a client: clears fullscreen, destroys its frame and
// removes it from whichever workspace owns it.
func (wm *PapyrWM) unmanage(win xproto.Window) {
	if _, ws := wm.findWorkspaceOf(win); ws != nil && win == ws.FullscreenWin {
		ws.FullscreenWin = 0
		if ws == wm.Workspace {
			wm.mapUnframedWorkspace(ws)
		}
	}
	if f, ok := wm.Frames[win]; ok {
		wm.destroyFrame(f)
		delete(wm.Frames, win)
		delete(wm.frameToClient, f.FrameID)
	}
	wm.removeWindow(win)
}

func (wm *PapyrWM) adoptExistingWindows() {
	tree, err := xproto.QueryTree(wm.X.Conn(), wm.X.RootWin()).Reply()
	if err != nil {
		return
	}
	for _, child := range tree.Children {
		if wm.ownsOverlayWindow(child) {
			continue
		}
		attrs, err := xproto.GetWindowAttributes(wm.X.Conn(), child).Reply()
		if err != nil {
			continue
		}
		if attrs.OverrideRedirect || attrs.Class == xproto.WindowClassInputOnly {
			continue
		}
		wsHint, hasWSHint := wm.readCardinalProp(child, wm.netWMDesktopAtom)
		if attrs.MapState != xproto.MapStateViewable {
			// Adopt unmapped inactive-workspace windows preserved across an in-place restart
			// (identified by WM_STATE == NormalState (1) + valid _NET_WM_DESKTOP).
			if !hasWSHint || wsHint < 0 || wsHint >= len(wm.Workspaces) {
				continue
			}
			if wm.wmStateAtom == 0 {
				continue
			}
			reply, err := xproto.GetProperty(wm.X.Conn(), false, child, wm.wmStateAtom, wm.wmStateAtom, 0, 2).Reply()
			if err != nil || reply == nil || reply.Format != 32 || len(reply.Value) < 4 || reply.Value[0] != 1 {
				continue
			}
		}
		if hasWSHint && wsHint >= 0 && wsHint < len(wm.Workspaces) {
			wm.manageWindow(child, false, wsHint)
		} else {
			wm.manageWindow(child, false)
		}
	}
}

func (wm *PapyrWM) sendSyntheticConfigure(winID xproto.Window) {
	var x, y int16
	var w, h uint16
	if f, ok := wm.Frames[winID]; ok {
		wm.sendFrameConfigure(f)
		return
	} else {
		reply, err := xproto.GetGeometry(wm.X.Conn(), xproto.Drawable(winID)).Reply()
		if err != nil {
			return
		}
		x, y, w, h = reply.X, reply.Y, reply.Width, reply.Height
	}
	ev := xproto.ConfigureNotifyEvent{
		Event:            winID,
		Window:           winID,
		X:                x,
		Y:                y,
		Width:            w,
		Height:           h,
		BorderWidth:      0,
		OverrideRedirect: false,
	}
	_ = xproto.SendEventChecked(wm.X.Conn(), false, winID, xproto.EventMaskStructureNotify, string(ev.Bytes())).Check()
}

func (wm *PapyrWM) sendFrameConfigure(f *Frame) {
	e := wm.effectiveExtents(f)
	ev := xproto.ConfigureNotifyEvent{Event: f.ClientID, Window: f.ClientID,
		X: int16(xPosition(f.X + e.Left)), Y: int16(xPosition(f.Y + e.Top)),
		Width: uint16(max(1, f.W-e.Left-e.Right)), Height: uint16(max(1, f.H-e.Top-e.Bottom))}
	xproto.SendEvent(wm.X.Conn(), false, f.ClientID, xproto.EventMaskStructureNotify, string(ev.Bytes()))
}

// ---------------------------------------------------------------------------
// Background & autostart
// ---------------------------------------------------------------------------

func (wm *PapyrWM) setupRootBackground() {
	xproto.ChangeWindowAttributes(wm.X.Conn(), wm.X.RootWin(),
		xproto.CwBackPixel, []uint32{wm.decorationTheme().Palette.Background})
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
		if err := wm.launch(line); err != nil {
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
// Window list
// ---------------------------------------------------------------------------

func (wm *PapyrWM) removeWindow(id xproto.Window) bool {
	if wm.restoreOrderByWin != nil {
		delete(wm.restoreOrderByWin, id)
	}
	if wm.suppressUnmap != nil {
		delete(wm.suppressUnmap, id)
	}
	if wm.clientMeta != nil {
		delete(wm.clientMeta, id)
	}
	for _, dlg := range wm.dialogs {
		if dlg.PrevFocus == id {
			dlg.PrevFocus = 0
		}
	}
	wsIdx, ws := wm.findWorkspaceOf(id)
	if ws == nil {
		if wm.activeWS().winWidthRatioIdx != nil {
			delete(wm.activeWS().winWidthRatioIdx, id)
		}
		return false
	}
	wm.debugf("removeWindow: 0x%x on ws=%d (of %d windows)", id, wsIdx, len(ws.Windows))
	ws.Remove(id)

	if wm.quitting {
		if len(wm.allWindows()) == 0 {
			if wm.quitTimer != nil {
				wm.quitTimer.Stop()
				wm.quitTimer = nil
			}
			wm.finishQuit("all windows closed")
		}
		return true
	}
	if wsIdx == wm.ActiveWS {
		if len(ws.Windows) > 0 {
			wm.animateTo(ws.EffectiveCameraIdx())
		} else {
			wm.Relayout()
		}
	} else {
		wm.applyState()
	}
	return true
}

// newWM constructs a PapyrWM instance with default values and standard OS executor.
func newWM(X *xgbutil.XUtil, cfg Config, sw, sh int) *PapyrWM {
	var zeroWM *PapyrWM
	wsCount := zeroWM.effectiveWorkspaceCount(cfg)
	workspaces := make([]*Workspace, wsCount)
	for i := range workspaces {
		workspaces[i] = newWorkspace()
	}
	wm := &PapyrWM{
		X:             X,
		Cfg:           cfg,
		Exec:          OSExecutor{},
		Workspace:     workspaces[0],
		Workspaces:    workspaces,
		ActiveWS:      0,
		ScreenWidth:   sw,
		ScreenHeight:  sh,
		suppressUnmap: make(map[xproto.Window]int),
		Frames:        make(map[xproto.Window]*Frame),
		frameToClient: make(map[xproto.Window]xproto.Window),
		clientMeta:    make(map[xproto.Window]clientAppMeta),
		dialogs:       make(map[xproto.Window]*floatingDialog),
		wmRestoreState: wmRestoreState{
			restoreOrderByWin:       make(map[xproto.Window]int),
			restoreFocusByWS:        make(map[int]int),
			restoreFocusAppliedByWS: make(map[int]bool),
		},
	}
	theme, err := resolveTheme(cfg)
	if err != nil {
		log.Printf("Invalid appearance: %v; using %s defaults", err, defaultThemeName)
		wm.Cfg.Appearance = DefaultConfig().Appearance
		wm.Cfg.Colors = ConfigColors{}
		theme, err = resolveTheme(wm.Cfg)
		if err != nil {
			// A broken user override of the default theme must not prevent startup.
			theme = mustBuiltinTheme(defaultThemeName)
		}
	}
	wm.setTheme(theme)
	wm.plugins = newDefaultPluginHost()
	if err := wm.plugins.SyncConfig(wm, wm.Cfg); err != nil {
		log.Printf("Plugin initialization warning: %v", err)
	}
	wm.publishIPCSnapshot()
	return wm
}

// internAtoms interns standard ICCCM and EWMH atoms used by PapyrWM in a
// single pipelined X11 round-trip.
func (wm *PapyrWM) internAtoms() {
	if wm.X == nil {
		return
	}
	defs := []struct {
		name string
		dst  *xproto.Atom
	}{
		{"WM_PROTOCOLS", &wm.wmProtocolsAtom},
		{"WM_DELETE_WINDOW", &wm.wmDeleteWindowAtom},
		{"WM_TAKE_FOCUS", &wm.wmTakeFocusAtom},
		{"WM_STATE", &wm.wmStateAtom},
		{"WM_CLIENT_LEADER", &wm.wmClientLeaderAtom},
		{"_NET_WM_STATE", &wm.netWMStateAtom},
		{"_NET_WM_STATE_FULLSCREEN", &wm.netWMStateFullscreenAtom},
		{"_NET_WM_WINDOW_TYPE", &wm.netWMWindowTypeAtom},
		{"_NET_WM_WINDOW_TYPE_DESKTOP", &wm.netWMWindowTypeDesktopAtom},
		{"_NET_WM_WINDOW_TYPE_DOCK", &wm.netWMWindowTypeDockAtom},
		{"_NET_WM_WINDOW_TYPE_TOOLBAR", &wm.netWMWindowTypeToolbarAtom},
		{"_NET_WM_WINDOW_TYPE_MENU", &wm.netWMWindowTypeMenuAtom},
		{"_NET_WM_WINDOW_TYPE_UTILITY", &wm.netWMWindowTypeUtilityAtom},
		{"_NET_WM_WINDOW_TYPE_SPLASH", &wm.netWMWindowTypeSplashAtom},
		{"_NET_WM_WINDOW_TYPE_DIALOG", &wm.netWMWindowTypeDialogAtom},
		{"_NET_WM_WINDOW_TYPE_DROPDOWN_MENU", &wm.netWMWindowTypeDropdownMenuAtom},
		{"_NET_WM_WINDOW_TYPE_POPUP_MENU", &wm.netWMWindowTypePopupMenuAtom},
		{"_NET_WM_WINDOW_TYPE_TOOLTIP", &wm.netWMWindowTypeTooltipAtom},
		{"_NET_WM_WINDOW_TYPE_NOTIFICATION", &wm.netWMWindowTypeNotificationAtom},
		{"_NET_WM_WINDOW_TYPE_COMBO", &wm.netWMWindowTypeComboAtom},
		{"_NET_WM_WINDOW_TYPE_DND", &wm.netWMWindowTypeDNDAtom},
		{"_NET_FRAME_EXTENTS", &wm.netFrameExtentsAtom},
		{"_NET_WM_NAME", &wm.netWMNameAtom},
		{"UTF8_STRING", &wm.utf8StringAtom},
		{"_NET_DESKTOP_VIEWPORT", &wm.netDesktopViewportAtom},
		{"_NET_WORKAREA", &wm.netWorkareaAtom},
		{"_NET_DESKTOP_GEOMETRY", &wm.netDesktopGeometryAtom},
		{"_NET_CURRENT_DESKTOP", &wm.netCurrentDesktopAtom},
		{"_NET_NUMBER_OF_DESKTOPS", &wm.netNumberOfDesktopsAtom},
		{"_NET_WM_DESKTOP", &wm.netWMDesktopAtom},
		{"PAPYRWM_ANIM_TICK", &wm.animTickAtom},
		{"PAPYRWM_IPC_COMMAND", &wm.ipcCommandAtom},
		{"PAPYRWM_MINIMAP_HIDE", &wm.minimapHideAtom},
	}
	cookies := make([]xproto.InternAtomCookie, len(defs))
	for i, d := range defs {
		cookies[i] = xproto.InternAtom(wm.X.Conn(), false, uint16(len(d.name)), d.name)
	}
	for i, c := range cookies {
		reply, err := c.Reply()
		if err != nil {
			log.Fatalf("Failed to intern atom %q: %v", defs[i].name, err)
		}
		*defs[i].dst = reply.Atom
	}
}
