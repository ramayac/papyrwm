package wm

import (
	"log"

	"github.com/jezek/xgb/xproto"
)

func (wm *PapyrWM) frameBackground(active bool) uint32 {
	t := wm.decorationTheme()
	if t.Style != stylePapyr {
		return t.Palette.Face
	}
	if active {
		return t.Palette.BorderActive
	}
	return t.Palette.BorderInactive
}
func (wm *PapyrWM) isFrameActive(f *Frame) bool {
	return wm.FocusIdx >= 0 && wm.FocusIdx < len(wm.Windows) && wm.Windows[wm.FocusIdx] == f.ClientID
}

func (wm *PapyrWM) redrawRetroFrame(f *Frame, active bool) {
	t := wm.decorationTheme()
	l := t.layout(f.W, f.H, f.Minimized)
	drawable := xproto.Drawable(f.FrameID)
	gc := f.gc
	if gc == 0 {
		var err error
		gc, err = xproto.NewGcontextId(wm.X.Conn())
		if err != nil {
			log.Printf("Create decoration GC for 0x%x: %v", f.ClientID, err)
			return
		}
		xproto.CreateGC(wm.X.Conn(), gc, drawable, 0, nil)
		defer xproto.FreeGC(wm.X.Conn(), gc)
	} else {
		xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcFillStyle, []uint32{xproto.FillStyleSolid})
	}

	fillRects := func(color uint32, rects ...frameRect) {
		var xr [8]xproto.Rectangle
		out := xr[:0]
		for _, r := range rects {
			if r.W > 0 && r.H > 0 {
				out = append(out, xproto.Rectangle{X: int16(r.X), Y: int16(r.Y), Width: uint16(r.W), Height: uint16(r.H)})
			}
		}
		if len(out) == 0 {
			return
		}
		xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground, []uint32{color})
		xproto.PolyFillRectangle(wm.X.Conn(), drawable, gc, out)
	}
	btnBevel := func(r frameRect, down bool) {
		if t.Style == styleFastTracker && r.W > 2 && r.H > 2 {
			fillRects(t.Palette.Outline,
				frameRect{r.X - 1, r.Y - 1, r.W + 2, 1},
				frameRect{r.X - 1, r.Y + r.H, r.W + 2, 1},
				frameRect{r.X - 1, r.Y, 1, r.H},
				frameRect{r.X + r.W, r.Y, 1, r.H},
			)
			fillRects(t.Palette.ButtonFace, r)
			if down {
				fillRects(t.Palette.ButtonShadow,
					frameRect{r.X, r.Y, r.W, 1},
					frameRect{r.X, r.Y + 1, 1, r.H - 1},
				)
			} else {
				fillRects(t.Palette.ButtonHighlight,
					frameRect{r.X, r.Y, r.W - 1, 1},
					frameRect{r.X, r.Y + 1, 1, r.H - 2},
				)
				fillRects(t.Palette.ButtonShadow,
					frameRect{r.X, r.Y + r.H - 1, r.W, 1},
					frameRect{r.X + r.W - 1, r.Y, 1, r.H - 1},
				)
			}
			return
		}
		hi, lo := t.Palette.ButtonHighlight, t.Palette.ButtonShadow
		if down {
			hi, lo = lo, hi
		}
		fillRects(t.Palette.ButtonFace, r)
		fillRects(hi, frameRect{r.X, r.Y, r.W, 1}, frameRect{r.X, r.Y, 1, r.H})
		fillRects(lo, frameRect{r.X, r.Y + r.H - 1, r.W, 1}, frameRect{r.X + r.W - 1, r.Y, 1, r.H})
	}
	caption, text := t.Palette.TitleInactive, t.Palette.TextInactive
	if active {
		caption, text = t.Palette.TitleActive, t.Palette.TextActive
	}
	// Only the exposed surround is painted; never overwrite the client interior.
	e := t.Extents
	if t.Style == styleWindowMaker {
		// Black outline and separators, flat beveled title bar, resize bar with corner grips.
		fillRects(t.Palette.Outline,
			frameRect{0, 0, f.W, e.Top},
			frameRect{0, f.H - e.Bottom, f.W, e.Bottom},
			frameRect{0, e.Top, e.Left, f.H - e.Top - e.Bottom},
			frameRect{f.W - e.Right, e.Top, e.Right, f.H - e.Top - e.Bottom},
		)
		c := l.Caption
		fillRects(caption, c)
		fillRects(t.Palette.Highlight, frameRect{c.X, c.Y, c.W, 1}, frameRect{c.X, c.Y, 1, c.H})
		fillRects(t.Palette.Shadow, frameRect{c.X, c.Y + c.H - 1, c.W, 1}, frameRect{c.X + c.W - 1, c.Y, 1, c.H})
		bar := frameRect{1, f.H - e.Bottom + 1, f.W - 2, e.Bottom - 2}
		fillRects(t.Palette.Face, bar)
		fillRects(t.Palette.Highlight, frameRect{bar.X, bar.Y, bar.W, 1}, frameRect{bar.X, bar.Y, 1, bar.H})
		fillRects(t.Palette.Shadow, frameRect{bar.X, bar.Y + bar.H - 1, bar.W, 1}, frameRect{bar.X + bar.W - 1, bar.Y, 1, bar.H})
		if grip := 28; f.W > 4*grip && !t.Buttons.hasBottom() {
			x1, x2 := grip, f.W-grip-2
			fillRects(t.Palette.Shadow, frameRect{x1, bar.Y, 1, bar.H}, frameRect{x2, bar.Y, 1, bar.H})
			fillRects(t.Palette.Highlight, frameRect{x1 + 1, bar.Y, 1, bar.H}, frameRect{x2 + 1, bar.Y, 1, bar.H})
		}
	} else {
		fillRects(t.Palette.Face,
			frameRect{0, 0, f.W, e.Top},
			frameRect{0, f.H - e.Bottom, f.W, e.Bottom},
			frameRect{0, e.Top, e.Left, f.H - e.Top - e.Bottom},
			frameRect{f.W - e.Right, e.Top, e.Right, f.H - e.Top - e.Bottom},
		)
		fillRects(t.Palette.Outline,
			frameRect{0, 0, f.W, 1},
			frameRect{0, 0, 1, f.H},
			frameRect{0, f.H - 1, f.W, 1},
			frameRect{f.W - 1, 0, 1, f.H},
		)
		fillRects(t.Palette.Highlight, frameRect{1, 1, f.W - 2, 1}, frameRect{1, 1, 1, f.H - 2})
		fillRects(t.Palette.Shadow, frameRect{1, f.H - 2, f.W - 2, 1}, frameRect{f.W - 2, 1, 1, f.H - 2})
		if t.Style == styleFastTracker {
			// Sunken 1px inner bevel framing the client cutout and header seam.
			cw, ch := f.W-e.Left-e.Right+2, f.H-e.Top-e.Bottom+2
			fillRects(t.Palette.Shadow, frameRect{e.Left - 1, e.Top - 1, cw, 1}, frameRect{e.Left - 1, e.Top - 1, 1, ch})
			fillRects(t.Palette.Highlight, frameRect{e.Left - 1, f.H - e.Bottom, cw, 1}, frameRect{f.W - e.Right, e.Top - 1, 1, ch})
			fillRects(t.Palette.Outline, frameRect{2, e.Top - 2, f.W - 4, 1})
			if capRect := l.Caption; capRect.W > 0 && capRect.H > 0 {
				fillRects(t.Palette.Shadow,
					frameRect{capRect.X - 1, capRect.Y - 1, capRect.W + 2, 1},
					frameRect{capRect.X - 1, capRect.Y - 1, 1, capRect.H + 2},
				)
				fillRects(t.Palette.Highlight,
					frameRect{capRect.X - 1, capRect.Y + capRect.H, capRect.W + 2, 1},
					frameRect{capRect.X + capRect.W, capRect.Y - 1, 1, capRect.H + 2},
				)
			}
			if !t.Buttons.hasBottom() && f.W > 120 {
				x1, x2 := 32, f.W-34
				gy, gh := f.H-e.Bottom+1, e.Bottom-3
				fillRects(t.Palette.Shadow, frameRect{x1, gy, 1, gh}, frameRect{x2, gy, 1, gh})
				fillRects(t.Palette.Highlight, frameRect{x1 + 1, gy, 1, gh}, frameRect{x2 + 1, gy, 1, gh})
			}
		}
		fillRects(caption, l.Caption)
	}
	glyphCol := t.Palette.ButtonText
	for _, b := range l.Buttons {
		down := f.Pressed == b.Action && f.PressInside
		btnBevel(b.Rect, down)
		x, y := b.Rect.X+(b.Rect.W-8)/2, b.Rect.Y+(b.Rect.H-8)/2
		if down {
			x++
			y++
		}
		var seg []xproto.Segment
		switch b.Action {
		case collapseAction:
			switch t.Style {
			case styleWindowMaker:
				// Miniaturize: a small hollow window.
				fillRects(glyphCol, frameRect{x + 1, y + 1, 6, 6})
				fillRects(t.Palette.ButtonFace, frameRect{x + 2, y + 3, 4, 3})
			case styleFastTracker:
				// Tracker slot / underscore collapse glyph.
				fillRects(glyphCol, frameRect{x + 1, y + 1, 6, 6})
				fillRects(t.Palette.ButtonFace, frameRect{x + 2, y + 2, 4, 3})
			default:
				fillRects(glyphCol,
					frameRect{x, y + 2, 7, 1},
					frameRect{x + 1, y + 3, 5, 1},
					frameRect{x + 2, y + 4, 3, 1},
					frameRect{x + 3, y + 5, 1, 1},
				)
			}
		case closeAction:
			seg = []xproto.Segment{{X1: int16(x + 1), Y1: int16(y + 1), X2: int16(x + 6), Y2: int16(y + 6)}, {X1: int16(x + 6), Y1: int16(y + 1), X2: int16(x + 1), Y2: int16(y + 6)}}
		case leftAction:
			if t.Style == styleFastTracker {
				fillRects(glyphCol,
					frameRect{x + 5, y + 1, 1, 7},
					frameRect{x + 4, y + 2, 1, 5},
					frameRect{x + 3, y + 3, 1, 3},
					frameRect{x + 2, y + 4, 1, 1},
				)
				break
			}
			seg = []xproto.Segment{{X1: int16(x + 6), Y1: int16(y + 1), X2: int16(x + 2), Y2: int16(y + 4)}, {X1: int16(x + 2), Y1: int16(y + 4), X2: int16(x + 6), Y2: int16(y + 7)}}
		case rightAction:
			if t.Style == styleFastTracker {
				fillRects(glyphCol,
					frameRect{x + 2, y + 1, 1, 7},
					frameRect{x + 3, y + 2, 1, 5},
					frameRect{x + 4, y + 3, 1, 3},
					frameRect{x + 5, y + 4, 1, 1},
				)
				break
			}
			seg = []xproto.Segment{{X1: int16(x + 2), Y1: int16(y + 1), X2: int16(x + 6), Y2: int16(y + 4)}, {X1: int16(x + 6), Y1: int16(y + 4), X2: int16(x + 2), Y2: int16(y + 7)}}
		}
		if len(seg) > 0 {
			xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground, []uint32{glyphCol})
			xproto.PolySegment(wm.X.Conn(), drawable, gc, seg)
		}
	}
	if wm.titleFont == nil || l.Title.W <= 0 {
		f.markDrawn(active, f.W, f.H, t)
		return
	}
	s := wm.titleFont.fit(f.Title, l.Title.W)
	if s == "" {
		f.markDrawn(active, f.W, f.H, t)
		return
	}
	tx := l.Title.X
	if t.Style == styleWindowMaker {
		tx += max(0, (l.Title.W-wm.titleFont.measure(s))/2)
	}
	wm.drawText(wm.titleFont, textTarget{drawable, f.depth, f.visual}, gc, l.Title, tx, s, text, caption)
	f.markDrawn(active, f.W, f.H, t)
}
