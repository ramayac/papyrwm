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

// grabRoot captures the whole X11 root window as an opaque RGBA image.
func grabRoot(X *xgbutil.XUtil) (*image.RGBA, error) {
	if X == nil {
		return nil, fmt.Errorf("X11 connection is not available")
	}
	geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(X.RootWin())).Reply()
	if err != nil {
		return nil, fmt.Errorf("get root geometry: %w", err)
	}
	w, h := int(geom.Width), int(geom.Height)
	reply, err := xproto.GetImage(
		X.Conn(), xproto.ImageFormatZPixmap, xproto.Drawable(X.RootWin()),
		0, 0, geom.Width, geom.Height, 0xffffffff,
	).Reply()
	if err != nil {
		return nil, fmt.Errorf("get root image: %w", err)
	}
	stride, bpp, msbFirst := zPixmapLayoutForConn(X, reply.Depth, len(reply.Data), w, h)
	return zPixmapToImageWithFormat(reply.Data, w, h, stride, bpp, msbFirst)
}

func zPixmapLayoutForConn(X *xgbutil.XUtil, depth byte, dataLen, w, h int) (stride, bpp int, msbFirst bool) {
	if X != nil && X.Setup() != nil {
		setup := X.Setup()
		msbFirst = setup.ImageByteOrder == xproto.ImageOrderMSBFirst
		for _, f := range setup.PixmapFormats {
			if f.Depth == depth && f.BitsPerPixel >= 24 && f.ScanlinePad >= 8 && f.ScanlinePad%8 == 0 {
				pf := pixelFormat{BitsPerPixel: int(f.BitsPerPixel), ScanlinePad: int(f.ScanlinePad)}
				return pf.stride(w), int(f.BitsPerPixel) / 8, msbFirst
			}
		}
	}
	if w > 0 && h > 0 {
		bpp = dataLen / (w * h)
		stride = w * bpp
	}
	return stride, bpp, msbFirst
}

func zPixmapToImage(data []byte, w, h int) (*image.RGBA, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("empty image %dx%d", w, h)
	}
	bpp := len(data) / (w * h)
	return zPixmapToImageWithFormat(data, w, h, w*bpp, bpp, false)
}

func zPixmapToImageWithFormat(data []byte, w, h, stride, bpp int, msbFirst bool) (*image.RGBA, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("empty image %dx%d", w, h)
	}
	if bpp < 3 || stride < w*bpp {
		return nil, fmt.Errorf("unsupported pixel format bpp=%d stride=%d", bpp, stride)
	}
	if len(data) < (h-1)*stride+w*bpp {
		return nil, fmt.Errorf("truncated ZPixmap buffer: got %d bytes for %dx%d (stride=%d bpp=%d)", len(data), w, h, stride, bpp)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := data[y*stride:]
		for x := 0; x < w; x++ {
			px := row[x*bpp:]
			var r, g, b byte
			if msbFirst {
				if bpp >= 4 {
					r, g, b = px[1], px[2], px[3]
				} else {
					r, g, b = px[0], px[1], px[2]
				}
			} else {
				b, g, r = px[0], px[1], px[2]
			}
			// Root X11 captures on an uncomposited WM are strictly opaque; copying
			// undefined 32bpp padding bytes into premultiplied color.RGBA would violate R,G,B <= A.
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 0xff})
		}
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
// centering the camera on each strip in sequence using geometry-only pans (so
// dialog focus, EWMH hints, and IPC snapshots are untouched) and restoring the
// original camera position afterward.
func captureRibbonPanorama(X *xgbutil.XUtil, wm *PapyrWM) (*image.RGBA, []panoramaStrip, error) {
	if wm == nil || len(wm.Windows) == 0 {
		return nil, nil, fmt.Errorf("no managed windows for panorama")
	}
	if X == nil {
		return nil, nil, fmt.Errorf("X11 connection is not available")
	}
	if wm.activeWS().FullscreenWin != 0 {
		return nil, nil, fmt.Errorf("cannot capture ribbon panorama while fullscreen is active")
	}
	rootGeom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(X.RootWin())).Reply()
	if err != nil {
		return nil, nil, fmt.Errorf("get root geometry: %w", err)
	}
	w, h := int(rootGeom.Width), int(rootGeom.Height)
	if w <= 0 || h <= 0 {
		return nil, nil, fmt.Errorf("invalid root geometry %dx%d", w, h)
	}

	wm.invalidateAnimation()
	origFocus := wm.FocusIdx
	restoreCamera := func() {
		wm.FocusIdx = origFocus
		wm.applyGeometry(true)
		X.Sync()
	}

	type capturedStrip struct {
		img     *image.RGBA
		cameraX int
		srcX    int
		cropW   int
	}
	captured := make([]capturedStrip, 0, len(wm.Windows))
	totalWidth := 0

	for i := range wm.Windows {
		wm.FocusIdx = i
		wm.applyGeometry(true)
		X.Sync()

		img, err := grabRoot(X)
		if err != nil {
			restoreCamera()
			return nil, nil, fmt.Errorf("capture at focus %d: %w", i, err)
		}

		stripW := wm.windowOuterWidth(i)
		rawX := wm.windowScreenX(i)
		srcX := max(0, rawX)
		cropEnd := min(w, rawX+stripW)
		cropW := cropEnd - srcX
		if cropW <= 0 {
			restoreCamera()
			return nil, nil, fmt.Errorf("strip crop out of bounds at focus %d: x=%d w=%d rootW=%d", i, rawX, stripW, w)
		}
		captured = append(captured, capturedStrip{
			img:     img,
			cameraX: wm.cameraX(),
			srcX:    srcX,
			cropW:   cropW,
		})
		totalWidth += cropW
	}
	restoreCamera()

	if totalWidth <= 0 {
		return nil, nil, fmt.Errorf("invalid ribbon width: %d", totalWidth)
	}
	pano := image.NewRGBA(image.Rect(0, 0, totalWidth, h))
	strips := make([]panoramaStrip, 0, len(captured))
	xOff := 0
	for i, cs := range captured {
		draw.Draw(pano, image.Rect(xOff, 0, xOff+cs.cropW, h), cs.img, image.Point{X: cs.srcX, Y: 0}, draw.Src)
		strips = append(strips, panoramaStrip{
			Index:     i,
			CameraX:   cs.cameraX,
			SourceX:   cs.srcX,
			PanoramaX: xOff,
			Width:     cs.cropW,
		})
		xOff += cs.cropW
	}
	return pano, strips, nil
}

func writeAtomicPNG(path string, img image.Image, perm os.FileMode) error {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return fmt.Errorf("png encode: %w", err)
	}
	return writeFileAtomic(path, buf.Bytes(), perm)
}
