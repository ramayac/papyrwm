//go:build integration
// +build integration

package main

import (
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

func screenshotOnExit(t *testing.T, X *xgbutil.XUtil, label string) func() {
	t.Helper()
	return func() {
		always := os.Getenv("PAPYRWM_TEST_DUMP_SCREENSHOTS") == "1"
		if !always && !t.Failed() {
			return
		}

		func panoramaOnExit(t *testing.T, X *xgbutil.XUtil, wm *PapyrWM, label string) func() {
			t.Helper()
			return func() {
				always := os.Getenv("PAPYRWM_TEST_DUMP_PANORAMA") == "1"
				if !always && !t.Failed() {
					return
				}
				path, err := dumpRibbonPanorama(X, wm, label)
				if err != nil {
					t.Logf("panorama capture failed (%s): %v", label, err)
					return
				}
				t.Logf("panorama saved: %s", path)
			}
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

	func dumpRibbonPanorama(X *xgbutil.XUtil, wm *PapyrWM, label string) (string, error) {
		if wm == nil || len(wm.Windows) == 0 {
			return "", fmt.Errorf("no managed windows for panorama")
		}
		height := wm.windowHeight()
		if height <= 0 {
			return "", fmt.Errorf("invalid panorama height: %d", height)
		}

		type snap struct {
			img image.Image
			w   int
		}
		snaps := make([]snap, 0, len(wm.Windows))
		totalWidth := 0
		for i, winID := range wm.Windows {
			geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(winID)).Reply()
			if err != nil {
				return "", fmt.Errorf("get geometry for window %d: %w", i, err)
			}
			w, h := int(geom.Width), int(geom.Height)
			if w <= 0 || h <= 0 {
				return "", fmt.Errorf("invalid geometry for window %d: %dx%d", i, w, h)
			}
			reply, err := xproto.GetImage(
				X.Conn(),
				xproto.ImageFormatZPixmap,
				xproto.Drawable(winID),
				0,
				0,
				geom.Width,
				geom.Height,
				0xffffffff,
			).Reply()
			if err != nil {
				return "", fmt.Errorf("get image for window %d: %w", i, err)
			}
			winImg, err := zPixmapToImage(reply.Data, w, h)
			if err != nil {
				return "", fmt.Errorf("decode window %d image: %w", i, err)
			}
			snaps = append(snaps, snap{img: winImg, w: w})
			totalWidth += w
		}

		pano := image.NewRGBA(image.Rect(0, 0, totalWidth, height))
		xOff := 0
		for _, s := range snaps {
			draw.Draw(pano, image.Rect(xOff, 0, xOff+s.w, height), s.img, image.Point{}, draw.Src)
			xOff += s.w
		}

		sanitized := sanitizeArtifactLabel(label)
		dir := os.Getenv("PAPYRWM_TEST_ARTIFACT_DIR")
		if dir == "" {
			dir = filepath.Join("test-artifacts", "screenshots")
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", fmt.Errorf("mkdir %s: %w", dir, err)
		}
		path := filepath.Join(dir, sanitized+"-panorama.png")
		f, err := os.Create(path)
		if err != nil {
			return "", fmt.Errorf("create %s: %w", path, err)
		}
		defer f.Close()
		if err := png.Encode(f, pano); err != nil {
			return "", fmt.Errorf("png encode: %w", err)
		}
		return path, nil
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
			b := data[off]
			g := data[off+1]
			r := data[off+2]
			a := byte(0xff)
			if bpp >= 4 {
				a = data[off+3]
				if a == 0 {
					a = 0xff
				}
			}
			x := i % w
			y := i / w
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: a})
		}
		return img, nil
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
