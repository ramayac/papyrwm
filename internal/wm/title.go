package wm

import (
	"fmt"
	"log"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/xevent"
)

// prepareTitleFont returns the caption font for t, reusing the live one when
// the font selection is unchanged. A newly opened font is owned by the caller.
func (wm *PapyrWM) prepareTitleFont(t Theme) (*titleFont, error) {
	if t.Style == stylePapyr || wm.X == nil {
		return nil, nil
	}
	font := wm.titleFont
	if font == nil || font.spec != t.Font {
		var err error
		font, err = wm.openTextFont(t.Font)
		if err != nil {
			return nil, err
		}
	}
	if font.height()+4 > t.CaptionHeight {
		if font != wm.titleFont {
			wm.closeTextFont(font)
		}
		return nil, fmt.Errorf("appearance.titlebar_height %d cannot fit the %s font (%dpx plus 4px padding; needs titlebar_height >= %d)",
			t.CaptionHeight, font.spec.backend(), font.height(), font.height()+4)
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
	wm.closePluginDrawer(false)
	wm.closeThemePicker(false)
	if wm.plugins != nil {
		wm.plugins.releaseAll(wm)
	}
	wm.clearDialogTracking()
	wm.cancelFramePress()
	wm.closeTextFont(wm.titleFont)
	wm.titleFont = nil
	if wm.X == nil || wm.xDead.Load() {
		return
	}
	if wm.stipplePixmap != 0 {
		xproto.FreePixmap(wm.X.Conn(), wm.stipplePixmap)
		wm.stipplePixmap = 0
	}
}

// normalizeTitle removes control characters and bounds the length. Unicode is
// kept; each font backend substitutes characters it cannot draw.
func normalizeTitle(s string) string {
	var b strings.Builder
	for _, r := range strings.ToValidUTF8(s, "?") {
		if unicode.IsControl(r) {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > 4096 {
			break
		}
		b.WriteRune(r)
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

func decodeTitleProperty(win xproto.Window, atom, expected xproto.Atom, r *xproto.GetPropertyReply, err error) string {
	if err != nil {
		log.Printf("Read title property %d on 0x%x: %v", atom, win, err)
		return ""
	}
	if r == nil || r.Type == 0 {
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

// refreshTitle queries _NET_WM_NAME, WM_NAME, and WM_CLASS in a single
// pipelined X11 round-trip and updates f.Title.
func (wm *PapyrWM) refreshTitle(f *Frame) {
	conn := wm.X.Conn()
	cUTF8 := xproto.GetProperty(conn, false, f.ClientID, wm.netWMNameAtom, xproto.GetPropertyTypeAny, 0, 1024)
	cName := xproto.GetProperty(conn, false, f.ClientID, xproto.AtomWmName, xproto.GetPropertyTypeAny, 0, 1024)
	cClass := xproto.GetProperty(conn, false, f.ClientID, xproto.AtomWmClass, xproto.GetPropertyTypeAny, 0, 1024)

	rUTF8, errUTF8 := cUTF8.Reply()
	rName, errName := cName.Reply()
	rClass, errClass := cClass.Reply()

	if name := normalizeTitle(decodeTitleProperty(f.ClientID, wm.netWMNameAtom, wm.utf8StringAtom, rUTF8, errUTF8)); name != "" {
		f.Title = name
		return
	}
	if legacy := normalizeTitle(decodeTitleProperty(f.ClientID, xproto.AtomWmName, xproto.AtomString, rName, errName)); legacy != "" {
		f.Title = legacy
		return
	}
	class := decodeTitleProperty(f.ClientID, xproto.AtomWmClass, xproto.AtomString, rClass, errClass)
	parts := strings.Split(class, "\x00")
	if len(parts) > 1 && parts[1] != "" {
		class = parts[1]
	} else {
		class = parts[0]
	}
	f.Title = titleFromProperties("", "", class, f.ClientID)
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
