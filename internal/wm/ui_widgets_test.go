package wm

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFT2WidgetTemplatesAndUITestLayout(t *testing.T) {
	for name, grid := range map[string][uiRadioH]string{
		"unchecked": ft2RadioUnchecked,
		"checked":   ft2RadioChecked,
		"pressed":   ft2RadioPressed,
	} {
		for ry, row := range grid {
			if len(row) != uiRadioW {
				t.Fatalf("radio %s row %d width=%d, want %d", name, ry, len(row), uiRadioW)
			}
		}
	}

	l := computeUITestLayout(600, 388, 21)
	for i, r := range l.controls {
		if r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > 600 || r.Y+r.H > 388 {
			t.Fatalf("control %d out of popup bounds: %+v", i, r)
		}
		for j := i + 1; j < len(l.controls); j++ {
			o := l.controls[j]
			overlapsX := r.X < o.X+o.W && o.X < r.X+r.W
			overlapsY := r.Y < o.Y+o.H && o.Y < r.Y+r.H
			if overlapsX && overlapsY {
				t.Fatalf("control %d (%+v) overlaps control %d (%+v)", i, r, j, o)
			}
		}
	}

	sb := frameRect{500, 30, uiScrollW, 140}
	if hitVScrollBar(sb, 509, 34) != scrollHitPrev || hitVScrollBar(sb, 509, 166) != scrollHitNext || hitVScrollBar(sb, 509, 95) != scrollHitTrack {
		t.Fatalf("unexpected hitVScrollBar regions for %+v", sb)
	}
	if sampleAmplitude(0, 0.25, true) == sampleAmplitude(0, 0.25, false) && sampleAmplitude(1, 0.15, true) == sampleAmplitude(1, 0.15, false) {
		t.Fatal("expected 8-bit quantization to quantize waveform amplitudes")
	}

	u := newDefaultUITestPopup()
	u.layout = l
	if u.checkMask() != 0b1011 || u.loopMode != 2 || u.depthMode != 1 {
		t.Fatalf("unexpected default test bench state: mask=%b loop=%d depth=%d", u.checkMask(), u.loopMode, u.depthMode)
	}
	for i, r := range l.controls {
		if got := u.hitControl(r.X+r.W/2, r.Y+r.H/2); got != i {
			t.Fatalf("hitControl center of %d = %d", i, got)
		}
	}
	if got := u.hitControl(2, 2); got != -1 {
		t.Fatalf("expected -1 on outer bevel, got %d", got)
	}

	// ui_test_window defaults to OFF and rejects ui-test IPC until enabled.
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	if wm.plugins.IsEnabled(pluginIDUITestWindow) {
		t.Fatal("ui_test_window must default to disabled")
	}
	srv := &IPCServer{wm: wm}
	if resp := srv.dispatch([]byte(`{"command":"ui-test"}`)); !strings.Contains(resp, "disabled") {
		t.Fatalf("expected disabled response for ui-test, got %s", resp)
	}
}
