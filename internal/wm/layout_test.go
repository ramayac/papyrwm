package wm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestValidateWidthRatios(t *testing.T) {
	if err := validateWidthRatios([]float64{0.25, 0.5, 1.0}); err != nil {
		t.Fatalf("expected valid ratios, got %v", err)
	}
	if err := validateWidthRatios([]float64{0, 0.5}); err == nil {
		t.Fatal("expected invalid ratio error for zero value")
	}
}

func TestFindWindowIndexAt(t *testing.T) {
	// Setup: ScreenWidth=1280, default 50% window width=608, Gap=16, BorderWidth=3
	// totalStripWidth = 608 + 16*2 + 3*2 = 646
	// With 3 windows, FocusIdx=1:
	//   cameraX = 1*646 - (1280/2 - 646/2) = 646 - (640 - 323) = 646 - 317 = 329
	// Window positions on screen:
	//   win0: screenX = 16 + 0*646 - 329 = -313 (off-screen left)
	//   win1: screenX = 16 + 1*646 - 329 = 333
	//   win2: screenX = 16 + 2*646 - 329 = 979

	wm := newTestWM([]xproto.Window{100, 200, 300}, 1)
	wm.ScreenWidth = 1280
	wm.ScreenHeight = 720

	// Click at rootX=400 should hit win1 (screenX=333..333+608=941)
	idx := wm.findWindowIndexAt(400)
	if idx != 1 {
		t.Errorf("click at x=400: expected win 1, got %d", idx)
	}

	// Click at rootX=1000 should hit win2 (screenX=979..1587)
	idx = wm.findWindowIndexAt(1000)
	if idx != 2 {
		t.Errorf("click at x=1000: expected win 2, got %d", idx)
	}

	// Click at rootX=0 should hit win0 (screenX=-313..295)
	idx = wm.findWindowIndexAt(0)
	if idx != 0 {
		t.Errorf("click at x=0: expected win 0, got %d", idx)
	}
}

func TestFindWindowIndexAtEmpty(t *testing.T) {
	wm := newTestWM(nil, 0)
	idx := wm.findWindowIndexAt(100)
	if idx != -1 {
		t.Errorf("expected -1 for empty windows, got %d", idx)
	}
}

func TestFindWindowIndexAtSingleWindow(t *testing.T) {
	wm := newTestWM([]xproto.Window{42}, 0)
	wm.ScreenWidth = 1280
	wm.ScreenHeight = 720

	// With one window focused, it should be centered.
	// cameraX = 0*646 - (640 - 323) = -317
	// win0: screenX = 16 + 0 - (-317) = 333
	// Click in the middle should hit it.
	idx := wm.findWindowIndexAt(500)
	if idx != 0 {
		t.Errorf("expected win 0, got %d", idx)
	}
}

func TestFindWindowIndexAtNoWindows(t *testing.T) {
	wm := newTestWM([]xproto.Window{}, 0)
	idx := wm.findWindowIndexAt(100)
	if idx != -1 {
		t.Errorf("expected -1 for no windows, got %d", idx)
	}
}

func TestWindowStripWidth(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.Cfg = DefaultConfig() // Gap=16, BorderWidth=3
	wm.ScreenWidth = 1280
	// 50% ratio at 1280: client=608, outer=614, strip=630.
	if wm.windowStripWidth(0) != 630 {
		t.Errorf("expected 630, got %d", wm.windowStripWidth(0))
	}

	wm.Cfg.Gap = 0
	wm.Cfg.BorderWidth = 0
	// 50% ratio at 1280: client=640, outer=640, strip=640.
	if wm.windowStripWidth(0) != 640 {
		t.Errorf("expected 640, got %d", wm.windowStripWidth(0))
	}
}

func TestCameraX(t *testing.T) {
	// With 3 windows, focus on index 1:
	// windowOuterWidth = 608 + 2*border(3) = 614
	// windowStripWidth = 614 + gap(16) = 630
	// cameraX = gap + 1*630 - (1280/2 - 614/2) = 16 + 630 - (640 - 307) = 313
	wm := newTestWM([]xproto.Window{10, 20, 30}, 1)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()

	cx := wm.cameraX()
	if cx != 313 {
		t.Errorf("expected cameraX=313, got %d", cx)
	}

	// Focus on index 0:
	// cameraX = 0*646 - 317 = -317
	wm.FocusIdx = 0
	cx = wm.cameraX()
	if cx != -317 {
		t.Errorf("expected cameraX=-317, got %d", cx)
	}

	// Focus on index 2 (last):
	// cameraX = gap + 2*630 - (640 - 307) = 16 + 1260 - 333 = 943
	wm.FocusIdx = 2
	cx = wm.cameraX()
	if cx != 943 {
		t.Errorf("expected cameraX=943, got %d", cx)
	}
}

func TestCameraXCentersFocusedWindow(t *testing.T) {
	// The focused window's visual center (including border) should
	// equal the screen center.

	tests := []struct {
		screenWidth int
		focusIdx    int
		numWindows  int
	}{
		{1920, 0, 3},
		{1280, 1, 5},
		{1024, 2, 4},
		{800, 0, 1},
		{3840, 7, 10},
	}

	for _, tt := range tests {
		ids := make([]xproto.Window, tt.numWindows)
		for i := range ids {
			ids[i] = xproto.Window(i + 1)
		}
		wm := newTestWM(ids, tt.focusIdx)
		wm.ScreenWidth = tt.screenWidth
		wm.Cfg = DefaultConfig()

		windowVisualCenter := wm.windowScreenX(tt.focusIdx) +
			wm.windowOuterWidth(tt.focusIdx)/2
		screenCenter := wm.ScreenWidth / 2
		if windowVisualCenter != screenCenter {
			t.Errorf("screen=%d focus=%d: visual center %d != screen center %d",
				tt.screenWidth, tt.focusIdx, windowVisualCenter, screenCenter)
		}
	}
}

func TestWindowScreenX(t *testing.T) {
	// stripWidth=630, 3 windows, focus=1, cameraX=313
	wm := newTestWM([]xproto.Window{10, 20, 30}, 1)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()

	// win0: 16 + 0*630 - 313 = -297
	if x := wm.windowScreenX(0); x != -297 {
		t.Errorf("win0 screenX: expected -297, got %d", x)
	}
	// win1: 16 + 1*630 - 313 = 333
	if x := wm.windowScreenX(1); x != 333 {
		t.Errorf("win1 screenX: expected 333, got %d", x)
	}
	// win2: 16 + 2*630 - 313 = 963
	if x := wm.windowScreenX(2); x != 963 {
		t.Errorf("win2 screenX: expected 963, got %d", x)
	}
}

func TestWindowScreenY(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.Cfg = DefaultConfig() // Gap=16
	if y := wm.windowScreenY(); y != 16 {
		t.Errorf("expected 16, got %d", y)
	}
	wm.Cfg.Gap = 0
	if y := wm.windowScreenY(); y != 0 {
		t.Errorf("expected 0, got %d", y)
	}
}

func TestWindowStripWidthTwoHalfWindowsFillScreen(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2}, 0)
	wm.Cfg = DefaultConfig()
	wm.Cfg.Appearance.Theme = "papyr"
	wm.ScreenWidth = 1280
	wm.ScreenHeight = 720
	wm.widthRatioIdx = 2
	wm.winWidthRatioIdx = map[xproto.Window]int{
		1: 2,
		2: 2,
	}
	wm.Frames = map[xproto.Window]*Frame{
		1: {ClientID: 1},
		2: {ClientID: 2},
	}

	total := wm.windowStripWidth(0) + wm.windowStripWidth(1)
	if total != wm.ScreenWidth {
		t.Fatalf("two half-width strips should fill screen: got %d want %d", total, wm.ScreenWidth)
	}
}

func TestWindowHeight(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.ScreenHeight = 720
	wm.Cfg = DefaultConfig()
	wm.Cfg.Appearance.Theme = "papyr" // Gap=16, BorderWidth=3
	// Framed: 720 - 16*2 - 8*2 = 672 (frames have no X border)
	if h := wm.windowHeight(); h != 672 {
		t.Errorf("expected 672, got %d", h)
	}
}

func TestWindowClientHeightSymmetricMargins(t *testing.T) {
	for _, theme := range []string{"papyr", "win31", "windowmaker", "fasttracker"} {
		wm := newWM(nil, DefaultConfig(), 1280, 720)
		wm.Cfg.Appearance.Theme = theme
		wm.Theme = Theme{}
		wm.Windows = []xproto.Window{1, 2}
		wm.Frames[1] = &Frame{ClientID: 1}
		e := wm.decorationTheme().Extents

		framedBottom := wm.ScreenHeight - (wm.windowScreenY() + wm.windowClientHeight(0) + e.Top + e.Bottom)
		if framedBottom != wm.windowScreenY() {
			t.Errorf("%s framed: top margin %d, bottom margin %d", theme, wm.windowScreenY(), framedBottom)
		}
		bw := wm.Cfg.BorderWidth
		unframedBottom := wm.ScreenHeight - (wm.windowScreenY() + wm.windowClientHeight(1) + 2*bw)
		if unframedBottom != wm.windowScreenY() {
			t.Errorf("%s unframed: top margin %d, bottom margin %d", theme, wm.windowScreenY(), unframedBottom)
		}
	}
}

func TestWindowHeightWithButtonBars(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.ScreenHeight = 1080
	wm.Cfg = DefaultConfig()
	wm.Cfg.Appearance.Theme = "papyr"
	wm.Cfg.Gap = 10
	wm.Cfg.BorderWidth = 2
	// 1080 - 10*2 - 8*2 = 1044 (border_width only applies to unframed windows)
	if h := wm.windowHeight(); h != 1044 {
		t.Errorf("expected 1044, got %d", h)
	}
}

func TestWindowWidthMinimized(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()
	wm.Cfg.Appearance.Theme = "papyr"
	wm.Frames = make(map[xproto.Window]*Frame)
	wm.Frames[1] = &Frame{Minimized: true}

	if w := wm.windowWidth(0); w != buttonSize*2 {
		t.Errorf("expected minimized width to be %d, got %d", buttonSize*2, w)
	}
}

func TestFindWindowIndexAtBoundaries(t *testing.T) {
	wm := newTestWM([]xproto.Window{10, 20, 30}, 1)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()

	// win1: screenX=333..333+608=941
	// Click just inside left edge.
	if idx := wm.findWindowIndexAt(333); idx != 1 {
		t.Errorf("left edge: expected 1, got %d", idx)
	}
	// Click just inside right edge.
	if idx := wm.findWindowIndexAt(941); idx != 1 {
		t.Errorf("right edge: expected 1, got %d", idx)
	}
	// Click just outside left edge — should still get win0 or win1.
	// The implementation returns FocusIdx as fallback.
	if idx := wm.findWindowIndexAt(332); idx == -1 {
		t.Errorf("just outside: should not return -1")
	}
}

func TestCameraXForManyWindows(t *testing.T) {
	// 50 windows — everything should stay integer and not overflow.
	ids := make([]xproto.Window, 50)
	for i := range ids {
		ids[i] = xproto.Window(i + 1)
	}
	wm := newTestWM(ids, 25)
	wm.ScreenWidth = 3840
	wm.Cfg = DefaultConfig()

	cx := wm.cameraX()
	if cx < 0 {
		t.Errorf("cameraX should not be negative for middle focus, got %d", cx)
	}
	// Focused window (idx 25) should be centered (visual center).
	windowVisualCenter := wm.windowScreenX(25) + wm.windowOuterWidth(25)/2
	screenCenter := wm.ScreenWidth / 2
	if windowVisualCenter != screenCenter {
		t.Errorf("large set: visual center %d != screen center %d", windowVisualCenter, screenCenter)
	}
}

func TestRelayoutNilX(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2, 3}, 0)
	wm.X = nil
	// Should not panic — early return on nil X.
	wm.Relayout()
}

func TestRelayoutEmptyWindows(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.Relayout() // should not panic
}

func TestCycleWidth(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2, 3}, 1)
	wm.ScreenWidth = 1280

	// Default should be 50% (index 2).
	if wm.widthRatioIdx != 2 {
		t.Errorf("expected widthRatioIdx=2 (50%%), got %d", wm.widthRatioIdx)
	}

	// Cycle to 75%.
	wm.CycleWidth()
	if wm.widthRatioIdx != 3 {
		t.Errorf("after 1 cycle: expected idx=3 (75%%), got %d", wm.widthRatioIdx)
	}

	// Cycle to 25% (wraps around).
	wm.CycleWidth()
	if wm.widthRatioIdx != 0 {
		t.Errorf("after 2 cycles: expected idx=0 (25%%), got %d", wm.widthRatioIdx)
	}

	// Cycle to 33%.
	wm.CycleWidth()
	if wm.widthRatioIdx != 1 {
		t.Errorf("after 3 cycles: expected idx=1 (33%%), got %d", wm.widthRatioIdx)
	}

	// Cycle to 50% (back to start).
	wm.CycleWidth()
	if wm.widthRatioIdx != 2 {
		t.Errorf("after 4 cycles: expected idx=2 (50%%), got %d", wm.widthRatioIdx)
	}
}

func TestCycleWidthRecalculatesWinWidth(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.ScreenWidth = 1280
	win50 := wm.windowWidth(0)

	// Cycle to 75%.
	wm.CycleWidth()
	win75 := wm.windowWidth(0)
	if win75 <= win50 {
		t.Errorf("75%% width (%d) should be > 50%% width (%d)", win75, win50)
	}

	// Cycle to 25%.
	wm.CycleWidth()
	win25 := wm.windowWidth(0)
	if win25 >= win75 {
		t.Errorf("25%% width (%d) should be < 75%% width (%d)", win25, win75)
	}
}

func TestCurrentWidthRatio(t *testing.T) {
	wm := newTestWM(nil, 0)
	if wm.currentWidthRatio() != 0.50 {
		t.Errorf("expected 0.50, got %.3f", wm.currentWidthRatio())
	}
}

func TestPerWindowCycleWidth(t *testing.T) {
	winIDs := []xproto.Window{101, 102, 103}
	wm := newTestWM(winIDs, 1) // focus on window 102 (index 1)
	wm.ScreenWidth = 1280

	// Initially, all windows have 50% ratio index (index 2)
	for i, w := range winIDs {
		if idx := wm.windowRatioIdx(i); idx != 2 {
			t.Errorf("window %d expected ratio index 2 (50%%), got %d", w, idx)
		}
	}

	// Cycle width on focused window (102) -> should advance to index 3 (75%)
	wm.CycleWidth()

	if idx := wm.windowRatioIdx(1); idx != 3 {
		t.Errorf("focused window 102 expected ratio index 3 (75%%), got %d", idx)
	}
	// Unfocused windows (101 and 103) should remain at index 2 (50%)
	if idx := wm.windowRatioIdx(0); idx != 2 {
		t.Errorf("unfocused window 101 expected ratio index 2 (50%%), got %d", idx)
	}
	if idx := wm.windowRatioIdx(2); idx != 2 {
		t.Errorf("unfocused window 103 expected ratio index 2 (50%%), got %d", idx)
	}

	// Verify per-window pixel widths
	w0 := wm.windowWidth(0) // 50%
	w1 := wm.windowWidth(1) // 75%
	w2 := wm.windowWidth(2) // 50%

	if w1 <= w0 {
		t.Errorf("window 102 width (%d) should be strictly greater than window 101 width (%d)", w1, w0)
	}
	if w0 != w2 {
		t.Errorf("window 101 width (%d) and window 103 width (%d) should match", w0, w2)
	}

	// Verify ribbon geometry offsets (ribbonX)
	sw0 := wm.windowStripWidth(0)
	sw1 := wm.windowStripWidth(1)
	if rx1 := wm.ribbonX(1); rx1 != sw0 {
		t.Errorf("ribbonX(1) expected %d, got %d", sw0, rx1)
	}
	if rx2 := wm.ribbonX(2); rx2 != sw0+sw1 {
		t.Errorf("ribbonX(2) expected %d, got %d", sw0+sw1, rx2)
	}
}

func TestFocusAndAnimateNilX(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2, 3}, 0)
	wm.ScreenWidth = 1280
	wm.ScreenHeight = 720
	// X is nil — should just relayout without animation.
	wm.focusAndAnimate(1)
	if wm.FocusIdx != 1 {
		t.Errorf("expected FocusIdx=1, got %d", wm.FocusIdx)
	}
}

func TestFocusAndAnimateOutOfRange(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2}, 0)
	// idx -1 should be a no-op.
	wm.focusAndAnimate(-1)
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0 after -1, got %d", wm.FocusIdx)
	}
	// idx >= len should be a no-op.
	wm.focusAndAnimate(5)
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0 after 5, got %d", wm.FocusIdx)
	}
}

func TestAnimateToNilX(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2, 3}, 0)
	wm.ScreenWidth = 1280
	wm.ScreenHeight = 720
	// X is nil — should just call Relayout and return.
	// Relayout returns early when wm.X is nil, so no panic.
	wm.animateTo(1)
}

func TestAnimateToEmptyWindows(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.X = nil // explicit
	wm.animateTo(0)
	// Should return early without panic.
}

func TestCameraXDuringAnimation(t *testing.T) {
	// Simulate animation state: cameraX should return the animated value.
	wm := newTestWM([]xproto.Window{1, 2, 3}, 1)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()

	// Without animation, cameraX uses FocusIdx.
	expected := wm.Cfg.Gap + wm.ribbonX(wm.FocusIdx) - (wm.ScreenWidth/2 - wm.windowOuterWidth(wm.FocusIdx)/2)
	if wm.cameraX() != expected {
		t.Errorf("expected %d, got %d", expected, wm.cameraX())
	}

	// Simulate mid-animation.
	wm.animating = true
	wm.animCameraX = 500.0
	if wm.cameraX() != 500 {
		t.Errorf("during animation, expected 500, got %d", wm.cameraX())
	}

	// After animation ends.
	wm.animating = false
	if wm.cameraX() != expected {
		t.Errorf("after animation, expected %d, got %d", expected, wm.cameraX())
	}
}

func TestCameraMatchesTargetAfterAnimationEnds(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2, 3}, 2)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()

	// Simulate animation reaching its final tween value.
	wm.animating = true
	wm.animCameraX = float64(wm.cameraTarget(wm.FocusIdx))
	wm.animating = false

	if got, want := wm.cameraX(), wm.cameraTarget(wm.FocusIdx); got != want {
		t.Fatalf("cameraX after animation end = %d, want %d", got, want)
	}
}

func TestFrameForIndexEdgeCases(t *testing.T) {
	wm := newTestWM([]xproto.Window{10, 20, 30}, 1)
	wm.Frames = map[xproto.Window]*Frame{
		10: {FrameID: 110, ClientID: 10},
		20: {FrameID: 120, ClientID: 20},
		30: {FrameID: 130, ClientID: 30},
	}

	// Valid index.
	if f := wm.frameForIndex(0); f == nil || f.ClientID != 10 {
		t.Error("frameForIndex(0) should return frame for window 10")
	}
	if f := wm.frameForIndex(2); f == nil || f.ClientID != 30 {
		t.Error("frameForIndex(2) should return frame for window 30")
	}

	// Negative index.
	if f := wm.frameForIndex(-1); f != nil {
		t.Error("frameForIndex(-1) should return nil")
	}

	// Out of range.
	if f := wm.frameForIndex(5); f != nil {
		t.Error("frameForIndex(5) should return nil")
	}

	// Empty windows.
	wm2 := newTestWM(nil, 0)
	if f := wm2.frameForIndex(0); f != nil {
		t.Error("frameForIndex on empty Windows should return nil")
	}
}

func TestFrameForIndexNilFramesMap(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.Frames = nil
	if f := wm.frameForIndex(0); f != nil {
		t.Error("frameForIndex with nil Frames map should return nil")
	}
}

func TestFrameForIndexWindowNotInFrames(t *testing.T) {
	wm := newTestWM([]xproto.Window{99}, 0)
	wm.Frames = map[xproto.Window]*Frame{
		42: {FrameID: 142, ClientID: 42},
	}
	// Window 99 is not in Frames map.
	if f := wm.frameForIndex(0); f != nil {
		t.Error("frameForIndex should return nil for window not in Frames")
	}
}

func TestToggleMinimizeState(t *testing.T) {
	f := &Frame{Minimized: false}
	wm := &PapyrWM{Cfg: DefaultConfig(), Exec: mockExecutor{}}
	// toggleMinimize calls Relayout() which needs X — but we can test
	// that the state toggles at least.
	// We use a nil X; Relayout returns early.
	wm.toggleMinimize(f)
	if !f.Minimized {
		t.Error("toggleMinimize should set Minimized to true")
	}
	wm.toggleMinimize(f)
	if f.Minimized {
		t.Error("toggleMinimize should set Minimized back to false")
	}
}

func TestWindowRatioIdxOutOfRange(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2}, 0)
	// Negative index → falls back to global.
	if idx := wm.windowRatioIdx(-1); idx != wm.widthRatioIdx {
		t.Errorf("windowRatioIdx(-1) should return global %d, got %d", wm.widthRatioIdx, idx)
	}
	// Past-end index → falls back to global.
	if idx := wm.windowRatioIdx(10); idx != wm.widthRatioIdx {
		t.Errorf("windowRatioIdx(10) should return global %d, got %d", wm.widthRatioIdx, idx)
	}
}

func TestWindowRatioIdxNilMap(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.winWidthRatioIdx = nil
	// Should fall back to wm.widthRatioIdx.
	if idx := wm.windowRatioIdx(0); idx != wm.widthRatioIdx {
		t.Errorf("expected global %d, got %d", wm.widthRatioIdx, idx)
	}
}

func TestCameraXLockedEmptyWindows(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.ScreenWidth = 1280
	cx := wm.cameraXLocked()
	if cx != 0 {
		t.Errorf("cameraXLocked with empty windows should be 0, got %d", cx)
	}
}

func TestCameraXLockedWhileAnimating(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2, 3}, 1)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()

	// Set animating + manual cameraX.
	wm.animating = true
	wm.animCameraX = 777.5

	// cameraXLocked does NOT check animating (cameraX does).
	// cameraXLocked uses wm.animCameraX only when animating.
	// But wait — cameraXLocked only checks `wm.animating`, not `wm.animCameraX`.
	// Let's re-read: cameraXLocked checks animating, then returns int(wm.animCameraX).
	cx := wm.cameraXLocked()
	if cx != 777 {
		t.Errorf("cameraXLocked during animation should return animCameraX (777), got %d", cx)
	}
}

func TestWindowStripWidthMinimized(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()
	wm.Cfg.Appearance.Theme = "papyr"
	wm.Frames = map[xproto.Window]*Frame{
		1: {Minimized: true},
	}
	// Minimized framed strip: client=16, frame outer=32, strip=32+gap(16)=48.
	sw := wm.windowStripWidth(0)
	expected := buttonSize*4 + wm.Cfg.Gap
	if sw != expected {
		t.Errorf("minimized stripWidth: expected %d, got %d", expected, sw)
	}
}

func TestRibbonXEmpty(t *testing.T) {
	wm := newTestWM(nil, 0)
	if x := wm.ribbonX(0); x != 0 {
		t.Errorf("ribbonX(0) with empty windows should be 0, got %d", x)
	}
}

func TestRibbonXPastEnd(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2, 3}, 1)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()
	// ribbonX past end should sum all strips.
	rx := wm.ribbonX(100)
	expected := wm.windowStripWidth(0) + wm.windowStripWidth(1) + wm.windowStripWidth(2)
	if rx != expected {
		t.Errorf("ribbonX(100): expected %d, got %d", expected, rx)
	}
}

func TestCycleWidthWithNilWinWidthRatioIdx(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.winWidthRatioIdx = nil
	wm.ScreenWidth = 1280
	oldIdx := wm.widthRatioIdx
	wm.CycleWidth()
	// Should initialize map and advance.
	if wm.winWidthRatioIdx == nil {
		t.Error("CycleWidth should initialize nil winWidthRatioIdx map")
	}
	if wm.widthRatioIdx != (oldIdx+1)%len(wm.widthRatios()) {
		t.Error("CycleWidth should advance widthRatioIdx")
	}
}

func TestCycleWidthEmptyWindows(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.ScreenWidth = 1280
	oldIdx := wm.widthRatioIdx
	wm.CycleWidth()
	// Just advances global ratio.
	if wm.widthRatioIdx != (oldIdx+1)%len(wm.widthRatios()) {
		t.Errorf("CycleWidth on empty windows should advance global ratio")
	}
}

func TestCycleWidthOutOfRangeFocusIdx(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2}, 0)
	wm.FocusIdx = 5 // out of range
	wm.ScreenWidth = 1280
	oldIdx := wm.widthRatioIdx
	wm.CycleWidth()
	// Should fall back to global ratio advancement.
	if wm.widthRatioIdx != (oldIdx+1)%len(wm.widthRatios()) {
		t.Errorf("expected global advancement for out-of-range FocusIdx")
	}
}

func TestWindowWidthConsistency(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.ScreenWidth = 1920
	wm.Cfg = DefaultConfig()
	// 1920 * 0.50 - 32 = 928
	if w0 := wm.windowWidth(0); w0 != 928 {
		t.Errorf("windowWidth(0): expected 928, got %d", w0)
	}
}

func TestCurrentWidthRatioWithWindows(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2}, 0)
	wm.ScreenWidth = 1280
	// Default should be 50%.
	if r := wm.currentWidthRatio(); r != 0.50 {
		t.Errorf("expected 0.50, got %.3f", r)
	}
	// Set a per-window ratio on the focused window.
	wm.winWidthRatioIdx[wm.Windows[0]] = 3 // 75%
	if r := wm.currentWidthRatio(); r != 0.75 {
		t.Errorf("expected 0.75 after per-window override, got %.3f", r)
	}
}

func TestCurrentWidthRatioEmptyWindows(t *testing.T) {
	wm := newTestWM(nil, 0)
	// Should still return a valid ratio from global index.
	if r := wm.currentWidthRatio(); r != 0.50 {
		t.Errorf("expected 0.50 for empty windows, got %.3f", r)
	}
}

func TestPostAnimTickNilX(t *testing.T) {
	wm := &PapyrWM{X: nil}
	// Should return early without panic.
	wm.postAnimTick()
}

func TestPostAnimTickXDead(t *testing.T) {
	wm := &PapyrWM{X: nil}
	wm.xDead.Store(true)
	// Should return early without panic.
	wm.postAnimTick()
}

func TestFocusAndAnimateValidIdxNilX(t *testing.T) {
	wm := newTestWM([]xproto.Window{10, 20, 30}, 0)
	wm.ScreenWidth = 1280
	// X is nil — focusAndAnimate should just update FocusIdx and call animateTo
	// which falls through to Relayout which returns early on nil X.
	wm.focusAndAnimate(2)
	if wm.FocusIdx != 2 {
		t.Errorf("expected FocusIdx=2, got %d", wm.FocusIdx)
	}
}

func TestAnimateToXDead(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2}, 0)
	wm.ScreenWidth = 1280
	wm.xDead.Store(true)
	// Should return early — just call Relayout (which also returns early for xDead).
	wm.animateTo(1)
	// No panic = pass.
}

func TestFindWindowIndexAtWithFrame(t *testing.T) {
	// Create a WM with windows that have frames.
	winIDs := []xproto.Window{10, 20, 30}
	wm := newTestWM(winIDs, 1)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()
	wm.Frames = map[xproto.Window]*Frame{
		10: {FrameID: 110, ClientID: 10},
		20: {FrameID: 120, ClientID: 20},
		30: {FrameID: 130, ClientID: 30},
	}

	// frame width = 624, stripWidth = 624 + gap(16) = 640
	// cameraX for focus=1: 16 + 640 - (640 - 312) = 328
	// win0 frame spans -312..312
	// win1 frame spans 328..952
	// win2 frame spans 968..1592

	// Click on the right side of win1's frame (inside frame border, past client edge).
	// Client edge ends at 328+608=936. Frame edge ends at 328+624=952.
	idx := wm.findWindowIndexAt(950)
	if idx != 1 {
		t.Errorf("click at x=950 (frame right border): expected win 1, got %d", idx)
	}

	// Click on left side of win2's frame border.
	// Frame starts at 968, client starts at 976.
	idx = wm.findWindowIndexAt(972)
	if idx != 2 {
		t.Errorf("click at x=983 (frame left border): expected win 2, got %d", idx)
	}

	// Click in the gap between frames should fall back to FocusIdx.
	// Gap between win1 right frame edge (952) and win2 left frame edge (968) = 16px.
	idx = wm.findWindowIndexAt(960)
	if idx != wm.FocusIdx {
		t.Errorf("click in gap at x=968: should fall back to FocusIdx=%d, got %d", wm.FocusIdx, idx)
	}
}

func TestFindWindowIndexAtMinimizedFrame(t *testing.T) {
	winIDs := []xproto.Window{10, 20}
	wm := newTestWM(winIDs, 0)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()
	wm.Frames = map[xproto.Window]*Frame{
		10: {FrameID: 110, ClientID: 10, Minimized: true},
		20: {FrameID: 120, ClientID: 20},
	}

	// Minimized window: client width 16, framed outer width 32.
	// Hit-testing must include the full framed width.
	idx := wm.findWindowIndexAt(630)
	if idx != 0 {
		t.Errorf("click on minimized window: expected 0, got %d", idx)
	}
}

func BenchmarkFindWindowIndexAt(b *testing.B) {
	ids := make([]xproto.Window, 20)
	for i := range ids {
		ids[i] = xproto.Window(i + 1)
	}
	wm := newTestWM(ids, 10)
	wm.ScreenWidth = 1920
	wm.ScreenHeight = 1080

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		wm.findWindowIndexAt(500)
	}
}

func TestRemoveWindowClearsWidthRatio(t *testing.T) {
	// Positive: removing a window that has a width ratio entry clears it.
	winIDs := []xproto.Window{10, 20, 30}
	wm := newTestWM(winIDs, 0)

	// Set custom ratios for all windows.
	wm.winWidthRatioIdx[10] = 0
	wm.winWidthRatioIdx[20] = 3
	wm.winWidthRatioIdx[30] = 1

	removed := wm.removeWindow(20)
	if !removed {
		t.Error("expected removeWindow(20) to return true")
	}
	if _, ok := wm.winWidthRatioIdx[20]; ok {
		t.Error("expected winWidthRatioIdx[20] to be deleted")
	}
	if wm.winWidthRatioIdx[10] != 0 {
		t.Error("expected winWidthRatioIdx[10] to remain 0")
	}
	if wm.winWidthRatioIdx[30] != 1 {
		t.Error("expected winWidthRatioIdx[30] to remain 1")
	}

	// Negative: removing a window not in the list should not affect the map.
	removed2 := wm.removeWindow(99)
	if removed2 {
		t.Error("expected removeWindow(99) to return false")
	}
	if _, ok := wm.winWidthRatioIdx[99]; ok {
		t.Error("expected winWidthRatioIdx[99] to not exist")
	}
	// Existing entries unchanged.
	if wm.winWidthRatioIdx[10] != 0 {
		t.Error("expected winWidthRatioIdx[10] to remain 0 after failed removal")
	}
	if wm.winWidthRatioIdx[30] != 1 {
		t.Error("expected winWidthRatioIdx[30] to remain 1 after failed removal")
	}
}

func TestRemoveWindowWinWidthRatioIdxNilMap(t *testing.T) {
	// Negative: removeWindow should not panic when winWidthRatioIdx is nil.
	wm := newWM(nil, DefaultConfig(), 0, 0)
	wm.Windows = []xproto.Window{1}
	wm.FocusIdx = 0
	wm.winWidthRatioIdx = nil // nil map

	removed := wm.removeWindow(1)
	if !removed {
		t.Error("expected removeWindow(1) to return true")
	}
	if len(wm.Windows) != 0 {
		t.Errorf("expected 0 windows, got %d", len(wm.Windows))
	}
}

func TestLoadSessionPendingRestoredWidthRatios(t *testing.T) {
	// Positive: WidthRatioIdx values are correctly loaded into pendingRestoredWindows.
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	ratio1 := 0
	ratio2 := 3
	session := SessionState{
		FocusedIdx: 0,
		Windows: []SavedWindow{
			{Class: "Konsole", Exec: "konsole", WidthRatioIdx: &ratio1},
			{Class: "Dolphin", Exec: "dolphin", WidthRatioIdx: &ratio2},
		},
	}
	data, _ := json.MarshalIndent(session, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "session.json"), data, 0644)

	wm := &PapyrWM{Cfg: DefaultConfig(), Exec: mockExecutor{}}
	wm.LoadSession()

	if len(wm.pendingRestoredWindows) != 2 {
		t.Fatalf("expected 2 pending, got %d", len(wm.pendingRestoredWindows))
	}
	if wm.pendingRestoredWindows[0].Class != "Konsole" {
		t.Errorf("expected first=Konsole, got %s", wm.pendingRestoredWindows[0].Class)
	}
	if wm.pendingRestoredWindows[0].WidthRatioIdx == nil || *wm.pendingRestoredWindows[0].WidthRatioIdx != 0 {
		t.Errorf("expected Konsole ratio=0, got %v", wm.pendingRestoredWindows[0].WidthRatioIdx)
	}
	if wm.pendingRestoredWindows[1].Class != "Dolphin" {
		t.Errorf("expected second=Dolphin, got %s", wm.pendingRestoredWindows[1].Class)
	}
	if wm.pendingRestoredWindows[1].WidthRatioIdx == nil || *wm.pendingRestoredWindows[1].WidthRatioIdx != 3 {
		t.Errorf("expected Dolphin ratio=3, got %v", wm.pendingRestoredWindows[1].WidthRatioIdx)
	}
}

func TestLoadSessionPendingNoWidthRatios(t *testing.T) {
	// Negative: LoadSession with windows that have nil WidthRatioIdx.
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	session := SessionState{
		FocusedIdx: 0,
		Windows: []SavedWindow{
			{Class: "Gedit", Exec: "gedit"},
			{Class: "KCalc", Exec: "kcalc"},
		},
	}
	data, _ := json.MarshalIndent(session, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "session.json"), data, 0644)

	wm := &PapyrWM{Cfg: DefaultConfig(), Exec: mockExecutor{}}
	wm.LoadSession()

	if len(wm.pendingRestoredWindows) != 2 {
		t.Fatalf("expected 2 pending, got %d", len(wm.pendingRestoredWindows))
	}
	if wm.pendingRestoredWindows[0].WidthRatioIdx != nil {
		t.Errorf("expected Gedit ratio=nil, got %v", *wm.pendingRestoredWindows[0].WidthRatioIdx)
	}
	if wm.pendingRestoredWindows[1].WidthRatioIdx != nil {
		t.Errorf("expected KCalc ratio=nil, got %v", *wm.pendingRestoredWindows[1].WidthRatioIdx)
	}
}

func TestSessionStateJSONOmitWidthRatio(t *testing.T) {
	// Negative: WidthRatioIdx with nil value should be omitted from JSON output.
	session := SessionState{
		FocusedIdx: 0,
		Windows: []SavedWindow{
			{Class: "NoRatio", Exec: "noratio", WidthRatioIdx: nil},
		},
	}
	data, err := json.Marshal(session)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if strings.Contains(string(data), "width_ratio_idx") {
		t.Error("expected width_ratio_idx to be omitted when nil")
	}
	// But round-trip should still work.
	var restored SessionState
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(restored.Windows) != 1 {
		t.Fatalf("expected 1 window, got %d", len(restored.Windows))
	}
	if restored.Windows[0].WidthRatioIdx != nil {
		t.Error("expected nil WidthRatioIdx after round-trip")
	}
}
