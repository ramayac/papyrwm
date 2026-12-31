//go:build integration
// +build integration

package wm

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
)

// saveIntegrationImageIfRequested writes img and its layout JSON sidecar only
// when the test failed or PAPYRWM_TEST_DUMP_SCREENSHOTS=1 (such as make test-matrix-artifacts).
func saveIntegrationImageIfRequested(t *testing.T, X *xgbutil.XUtil, wm *PapyrWM, img image.Image, label string) {
	t.Helper()
	if os.Getenv("PAPYRWM_TEST_DUMP_SCREENSHOTS") != "1" && !t.Failed() {
		return
	}
	path, err := writeArtifactPNG(img, sanitizeArtifactLabel(label)+".png")
	if err != nil {
		t.Fatalf("writeArtifactPNG(%s): %v", label, err)
	}
	logLayoutMetadata(t, X, wm, label, "screenshot", path, nil)
}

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

// dumpRibbonPanorama delegates stitching to captureRibbonPanorama and saves the PNG artifact.
func dumpRibbonPanorama(X *xgbutil.XUtil, wm *PapyrWM, label string) (string, []panoramaStrip, error) {
	pano, strips, err := captureRibbonPanorama(X, wm)
	if err != nil {
		return "", nil, err
	}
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
