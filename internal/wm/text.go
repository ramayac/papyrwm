package wm

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/jezek/xgb/xproto"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	fontSourceBundled = "bundled"
	fontSourceFile    = "file"
	defaultFontSizePx = 13.0 // Largest Go Regular size that fits every built-in caption.
	minFontSizePx     = 8.0
	maxFontSizePx     = 32.0
	maxTextRunes      = 512
	fontBackendCore   = "core"
	fontBackendTT     = "truetype"
)

// maxFontFileBytes bounds custom font reads; tests lower it.
var maxFontFileBytes int64 = 16 << 20

// ConfigFont is the optional font section of theme files and appearance overrides.
// Pointer fields distinguish omitted values from explicit false/zero.
type ConfigFont struct {
	Enabled *bool    `json:"enabled,omitempty"`
	Source  string   `json:"source,omitempty"`
	File    string   `json:"file,omitempty"`
	SizePx  *float64 `json:"size_px,omitempty"`
}

// fontSpec is the resolved, comparable font selection. The zero value selects
// the X core "fixed" font.
type fontSpec struct {
	Enabled bool
	Source  string
	File    string
	SizePx  float64
}

func (s fontSpec) backend() string {
	if s.Enabled {
		return fontBackendTT
	}
	return fontBackendCore
}

// resolveFont layers appearance.font over the theme's font section, then the
// compatibility defaults (disabled, bundled, 13px). Structural errors are
// reported even when the result is disabled; disabled fonts are never opened.
func resolveFont(themeFont, appearance *ConfigFont) (fontSpec, error) {
	merged := ConfigFont{}
	for _, layer := range []struct {
		name string
		f    *ConfigFont
	}{{"theme font", themeFont}, {"appearance.font", appearance}} {
		l := layer.f
		if l == nil {
			continue
		}
		if l.Source == fontSourceBundled && l.File != "" {
			return fontSpec{}, fmt.Errorf("%s: file %q contradicts source %q", layer.name, l.File, fontSourceBundled)
		}
		if l.Enabled != nil {
			merged.Enabled = l.Enabled
		}
		if l.SizePx != nil {
			merged.SizePx = l.SizePx
		}
		switch {
		case l.Source != "":
			merged.Source = l.Source
			if l.Source == fontSourceBundled {
				merged.File = ""
			}
		case l.File != "":
			merged.Source = fontSourceFile
		}
		if l.File != "" {
			merged.File = l.File
		}
	}
	spec := fontSpec{Source: fontSourceBundled, SizePx: defaultFontSizePx, File: merged.File}
	if merged.Enabled != nil {
		spec.Enabled = *merged.Enabled
	}
	if merged.Source != "" {
		spec.Source = merged.Source
	}
	if merged.SizePx != nil {
		spec.SizePx = *merged.SizePx
	}
	if math.IsNaN(spec.SizePx) || spec.SizePx < minFontSizePx || spec.SizePx > maxFontSizePx {
		return fontSpec{}, fmt.Errorf("font.size_px must be in [%g, %g]", minFontSizePx, maxFontSizePx)
	}
	switch spec.Source {
	case fontSourceBundled:
	case fontSourceFile:
		ext := strings.ToLower(filepath.Ext(spec.File))
		if spec.File == "" || !filepath.IsAbs(spec.File) {
			return fontSpec{}, fmt.Errorf("font.file must be an absolute path when font.source is %q", fontSourceFile)
		}
		if ext != ".ttf" && ext != ".otf" {
			return fontSpec{}, fmt.Errorf("font.file %q must be a .ttf or .otf file", spec.File)
		}
	default:
		return fontSpec{}, fmt.Errorf("font.source %q is not supported (use %q or %q)", spec.Source, fontSourceBundled, fontSourceFile)
	}
	if !spec.Enabled {
		return fontSpec{}, nil
	}
	return spec, nil
}

var bundledFont = sync.OnceValues(func() (*opentype.Font, error) { return opentype.Parse(goregular.TTF) })

func loadFontData(spec fontSpec) (*opentype.Font, error) {
	if spec.Source == fontSourceBundled {
		f, err := bundledFont()
		if err != nil {
			return nil, fmt.Errorf("parse bundled Go Regular font: %w", err)
		}
		return f, nil
	}
	file, err := os.Open(spec.File)
	if err != nil {
		return nil, fmt.Errorf("open font: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxFontFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read font %s: %w", spec.File, err)
	}
	if int64(len(data)) > maxFontFileBytes {
		return nil, fmt.Errorf("font %s is larger than %d bytes", spec.File, maxFontFileBytes)
	}
	f, err := opentype.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("parse font %s (TrueType/OpenType single fonts only): %w", spec.File, err)
	}
	return f, nil
}

func newFace(spec fontSpec) (font.Face, error) {
	data, err := loadFontData(spec)
	if err != nil {
		return nil, err
	}
	// At 72 DPI the OpenType point size equals the pixel size.
	face, err := opentype.NewFace(data, &opentype.FaceOptions{Size: spec.SizePx, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil, fmt.Errorf("create font face: %w", err)
	}
	return face, nil
}

// titleFont is a text resource owned by the main event loop: either an X core
// font (ID) or a TrueType face. Each instance is closed exactly once.
type titleFont struct {
	ID              xproto.Font
	face            font.Face
	spec            fontSpec
	Ascent, Descent int
	Widths          [256]int
}

func newFaceFont(spec fontSpec) (*titleFont, error) {
	face, err := newFace(spec)
	if err != nil {
		return nil, err
	}
	m := face.Metrics()
	return &titleFont{face: face, spec: spec, Ascent: m.Ascent.Ceil(), Descent: m.Descent.Ceil()}, nil
}

func (f *titleFont) height() int { return f.Ascent + f.Descent }

// fit prepares s for this font: core fonts get printable ASCII, TrueType keeps
// Unicode with unsupported glyphs replaced; both are truncated with "...".
func (f *titleFont) fit(s string, width int) string {
	if f.face == nil {
		return fitTitle(coreText(s), width, f.Widths)
	}
	return fitFace(f.face, s, width)
}

func (f *titleFont) measure(s string) int {
	if f.face == nil {
		w := 0
		for i := 0; i < len(s); i++ {
			w += f.Widths[s[i]]
		}
		return w
	}
	return font.MeasureString(f.face, s).Ceil()
}

func coreText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 32 || r > 126 {
			r = '?'
		}
		b.WriteByte(byte(r))
	}
	return b.String()
}

func fitFace(face font.Face, s string, width int) string {
	runes := make([]rune, 0, min(len(s), maxTextRunes))
	truncated := false
	for _, r := range s {
		if len(runes) == maxTextRunes {
			truncated = true
			break
		}
		if _, ok := face.GlyphAdvance(r); !ok {
			r = '?'
			if _, ok := face.GlyphAdvance(utf8.RuneError); ok {
				r = utf8.RuneError
			}
		}
		runes = append(runes, r)
	}
	measure := func(rs []rune, suffix string) int {
		return font.MeasureString(face, string(rs)+suffix).Ceil()
	}
	if !truncated && measure(runes, "") <= width {
		return string(runes)
	}
	if measure(nil, "...") > width {
		return ""
	}
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if measure(runes[:mid], "...") <= width {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(runes[:lo]) + "..."
}

func rgbaColor(c uint32) color.RGBA {
	return color.RGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xFF}
}

// renderLabel rasterizes s with its origin at dx over an opaque w×h background,
// vertically centred like the core-font path.
func renderLabel(face font.Face, s string, w, h, dx int, fg, bg uint32) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(rgbaColor(bg)), image.Point{}, draw.Src)
	m := face.Metrics()
	ascent, descent := m.Ascent.Ceil(), m.Descent.Ceil()
	d := font.Drawer{Dst: dst, Src: image.NewUniform(rgbaColor(fg)), Face: face,
		Dot: fixed.P(dx, (h-ascent-descent)/2+ascent)}
	d.DrawString(s)
	return dst
}

// renderLabelShadow rasterizes s with an FT2 (+1, +1) drop shadow over bg.
func renderLabelShadow(face font.Face, s string, w, h, dx int, fg, shadowCol, bg uint32) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(rgbaColor(bg)), image.Point{}, draw.Src)
	m := face.Metrics()
	ascent, descent := m.Ascent.Ceil(), m.Descent.Ceil()
	baseY := (h-ascent-descent)/2 + ascent
	ds := font.Drawer{Dst: dst, Src: image.NewUniform(rgbaColor(shadowCol)), Face: face,
		Dot: fixed.P(dx+1, baseY+1)}
	ds.DrawString(s)
	df := font.Drawer{Dst: dst, Src: image.NewUniform(rgbaColor(fg)), Face: face,
		Dot: fixed.P(dx, baseY)}
	df.DrawString(s)
	return dst
}

func polyTextItems(s string) []byte {
	if s == "" {
		return nil
	}
	out := make([]byte, 0, len(s)+2*(1+len(s)/254))
	for rem := s; len(rem) > 0; {
		n := min(254, len(rem))
		out = append(out, byte(n), 0)
		out = append(out, rem[:n]...)
		rem = rem[n:]
	}
	return out
}

// pixelFormat describes how a ZPixmap PutImage must encode pixels for a drawable.
type pixelFormat struct {
	Depth, BitsPerPixel, ScanlinePad int
	RedMask, GreenMask, BlueMask     uint32
	MSBFirst                         bool
}

func (pf pixelFormat) stride(w int) int {
	bits := w * pf.BitsPerPixel
	return (bits + pf.ScanlinePad - 1) / pf.ScanlinePad * pf.ScanlinePad / 8
}

func (pf pixelFormat) validate() error {
	switch pf.BitsPerPixel {
	case 16, 24, 32:
	default:
		return fmt.Errorf("unsupported %d bits per pixel", pf.BitsPerPixel)
	}
	if pf.ScanlinePad%8 != 0 || pf.ScanlinePad <= 0 {
		return fmt.Errorf("unsupported scanline pad %d", pf.ScanlinePad)
	}
	if pf.RedMask == 0 || pf.GreenMask == 0 || pf.BlueMask == 0 || pf.Depth <= 0 || pf.Depth > pf.BitsPerPixel {
		return fmt.Errorf("unsupported visual masks or depth %d", pf.Depth)
	}
	return nil
}

type channelMask struct {
	mask  uint32
	shift uint
	bits  uint
}

func makeChannelMask(mask uint32) channelMask {
	if mask == 0 {
		return channelMask{}
	}
	var shift, bits uint
	for mask>>shift&1 == 0 {
		shift++
	}
	for shift+bits < 32 && mask>>(shift+bits)&1 == 1 {
		bits++
	}
	return channelMask{mask: mask, shift: shift, bits: bits}
}

func (cm channelMask) scale(v uint8) uint32 {
	if cm.mask == 0 {
		return 0
	}
	x := uint32(v)
	if cm.bits < 8 {
		x >>= 8 - cm.bits
	} else {
		x <<= cm.bits - 8
	}
	return x << cm.shift & cm.mask
}

// encodeZPixmap converts img into the server's ZPixmap layout. Bits inside the
// depth that are not RGB (an ARGB visual's alpha) are set, keeping pixels opaque.
func encodeZPixmap(img *image.RGBA, pf pixelFormat) ([]byte, error) {
	if err := pf.validate(); err != nil {
		return nil, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	stride := pf.stride(w)
	if w <= 0 || h <= 0 || stride <= 0 || h > math.MaxInt32/stride {
		return nil, fmt.Errorf("invalid image size %dx%d", w, h)
	}
	depthMask := uint32(math.MaxUint32)
	if pf.Depth < 32 {
		depthMask = 1<<pf.Depth - 1
	}
	extra := depthMask &^ (pf.RedMask | pf.GreenMask | pf.BlueMask)
	rm, gm, bm := makeChannelMask(pf.RedMask), makeChannelMask(pf.GreenMask), makeChannelMask(pf.BlueMask)
	var order binary.ByteOrder = binary.LittleEndian
	if pf.MSBFirst {
		order = binary.BigEndian
	}
	out := make([]byte, stride*h)
	bpp := pf.BitsPerPixel / 8
	for y := 0; y < h; y++ {
		row := out[y*stride:]
		for x := 0; x < w; x++ {
			c := img.RGBAAt(b.Min.X+x, b.Min.Y+y)
			p := rm.scale(c.R) | gm.scale(c.G) | bm.scale(c.B) | extra
			px := row[x*bpp:]
			switch bpp {
			case 2:
				order.PutUint16(px, uint16(p))
			case 3:
				if pf.MSBFirst {
					px[0], px[1], px[2] = byte(p>>16), byte(p>>8), byte(p)
				} else {
					px[0], px[1], px[2] = byte(p), byte(p>>8), byte(p>>16)
				}
			case 4:
				order.PutUint32(px, p)
			}
		}
	}
	return out, nil
}

// imageTiles splits a w×h upload so each PutImage payload fits maxBytes.
func imageTiles(w, h int, pf pixelFormat, maxBytes int) ([]image.Rectangle, error) {
	tw := w
	for tw > 0 && pf.stride(tw) > maxBytes {
		tw = min(tw-1, maxBytes*8/pf.BitsPerPixel)
	}
	if tw <= 0 {
		return nil, errors.New("request size too small for one pixel")
	}
	rows := max(1, maxBytes/pf.stride(tw))
	var tiles []image.Rectangle
	for y := 0; y < h; y += rows {
		for x := 0; x < w; x += tw {
			tiles = append(tiles, image.Rect(x, y, min(w, x+tw), min(h, y+rows)))
		}
	}
	return tiles, nil
}

// textTarget is a drawable plus the depth/visual its pixels must be encoded for.
type textTarget struct {
	Drawable xproto.Drawable
	Depth    byte
	Visual   xproto.Visualid
}

func (wm *PapyrWM) rootTextTarget(d xproto.Drawable) textTarget {
	return textTarget{d, wm.X.Screen().RootDepth, wm.X.Screen().RootVisual}
}

type pixelFormatKey struct {
	depth  byte
	visual xproto.Visualid
}

func (wm *PapyrWM) pixelFormatFor(depth byte, visual xproto.Visualid) (pixelFormat, error) {
	key := pixelFormatKey{depth: depth, visual: visual}
	if wm.pixelFormatCache != nil {
		if pf, ok := wm.pixelFormatCache[key]; ok {
			return pf, nil
		}
	}
	setup := wm.X.Setup()
	pf := pixelFormat{Depth: int(depth), MSBFirst: setup.ImageByteOrder == xproto.ImageOrderMSBFirst}
	for _, f := range setup.PixmapFormats {
		if f.Depth == depth {
			pf.BitsPerPixel, pf.ScanlinePad = int(f.BitsPerPixel), int(f.ScanlinePad)
		}
	}
	found := false
	for _, s := range setup.Roots {
		for _, d := range s.AllowedDepths {
			for _, v := range d.Visuals {
				if d.Depth == depth && v.VisualId == visual {
					if v.Class != xproto.VisualClassTrueColor && v.Class != xproto.VisualClassDirectColor {
						return pf, fmt.Errorf("visual 0x%x class %d is not TrueColor", visual, v.Class)
					}
					pf.RedMask, pf.GreenMask, pf.BlueMask, found = v.RedMask, v.GreenMask, v.BlueMask, true
				}
			}
		}
	}
	if !found {
		return pf, fmt.Errorf("visual 0x%x not found at depth %d", visual, depth)
	}
	if err := pf.validate(); err != nil {
		return pf, err
	}
	if wm.pixelFormatCache == nil {
		wm.pixelFormatCache = make(map[pixelFormatKey]pixelFormat)
	}
	wm.pixelFormatCache[key] = pf
	return pf, nil
}

func (wm *PapyrWM) putImage(t textTarget, gc xproto.Gcontext, img *image.RGBA, x, y int) error {
	pf, err := wm.pixelFormatFor(t.Depth, t.Visual)
	if err != nil {
		return err
	}
	// MaximumRequestLength counts 4-byte units; PutImage has a 24-byte header.
	tiles, err := imageTiles(img.Bounds().Dx(), img.Bounds().Dy(), pf, int(wm.X.Setup().MaximumRequestLength)*4-24)
	if err != nil {
		return err
	}
	for _, r := range tiles {
		data, err := encodeZPixmap(img.SubImage(r).(*image.RGBA), pf)
		if err != nil {
			return err
		}
		xproto.PutImage(wm.X.Conn(), xproto.ImageFormatZPixmap, t.Drawable, gc,
			uint16(r.Dx()), uint16(r.Dy()), int16(x+r.Min.X), int16(y+r.Min.Y), 0, t.Depth, data)
	}
	return nil
}

// openTextFont opens the resource for spec; the zero spec opens core "fixed".
func (wm *PapyrWM) openTextFont(spec fontSpec) (*titleFont, error) {
	if !spec.Enabled {
		return wm.openFixedFont()
	}
	if wm.X != nil {
		if _, err := wm.pixelFormatFor(wm.X.Screen().RootDepth, wm.X.Screen().RootVisual); err != nil {
			return nil, fmt.Errorf("TrueType text needs a TrueColor root visual: %w", err)
		}
	}
	return newFaceFont(spec)
}

func (wm *PapyrWM) closeTextFont(f *titleFont) {
	if f == nil {
		return
	}
	if f.face != nil {
		if err := f.face.Close(); err != nil {
			log.Printf("Close font face: %v", err)
		}
		f.face = nil
	}
	if f.ID != 0 && wm.X != nil && !wm.xDead.Load() {
		xproto.CloseFont(wm.X.Conn(), f.ID)
	}
	f.ID = 0
}

// drawText draws an already fitted s at x, vertically centred in r and clipped
// to it, over bg. TrueType text is antialiased in Go and uploaded via PutImage.
func (wm *PapyrWM) drawText(f *titleFont, t textTarget, gc xproto.Gcontext, r frameRect, x int, s string, fg, bg uint32) {
	if f == nil || s == "" || r.W <= 0 || r.H <= 0 {
		return
	}
	if f.face == nil {
		xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground|xproto.GcBackground|xproto.GcFont, []uint32{fg, bg, uint32(f.ID)})
		xproto.SetClipRectangles(wm.X.Conn(), xproto.ClipOrderingUnsorted, gc, 0, 0,
			[]xproto.Rectangle{{X: int16(r.X), Y: int16(r.Y), Width: uint16(r.W), Height: uint16(r.H)}})
		baseline := r.Y + (r.H-f.height())/2 + f.Ascent
		xproto.ImageText8(wm.X.Conn(), byte(len(s)), t.Drawable, gc, int16(x), int16(baseline), s)
		xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcClipMask, []uint32{xproto.PixmapNone})
		return
	}
	// Like ImageText8, paint only the text band so bevel lines above/below survive.
	band := frameRect{r.X, r.Y + max(0, (r.H-f.height())/2), r.W, min(r.H, f.height())}
	img := renderLabel(f.face, s, band.W, band.H, x-band.X, fg, bg)
	if err := wm.putImage(t, gc, img, band.X, band.Y); err != nil {
		log.Printf("Draw text on 0x%x: %v", t.Drawable, err)
	}
}

// drawTextShadow draws an already fitted s at x with an FT2 (+1, +1) drop
// shadow (textOutShadow in ft2_gui.c) over bg, supporting both core PolyText8
// and TrueType PutImage backends.
func (wm *PapyrWM) drawTextShadow(f *titleFont, t textTarget, gc xproto.Gcontext, r frameRect, x int, s string, fg, shadowCol, bg uint32) {
	if f == nil || s == "" || r.W <= 0 || r.H <= 0 {
		return
	}
	if f.face == nil {
		items := polyTextItems(s)
		xproto.SetClipRectangles(wm.X.Conn(), xproto.ClipOrderingUnsorted, gc, 0, 0,
			[]xproto.Rectangle{{X: int16(r.X), Y: int16(r.Y), Width: uint16(r.W), Height: uint16(r.H)}})
		baseline := r.Y + (r.H-f.height())/2 + f.Ascent
		xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground|xproto.GcFont, []uint32{shadowCol, uint32(f.ID)})
		xproto.PolyText8(wm.X.Conn(), t.Drawable, gc, int16(x+1), int16(baseline+1), items)
		xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcForeground, []uint32{fg})
		xproto.PolyText8(wm.X.Conn(), t.Drawable, gc, int16(x), int16(baseline), items)
		xproto.ChangeGC(wm.X.Conn(), gc, xproto.GcClipMask, []uint32{xproto.PixmapNone})
		return
	}
	bandH := min(r.H, f.height()+1)
	band := frameRect{r.X, r.Y + max(0, (r.H-bandH)/2), r.W, bandH}
	img := renderLabelShadow(f.face, s, band.W, band.H, x-band.X, fg, shadowCol, bg)
	if err := wm.putImage(t, gc, img, band.X, band.Y); err != nil {
		log.Printf("Draw shadowed text on 0x%x: %v", t.Drawable, err)
	}
}
