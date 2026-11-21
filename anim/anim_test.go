package anim

import (
	"runtime"
	"testing"
	"time"
)

func assertNoGoroutineLeak(t *testing.T, before int) {
	t.Helper()
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= before {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	buf := make([]byte, 16*1024)
	n := runtime.Stack(buf, true)
	t.Fatalf("goroutine leak: before=%d after=%d\n%s", before, runtime.NumGoroutine(), buf[:n])
}

func TestTweenLinear(t *testing.T) {
	tw := New(0, 100, 100*time.Millisecond, Linear)
	defer func() { <-tw.Done() }()

	// Collect values.
	var values []float64
	for range tw.C {
		values = append(values, tw.Value())
	}

	if len(values) < 3 {
		t.Errorf("expected at least 3 ticks, got %d", len(values))
	}
	if tw.Value() != 100 {
		t.Errorf("final value should be 100, got %f", tw.Value())
	}
	if !tw.Finished() {
		t.Error("expected Finished() to be true")
	}
	// First value should be close to start.
	if values[0] < 0 || values[0] > 30 {
		t.Errorf("first tick value %f out of expected range [0,30]", values[0])
	}
	// Values should be monotonically increasing.
	for i := 1; i < len(values); i++ {
		if values[i] < values[i-1] {
			t.Errorf("values not monotonic: %f then %f", values[i-1], values[i])
		}
	}
}

func TestTweenEaseOut(t *testing.T) {
	tw := New(0, 200, 80*time.Millisecond, EaseOutCubic)
	for range tw.C {
		_ = tw.Value()
	}
	if tw.Value() != 200 {
		t.Errorf("expected 200, got %f", tw.Value())
	}
}

func TestTweenEaseIn(t *testing.T) {
	tw := New(50, 150, 60*time.Millisecond, EaseInCubic)
	for range tw.C {
		_ = tw.Value()
	}
	if tw.Value() != 150 {
		t.Errorf("expected 150, got %f", tw.Value())
	}
}

func TestTweenEaseInOut(t *testing.T) {
	tw := New(-100, 100, 100*time.Millisecond, EaseInOutCubic)
	for range tw.C {
		_ = tw.Value()
	}
	if tw.Value() != 100 {
		t.Errorf("expected 100, got %f", tw.Value())
	}
}

func TestTweenEaseOutQuad(t *testing.T) {
	tw := New(0, 50, 50*time.Millisecond, EaseOutQuad)
	for range tw.C {
		_ = tw.Value()
	}
	if tw.Value() != 50 {
		t.Errorf("expected 50, got %f", tw.Value())
	}
}

func TestTweenZeroDuration(t *testing.T) {
	tw := New(10, 20, 0, Linear)
	<-tw.Done()
	if tw.Value() != 20 {
		t.Errorf("expected 20, got %f", tw.Value())
	}
}

func TestTweenReverse(t *testing.T) {
	tw := New(100, 0, 80*time.Millisecond, EaseOutCubic)
	var last float64 = 100
	for range tw.C {
		v := tw.Value()
		if v > last {
			t.Errorf("reverse tween should decrease: %f > %f", v, last)
		}
		last = v
	}
	if tw.Value() != 0 {
		t.Errorf("expected 0, got %f", tw.Value())
	}
}

func TestTweenDoneChannel(t *testing.T) {
	tw := New(0, 10, 50*time.Millisecond, Linear)
	<-tw.Done()
	if !tw.Finished() {
		t.Error("should be finished after Done channel closes")
	}
	if tw.Value() != 10 {
		t.Errorf("expected 10, got %f", tw.Value())
	}
}

func TestEasingBoundaries(t *testing.T) {
	easings := map[string]Easing{
		"linear":         Linear,
		"easeOutCubic":   EaseOutCubic,
		"easeInCubic":    EaseInCubic,
		"easeInOutCubic": EaseInOutCubic,
		"easeOutQuad":    EaseOutQuad,
	}
	for name, e := range easings {
		if e(0) != 0 {
			t.Errorf("%s: e(0) should be 0, got %f", name, e(0))
		}
		if e(1) != 1 {
			t.Errorf("%s: e(1) should be 1, got %f", name, e(1))
		}
	}
}

func TestTweenStop(t *testing.T) {
	before := runtime.NumGoroutine()
	tw := New(0, 100, 10*time.Second, Linear)
	tw.Stop()
	tw.Stop() // idempotent
	select {
	case <-tw.Done():
	case <-time.After(500 * time.Millisecond):
		t.Fatal("tween did not stop promptly")
	}
	if tw.Finished() {
		t.Error("stopped tween should not report Finished()")
	}
	assertNoGoroutineLeak(t, before)
}

func BenchmarkTween(b *testing.B) {
	for i := 0; i < b.N; i++ {
		tw := New(0, 1000, 1*time.Millisecond, EaseOutCubic)
		for range tw.C {
			_ = tw.Value()
		}
	}
}
