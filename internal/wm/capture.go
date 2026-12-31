package wm

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
)

type panoramaStrip struct {
	Index     int `json:"index"`
	CameraX   int `json:"camera_x"`
	SourceX   int `json:"source_x"`
	PanoramaX int `json:"panorama_x"`
	Width     int `json:"width"`
}

// grabRoot captures the whole X11 root window as an RGBA image.
func grabRoot(X *xgbutil.XUtil) (*image.RGBA, error) {
	if X == nil {
		return nil, fmt.Errorf("X11 connection is not available")
	}
	geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(X.RootWin())).Reply()
	if err != nil {
		return nil, fmt.Errorf("get root geometry: %w", err)
	}
	reply, err := xproto.GetImage(
		X.Conn(), xproto.ImageFormatZPixmap, xproto.Drawable(X.RootWin()),
		0, 0, geom.Width, geom.Height, 0xffffffff,
	).Reply()
	if err != nil {
		return nil, fmt.Errorf("get root image: %w", err)
	}
	return zPixmapToImage(reply.Data, int(geom.Width), int(geom.Height))
}

func zPixmapToImage(data []byte, w, h int) (*image.RGBA, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("empty image %dx%d", w, h)
	}
	pixels := w * h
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
		img.SetRGBA(i%w, i/w, color.RGBA{R: r, G: g, B: b, A: a})
	}
	return img, nil
}

// captureFocusedWindow grabs the root framebuffer and crops the focused window
// (floating dialog if active, fullscreen viewport, or outer decorative frame).
func captureFocusedWindow(X *xgbutil.XUtil, wm *PapyrWM) (*image.RGBA, error) {
	img, err := grabRoot(X)
	if err != nil {
		return nil, err
	}
	if wm == nil {
		return nil, fmt.Errorf("window manager is not available")
	}

	var crop image.Rectangle
	if wm.focusedDialog != 0 {
		if dlg, ok := wm.dialogs[wm.focusedDialog]; ok && dlg.Workspace == wm.ActiveWS && dlg.Mapped {
			if g, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(dlg.WinID)).Reply(); err == nil {
				crop = image.Rect(int(g.X), int(g.Y), int(g.X)+int(g.Width), int(g.Y)+int(g.Height)).Intersect(img.Bounds())
			}
		}
	}
	if crop.Empty() {
		ws := wm.activeWS()
		if len(ws.Windows) == 0 || ws.FocusIdx < 0 || ws.FocusIdx >= len(ws.Windows) {
			return nil, fmt.Errorf("no focused window to capture")
		}
		if ws.FullscreenWin != 0 {
			return img, nil
		}
		winID := ws.Windows[ws.FocusIdx]
		if f := wm.Frames[winID]; f != nil {
			crop = image.Rect(f.X, f.Y, f.X+f.W, f.Y+f.H).Intersect(img.Bounds())
		} else {
			bw := wm.Cfg.BorderWidth
			sx, sy := wm.windowScreenX(ws.FocusIdx), wm.windowScreenY()
			ow := wm.windowOuterWidth(ws.FocusIdx)
			oh := wm.windowClientHeight(ws.FocusIdx) + 2*bw
			crop = image.Rect(sx, sy, sx+ow, sy+oh).Intersect(img.Bounds())
		}
	}
	if crop.Empty() {
		return nil, fmt.Errorf("focused window is off-screen")
	}
	out := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	draw.Draw(out, out.Bounds(), img, crop.Min, draw.Src)
	return out, nil
}

// captureRibbonPanorama stitches each window strip on the active workspace by
// centering the camera on each strip in sequence and restoring focus afterward.
func captureRibbonPanorama(X *xgbutil.XUtil, wm *PapyrWM) (*image.RGBA, []panoramaStrip, error) {
	if wm == nil || len(wm.Windows) == 0 {
		return nil, nil, fmt.Errorf("no managed windows for panorama")
	}
	if X == nil {
		return nil, nil, fmt.Errorf("X11 connection is not available")
	}
	rootGeom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(X.RootWin())).Reply()
	if err != nil {
		return nil, nil, fmt.Errorf("get root geometry: %w", err)
	}
	w, h := int(rootGeom.Width), int(rootGeom.Height)
	if w <= 0 || h <= 0 {
		return nil, nil, fmt.Errorf("invalid root geometry %dx%d", w, h)
	}

	totalWidth := 0
	for i := range wm.Windows {
		totalWidth += wm.windowOuterWidth(i)
	}
	if totalWidth <= 0 {
		return nil, nil, fmt.Errorf("invalid ribbon width: %d", totalWidth)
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
			return nil, nil, fmt.Errorf("capture at focus %d: %w", i, err)
		}

		stripW := wm.windowOuterWidth(i)
		srcX := wm.windowScreenX(i)
		if srcX < 0 || srcX+stripW > w {
			wm.FocusIdx = origFocus
			wm.Relayout()
			return nil, nil, fmt.Errorf("strip crop out of bounds at focus %d: x=%d w=%d rootW=%d", i, srcX, stripW, w)
		}

		draw.Draw(pano, image.Rect(xOff, 0, xOff+stripW, h), img, image.Point{X: srcX, Y: 0}, draw.Src)
		strips = append(strips, panoramaStrip{
			Index:     i,
			CameraX:   wm.cameraX(),
			SourceX:   srcX,
			PanoramaX: xOff,
			Width:     stripW,
		})
		xOff += stripW
	}
	wm.FocusIdx = origFocus
	wm.Relayout()
	return pano, strips, nil
}

func writeAtomicPNG(path string, img image.Image, perm os.FileMode) error {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return fmt.Errorf("png encode: %w", err)
	}
	return writeFileAtomic(path, buf.Bytes(), perm)
}
