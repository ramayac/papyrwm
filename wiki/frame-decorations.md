# Windows 2.x-Style Frame Decorations for PapyrWM

Add retro Windows 2.x / ratpoison-style window decorations with native X11-drawn corner buttons. The WM is a **reparenting window manager** that wraps each client window in a frame with four corner buttons.

> **Related:** [`colors.md`](colors.md) — colour theming · [`keyboard-mappings.md`](keyboard-mappings.md) — button actions · [`margins.md`](margins.md) — border & gap layout · [`lessons.md`](lessons.md) — CopyPlane depth bug, sub-windows vs direct drawing · [`fixplan.md`](fixplan.md) — reparenting integration plan

> **Proposed evolution:** [Retro UI plan](retro-ui-plan.md) describes opt-in
> Windows 3.1 and Window Maker-inspired presets with title bars and beveled
> controls. The current no-title-bar design below remains the default; the
> proposed theme settings are not implemented yet.

## Resolved Decisions

- **No title bar** — placeholder structure only, title bar height = 0
- **No font/text rendering** — buttons only, no window name display
- **Colors** — buttons use existing `border_active` / `border_inactive` colors (no new config keys)
- **Minimize** — collapse to a narrow strip in the ribbon
- **Drawing method** — native X11 primitives (`PolyFillRectangle`, `PolySegment`) directly on the frame window — no sub-windows, no `CopyPlane`

## Visual Design

```
┌─[▼]──────────────────────[✕]─┐   ← Top edge: minimize (left), close (right)
│                               │
│       Client Window           │   ← Client reparented inside frame
│                               │
└─[◄]──────────────────────[►]─┘   ← Bottom edge: slide-left (left), slide-right (right)
```

- **Top-left button (▼):** Minimize (collapse to narrow strip)
- **Top-right button (✕):** Close (calls `sendDeleteWindow`)
- **Bottom-left button (◄):** Slide window one position left in the ribbon
- **Bottom-right button (►):** Slide window one position right in the ribbon
- **All graphics:** Native X11 primitives — no pixmaps, no `CopyPlane`, no sub-windows

## Architecture

### Data structures

```go
// buttonSize is the square dimension of corner buttons (pixels).
const buttonSize = 8

// Frame wraps a client window with decorations.
// Buttons are drawn directly on the frame window — no sub-windows.
type Frame struct {
    FrameID   xproto.Window // The outer frame window (parent)
    ClientID  xproto.Window // The original client window (reparented child)
    Minimized bool          // True if collapsed to narrow strip
    W, H      int           // Current frame geometry for hit-testing/redraw
    ignoreUnmap int         // WM-initiated unmaps to swallow
}
```

### Key functions

```go
func (wm *PapyrWM) createFrame(clientID xproto.Window, x, y, w, h int) (*Frame, error)
func (wm *PapyrWM) destroyFrame(f *Frame)
func (wm *PapyrWM) resizeFrame(f *Frame, x, y, w, h int)
func (wm *PapyrWM) redrawFrame(f *Frame, active bool, fw, fh int)
func (wm *PapyrWM) drawCheckerboard(drawable, x, y int16, w, h uint16, col, bg uint32)
func (wm *PapyrWM) drawMinimizeIcon(drawable xproto.Window, cx, cy int16, col uint32)
func (wm *PapyrWM) drawCloseIcon(drawable xproto.Window, cx, cy int16, col uint32)
func (wm *PapyrWM) drawLeftIcon(drawable xproto.Window, cx, cy int16, col uint32)
func (wm *PapyrWM) drawRightIcon(drawable xproto.Window, cx, cy int16, col uint32)
func (wm *PapyrWM) toggleMinimize(f *Frame)
func (wm *PapyrWM) frameForIndex(idx int) *Frame
```

### createFrame procedure

1. Query client geometry and attributes to match depth, visual, and colormap
2. Create frame window with `CwBorderPixel` and error checking (child of root, no X11 border — we draw our own)
3. Remove border from client window (frame provides the visual border)
4. Add client to save-set (`ChangeSaveSet`) so it survives WM exit/crash, then reparent client into frame, offset by `buttonSize` on all sides
5. Map the frame (client mapped separately via `Relayout`)
6. Wire `ButtonPress` on the frame — coordinate-based hit detection
7. Set `_NET_FRAME_EXTENTS` so clients (such as GTK CSD) know the frame decoration extents
8. Wire `Expose` handler — redraw decorations when frame is exposed

### Button hit detection

Coordinate-based on the frame's `ButtonPress` event — no sub-windows:

```go
xevent.ButtonPressFun(func(...) {
    switch {
    case bx < bs16 && by < bs16:                      wm.toggleMinimize(f)
    case bx >= fw-bs16 && by < bs16:                 wm.sendDeleteWindow(f.ClientID)
    case bx < bs16 && by >= fh-bs16:                  wm.slideWindowLeft(f.ClientID)
    case bx >= fw-bs16 && by >= fh-bs16:             wm.slideWindowRight(f.ClientID)
    }
}).Connect(wm.X, frameID)
```

### Checkerboard pattern

Static 8×8 bitmap pattern tiled across all four frame border strips. The
pattern is hardcoded as the `framePattern` array in `frame.go`.

Each byte is one row of 8 pixels (MSB left, 1 = foreground colour). The pattern
tiles across all 4 frame border strips. The function `drawCheckerboard` first
fills the region with the background colour, then draws the set-bit squares
with the foreground colour on top — self-contained, no dependency on window
`BackPixel`.

### Drawing primitives

All icons use native X11 drawing primitives that work at any depth:

- **Checkerboard** → batch `PolyFillRectangle` with 1×1 cells
- **Minimize dash** → `PolyFillRectangle` (6×2 horizontal bar)
- **Close X** → `PolySegment` (two diagonal lines)
- **Left arrow** → `PolySegment` (two lines forming ◄)
- **Right arrow** → `PolySegment` (two lines forming ►)

## Frame ↔ Client relationship

| Concept | Window |
|---|---|
| Frame window | Parent, child of root, borderWidth=0, 8px checkerboard surround |
| Client window | Child of frame, offset by 8px on all sides, borderWidth=0 |
| `wm.Frames` | `map[clientID]*Frame` — fast lookup by client |
| `wm.frameToClient` | `map[frameID]clientID` — reverse lookup |

## Layout impact

Frame decorations eat into client area:
- `windowHeight()` subtracts `buttonBarHeight() * 2` (16px total)
- Frame total size = `windowWidth() + buttonSize*2` × `windowHeight() + buttonSize*2`
- Minimized frames collapse to `buttonSize * 2` wide

## Design decisions

- **Direct drawing over sub-windows** — simpler, faster, visually cleaner. One window per frame. See [`lessons.md#6`](lessons.md).
- **Native drawing over CopyPlane** — avoids depth mismatches. See [`lessons.md#4`](lessons.md).
- **Checkerboard self-contained** — fills background explicitly rather than relying on window `BackPixel`. See [`lessons.md#3`](lessons.md).
