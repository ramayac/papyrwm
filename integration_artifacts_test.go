//go:build integration
// +build integration

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
)

func screenshotOnExit(t *testing.T, X *xgbutil.XUtil, label string) func() {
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
	}
}

func dumpRootScreenshot(X *xgbutil.XUtil, label string) (string, error) {
	root := X.RootWin()
	geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(root)).Reply()
	if err != nil {
		return "", fmt.Errorf("get root geometry: %w", err)
	}
	if geom.Width == 0 || geom.Height == 0 {
		return "", fmt.Errorf("invalid root geometry %dx%d", geom.Width, geom.Height)
	}

	reply, err := xproto.GetImage(
		X.Conn(),
		xproto.ImageFormatZPixmap,
		xproto.Drawable(root),
		0,
		0,
		geom.Width,
		geom.Height,
		0xffffffff,
	).Reply()
	if err != nil {
		return "", fmt.Errorf("get image: %w", err)
	}

	w, h := int(geom.Width), int(geom.Height)
	pixels := w * h
	if pixels == 0 {
		return "", fmt.Errorf("empty image")
	}
	bpp := len(reply.Data) / pixels
	if bpp < 3 {
		return "", fmt.Errorf("unsupported pixel format bpp=%d", bpp)
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < pixels; i++ {
		off := i * bpp
		b := reply.Data[off]
		g := reply.Data[off+1]
		r := reply.Data[off+2]
		a := byte(0xff)
		if bpp >= 4 {
			a = reply.Data[off+3]
			if a == 0 {
				a = 0xff
			}
		}
		x := i % w
		y := i / w
		img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: a})
	}

	sanitized := sanitizeArtifactLabel(label)
	dir := os.Getenv("PAPYRWM_TEST_ARTIFACT_DIR")
	if dir == "" {
		dir = filepath.Join("test-artifacts", "screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", dir, err)
	}
	path := filepath.Join(dir, sanitized+".png")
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
