package wm

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
)

func TestResolveFont(t *testing.T) {
	bundled := fontSpec{Enabled: true, Source: fontSourceBundled, SizePx: defaultFontSizePx}
	for _, tc := range []struct {
		name            string
		theme, override *ConfigFont
		want            fontSpec
		err             string
	}{
		{name: "omitted stays core"},
		{name: "theme enables", theme: &ConfigFont{Enabled: ptr(true)}, want: bundled},
		{name: "explicit false overrides theme", theme: &ConfigFont{Enabled: ptr(true)}, override: &ConfigFont{Enabled: ptr(false)}},
		{name: "partial size override", theme: &ConfigFont{Enabled: ptr(true)}, override: &ConfigFont{SizePx: ptr(16.0)},
			want: fontSpec{Enabled: true, Source: fontSourceBundled, SizePx: 16}},
		{name: "file implies file source", override: &ConfigFont{Enabled: ptr(true), File: "/fonts/A.ttf"},
			want: fontSpec{Enabled: true, Source: fontSourceFile, File: "/fonts/A.ttf", SizePx: defaultFontSizePx}},
		{name: "bundled ignores inherited file", theme: &ConfigFont{Enabled: ptr(true), Source: fontSourceFile, File: "/fonts/A.otf"},
			override: &ConfigFont{Source: fontSourceBundled}, want: bundled},
		{name: "contradictory layer", override: &ConfigFont{Source: fontSourceBundled, File: "/fonts/A.ttf"}, err: "contradicts"},
		{name: "relative file", override: &ConfigFont{Source: fontSourceFile, File: "A.ttf"}, err: "absolute"},
		{name: "missing file", override: &ConfigFont{Source: fontSourceFile}, err: "absolute"},
		{name: "wrong extension", override: &ConfigFont{File: "/fonts/A.ttc"}, err: ".ttf or .otf"},
		{name: "unknown source", override: &ConfigFont{Source: "system"}, err: "not supported"},
		{name: "too small even when disabled", override: &ConfigFont{SizePx: ptr(7.5)}, err: "size_px"},
		{name: "too large", override: &ConfigFont{Enabled: ptr(true), SizePx: ptr(33.0)}, err: "size_px"},
		{name: "NaN", override: &ConfigFont{SizePx: ptr(math.NaN())}, err: "size_px"},
		{name: "disabled missing file is not opened", override: &ConfigFont{Enabled: ptr(false), File: "/missing/A.ttf"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveFont(tc.theme, tc.override)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestThemeFontInheritance(t *testing.T) {
	withUserThemes(t, map[string]string{
		"tt.json":    `{"style":"win31","font":{"enabled":true,"size_px":12}}`,
		"plain.json": `{"style":"windowmaker"}`,
	})
	for _, tc := range []struct {
		theme    string
		override *ConfigFont
		want     fontSpec
	}{
		{"win31", nil, fontSpec{}},
		{"tt", nil, fontSpec{Enabled: true, Source: fontSourceBundled, SizePx: 12}},
		{"tt", &ConfigFont{Enabled: ptr(false)}, fontSpec{}},
		{"plain", &ConfigFont{Enabled: ptr(true)}, fontSpec{Enabled: true, Source: fontSourceBundled, SizePx: defaultFontSizePx}},
	} {
		th, err := resolveTheme(Config{Appearance: ConfigAppearance{Theme: tc.theme, Font: tc.override}})
		if err != nil || th.Font != tc.want {
			t.Fatalf("%s: got %+v, %v; want %+v", tc.theme, th.Font, err, tc.want)
		}
	}
	if _, err := resolveTheme(Config{Appearance: ConfigAppearance{Font: &ConfigFont{Source: "x"}}}); err == nil {
		t.Fatal("invalid appearance.font accepted")
	}
}

func TestDefaultConfigUsesCoreFont(t *testing.T) {
	cfg, err := parseConfig([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	th, err := resolveTheme(cfg)
	if err != nil || th.Font.Enabled || th.Font.backend() != fontBackendCore {
		t.Fatalf("default font %+v, %v", th.Font, err)
	}
	cfg, err = parseConfig([]byte(`{"appearance":{"font":{"enabled":true,"size_px":14}}}`))
	if err != nil || cfg.Appearance.Font == nil || *cfg.Appearance.Font.SizePx != 14 {
		t.Fatalf("parse appearance.font: %+v, %v", cfg.Appearance.Font, err)
	}
}

func TestLoadFontFiles(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "Good.ttf")
	bad := filepath.Join(dir, "Bad.otf")
	if err := os.WriteFile(good, goregular.TTF, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("not a font"), 0600); err != nil {
		t.Fatal(err)
	}
	spec := func(file string) fontSpec {
		return fontSpec{Enabled: true, Source: fontSourceFile, File: file, SizePx: 14}
	}
	f, err := newFaceFont(spec(good))
	if err != nil || f.height() < 14 {
		t.Fatalf("custom font: %+v, %v", f, err)
	}
	(&PapyrWM{}).closeTextFont(f)
	if f.face != nil {
		t.Fatal("face not released")
	}
	for name, tc := range map[string]struct{ file, err string }{
		"missing": {filepath.Join(dir, "Missing.ttf"), "open font"},
		"corrupt": {bad, "parse font"},
	} {
		if _, err := newFaceFont(spec(tc.file)); err == nil || !strings.Contains(err.Error(), tc.err) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	old := maxFontFileBytes
	maxFontFileBytes = 1024
	t.Cleanup(func() { maxFontFileBytes = old })
	if _, err := newFaceFont(spec(good)); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("oversized: %v", err)
	}
}

func bundledTestFace(t testing.TB, size float64) font.Face {
	t.Helper()
	f, err := newFaceFont(fontSpec{Enabled: true, Source: fontSourceBundled, SizePx: size})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.face.Close() })
	return f.face
}

func TestFitFace(t *testing.T) {
	face := bundledTestFace(t, 13)
	if font.MeasureString(face, "iiii") >= font.MeasureString(face, "WWWW") {
		t.Fatal("bundled font is not proportional")
	}
	if got := fitFace(face, "café", 1000); got != "café" {
		t.Fatalf("unicode lost: %q", got)
	}
	if got := fitFace(face, "a界b", 1000); got != "a\uFFFDb" && got != "a?b" {
		t.Fatalf("missing glyph: %q", got)
	}
	long := strings.Repeat("Window ", 40)
	for _, w := range []int{30, 80, 200} {
		got := fitFace(face, long, w)
		if !strings.HasSuffix(got, "...") || font.MeasureString(face, got).Ceil() > w {
			t.Fatalf("fit %d: %q", w, got)
		}
	}
	if got := fitFace(face, long, 2); got != "" {
		t.Fatalf("too narrow: %q", got)
	}
	if got := fitFace(face, strings.Repeat("i", 2000), 1<<20); utf8.RuneCountInString(got) > maxTextRunes+3 || !strings.HasSuffix(got, "...") {
		t.Fatalf("unbounded text: %d runes", utf8.RuneCountInString(got))
	}
}

func TestRenderLabelAntialiased(t *testing.T) {
	face := bundledTestFace(t, 13)
	const fg, bg = 0xFF000000, 0xFFFFFFFF
	img := renderLabel(face, "Go Regular", 120, 20, 4, fg, bg)
	var ink, partial int
	for y := 0; y < 20; y++ {
		for x := 0; x < 120; x++ {
			c := img.RGBAAt(x, y)
			if c.A != 0xFF || c.R != c.G || c.G != c.B {
				t.Fatalf("pixel %d,%d %v is not an opaque fg/bg blend", x, y, c)
			}
			switch c.R {
			case 0x00:
				ink++
			case 0xFF:
			default:
				partial++
			}
		}
	}
	if ink == 0 || partial == 0 {
		t.Fatalf("expected solid and antialiased coverage, got ink=%d partial=%d", ink, partial)
	}
	for y := 0; y < 20; y++ {
		if c := img.RGBAAt(0, y); c.R != 0xFF {
			t.Fatal("ink left of text origin")
		}
	}
}

func TestEncodeZPixmap(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, color.RGBA{0x12, 0x34, 0x56, 0xFF})
	rgb24 := pixelFormat{Depth: 24, BitsPerPixel: 32, ScanlinePad: 32, RedMask: 0xFF0000, GreenMask: 0xFF00, BlueMask: 0xFF}
	argb := rgb24
	argb.Depth = 32
	msb := rgb24
	msb.MSBFirst = true
	rgb565 := pixelFormat{Depth: 16, BitsPerPixel: 16, ScanlinePad: 32, RedMask: 0xF800, GreenMask: 0x7E0, BlueMask: 0x1F}
	packed := pixelFormat{Depth: 24, BitsPerPixel: 24, ScanlinePad: 8, RedMask: 0xFF0000, GreenMask: 0xFF00, BlueMask: 0xFF}
	for name, tc := range map[string]struct {
		pf   pixelFormat
		want []byte
	}{
		"depth24 LSB":   {rgb24, []byte{0x56, 0x34, 0x12, 0x00}},
		"depth24 MSB":   {msb, []byte{0x00, 0x12, 0x34, 0x56}},
		"ARGB opaque":   {argb, []byte{0x56, 0x34, 0x12, 0xFF}},
		"RGB565 padded": {rgb565, []byte{0xAA, 0x11, 0x00, 0x00}},
		"packed 24bpp":  {packed, []byte{0x56, 0x34, 0x12}},
	} {
		got, err := encodeZPixmap(img, tc.pf)
		if err != nil || !bytes.Equal(got, tc.want) {
			t.Fatalf("%s: got % x, %v; want % x", name, got, err, tc.want)
		}
	}
	sub := image.NewRGBA(image.Rect(0, 0, 3, 2))
	sub.SetRGBA(2, 1, color.RGBA{0xFF, 0, 0, 0xFF})
	got, err := encodeZPixmap(sub.SubImage(image.Rect(2, 1, 3, 2)).(*image.RGBA), rgb24)
	if err != nil || !bytes.Equal(got, []byte{0, 0, 0xFF, 0}) {
		t.Fatalf("sub-image offset: % x, %v", got, err)
	}
	for _, pf := range []pixelFormat{{Depth: 8, BitsPerPixel: 8, ScanlinePad: 32, RedMask: 1, GreenMask: 2, BlueMask: 4}, {Depth: 24, BitsPerPixel: 32, ScanlinePad: 32}} {
		if _, err := encodeZPixmap(img, pf); err == nil {
			t.Fatalf("unsupported format accepted: %+v", pf)
		}
	}
}

func TestImageTiles(t *testing.T) {
	pf := pixelFormat{Depth: 24, BitsPerPixel: 32, ScanlinePad: 32, RedMask: 0xFF0000, GreenMask: 0xFF00, BlueMask: 0xFF}
	for _, tc := range []struct{ w, h, max int }{{100, 20, 1 << 18}, {100, 20, 1000}, {1000, 3, 1000}, {7, 7, 4}} {
		tiles, err := imageTiles(tc.w, tc.h, pf, tc.max)
		if err != nil {
			t.Fatal(err)
		}
		area := 0
		for _, r := range tiles {
			if pf.stride(r.Dx())*r.Dy() > tc.max || !r.In(image.Rect(0, 0, tc.w, tc.h)) {
				t.Fatalf("%+v: tile %v exceeds request or bounds", tc, r)
			}
			area += r.Dx() * r.Dy()
		}
		if area != tc.w*tc.h {
			t.Fatalf("%+v: tiles cover %d of %d pixels", tc, area, tc.w*tc.h)
		}
	}
	if _, err := imageTiles(10, 10, pf, 3); err == nil {
		t.Fatal("request smaller than one pixel accepted")
	}
}

func FuzzImageTiles(f *testing.F) {
	f.Add(100, 20, 1000)
	f.Fuzz(func(t *testing.T, w, h, maxBytes int) {
		if w <= 0 || h <= 0 || w > 4096 || h > 512 || maxBytes <= 0 || maxBytes > 1<<20 {
			return
		}
		pf := pixelFormat{Depth: 24, BitsPerPixel: 24, ScanlinePad: 32, RedMask: 0xFF0000, GreenMask: 0xFF00, BlueMask: 0xFF}
		tiles, err := imageTiles(w, h, pf, maxBytes)
		if err != nil {
			return
		}
		area := 0
		for _, r := range tiles {
			if pf.stride(r.Dx())*r.Dy() > maxBytes {
				t.Fatalf("tile %v too large", r)
			}
			area += r.Dx() * r.Dy()
		}
		if area != w*h {
			t.Fatalf("coverage %d != %d", area, w*h)
		}
	})
}

// BenchmarkTrueTypeLabel measures one caption repaint's CPU work: fit, raster
// and ZPixmap encode (the X round trip is excluded).
func BenchmarkTrueTypeLabel(b *testing.B) {
	pf := pixelFormat{Depth: 24, BitsPerPixel: 32, ScanlinePad: 32, RedMask: 0xFF0000, GreenMask: 0xFF00, BlueMask: 0xFF}
	titles := map[string]string{
		"short": "xterm",
		"long":  strings.Repeat("A fairly long browser window title - ", 8),
	}
	for _, size := range []float64{14, 24} {
		face := bundledTestFace(b, size)
		h := face.Metrics().Height.Ceil()
		for name, title := range titles {
			b.Run(fmt.Sprintf("%gpx-%s", size, name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					text := fitFace(face, title, 600)
					img := renderLabel(face, text, 600, h, 4, 0xFFFFFFFF, 0xFF000080)
					if _, err := encodeZPixmap(img, pf); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
