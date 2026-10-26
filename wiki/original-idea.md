---
id: original-idea
title: Original Idea (Historical v0 Prompt)
type: concept
lifecycle: legacy
description: "Historical v0 prompt and early scaffold used to bootstrap PapyrWM."
created: "2026-08-02"
updated: "2026-10-16"
tags: [historical]
---

> ⚠️ **STATUS: LEGACY** — Historical context. Do not treat as current behavior.

# Original Idea (Historical v0 Prompt)

This page preserves the initial prompt and early scaffold used to bootstrap PapyrWM.
It is historical context, not the current implementation spec. Current execution and
audit tracking live in [`docker_audit_plan.md`](docker_audit_plan.md).

> **Related:** [`paperwm-concepts.md`](paperwm-concepts.md) — concept evaluation · [`frame-decorations.md`](frame-decorations.md) — frame decoration design

Please write a complete, production-ready Go program for a minimalist X11 paper-style window manager named "PapyrWM", along with  
 a comprehensive Makefile.                                                                                                          
                                                                                                                                    
 ### WM Architecture & Functional Requirements:                                                                                     
                                                                                                                                    
 1. Canvas Model: Windows are arranged in an infinite horizontal ribbon (1D slice). Each window gets a fixed width (50% of screen   
    width) and 100% of screen height (minus gaps).                                                                                  
 2. Panning & Layout: Switching focus or panning shifts the "camera" horizontally to keep the active window centered on screen.     
 3. Gaps & Visual Focus:                                                                                                            
     - Configurable margins/gaps (16px) around windows.                                                                             
     - Distinct 2px borders: Active/Focused window gets a Cyan border (0x00AFFF), inactive windows get Dark Gray (0x333333).        
 4. Interactions & Bindings (via xgbutil):                                                                                          
     - Super + Return: Launch terminal (st or alacritty).                                                                           
     - Super + H / Super + L: Pan focus left and right.                                                                             
     - Super + Mouse Scroll (Button 4/5 or Horizontal Tilt 6/7): Mouse-wheel horizontal panning.                                    
     - Super + Left Click Drag: Interactively drag a paper strip left or right to swap its position in the ribbon.                  
     - Super + Shift + S: Save current workspace session to ~/.config/papyrwm/session.json.                                        
 5. Session Persistence:                                                                                                            
     - Save WM_CLASS and executable commands on Super + Shift + S.                                                                  
     - On startup, read ~/.config/papyrwm/session.json and re-launch saved applications sequentially in order.                     
                                                                                                                                    
 ### Build Tooling (Makefile Requirements):                                                                                         
                                                                                                                                    
 Include a well-structured Makefile at the root with the following targets:                                                         
 - all / build: Compiles the binary to ./bin/papyrwm.                                                                              
 - run: Runs the WM targeting display :1 (DISPLAY=:1 ./bin/papyrwm).                                                               
 - test-xephyr: Starts a nested Xephyr X11 server on display :1 at 1280x720 in the background.                                      
 - dev: Builds the binary, launches Xephyr, and runs PapyrWM inside Xephyr for instant testing.                                    
 - clean: Removes compiled binaries and build artifacts.                                                                            
 - install / uninstall: Installs the compiled binary to /usr/local/bin and creates an XSession desktop entry at                     
   /usr/share/xsessions/papyrwm.desktop.                                                                                           
                                                                                                                                    
 Provide the full Go code in main.go and the exact contents of the Makefile. 

 --- main.go ---

package main

import (
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/mousebind"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

type SavedWindow struct {
	Class string `json:"class"`
	Exec  string `json:"exec"`
}

type SessionState struct {
	FocusedIdx int           `json:"focused_idx"`
	Windows    []SavedWindow `json:"windows"`
}

type PapyrWM struct {
	X            *xgbutil.XUtil
	Windows      []xproto.Window
	FocusIdx     int
	ScreenWidth  int
	ScreenHeight int
	WinWidth     int
	Gap          int
	BorderWidth  int

	// Drag state
	IsDragging bool
	DragStartX int
	DragWinIdx int
}

func main() {
	X, err := xgbutil.NewConn()
	if err != nil {
		log.Fatal(err)
	}
	defer X.Conn().Close()

	keybind.Initialize(X)
	mousebind.Initialize(X)

	wm := &PapyrWM{
		X:            X,
		ScreenWidth:  int(X.Setup().Roots[0].WidthInPixels),
		ScreenHeight: int(X.Setup().Roots[0].HeightInPixels),
		Gap:          16,
		BorderWidth:  2,
	}

	wm.WinWidth = (wm.ScreenWidth / 2) - (wm.Gap * 2)

	root := xwindow.New(X, X.RootWin())

	err = root.Listen(
		xproto.EventMaskSubstructureRedirect |
			xproto.EventMaskPointerMotion,
	)
	if err != nil {
		log.Fatalf("Another WM is running: %v", err)
	}

	// 1. Window Mapping Handlers
	xevent.MapRequestFun(func(X *xgbutil.XUtil, e xevent.MapRequestEvent) {
		wm.Windows = append(wm.Windows, e.Window)
		xwindow.New(X, e.Window).Map()
		if wm.FocusIdx >= len(wm.Windows) {
			wm.FocusIdx = len(wm.Windows) - 1
		}
		wm.Relayout()
	}).Connect(X, root.Id)

	xevent.UnmapNotifyFun(func(X *xgbutil.XUtil, e xevent.UnmapNotifyEvent) {
		wm.removeWindow(e.Window)
		wm.Relayout()
	}).Connect(X, root.Id)

	// 2. Keybindings
	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		exec.Command("st").Start()
	}).Connect(X, root.Id, "Mod4-Return", true)

	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.ScrollLeft()
	}).Connect(X, root.Id, "Mod4-h", true)

	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.ScrollRight()
	}).Connect(X, root.Id, "Mod4-l", true)

	keybind.KeyPressFun(func(X *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.SaveSession()
	}).Connect(X, root.Id, "Mod4-Shift-s", true)

	// 3. Mouse Wheel Navigation
	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.ScrollRight()
	}).Connect(X, root.Id, "Mod4-5", true, true)

	mousebind.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.ScrollLeft()
	}).Connect(X, root.Id, "Mod4-4", true, true)

	// 4. Drag-to-Reorder Handlers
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

		totalStripWidth := wm.WinWidth + (wm.Gap * 2) + (wm.BorderWidth * 2)
		threshold := totalStripWidth / 2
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

	// 5. Restore session on startup
	wm.LoadSession()

	log.Println("PapyrWM running...")
	xevent.Main(X)
}

func (wm *PapyrWM) ScrollRight() {
	if wm.FocusIdx < len(wm.Windows)-1 {
		wm.FocusIdx++
		wm.Relayout()
	}
}

func (wm *PapyrWM) ScrollLeft() {
	if wm.FocusIdx > 0 {
		wm.FocusIdx--
		wm.Relayout()
	}
}

func (wm *PapyrWM) swapWindows(i, j int) {
	wm.Windows[i], wm.Windows[j] = wm.Windows[j], wm.Windows[i]
}

func (wm *PapyrWM) findWindowIndexAt(rootX int16) int {
	if len(wm.Windows) == 0 {
		return -1
	}

	totalStripWidth := wm.WinWidth + (wm.Gap * 2) + (wm.BorderWidth * 2)
	cameraX := (wm.FocusIdx * totalStripWidth) - (wm.ScreenWidth/2 - totalStripWidth/2)

	for i := range wm.Windows {
		screenX := wm.Gap + (i * totalStripWidth) - cameraX
		if int(rootX) >= screenX && int(rootX) <= screenX+wm.WinWidth {
			return i
		}
	}
	return wm.FocusIdx
}

func (wm *PapyrWM) Relayout() {
	if len(wm.Windows) == 0 {
		return
	}

	totalStripWidth := wm.WinWidth + (wm.Gap * 2) + (wm.BorderWidth * 2)
	cameraX := (wm.FocusIdx * totalStripWidth) - (wm.ScreenWidth/2 - totalStripWidth/2)

	for i, winId := range wm.Windows {
		screenX := wm.Gap + (i * totalStripWidth) - cameraX
		screenY := wm.Gap
		availHeight := wm.ScreenHeight - (wm.Gap * 2) - (wm.BorderWidth * 2)

		win := xwindow.New(wm.X, winId)
		win.MoveResize(screenX, screenY, wm.WinWidth, availHeight)
		win.Configure(xproto.ConfigWindowBorderWidth, wm.BorderWidth)

		if i == wm.FocusIdx {
			xproto.ChangeWindowAttributes(wm.X.Conn(), winId, xproto.CwBorderPixel, []uint32{0x00AFFF})
			win.Focus()
		} else {
			xproto.ChangeWindowAttributes(wm.X.Conn(), winId, xproto.CwBorderPixel, []uint32{0x333333})
		}
	}
}

func (wm *PapyrWM) SaveSession() {
	session := SessionState{
		FocusedIdx: wm.FocusIdx,
		Windows:    make([]SavedWindow, 0, len(wm.Windows)),
	}

	for _, winId := range wm.Windows {
		wmClass, err := icccm.WmClassGet(wm.X, winId)
		if err == nil && wmClass != nil {
			execCmd := strings.ToLower(wmClass.Class)
			session.Windows = append(session.Windows, SavedWindow{
				Class: wmClass.Class,
				Exec:  execCmd,
			})
		}
	}

	home, _ := os.UserHomeDir()
	configDir := filepath.Join(home, ".config", "papyrwm")
	os.MkdirAll(configDir, 0755)

	data, _ := json.MarshalIndent(session, "", "  ")
	os.WriteFile(filepath.Join(configDir, "session.json"), data, 0644)
	log.Println("Session saved successfully!")
}

func (wm *PapyrWM) LoadSession() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	sessionFile := filepath.Join(home, ".config", "papyrwm", "session.json")

	data, err := os.ReadFile(sessionFile)
	if err != nil {
		log.Println("No saved session found. Starting fresh.")
		return
	}

	var session SessionState
	if err := json.Unmarshal(data, &session); err != nil {
		log.Printf("Failed to parse session file: %v\n", err)
		return
	}

	log.Printf("Restoring session with %d windows...\n", len(session.Windows))

	for _, win := range session.Windows {
		if win.Exec == "" {
			continue
		}
		cmd := exec.Command(win.Exec)
		if err := cmd.Start(); err != nil {
			log.Printf("Failed to restore app '%s': %v\n", win.Exec, err)
		}
	}

	wm.FocusIdx = session.FocusedIdx
}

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

 ---

 test:

 2.Build PapyrWM:Compile binary using Makefile or Go.In your project folder, compile the binary using make (or go build directly):Bashmake build
`# or: go build -o bin/papyrwm main.go`
3.Launch Xephyr Test Server:Creates a nested window inside your KDE Plasma session.Start a nested X11 server on display :1:BashXephyr -ac -br -noreset -screen 1280x720 :1 &
A blank black/gray window will appear on your desktop.4.Run PapyrWM in Xephyr:Target display :1.Target PapyrWM to display :1 using make run or running the binary directly:Bashmake run
`# or: DISPLAY=:1 ./bin/papyrwm`
5.Test Interactions Inside Xephyr:Konsole is pre-installed on Kubuntu.Click inside the Xephyr window to focus it. Since Konsole is the default terminal in Kubuntu, you can test spawning windows by opening Konsole explicitly into display :1 from another terminal tab:BashDISPLAY=:1 konsole &
Once windows appear, test your controls:Super + H / Super + L: Focus left / right.Super + Mouse Scroll: Pan horizontally across paper strips.Super + Left Click & Drag: Drag a window left/right to swap its ribbon order.Super + Shift + S: Save session state.