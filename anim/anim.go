// Package anim provides lightweight float64 tweens for PapyrWM animations.
// No external dependencies — just time, math, and channels.
package anim

import (
	"sync"
	"time"
)

// Easing is a function that maps linear progress t ∈ [0,1] to eased progress.
type Easing func(t float64) float64

// Built-in easing functions.
var (
	Linear         Easing = func(t float64) float64 { return t }
	EaseOutCubic   Easing = func(t float64) float64 { inv := 1 - t; return 1 - inv*inv*inv }
	EaseInCubic    Easing = func(t float64) float64 { return t * t * t }
	EaseInOutCubic Easing = func(t float64) float64 {
		if t < 0.5 {
			return 4 * t * t * t
		}
		inv := -2*t + 2
		return 1 - inv*inv*inv/2
	}
	EaseOutQuad Easing = func(t float64) float64 { return 1 - (1-t)*(1-t) }
)

// Tween interpolates a float64 value from Start to End over Duration.
//
// Usage:
//
//	t := anim.New(0, 100, 200*time.Millisecond, anim.EaseOutCubic)
//	for range t.C {
//	    currentValue := t.Value()
//	    // update UI with currentValue
//	}
//	// tween complete — currentValue == 100
type Tween struct {
	Start    float64
	End      float64
	Duration time.Duration
	Easing   Easing

	C    <-chan struct{} // ticks once per frame (~16ms)
	done chan struct{}
	stop chan struct{}

	stopOnce sync.Once
	mu       sync.Mutex
	elapsed  time.Duration
	finished bool
}

// New creates and starts a Tween. It ticks approximately every 16ms (~60 fps).
// The caller should range over t.C and call t.Value() to get the current
// interpolated value. Call Stop to cancel an in-flight tween early. After the
// channel closes, if the tween completed naturally, the final value equals End.
func New(start, end float64, d time.Duration, easing Easing) *Tween {
	ch := make(chan struct{})
	t := &Tween{
		Start:    start,
		End:      end,
		Duration: d,
		Easing:   easing,
		C:        ch,
		done:     make(chan struct{}),
		stop:     make(chan struct{}),
	}
	go t.run(ch)
	return t
}

// Stop cancels the tween early, stopping its ticker and releasing its goroutine.
// Safe to call multiple times or after the tween has already finished.
func (t *Tween) Stop() {
	t.stopOnce.Do(func() {
		close(t.stop)
	})
}

func (t *Tween) run(ch chan struct{}) {
	defer close(ch)
	defer close(t.done)

	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()

	started := time.Now()
	for {
		select {
		case <-t.stop:
			return
		case <-ticker.C:
			durSince := time.Since(started)
			t.mu.Lock()
			t.elapsed = durSince
			if t.elapsed >= t.Duration {
				t.elapsed = t.Duration
				t.finished = true
				t.mu.Unlock()
				// Send one final tick.
				select {
				case ch <- struct{}{}:
				case <-t.stop:
				default:
				}
				return
			}
			t.mu.Unlock()
			select {
			case ch <- struct{}{}:
			case <-t.stop:
				return
			default:
				// Consumer is slow — skip this frame.
			}
		}
	}
}

// Value returns the current interpolated value.
func (t *Tween) Value() float64 {
	t.mu.Lock()
	el := t.elapsed
	fin := t.finished
	t.mu.Unlock()

	if el >= t.Duration || fin {
		return t.End
	}
	progress := float64(el) / float64(t.Duration)
	if t.Easing != nil {
		progress = t.Easing(progress)
	}
	return t.Start + (t.End-t.Start)*progress
}

// Done returns a channel that closes when the tween completes.
func (t *Tween) Done() <-chan struct{} {
	return t.done
}

// Finished reports whether the tween has run to completion.
func (t *Tween) Finished() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.finished
}
