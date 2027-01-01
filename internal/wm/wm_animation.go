package wm

import (
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xevent"

	"papyrwm/anim"
)

// ---------------------------------------------------------------------------
// Animation
// ---------------------------------------------------------------------------

// postAnimTick sends a PAPYRWM_ANIM_TICK ClientMessage to the root window,
// triggering Relayout() on the main event thread. Safe to call from any
// goroutine — checks xDead before making X calls.
func (wm *PapyrWM) postAnimTick() {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	cm, err := xevent.NewClientMessage(32, wm.X.RootWin(), wm.animTickAtom, 0)
	if err == nil {
		_ = xproto.SendEvent(wm.X.Conn(), false, wm.X.RootWin(),
			xproto.EventMaskSubstructureRedirect, string(cm.Bytes()))
	}
}

// animateTo pans the camera from the current position to center the window
// at targetIdx. Uses the internal anim.Tween engine with EaseOutCubic easing.
// Spawns a background goroutine for interpolation; all X protocol calls are
// routed back to the main event loop via PAPYRWM_ANIM_TICK ClientMessage.
func (wm *PapyrWM) animateTo(targetIdx int) {
	wm.debugf("animateTo: target=%d  windows=%d  xDead=%v", targetIdx, len(wm.Windows), wm.xDead.Load())
	if wm.xDead.Load() || len(wm.Windows) == 0 {
		wm.debugf("animateTo: skipping (xDead or no windows)")
		wm.Relayout()
		return
	}
	if wm.X == nil {
		wm.Relayout()
		return
	}

	if wm.Cfg.AnimationDurationMs == 0 {
		wm.invalidateAnimation()
		wm.Relayout()
		return
	}

	targetCam := float64(wm.cameraTarget(targetIdx))

	wm.animMu.Lock()
	if wm.activeTween != nil {
		wm.activeTween.Stop()
		wm.activeTween = nil
	}
	currentCam := float64(wm.cameraXLocked())
	gen := wm.animGen + 1
	wm.animGen = gen
	wm.animating = true
	wm.animCameraX = currentCam
	animMs := wm.Cfg.AnimationDurationMs
	if animMs < 0 {
		animMs = 0
	}
	tw := anim.New(currentCam, targetCam, time.Duration(animMs)*time.Millisecond, anim.EaseOutCubic)
	wm.activeTween = tw
	wm.animMu.Unlock()

	// Perform a synchronous relayout immediately on the main event thread
	// to ensure newly mapped or focused windows are placed correctly in space
	// right from the start of the camera pan sequence.
	wm.Relayout()

	go func(gen int, tw *anim.Tween) {
		defer tw.Stop()
		for range tw.C {
			if wm.xDead.Load() {
				return
			}
			wm.animMu.Lock()
			if wm.animGen != gen {
				wm.animMu.Unlock()
				return
			}
			wm.animCameraX = tw.Value()
			wm.animMu.Unlock()
			wm.postAnimTick()
		}
		if wm.xDead.Load() {
			return
		}
		wm.animMu.Lock()
		if wm.animGen == gen {
			wm.animating = false
			wm.activeTween = nil
		}
		wm.animMu.Unlock()
		wm.postAnimTick()
	}(gen, tw)
}

// ---------------------------------------------------------------------------
// Window reordering (ribbon manipulation)
// ---------------------------------------------------------------------------

// swapWindows exchanges the positions of two windows in the ribbon.
func (wm *PapyrWM) swapWindows(i, j int) {
	wm.Windows[i], wm.Windows[j] = wm.Windows[j], wm.Windows[i]
}

// slideWindowLeft moves the window with the given client ID one position
// to the left in the ribbon (swaps with the previous window).
func (wm *PapyrWM) slideWindowLeft(clientID xproto.Window) {
	for i, w := range wm.Windows {
		if w == clientID && i > 0 {
			wm.swapWindows(i, i-1)
			wm.FocusIdx = i - 1
			wm.activeWS().AttachCamera()
			wm.animateTo(wm.FocusIdx)
			return
		}
	}
}

// slideWindowRight moves the window with the given client ID one position
// to the right in the ribbon (swaps with the next window).
func (wm *PapyrWM) slideWindowRight(clientID xproto.Window) {
	for i, w := range wm.Windows {
		if w == clientID && i < len(wm.Windows)-1 {
			wm.swapWindows(i, i+1)
			wm.FocusIdx = i + 1
			wm.activeWS().AttachCamera()
			wm.animateTo(wm.FocusIdx)
			return
		}
	}
}

func (wm *PapyrWM) invalidateAnimation() {
	wm.animMu.Lock()
	wm.animGen++
	wm.animating = false
	if wm.activeTween != nil {
		wm.activeTween.Stop()
		wm.activeTween = nil
	}
	wm.animMu.Unlock()
}
