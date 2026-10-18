package wm

import (
	"github.com/jezek/xgb/xproto"
	"log"
)

func (wm *PapyrWM) frameBackground(active bool) uint32 {
	if wm.decorationTheme().Style != stylePapyr {
		return wm.decorationTheme().Palette.Face
	}
	if active {
		return wm.BorderActive
	}
	return wm.BorderInactive
}
func (wm *PapyrWM) isFrameActive(f *Frame) bool {
	return wm.FocusIdx >= 0 && wm.FocusIdx < len(wm.Windows) && wm.Windows[wm.FocusIdx] == f.ClientID
}

func (wm *PapyrWM) redrawRetroFrame(f *Frame, active bool) {
	t := wm.decorationTheme()
	l := t.layout(f.W, f.H, f.Minimized)
	gc, err := xproto.NewGcontextId(wm.X.Conn())
	if err == nil {
		err = xproto.CreateGCChecked(wm.X.Conn(), gc, xproto.Drawable(f.FrameID), 0, nil).Check()
	}
	if err != nil {
		log.Printf("Create decoration GC for 0x%x: %v", f.ClientID, err)
		return
	}
	defer xproto.FreeGC(wm.X.Conn(), gc)
	fill := func(r frameRect, color uint32) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground, []uint32{color})
		xproto.PolyFillRectangle(wm.X.Conn(), xproto.Drawable(f.FrameID), gc, []xproto.Rectangle{{X: int16(r.X), Y: int16(r.Y), Width: uint16(r.W), Height: uint16(r.H)}})
	}
	bevel := func(r frameRect, down bool) {
		hi, lo := t.Palette.Highlight, t.Palette.Shadow
		if down {
			hi, lo = lo, hi
		}
		fill(r, t.Palette.Face)
		fill(frameRect{r.X, r.Y, r.W, 1}, hi)
		fill(frameRect{r.X, r.Y, 1, r.H}, hi)
		fill(frameRect{r.X, r.Y + r.H - 1, r.W, 1}, lo)
		fill(frameRect{r.X + r.W - 1, r.Y, 1, r.H}, lo)
	}
	caption, text := t.Palette.TitleInactive, t.Palette.TextInactive
	if active {
		caption, text = t.Palette.TitleActive, t.Palette.TextActive
	}
	// Only the exposed surround is painted; never overwrite the client interior.
	e := t.Extents
	if t.Style == styleWindowMaker {
		// Black outline and separators, flat beveled title bar, resize bar with corner grips.
		fill(frameRect{0, 0, f.W, e.Top}, t.Palette.Outline)
		fill(frameRect{0, f.H - e.Bottom, f.W, e.Bottom}, t.Palette.Outline)
		fill(frameRect{0, e.Top, e.Left, f.H - e.Top - e.Bottom}, t.Palette.Outline)
		fill(frameRect{f.W - e.Right, e.Top, e.Right, f.H - e.Top - e.Bottom}, t.Palette.Outline)
		c := l.Caption
		fill(c, caption)
		fill(frameRect{c.X, c.Y, c.W, 1}, t.Palette.Highlight)
		fill(frameRect{c.X, c.Y, 1, c.H}, t.Palette.Highlight)
		fill(frameRect{c.X, c.Y + c.H - 1, c.W, 1}, t.Palette.Shadow)
		fill(frameRect{c.X + c.W - 1, c.Y, 1, c.H}, t.Palette.Shadow)
		bar := frameRect{1, f.H - e.Bottom + 1, f.W - 2, e.Bottom - 2}
		bevel(bar, false)
		if grip := 28; f.W > 4*grip && !t.Buttons.hasBottom() {
			for _, x := range []int{grip, f.W - grip - 2} {
				fill(frameRect{x, bar.Y, 1, bar.H}, t.Palette.Shadow)
				fill(frameRect{x + 1, bar.Y, 1, bar.H}, t.Palette.Highlight)
			}
		}
	} else {
		fill(frameRect{0, 0, f.W, e.Top}, t.Palette.Face)
		fill(frameRect{0, f.H - e.Bottom, f.W, e.Bottom}, t.Palette.Face)
		fill(frameRect{0, e.Top, e.Left, f.H - e.Top - e.Bottom}, t.Palette.Face)
		fill(frameRect{f.W - e.Right, e.Top, e.Right, f.H - e.Top - e.Bottom}, t.Palette.Face)
		fill(frameRect{0, 0, f.W, 1}, t.Palette.Outline)
		fill(frameRect{0, 0, 1, f.H}, t.Palette.Outline)
		fill(frameRect{0, f.H - 1, f.W, 1}, t.Palette.Outline)
		fill(frameRect{f.W - 1, 0, 1, f.H}, t.Palette.Outline)
		fill(frameRect{1, 1, f.W - 2, 1}, t.Palette.Highlight)
		fill(frameRect{1, 1, 1, f.H - 2}, t.Palette.Highlight)
		fill(frameRect{1, f.H - 2, f.W - 2, 1}, t.Palette.Shadow)
		fill(frameRect{f.W - 2, 1, 1, f.H - 2}, t.Palette.Shadow)
		fill(l.Caption, caption)
	}
	for _, b := range l.Buttons {
		down := f.Pressed == b.Action && f.PressInside
		bevel(b.Rect, down)
		x, y := b.Rect.X+(b.Rect.W-8)/2, b.Rect.Y+(b.Rect.H-8)/2
		if down {
			x++
			y++
		}
		xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground, []uint32{t.Palette.Outline})
		var seg []xproto.Segment
		switch b.Action {
		case collapseAction:
			if t.Style == styleWindowMaker {
				// Miniaturize: a small hollow window.
				fill(frameRect{x + 1, y + 1, 6, 6}, t.Palette.Outline)
				fill(frameRect{x + 2, y + 3, 4, 3}, t.Palette.Face)
				break
			}
			for i := 0; i < 4; i++ {
				fill(frameRect{x + i, y + 2 + i, 7 - 2*i, 1}, t.Palette.Outline)
			}
		case closeAction:
			seg = []xproto.Segment{{X1: int16(x + 1), Y1: int16(y + 1), X2: int16(x + 6), Y2: int16(y + 6)}, {X1: int16(x + 6), Y1: int16(y + 1), X2: int16(x + 1), Y2: int16(y + 6)}}
		case leftAction:
			seg = []xproto.Segment{{X1: int16(x + 6), Y1: int16(y + 1), X2: int16(x + 2), Y2: int16(y + 4)}, {X1: int16(x + 2), Y1: int16(y + 4), X2: int16(x + 6), Y2: int16(y + 7)}}
		case rightAction:
			seg = []xproto.Segment{{X1: int16(x + 2), Y1: int16(y + 1), X2: int16(x + 6), Y2: int16(y + 4)}, {X1: int16(x + 6), Y1: int16(y + 4), X2: int16(x + 2), Y2: int16(y + 7)}}
		}
		if len(seg) > 0 {
			xproto.PolySegment(wm.X.Conn(), xproto.Drawable(f.FrameID), gc, seg)
		}
	}
	if wm.titleFont == nil || l.Title.W <= 0 {
		return
	}
	s := fitTitle(f.Title, l.Title.W, wm.titleFont.Widths)
	if s == "" {
		return
	}
	xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground|xproto.GcBackground|xproto.GcFont, []uint32{text, caption, uint32(wm.titleFont.ID)})
	xproto.SetClipRectangles(wm.X.Conn(), xproto.ClipOrderingUnsorted, gc, 0, 0, []xproto.Rectangle{{X: int16(l.Title.X), Y: int16(l.Title.Y), Width: uint16(l.Title.W), Height: uint16(l.Title.H)}})
	baseline := l.Title.Y + (l.Title.H-wm.titleFont.Ascent-wm.titleFont.Descent)/2 + wm.titleFont.Ascent
	tx := l.Title.X
	if t.Style == styleWindowMaker {
		tw := 0
		for i := 0; i < len(s); i++ {
			tw += wm.titleFont.Widths[s[i]]
		}
		tx += max(0, (l.Title.W-tw)/2)
	}
	xproto.ImageText8(wm.X.Conn(), byte(len(s)), xproto.Drawable(f.FrameID), gc, int16(tx), int16(baseline), s)
}
