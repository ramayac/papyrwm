package wm

import (
	"fmt"
	"log"
	"strings"
	"unicode"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/xevent"
)

type titleFont struct {
	ID              xproto.Font
	Ascent, Descent int
	Widths          [256]int
}

func (wm *PapyrWM) prepareTitleFont(t Theme) (*titleFont, error) {
	if t.Style == stylePapyr || wm.X == nil {
		return nil, nil
	}
	font := wm.titleFont
	if font == nil {
		var err error
		font, err = wm.openFixedFont()
		if err != nil {
			return nil, err
		}
	}
	if font.Ascent+font.Descent+4 > t.CaptionHeight {
		if font != wm.titleFont {
			xproto.CloseFont(wm.X.Conn(), font.ID)
		}
		return nil, fmt.Errorf("appearance.titlebar_height %d cannot fit fixed font (%dpx plus 4px padding)", t.CaptionHeight, font.Ascent+font.Descent)
	}
	return font, nil
}

func (wm *PapyrWM) openFixedFont() (*titleFont, error) {
	id, err := xproto.NewFontId(wm.X.Conn())
	if err != nil {
		return nil, fmt.Errorf("title font ID: %w", err)
	}
	if err := xproto.OpenFontChecked(wm.X.Conn(), id, 5, "fixed").Check(); err != nil {
		return nil, fmt.Errorf("open title font fixed: %w", err)
	}
	reply, err := xproto.QueryFont(wm.X.Conn(), xproto.Fontable(id)).Reply()
	if err != nil {
		xproto.CloseFont(wm.X.Conn(), id)
		return nil, fmt.Errorf("query title font: %w", err)
	}
	font := &titleFont{ID: id, Ascent: int(reply.FontAscent), Descent: int(reply.FontDescent)}
	for c := range font.Widths {
		font.Widths[c] = int(reply.MaxBounds.CharacterWidth)
		if reply.MinByte1 == 0 && uint16(c) >= reply.MinCharOrByte2 && uint16(c) <= reply.MaxCharOrByte2 {
			i := c - int(reply.MinCharOrByte2)
			if i < len(reply.CharInfos) {
				font.Widths[c] = int(reply.CharInfos[i].CharacterWidth)
			}
		}
	}
	return font, nil
}

func (wm *PapyrWM) releaseDecorationResources() {
	wm.closeThemePicker(false)
	wm.cancelFramePress()
	if wm.X == nil || wm.xDead.Load() {
		return
	}
	if wm.titleFont != nil {
		xproto.CloseFont(wm.X.Conn(), wm.titleFont.ID)
		wm.titleFont = nil
	}
	if wm.stipplePixmap != 0 {
		xproto.FreePixmap(wm.X.Conn(), wm.stipplePixmap)
		wm.stipplePixmap = 0
	}
}

func normalizeTitle(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		if r < 32 || r > 126 {
			r = '?'
		}
		b.WriteByte(byte(r))
		if b.Len() == 4096 {
			break
		}
	}
	return b.String()
}

func fitTitle(s string, width int, widths [256]int) string {
	limit, used := 0, 0
	for limit < len(s) && limit < 255 && used+widths[s[limit]] <= width {
		used += widths[s[limit]]
		limit++
	}
	if limit == len(s) {
		return s
	}
	dots := widths['.'] * 3
	if dots > width {
		return ""
	}
	for limit > 0 && (used+dots > width || limit+3 > 255) {
		limit--
		used -= widths[s[limit]]
	}
	return s[:limit] + "..."
}

func titleFromProperties(utf8Name, legacyName, class string, id xproto.Window) string {
	for _, s := range []string{utf8Name, legacyName, class} {
		if title := normalizeTitle(s); title != "" {
			return title
		}
	}
	return fmt.Sprintf("Window 0x%x", id)
}

func (wm *PapyrWM) titleProperty(win xproto.Window, atom, expected xproto.Atom) string {
	r, err := xproto.GetProperty(wm.X.Conn(), false, win, atom, xproto.GetPropertyTypeAny, 0, 1024).Reply()
	if err != nil {
		log.Printf("Read title property %d on 0x%x: %v", atom, win, err)
		return ""
	}
	if r.Type == 0 {
		return ""
	}
	if r.Format != 8 || r.Type != expected {
		log.Printf("Invalid title property %d on 0x%x: type=%d format=%d", atom, win, r.Type, r.Format)
		return ""
	}
	if expected == xproto.AtomString {
		var b strings.Builder
		for _, c := range r.Value {
			b.WriteRune(rune(c))
		}
		return b.String()
	}
	return strings.ToValidUTF8(string(r.Value), "?")
}

func (wm *PapyrWM) refreshTitle(f *Frame) {
	name := wm.titleProperty(f.ClientID, wm.netWMNameAtom, wm.utf8StringAtom)
	legacy := wm.titleProperty(f.ClientID, xproto.AtomWmName, xproto.AtomString)
	class := wm.titleProperty(f.ClientID, xproto.AtomWmClass, xproto.AtomString)
	parts := strings.Split(class, "\x00")
	if len(parts) > 1 && parts[1] != "" {
		class = parts[1]
	} else {
		class = parts[0]
	}
	f.Title = titleFromProperties(name, legacy, class, f.ClientID)
}

func (wm *PapyrWM) watchTitle(f *Frame) {
	xevent.PropertyNotifyFun(func(_ *xgbutil.XUtil, e xevent.PropertyNotifyEvent) {
		if e.Atom != wm.netWMNameAtom && e.Atom != xproto.AtomWmName && e.Atom != xproto.AtomWmClass {
			return
		}
		wm.refreshTitle(f)
		wm.redrawFrame(f, wm.isFrameActive(f), f.W, f.H)
	}).Connect(wm.X, f.ClientID)
}
