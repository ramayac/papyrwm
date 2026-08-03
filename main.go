package main

import (
	"bufio"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/mousebind"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"

	"papyrwm/anim"
)

// ---------------------------------------------------------------------------
// Window manager
// ---------------------------------------------------------------------------

// PapyrWM is the core window manager state.
type PapyrWM struct {
	X             *xgbutil.XUtil
	Cfg           Config
	Windows       []xproto.Window
	FocusIdx      int
	ScreenWidth   int
	ScreenHeight  int
	WinWidth      int
	widthRatioIdx int // index into widthRatios (0=25%, 1=33%, 2=50%, 3=75%)

	// Parsed colours (populated from Cfg on startup).
	BgColor        uint32
	BorderActive   uint32
	BorderInactive uint32

	// Drag state
	IsDragging bool
	DragStartX int
	DragWinIdx int

	// Camera animation
	animating   bool
	animCameraX float64
	animMu      sync.Mutex
	animGen     int

	// Cached atoms for WM_DELETE_WINDOW protocol.
	wmProtocolsAtom    xproto.Atom
	wmDeleteWindowAtom xproto.Atom

	// Connection health — set atomically when the X server disconnects.
	// All X-dependent functions check this before making protocol calls.
	xDead atomic.Bool
}

func main() {
	X, err := xgbutil.NewConn()
	if err != nil {
		log.Fatal(err)
	}
	defer X.Conn().Close()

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

	wm := &PapyrWM{
		X:              X,
		Cfg:            cfg,
		ScreenWidth:    int(X.Setup().Roots[0].WidthInPixels),
		ScreenHeight:   int(X.Setup().Roots[0].HeightInPixels),
		BgColor:        bg,
		BorderActive:   ba,
		BorderInactive: bi,
		widthRatioIdx:  defaultWidthRatioIdx, // start at 50%
	}
	wm.WinWidth = wm.computeWinWidth()

	// Intern standard ICCCM atoms.
	wm.wmProtocolsAtom = internAtom(X, "WM_PROTOCOLS")
	wm.wmDeleteWindowAtom = internAtom(X, "WM_DELETE_WINDOW")

	root := xwindow.New(X, X.RootWin())

	err = root.Listen(
		xproto.EventMaskSubstructureRedirect |
			xproto.EventMaskPointerMotion |
			xproto.EventMaskButtonPress |
			xproto.EventMaskButtonRelease,
	)
	if err != nil {
		log.Fatalf("Another WM is running: %v", err)
	}

	// -------------------------------------------------------------------
	// 1. Window Mapping / Unmapping
	// -------------------------------------------------------------------

	xevent.MapRequestFun(func(X *xgbutil.XUtil, e xevent.MapRequestEvent) {
		if wm.isOverrideRedirect(e.Window) {
			// Floating / popup window (dmenu, rofi, tooltips, etc.) —
			// map it but don't tile it.
			xwindow.New(X, e.Window).Map()
			return
		}
		wm.Windows = append(wm.Windows, e.Window)
		xwindow.New(X, e.Window).Map()
		idx := len(wm.Windows) - 1
		wm.focusAndAnimate(idx)
	}).Connect(X, root.Id)

	xevent.UnmapNotifyFun(func(X *xgbutil.XUtil, e xevent.UnmapNotifyEvent) {
		wm.removeWindow(e.Window)
		wm.Relayout()
	}).Connect(X, root.Id)

	// -------------------------------------------------------------------
	// 2. Keybindings
	// -------------------------------------------------------------------

	// Terminal
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		terms := cfg.Terminals
		if len(terms) == 0 {
			terms = []string{"konsole", "st", "alacritty", "xterm"}
		}
		for _, term := range terms {
			if err := spawn(term); err == nil {
				log.Printf("Launched terminal: %s", term)
				return
			}
			log.Printf("Terminal '%s' not available: %v", term, err)
		}
		log.Println("ERROR: No terminal found")
	}).Connect(X, root.Id, cfg.Keys.Terminal, true)

	// Runner
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		for _, r := range []string{"dmenu_run", "rofi -show run", "wofi --show drun"} {
			parts := strings.Fields(r)
			if err := spawn(parts[0], parts[1:]...); err == nil {
				log.Printf("Launched runner: %s", r)
				return
			}
		}
		log.Println("No runner found — install dmenu, rofi, or wofi")
	}).Connect(X, root.Id, cfg.Keys.Runner, true)

	// Focus left / right
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.ScrollLeft()
	}).Connect(X, root.Id, cfg.Keys.FocusLeft, true)

	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.ScrollRight()
	}).Connect(X, root.Id, cfg.Keys.FocusRight, true)

	// Toggle wider (deprecated — kept for backward compat)
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.CycleWidth()
	}).Connect(X, root.Id, cfg.Keys.ToggleWider, true)

	// Cycle width (PaperWM-style cyclic ratios)
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.CycleWidth()
	}).Connect(X, root.Id, cfg.Keys.CycleWidth, true)

	// Save session
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.SaveSession()
	}).Connect(X, root.Id, cfg.Keys.SaveSession, true)

	// Quit PapyrWM
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.Quit()
	}).Connect(X, root.Id, cfg.Keys.Quit, true)

	// Clear session & close all windows
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.ClearSession()
	}).Connect(X, root.Id, cfg.Keys.ClearSession, true)

	// Close focused window
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.CloseFocusedWindow()
	}).Connect(X, root.Id, cfg.Keys.CloseWindow, true)

	// -------------------------------------------------------------------
	// 3. Mouse Wheel
	// -------------------------------------------------------------------

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.ScrollRight()
	}).Connect(X, root.Id, "Mod4-5", true, true)

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.ScrollLeft()
	}).Connect(X, root.Id, "Mod4-4", true, true)

	// -------------------------------------------------------------------
	// 4. Drag-to-Reorder
	// -------------------------------------------------------------------

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		clickIdx := wm.findWindowIndexAt(e.RootX)
		if clickIdx != -1 {
			wm.IsDragging = true
			wm.DragStartX = int(e.RootX)
			wm.DragWinIdx = clickIdx
			wm.FocusIdx = clickIdx
			wm.Relayout()
		}
	}).Connect(X, root.Id, "Mod4-1", true, true)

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
		wm.IsDragging = false
	}).Connect(X, root.Id, "Mod4-1", true, true)

	// Safety net: clear drag state on ANY button-1 release, even if Super
	// was released first (prevents stuck pointer grab / X cursor).
	// sync=false: don't freeze the pointer — let the event through to the app.
	mousebind.ButtonReleaseFun(func(X *xgbutil.XUtil, e xevent.ButtonReleaseEvent) {
		wm.IsDragging = false
	}).Connect(X, root.Id, "1", false, false)

	// -------------------------------------------------------------------
	// 4b. Click-to-focus
	// -------------------------------------------------------------------
	// sync=false: don't freeze the pointer — the app still receives the click.

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		clickIdx := wm.findWindowIndexAt(e.RootX)
		if clickIdx != -1 && clickIdx != wm.FocusIdx {
			wm.focusAndAnimate(clickIdx)
		}
	}).Connect(X, root.Id, "1", false, false)

	// -------------------------------------------------------------------
	// 4b. Background scroll
	// -------------------------------------------------------------------

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.ScrollRight()
	}).Connect(X, root.Id, "5", true, true)

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.ScrollLeft()
	}).Connect(X, root.Id, "4", true, true)

	// -------------------------------------------------------------------
	// 5. Startup
	// -------------------------------------------------------------------

	wm.setupRootBackground()
	wm.LoadSession()
	wm.runAutostart()

	log.Println("PapyrWM running...")
	xevent.Main(X)

	// X connection died (server shutdown, Xephyr killed, etc.).
	// Signal all goroutines to stop making X calls.
	wm.xDead.Store(true)
	log.Println("X connection closed — shutting down.")
}

// ---------------------------------------------------------------------------
// Navigation
// ---------------------------------------------------------------------------

func (wm *PapyrWM) ScrollRight() {
	if wm.FocusIdx < len(wm.Windows)-1 {
		wm.FocusIdx++
		wm.animateTo(wm.FocusIdx)
	}
}

func (wm *PapyrWM) ScrollLeft() {
	if wm.FocusIdx > 0 {
		wm.FocusIdx--
		wm.animateTo(wm.FocusIdx)
	}
}

func (wm *PapyrWM) focusAndAnimate(idx int) {
	if idx < 0 || idx >= len(wm.Windows) {
		return
	}
	wm.FocusIdx = idx
	wm.animateTo(idx)
}

func (wm *PapyrWM) animateTo(targetIdx int) {
	if wm.xDead.Load() || wm.X == nil || len(wm.Windows) == 0 {
		wm.Relayout()
		return
	}

	targetCam := float64((targetIdx * wm.stripWidth()) - (wm.ScreenWidth/2 - wm.stripWidth()/2))

	wm.animMu.Lock()
	currentCam := float64(wm.cameraX())
	gen := wm.animGen + 1
	wm.animGen = gen
	wm.animating = true
	wm.animCameraX = currentCam
	wm.animMu.Unlock()

	go func(gen int) {
		tw := anim.New(currentCam, targetCam, 180*time.Millisecond, anim.EaseOutCubic)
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
			wm.Relayout()
		}
		if wm.xDead.Load() {
			return
		}
		wm.animMu.Lock()
		if wm.animGen == gen {
			wm.animating = false
		}
		wm.animMu.Unlock()
		wm.Relayout()
	}(gen)
}

func (wm *PapyrWM) swapWindows(i, j int) {
	wm.Windows[i], wm.Windows[j] = wm.Windows[j], wm.Windows[i]
}

// ---------------------------------------------------------------------------
// Window lifecycle helpers
// ---------------------------------------------------------------------------

// isOverrideRedirect returns true if the window has the override-redirect
// flag set (used by dmenu, rofi, tooltips, and other floating/popup windows
// that should not be tiled).
func (wm *PapyrWM) isOverrideRedirect(winID xproto.Window) bool {
	attrs, err := xproto.GetWindowAttributes(wm.X.Conn(), winID).Reply()
	if err != nil {
		return false
	}
	return attrs.OverrideRedirect
}

// CloseFocusedWindow sends a WM_DELETE_WINDOW request to the currently
// focused window, asking it to close gracefully.
func (wm *PapyrWM) CloseFocusedWindow() {
	if wm.FocusIdx < 0 || wm.FocusIdx >= len(wm.Windows) {
		return
	}
	winID := wm.Windows[wm.FocusIdx]
	wm.sendDeleteWindow(winID)
}

// sendDeleteWindow sends WM_DELETE_WINDOW to a single window.
func (wm *PapyrWM) sendDeleteWindow(winID xproto.Window) {
	// Check if the window supports WM_DELETE_WINDOW.
	cookie := xproto.GetProperty(wm.X.Conn(), false, winID,
		wm.wmProtocolsAtom, xproto.AtomAtom, 0, 1024)
	reply, err := cookie.Reply()
	if err == nil && reply != nil {
		for _, atom := range reply.Value {
			if xproto.Atom(atom) == wm.wmDeleteWindowAtom {
				cm, err := xevent.NewClientMessage(32, winID, wm.wmProtocolsAtom, int(wm.wmDeleteWindowAtom))
				if err == nil {
					xproto.SendEvent(wm.X.Conn(), false, winID,
						xproto.EventMaskNoEvent, string(cm.Bytes()))
					log.Printf("Sent WM_DELETE_WINDOW to window %d", winID)
					return
				}
			}
		}
	}
	// Fallback: kill the client forcefully.
	log.Printf("Window %d does not support WM_DELETE_WINDOW — killing client", winID)
	xproto.KillClient(wm.X.Conn(), uint32(winID))
}

// Quit saves the current session and exits PapyrWM cleanly.
func (wm *PapyrWM) Quit() {
	wm.SaveSession()
	log.Println("Quitting PapyrWM…")
	wm.xDead.Store(true)
	os.Exit(0)
}

// ClearSession closes all managed windows, deletes the saved session file,
// and resets to a blank slate. Does not exit PapyrWM.
func (wm *PapyrWM) ClearSession() {
	log.Println("Clearing session — closing all windows…")

	for _, winID := range wm.Windows {
		wm.sendDeleteWindow(winID)
	}
	wm.Windows = nil
	wm.FocusIdx = 0

	sessionPath := filepath.Join(configDir(), "session.json")
	if err := os.Remove(sessionPath); err == nil {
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
		return
	}
	defer f.Close()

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
		if err := spawn(parts[0], parts[1:]...); err != nil {
			log.Printf("autostart: failed to launch '%s': %v", line, err)
		} else {
			log.Printf("autostart: launched '%s'", line)
		}
	}
	if err := scanner.Err(); err != nil {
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

func (wm *PapyrWM) removeWindow(id xproto.Window) {
	for i, w := range wm.Windows {
		if w == id {
			wm.Windows = append(wm.Windows[:i], wm.Windows[i+1:]...)
			if wm.FocusIdx >= len(wm.Windows) && wm.FocusIdx > 0 {
				wm.FocusIdx--
			}
			break
		}
	}
}
