//go:build integration
// +build integration

package wm

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
)

// screenshotOnExit captures the root window (and, when wm is non-nil, a
// <label>.json sidecar) on failure or when PAPYRWM_TEST_DUMP_SCREENSHOTS=1.
func screenshotOnExit(t *testing.T, X *xgbutil.XUtil, wm *PapyrWM, label string) func() {
	t.Helper()
	return func() {
		always := os.Getenv("PAPYRWM_TEST_DUMP_SCREENSHOTS") == "1"
		if !always && !t.Failed() {
			return
		}
		path, err := dumpRootScreenshot(X, label)
		if err != nil {
			t.Logf("screenshot capture failed (%s): %v", label, err)
			return
		}
		t.Logf("screenshot saved: %s", path)
		logLayoutMetadata(t, X, wm, label, "screenshot", path, nil)
	}
}

func panoramaOnExit(t *testing.T, X *xgbutil.XUtil, wm *PapyrWM, label string) func() {
	t.Helper()
	return func() {
		always := os.Getenv("PAPYRWM_TEST_DUMP_PANORAMA") == "1"
		if !always && !t.Failed() {
			return
		}
		path, strips, err := dumpRibbonPanorama(X, wm, label)
		if err != nil {
			t.Logf("panorama capture failed (%s): %v", label, err)
			return
		}
		t.Logf("panorama saved: %s", path)
		logLayoutMetadata(t, X, wm, label, "panorama", path, strips)
	}
}

// grabRoot captures the whole root window as an RGBA image.
func grabRoot(X *xgbutil.XUtil) (*image.RGBA, error) {
	geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(X.RootWin())).Reply()
	if err != nil {
		return nil, fmt.Errorf("get root geometry: %w", err)
	}
	reply, err := xproto.GetImage(X.Conn(), xproto.ImageFormatZPixmap, xproto.Drawable(X.RootWin()),
		0, 0, geom.Width, geom.Height, 0xffffffff).Reply()
	if err != nil {
		return nil, fmt.Errorf("get root image: %w", err)
	}
	return zPixmapToImage(reply.Data, int(geom.Width), int(geom.Height))
}

// captureRoot is grabRoot for tests that cannot continue without the image.
func captureRoot(t *testing.T, X *xgbutil.XUtil) *image.RGBA {
	t.Helper()
	img, err := grabRoot(X)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// pixelAt reads one raw pixel (0xAARRGGBB for 24/32-bit visuals) from a
// drawable. Only sample viewable, on-screen areas: X returns BadMatch otherwise.
func pixelAt(t *testing.T, X *xgbutil.XUtil, d xproto.Drawable, x, y int) uint32 {
	t.Helper()
	r, err := xproto.GetImage(X.Conn(), xproto.ImageFormatZPixmap, d, int16(x), int16(y), 1, 1, 0xffffffff).Reply()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Data) < 4 {
		t.Fatalf("unsupported pixel format: %d bytes", len(r.Data))
	}
	return binary.LittleEndian.Uint32(r.Data)
}

// rgb drops the alpha/padding byte so colours compare across visuals.
func rgb(c uint32) uint32 { return c & 0xffffff }

func dumpRootScreenshot(X *xgbutil.XUtil, label string) (string, error) {
	img, err := grabRoot(X)
	if err != nil {
		return "", err
	}
	return writeArtifactPNG(img, sanitizeArtifactLabel(label)+".png")
}

// dumpRibbonPanorama stitches the "real strip" view: for each ribbon index,
// we focus that window, capture the actual viewport, then crop just that strip.
func dumpRibbonPanorama(X *xgbutil.XUtil, wm *PapyrWM, label string) (string, []panoramaStrip, error) {
	if wm == nil || len(wm.Windows) == 0 {
		return "", nil, fmt.Errorf("no managed windows for panorama")
	}
	rootGeom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(X.RootWin())).Reply()
	if err != nil {
		return "", nil, fmt.Errorf("get root geometry: %w", err)
	}
	w, h := int(rootGeom.Width), int(rootGeom.Height)
	if w <= 0 || h <= 0 {
		return "", nil, fmt.Errorf("invalid root geometry %dx%d", w, h)
	}

	totalWidth := 0
	for i := range wm.Windows {
		totalWidth += wm.windowOuterWidth(i)
	}
	if totalWidth <= 0 {
		return "", nil, fmt.Errorf("invalid ribbon width: %d", totalWidth)
	}

	pano := image.NewRGBA(image.Rect(0, 0, totalWidth, h))
	origFocus := wm.FocusIdx
	var strips []panoramaStrip
	xOff := 0
	for i := range wm.Windows {
		wm.FocusIdx = i
		wm.Relayout()

		img, err := grabRoot(X)
		if err != nil {
			wm.FocusIdx = origFocus
			wm.Relayout()
			return "", nil, fmt.Errorf("capture at focus %d: %w", i, err)
		}

		stripW := wm.windowOuterWidth(i)
		srcX := wm.windowScreenX(i)
		if srcX < 0 || srcX+stripW > w {
			wm.FocusIdx = origFocus
			wm.Relayout()
			return "", nil, fmt.Errorf("strip crop out of bounds at focus %d: x=%d w=%d rootW=%d", i, srcX, stripW, w)
		}

		draw.Draw(pano, image.Rect(xOff, 0, xOff+stripW, h), img, image.Point{X: srcX, Y: 0}, draw.Src)
		strips = append(strips, panoramaStrip{Index: i, CameraX: wm.cameraX(), SourceX: srcX, PanoramaX: xOff, Width: stripW})
		xOff += stripW
	}
	wm.FocusIdx = origFocus
	wm.Relayout()

	path, err := writeArtifactPNG(pano, sanitizeArtifactLabel(label)+"-panorama.png")
	return path, strips, err
}

func logLayoutMetadata(t *testing.T, X *xgbutil.XUtil, wm *PapyrWM, label, kind, imagePath string, strips []panoramaStrip) {
	t.Helper()
	if wm == nil {
		return
	}
	m := collectLayoutMetadata(X, wm, label, kind, filepath.Base(imagePath))
	m.Strips = strips
	path, err := writeLayoutMetadata(m, imagePath)
	if err != nil {
		t.Logf("layout metadata failed (%s): %v", label, err)
		return
	}
	t.Logf("layout metadata saved: %s", path)
	for _, w := range m.Warnings {
		t.Logf("layout warning (%s): %s", label, w)
	}
}

func zPixmapToImage(data []byte, w, h int) (*image.RGBA, error) {
	pixels := w * h
	if pixels == 0 {
		return nil, fmt.Errorf("empty image")
	}
	bpp := len(data) / pixels
	if bpp < 3 {
		return nil, fmt.Errorf("unsupported pixel format bpp=%d", bpp)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < pixels; i++ {
		off := i * bpp
		b, g, r := data[off], data[off+1], data[off+2]
		a := byte(0xff)
		if bpp >= 4 && data[off+3] != 0 {
			a = data[off+3]
		}
		x := i % w
		y := i / w
		img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: a})
	}
	return img, nil
}

// artifactDir returns PAPYRWM_TEST_ARTIFACT_DIR (default test-artifacts/screenshots).
// Relative paths are resolved from the project root, not the package directory.
func artifactDir() string {
	dir := os.Getenv("PAPYRWM_TEST_ARTIFACT_DIR")
	if dir == "" {
		dir = filepath.Join("test-artifacts", "screenshots")
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(repoRoot(), dir)
	}
	return dir
}

func writeArtifactPNG(img image.Image, fileName string) (string, error) {
	dir := artifactDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", dir, err)
	}
	path := filepath.Join(dir, fileName)
	f, err := os.Create(path)
	if err != nil {
		return "", fmt.Errorf("create %s: %w", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		return "", fmt.Errorf("png encode: %w", err)
	}
	return path, nil
}

var artifactLabelRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func sanitizeArtifactLabel(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return "unnamed"
	}
	return artifactLabelRe.ReplaceAllString(label, "_")
}
