# Windows 2.x-Style Frame Decorations for PapyrWM

Add retro Windows 2.x / ratpoison-style window decorations with 1-bit depth bitmap corner buttons. The WM transitions from a simple border-only model to a **reparenting window manager** that wraps each client window in a frame with four corner buttons.

> **Related:** [`colors.md`](colors.md) — colour theming · [`keyboard-mappings.md`](keyboard-mappings.md) — button actions · [`margins.md`](margins.md) — border & gap layout · [`lessons.md`](lessons.md) — CopyPlane depth bug, sub-windows vs direct drawing · [`fixplan.md`](fixplan.md) — reparenting integration plan

## Resolved Decisions

- **No title bar** for now — placeholder structure only, title bar height = 0
- **No font/text rendering** — buttons only, no window name display
- **Colors** — buttons use existing `border_active` / `border_inactive` colors (no new config keys)
- **Minimize** — collapse to a narrow strip in the ribbon (Option B)

## Visual Design

```
┌─[▼]──────────────────────[✕]─┐   ← Top edge: minimize (left), close (right)
│                               │
│       Client Window           │   ← Client reparented inside frame
│                               │
└─[◄]──────────────────────[►]─┘   ← Bottom edge: slide-left (left), slide-right (right)
```

- **Top-left button (▼):** Minimize (collapse to narrow strip)
- **Top-right button (✕):** Close (calls existing `sendDeleteWindow`)
- **Bottom-left button (◄):** Slide left (`ScrollLeft`)
- **Bottom-right button (►):** Slide right (`ScrollRight`)
- **All graphics:** 1-bit depth XBM-style bitmaps, drawn via `xproto.CopyPlane`

## User Review Required

> [!IMPORTANT]
> **Reparenting is a fundamental architectural change.** The current WM manages client windows directly (no frame windows). This plan introduces frame windows as parents of client windows. Every place that references `wm.Windows[i]` must be audited — some should reference the frame, others the client.

> [!WARNING]
> **Button bar heights eat into client area.** With top and bottom button bars (e.g. 16px each), `windowHeight()` shrinks by 32px total. Existing windows will be slightly shorter.

---

## Proposed Changes

### [NEW] [frame.go](file:///mnt/plex_media/git/papyrwm/frame.go) — Frame Window Management

Core new file (~250–300 lines).

**Data structures:**

```go
// Frame wraps a client window with decorations.
type Frame struct {
    FrameID   xproto.Window // The outer frame window (parent)
    ClientID  xproto.Window // The original client window (reparented child)
    BtnMin    xproto.Window // Top-left: minimize button
    BtnClose  xproto.Window // Top-right: close button
    BtnLeft   xproto.Window // Bottom-left: slide left button
    BtnRight  xproto.Window // Bottom-right: slide right button
    Minimized bool          // True if collapsed to narrow strip

    // Placeholder for future title bar
    // TitleBar xproto.Window
    // Title    string
}

// buttonSize is the square dimension of corner buttons (pixels).
const buttonSize = 16
```

**Key functions:**

```go
func (wm *PapyrWM) createFrame(clientID xproto.Window, x, y, w, h int) (*Frame, error)
func (wm *PapyrWM) destroyFrame(f *Frame)
func (wm *PapyrWM) resizeFrame(f *Frame, x, y, w, h int)
func (wm *PapyrWM) drawButton(drawable xproto.Window, bitmap []byte, w, h uint16, fg, bg uint32)
func (wm *PapyrWM) redrawButtons(f *Frame, active bool)
func (wm *PapyrWM) toggleMinimize(f *Frame)
func (wm *PapyrWM) frameForIndex(idx int) *Frame
```

**createFrame sketch:**

```go
func (wm *PapyrWM) createFrame(clientID xproto.Window, x, y, w, h int) (*Frame, error) {
    bw := wm.Cfg.BorderWidth
    bs := buttonSize
    frameW, frameH := w, h + bs + bs  // top buttons + client + bottom buttons

    // 1. Create frame window (child of root)
    frameID, _ := xproto.NewWindowId(wm.X.Conn())
    xproto.CreateWindow(wm.X.Conn(),
        xproto.WindowClassCopyFromParent, frameID, wm.X.RootWin(),
        int16(x), int16(y), uint16(frameW), uint16(frameH), uint16(bw),
        xproto.WindowClassInputOutput, 0,
        xproto.CwBackPixel|xproto.CwEventMask,
        []uint32{wm.BgColor,
            xproto.EventMaskExposure | xproto.EventMaskSubstructureRedirect})

    // 2. Create 4 button sub-windows at corners of the frame
    btnMinID := createButtonWindow(wm, frameID, 0, 0, bs)                    // top-left
    btnCloseID := createButtonWindow(wm, frameID, w-bs, 0, bs)               // top-right
    btnLeftID := createButtonWindow(wm, frameID, 0, frameH-bs, bs)           // bottom-left
    btnRightID := createButtonWindow(wm, frameID, w-bs, frameH-bs, bs)       // bottom-right

    // 3. Reparent client into frame, below top button row
    xproto.ReparentWindow(wm.X.Conn(), clientID, frameID, 0, int16(bs))

    // 4. Map everything
    for _, id := range []xproto.Window{btnMinID, btnCloseID, btnLeftID, btnRightID, frameID} {
        xproto.MapWindow(wm.X.Conn(), id)
    }

    // 5. Wire ButtonPress on each button + Expose for bitmap redraw
    // ... (see button event wiring section) ...

    return &Frame{FrameID: frameID, ClientID: clientID,
        BtnMin: btnMinID, BtnClose: btnCloseID,
        BtnLeft: btnLeftID, BtnRight: btnRightID}, nil
}

func createButtonWindow(wm *PapyrWM, parent xproto.Window, x, y, size int) xproto.Window {
    id, _ := xproto.NewWindowId(wm.X.Conn())
    xproto.CreateWindow(wm.X.Conn(),
        xproto.WindowClassCopyFromParent, id, parent,
        int16(x), int16(y), uint16(size), uint16(size), 0,
        xproto.WindowClassInputOutput, 0,
        xproto.CwBackPixel|xproto.CwEventMask,
        []uint32{wm.BgColor,
            xproto.EventMaskExposure | xproto.EventMaskButtonPress})
    return id
}
```

**1-bit bitmap data (16×16 XBM, 32 bytes each):**

```go
// Minimize: horizontal dash/bar (─)
var bitmapMinimize = []byte{ /* 32 bytes, LSB-first */ }

// Close: X mark (✕)
var bitmapClose = []byte{ /* 32 bytes */ }

// Slide left: left arrow (◄)
var bitmapSlideLeft = []byte{ /* 32 bytes */ }

// Slide right: right arrow (►)
var bitmapSlideRight = []byte{ /* 32 bytes */ }
```

**Drawing with CopyPlane:**

```go
func (wm *PapyrWM) drawButton(drawable xproto.Window, bitmap []byte, w, h uint16, fg, bg uint32) {
    pixID, _ := xproto.NewPixmapId(wm.X.Conn())
    xproto.CreatePixmap(wm.X.Conn(), 1, pixID, xproto.Drawable(drawable), w, h)

    gcBit, _ := xproto.NewGcontextId(wm.X.Conn())
    xproto.CreateGC(wm.X.Conn(), gcBit, xproto.Drawable(pixID),
        xproto.GcForeground|xproto.GcBackground, []uint32{1, 0})
    xproto.PutImage(wm.X.Conn(), xproto.ImageFormatXYBitmap,
        xproto.Drawable(pixID), gcBit, w, h, 0, 0, 0, 1, bitmap)

    gcWin, _ := xproto.NewGcontextId(wm.X.Conn())
    xproto.CreateGC(wm.X.Conn(), gcWin, xproto.Drawable(drawable),
        xproto.GcForeground|xproto.GcBackground, []uint32{fg, bg})
    xproto.CopyPlane(wm.X.Conn(), xproto.Drawable(pixID),
        xproto.Drawable(drawable), gcWin, 0, 0, w, h, 0, 0, 1)

    xproto.FreeGC(wm.X.Conn(), gcBit)
    xproto.FreeGC(wm.X.Conn(), gcWin)
    xproto.FreePixmap(wm.X.Conn(), pixID)
}

func (wm *PapyrWM) redrawButtons(f *Frame, active bool) {
    var fg, bg uint32
    if active {
        fg, bg = wm.BorderActive, wm.BgColor
    } else {
        fg, bg = wm.BorderInactive, wm.BgColor
    }
    bs := uint16(buttonSize)
    wm.drawButton(f.BtnMin, bitmapMinimize, bs, bs, fg, bg)
    wm.drawButton(f.BtnClose, bitmapClose, bs, bs, fg, bg)
    wm.drawButton(f.BtnLeft, bitmapSlideLeft, bs, bs, fg, bg)
    wm.drawButton(f.BtnRight, bitmapSlideRight, bs, bs, fg, bg)
}
```

---

### [MODIFY] [main.go](file:///mnt/plex_media/git/papyrwm/main.go) — Reparenting Integration

**PapyrWM struct (lines 35–81):**
```diff
 type PapyrWM struct {
     // ... existing fields ...
+    Frames        map[xproto.Window]*Frame     // clientID → Frame
+    frameToClient map[xproto.Window]xproto.Window // frameID → clientID
 }
```

**MapRequest handler (lines 216–295) — replace bare Map with createFrame:**
```diff
-    xwindow.New(X, e.Window).Map()
+    frame, err := wm.createFrame(e.Window, 0, 0, wm.windowWidth(idx), wm.windowHeight())
+    if err != nil {
+        xwindow.New(X, e.Window).Map() // fallback
+    } else {
+        wm.Frames[e.Window] = frame
+        wm.frameToClient[frame.FrameID] = e.Window
+    }
```

**UnmapNotify / DestroyNotify (lines 270–292) — add frame cleanup:**
```diff
+    if f, ok := wm.Frames[ev.Window]; ok {
+        wm.destroyFrame(f)
+        delete(wm.Frames, ev.Window)
+        delete(wm.frameToClient, f.FrameID)
+    }
```

**Button event wiring (in createFrame):**
```go
xevent.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
    wm.sendDeleteWindow(frame.ClientID)
}).Connect(X, frame.BtnClose)

xevent.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
    wm.toggleMinimize(frame)
}).Connect(X, frame.BtnMin)

xevent.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
    wm.ScrollLeft()
}).Connect(X, frame.BtnLeft)

xevent.ButtonPressFun(func(X *xgbutil.XUtil, e xevent.ButtonPressEvent) {
    wm.ScrollRight()
}).Connect(X, frame.BtnRight)

// Expose handler for button redraw
for _, btnID := range []xproto.Window{frame.BtnMin, frame.BtnClose, frame.BtnLeft, frame.BtnRight} {
    xevent.ExposeFun(func(X *xgbutil.XUtil, e xevent.ExposeEvent) {
        wm.redrawButtons(frame, wm.FocusIdx == idx)
    }).Connect(X, btnID)
}
```

**Init maps at startup (around line 145):**
```diff
+    wm.Frames = make(map[xproto.Window]*Frame)
+    wm.frameToClient = make(map[xproto.Window]xproto.Window)
```

---

### [MODIFY] [layout.go](file:///mnt/plex_media/git/papyrwm/layout.go) — Geometry Adjustments

**New helpers:**
```go
// buttonBarHeight returns the height of one button row (top or bottom).
func (wm *PapyrWM) buttonBarHeight() int {
    return buttonSize // 16px
}
```

**windowHeight (line 155–157):**
```diff
 func (wm *PapyrWM) windowHeight() int {
-    return wm.ScreenHeight - (wm.Cfg.Gap * 2) - (wm.Cfg.BorderWidth * 2)
+    return wm.ScreenHeight - (wm.Cfg.Gap * 2) - (wm.Cfg.BorderWidth * 2) - (wm.buttonBarHeight() * 2)
 }
```

**windowWidth for minimized (line 45–49):**
```diff
 func (wm *PapyrWM) windowWidth(idx int) int {
+    if f := wm.frameForIndex(idx); f != nil && f.Minimized {
+        return buttonSize * 2 // collapsed: just two buttons wide
+    }
     ratios := wm.widthRatios()
     ratioIdx := wm.windowRatioIdx(idx) % len(ratios)
     return int(float64(wm.ScreenWidth)*ratios[ratioIdx]) - (wm.Cfg.Gap * 2)
 }
```

**Relayout (lines 196–231) — operate on frames:**
```go
func (wm *PapyrWM) Relayout() {
    if wm.xDead.Load() || len(wm.Windows) == 0 || wm.X == nil { return }
    bw := wm.Cfg.BorderWidth
    bbh := wm.buttonBarHeight()

    for i, clientID := range wm.Windows {
        screenX := wm.windowScreenX(i)
        screenY := wm.windowScreenY()
        winW := wm.windowWidth(i)
        clientH := wm.windowHeight()

        frame, hasFrame := wm.Frames[clientID]
        if hasFrame {
            frameH := clientH + bbh*2
            wm.resizeFrame(frame, screenX, screenY, winW, frameH)
            xproto.ConfigureWindow(wm.X.Conn(), frame.FrameID,
                xproto.ConfigWindowBorderWidth, []uint32{uint32(bw)})

            active := i == wm.FocusIdx
            if active {
                xproto.ChangeWindowAttributes(wm.X.Conn(), frame.FrameID,
                    xproto.CwBorderPixel, []uint32{wm.BorderActive})
                wm.focusWindow(clientID)
            } else {
                xproto.ChangeWindowAttributes(wm.X.Conn(), frame.FrameID,
                    xproto.CwBorderPixel, []uint32{wm.BorderInactive})
            }
            wm.redrawButtons(frame, active)

            if frame.Minimized {
                xproto.UnmapWindow(wm.X.Conn(), clientID)
            } else {
                xproto.MapWindow(wm.X.Conn(), clientID)
            }
        } else {
            // Fallback (no frame)
            win := xwindow.New(wm.X, clientID)
            win.MoveResize(screenX, screenY, winW, clientH)
            xproto.ConfigureWindow(wm.X.Conn(), clientID,
                xproto.ConfigWindowBorderWidth, []uint32{uint32(bw)})
            if i == wm.FocusIdx {
                xproto.ChangeWindowAttributes(wm.X.Conn(), clientID,
                    xproto.CwBorderPixel, []uint32{wm.BorderActive})
                wm.focusWindow(clientID)
            } else {
                xproto.ChangeWindowAttributes(wm.X.Conn(), clientID,
                    xproto.CwBorderPixel, []uint32{wm.BorderInactive})
            }
        }
    }
    _ = ewmh.ClientListSet(wm.X, wm.Windows)
    if wm.FocusIdx >= 0 && wm.FocusIdx < len(wm.Windows) {
        _ = ewmh.ActiveWindowSet(wm.X, wm.Windows[wm.FocusIdx])
    } else {
        _ = ewmh.ActiveWindowSet(wm.X, 0)
    }
}
```

---

### [MODIFY] [config.go](file:///mnt/plex_media/git/papyrwm/config.go) — No New Config Keys

No config changes needed for this phase. Button colors derive from existing `border_active` / `border_inactive`. Button size is a constant (`buttonSize = 16`).

---

## Implementation Order

1. **`frame.go`** — `Frame` struct, bitmap data, `createFrame`, `destroyFrame`, `resizeFrame`, `drawButton`, `redrawButtons`, `toggleMinimize`, `frameForIndex`, `createButtonWindow`
2. **`layout.go`** — add `buttonBarHeight()`, modify `windowHeight()`, modify `windowWidth()` for minimized, rewrite `Relayout()`
3. **`main.go`** — add `Frames`/`frameToClient` maps + init, modify `MapRequest` to call `createFrame`, modify `UnmapNotify`/`DestroyNotify` to call `destroyFrame`
4. **Tests** — unit tests for geometry math, integration tests for reparenting

## Verification Plan

### Automated Tests
```bash
make test               # Unit tests — geometry math with button bars
make test-integration   # Xvfb — reparenting, frame lifecycle, button clicks
```

**New unit tests:**
- `TestWindowHeightWithButtonBars` — client area shrinks by 2×buttonSize
- `TestWindowWidthMinimized` — collapsed strip width = buttonSize×2
- `TestBitmapDataValid` — each bitmap is 32 bytes (16×16 / 8)

**New integration tests:**
- `TestIntegration_FrameCreation` — client reparented, frame geometry correct
- `TestIntegration_FrameDestruction` — cleanup on window close
- `TestIntegration_ButtonClickClose` — close button sends WM_DELETE_WINDOW

### Manual Verification
```bash
make dev
```
- 4 buttons appear in correct corners with 1-bit retro icons
- Close button closes the window
- Minimize collapses to narrow strip
- Slide buttons navigate the ribbon
- Active/inactive colors match `border_active`/`border_inactive`
- Drag-to-reorder still works with frames
