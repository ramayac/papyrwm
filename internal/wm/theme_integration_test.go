//go:build integration

package wm

import (
	"encoding/binary"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/mousebind"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

// Dispatch queued X events on the test goroutine, including replayed input.
func internAtom(X *xgbutil.XUtil, name string) xproto.Atom {
	reply, err := xproto.InternAtom(X.Conn(), false, uint16(len(name)), name).Reply()
	if err != nil {
		panic("Failed to intern atom " + name + ": " + err.Error())
	}
	return reply.Atom
}

var themePumpPeers sync.Map // map[*xgbutil.XUtil]*xgbutil.XUtil

func themePump(t *testing.T, X *xgbutil.XUtil) {
	t.Helper()
	if peer, ok := themePumpPeers.Load(X); ok {
		peer.(*xgbutil.XUtil).Sync()
	}
	atom := internAtom(X, "PAPYRWM_TEST_DRAIN")
	if err := xproto.ChangeWindowAttributesChecked(X.Conn(), X.RootWin(), xproto.CwEventMask, []uint32{xproto.EventMaskStructureNotify}).Check(); err != nil {
		t.Fatal(err)
	}
	xevent.ClientMessageFun(func(_ *xgbutil.XUtil, e xevent.ClientMessageEvent) {
		if e.Type == atom {
			xevent.Quit(X)
		}
	}).Connect(X, X.RootWin())
	for i := 0; i < 4; i++ {
		if _, err := xproto.GetInputFocus(X.Conn()).Reply(); err != nil {
			t.Fatal(err)
		}
		cm, err := xevent.NewClientMessage(32, X.RootWin(), atom)
		if err != nil {
			t.Fatal(err)
		}
		if err := xproto.SendEventChecked(X.Conn(), false, X.RootWin(), xproto.EventMaskStructureNotify, string(cm.Bytes())).Check(); err != nil {
			t.Fatal(err)
		}
		X.Quit = false
		xevent.Main(X)
	}
}

func assertThemeExtents(t *testing.T, wm *PapyrWM, f *Frame) {
	t.Helper()
	r, err := xproto.GetProperty(wm.X.Conn(), false, f.ClientID, wm.netFrameExtentsAtom, xproto.AtomCardinal, 0, 4).Reply()
	if err != nil {
		t.Fatal(err)
	}
	if r.Type != xproto.AtomCardinal || r.Format != 32 || len(r.Value) != 16 {
		t.Fatalf("missing client extents: %+v", r)
	}
	e := wm.effectiveExtents(f)
	for i, want := range []int{e.Left, e.Right, e.Top, e.Bottom} {
		if int(binary.LittleEndian.Uint32(r.Value[i*4:])) != want {
			t.Fatalf("extent %d, expected %+v", i, e)
		}
	}
}

func TestIntegration_ThemeMatrix(t *testing.T) {
	cases := []struct {
		id, name string
		buttons  *ConfigButtons
	}{
		{"win31", "win31", nil}, {"windowmaker", "windowmaker", nil}, {"fasttracker", "fasttracker", nil}, {"papyr", "papyr", nil},
		// Window Maker with the Windows 3.1 placement: arrows move to a taller bottom bar.
		{"windowmaker-bottom-arrows", "windowmaker", &ConfigButtons{
			TitleLeft: []string{"collapse"}, TitleRight: []string{"close"},
			BottomLeft: []string{"left"}, BottomRight: []string{"right"},
		}},
	}
	for _, tc := range cases {
		name := tc.name
		t.Run(tc.id, func(t *testing.T) {
			display, cleanup := startXvfb(t)
			defer cleanup()
			X, err := xgbutil.NewConnDisplay(display)
			if err != nil {
				t.Fatal(err)
			}
			defer X.Conn().Close()
			client, err := xgbutil.NewConnDisplay(display)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Conn().Close()
			cfg := DefaultConfig()
			cfg.Appearance.Theme = name
			cfg.Appearance.Buttons = tc.buttons
			cfg.AnimationDurationMs = 0
			wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
			if wm.Theme.Name != name {
				t.Fatalf("theme %q rejected", tc.id)
			}
			wm.internAtoms()
			wm.initStipple()
			defer wm.releaseDecorationResources()
			var xErrors []string
			xevent.ErrorHandlerSet(X, func(err xgb.Error) { xErrors = append(xErrors, err.Error()) })
			wm.setupRootBackground()
			keybind.Initialize(X)
			mousebind.Initialize(X)
			wm.registerBindings()
			if err := xtest.Init(X.Conn()); err != nil {
				t.Fatal(err)
			}
			clientFills := []uint32{0xffcc3333, 0xff3366cc}
			for i, fill := range clientFills {
				win, err := xwindow.Create(client, client.RootWin())
				if err != nil {
					t.Fatal(err)
				}
				if err := icccm.WmNameSet(client, win.Id, fmt.Sprintf("Legacy %d", i)); err != nil {
					t.Fatal(err)
				}
				if err := ewmh.WmNameSet(client, win.Id, fmt.Sprintf("Retro client %d", i)); err != nil {
					t.Fatal(err)
				}
				if err := icccm.WmProtocolsSet(client, win.Id, []string{"WM_DELETE_WINDOW"}); err != nil {
					t.Fatal(err)
				}
				if err := xproto.ChangeWindowAttributesChecked(client.Conn(), win.Id,
					xproto.CwBackPixel|xproto.CwEventMask,
					[]uint32{fill, xproto.EventMaskStructureNotify}).Check(); err != nil {
					t.Fatal(err)
				}
				wm.manageWindow(win.Id, false)
			}
			wm.FocusIdx = 0
			wm.Relayout()
			themePump(t, X)
			f := wm.Frames[wm.Windows[0]]
			if f == nil {
				t.Fatal("no managed frame")
			}
			defer panoramaOnExit(t, X, wm, "theme-"+tc.id+"-final-state")()
			defer screenshotOnExit(t, X, wm, "theme-"+tc.id+"-final-state")()
			assertFixturePixels := func() {
				t.Helper()
				if got := rgb(pixelAt(t, X, xproto.Drawable(X.RootWin()), 0, 0)); got != rgb(wm.Theme.Palette.Background) {
					t.Fatalf("desktop background %06x, want %06x", got, rgb(wm.Theme.Palette.Background))
				}
				for i, id := range wm.Windows {
					g, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(id)).Reply()
					if err != nil {
						t.Fatal(err)
					}
					frame := wm.Frames[id]
					left, top := max(0, frame.X+int(g.X)), max(0, frame.Y+int(g.Y))
					right := min(wm.ScreenWidth, frame.X+int(g.X)+int(g.Width))
					bottom := min(wm.ScreenHeight, frame.Y+int(g.Y)+int(g.Height))
					if right <= left || bottom <= top {
						continue
					}
					// GetImage on off-screen portions of a window is not valid X11.
					for _, x := range []int{left + (right-left)/4, left + (right-left)/2, left + (right-left)*3/4} {
						for _, y := range []int{top + (bottom-top)/4, top + (bottom-top)/2, top + (bottom-top)*3/4} {
							if got := rgb(pixelAt(t, X, xproto.Drawable(X.RootWin()), x, y)); got != rgb(clientFills[i]) {
								t.Fatalf("client %d pixel %d,%d: %06x, want %06x", i, x, y, got, rgb(clientFills[i]))
							}
						}
					}
				}
			}
			assertFixturePixels()
			assertThemeExtents(t, wm, f)
			assertLayoutClean(t, X, wm)
			screenshotOnExit(t, X, wm, "theme-"+tc.id+"-initial")()
			g, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(f.ClientID)).Reply()
			if err != nil {
				t.Fatal(err)
			}
			e := wm.Theme.Extents
			if int(g.X) != e.Left || int(g.Y) != e.Top || int(g.Width) != wm.windowWidth(0) || int(g.Height) != wm.windowHeight() {
				t.Fatalf("client geometry %+v extents %+v", g, e)
			}
			// Expected colours come straight from theme/<name>.json via the resolved palette.
			pal := wm.Theme.Palette
			l := wm.Theme.layout(f.W, f.H, false)
			second := wm.Frames[wm.Windows[1]]
			var checks []struct {
				x, y int
				want uint32
			}
			switch tc.id {
			case "windowmaker-bottom-arrows":
				left := l.Buttons[2].Rect
				if left.Y < f.H-e.Bottom || left.X > f.W/2 || l.Buttons[3].Rect.X < f.W/2 {
					t.Fatalf("arrows not in bottom bar %+v", l.Buttons)
				}
				checks = append(checks, []struct {
					x, y int
					want uint32
				}{{f.W / 2, f.H - e.Bottom/2, pal.Face}, {f.W / 2, f.H - 1, pal.Outline}}...)
			case "win31":
				if got := rgb(pixelAt(t, X, xproto.Drawable(second.FrameID), 45, 3)); got != rgb(pal.TitleInactive) {
					t.Fatalf("inactive caption %06x", got)
				}
				checks = append(checks, []struct {
					x, y int
					want uint32
				}{{1, 1, pal.Highlight}, {2, 2, pal.Face}, {f.W / 2, 3, pal.TitleActive}}...)
			case "windowmaker":
				if got := rgb(pixelAt(t, X, xproto.Drawable(second.FrameID), l.Title.X+2, 10)); got != rgb(pal.TitleInactive) {
					t.Fatalf("inactive title %06x", got)
				}
				checks = append(checks, []struct {
					x, y int
					want uint32
				}{
					{0, 0, pal.Outline}, {1, 1, pal.Highlight}, {l.Title.X + 2, 10, pal.TitleActive}, {f.W / 2, 21, pal.Outline},
					{0, f.H / 2, pal.Outline}, {f.W / 2, f.H - 4, pal.Face}, {28, f.H - 4, pal.Shadow}, {f.W / 2, f.H - 1, pal.Outline},
				}...)
			case "fasttracker":
				if got := rgb(pixelAt(t, X, xproto.Drawable(second.FrameID), l.Caption.X+2, 10)); got != rgb(pal.TitleInactive) {
					t.Fatalf("inactive title %06x", got)
				}
				checks = append(checks, []struct {
					x, y int
					want uint32
				}{
					{0, 0, pal.Outline}, {1, 1, pal.Highlight},
					{l.Caption.X - 1, l.Caption.Y, pal.Shadow}, {l.Caption.X + 2, 10, pal.TitleActive},
					{f.W / 2, e.Top - 2, pal.Outline}, {f.W / 2, e.Top - 1, pal.Shadow},
					{32, f.H - 4, pal.Shadow}, {f.W / 2, f.H - 1, pal.Outline},
				}...)
			}
			for _, p := range checks {
				if got := rgb(pixelAt(t, X, xproto.Drawable(f.FrameID), p.x, p.y)); got != rgb(p.want) {
					t.Fatalf("pixel %d,%d: %06x want %06x", p.x, p.y, got, rgb(p.want))
				}
			}
			if err := ewmh.WmNameSet(client, f.ClientID, "Changed 界 title"); err != nil {
				t.Fatal(err)
			}
			themePump(t, X)
			if f.Title != "Changed 界 title" {
				t.Fatalf("title update: %q", f.Title)
			}
			if wm.titleFont != nil && wm.titleFont.face == nil {
				if got := wm.titleFont.fit(f.Title, 1000); got != "Changed ? title" {
					t.Fatalf("core font text: %q", got)
				}
			}
			if err := xproto.DeletePropertyChecked(client.Conn(), f.ClientID, wm.netWMNameAtom).Check(); err != nil {
				t.Fatal(err)
			}
			themePump(t, X)
			if f.Title != "Legacy 0" {
				t.Fatalf("deleted UTF title fallback: %q", f.Title)
			}
			if err := icccm.WmClassSet(client, f.ClientID, &icccm.WmClass{Instance: "instance", Class: "RetroClass"}); err != nil {
				t.Fatal(err)
			}
			if err := xproto.DeletePropertyChecked(client.Conn(), f.ClientID, xproto.AtomWmName).Check(); err != nil {
				t.Fatal(err)
			}
			themePump(t, X)
			if f.Title != "RetroClass" {
				t.Fatalf("class fallback: %q", f.Title)
			}
			// Exercise real root passive grabs and frame callbacks, not only hit-test math.
			input := func(typ, detail byte, x, y int) {
				t.Helper()
				if err := xtest.FakeInputChecked(X.Conn(), typ, detail, 0, X.RootWin(), int16(x), int16(y), 0).Check(); err != nil {
					t.Fatal(err)
				}
				themePump(t, X)
			}
			button := wm.Theme.layout(f.W, f.H, false).Buttons[0].Rect
			rootX, rootY := wm.windowScreenX(0)+button.X+2, wm.windowScreenY()+button.Y+2
			input(xproto.MotionNotify, 0, rootX, rootY)
			input(xproto.ButtonPress, 1, 0, 0)
			if name != "papyr" {
				screenshotOnExit(t, X, wm, "theme-"+tc.id+"-pressed")()
				if f.Minimized || f.Pressed != collapseAction {
					t.Fatal("control fired on press or press not received")
				}
				if got := rgb(pixelAt(t, X, xproto.Drawable(f.FrameID), button.X, button.Y)); got != rgb(wm.Theme.Palette.ButtonShadow) {
					t.Fatalf("pressed bevel: %06x, want %06x", got, rgb(wm.Theme.Palette.ButtonShadow))
				}
			}
			input(xproto.ButtonRelease, 1, 0, 0)
			if !f.Minimized {
				t.Fatal("collapse action not received")
			}
			screenshotOnExit(t, X, wm, "theme-"+tc.id+"-collapsed")()
			button = wm.Theme.layout(f.W, f.H, true).Buttons[0].Rect
			input(xproto.MotionNotify, 0, wm.windowScreenX(0)+button.X+2, wm.windowScreenY()+button.Y+2)
			input(xproto.ButtonPress, 1, 0, 0)
			input(xproto.ButtonRelease, 1, 0, 0)
			if f.Minimized {
				t.Fatal("restore action not received")
			}
			if name != "papyr" {
				button = wm.Theme.layout(f.W, f.H, false).Buttons[0].Rect
				input(xproto.MotionNotify, 0, wm.windowScreenX(0)+button.X+2, wm.windowScreenY()+button.Y+2)
				input(xproto.ButtonPress, 1, 0, 0)
				input(xproto.MotionNotify, 0, 0, 0)
				input(xproto.ButtonRelease, 1, 0, 0)
				if f.Minimized || wm.pressedFrame != nil {
					t.Fatal("release outside activated control or leaked grab")
				}
			}
			clickAction := func(a frameAction) {
				t.Helper()
				l := wm.Theme.layout(f.W, f.H, f.Minimized)
				var r frameRect
				for _, b := range l.Buttons {
					if b.Action == a {
						r = b.Rect
					}
				}
				idx := 0
				for i, w := range wm.Windows {
					if w == f.ClientID {
						idx = i
					}
				}
				input(xproto.MotionNotify, 0, wm.windowScreenX(idx)+r.X+2, wm.windowScreenY()+r.Y+2)
				input(xproto.ButtonPress, 1, 0, 0)
				input(xproto.ButtonRelease, 1, 0, 0)
			}
			clickAction(rightAction)
			if wm.Windows[1] != f.ClientID || wm.FocusIdx != 1 {
				t.Fatal("right control did not slide window")
			}
			clickAction(leftAction)
			if wm.Windows[0] != f.ClientID || wm.FocusIdx != 0 {
				t.Fatal("left control did not slide window")
			}
			ratioBefore := wm.currentWidthRatio()
			wm.CycleWidth()
			themePump(t, X)
			if wm.currentWidthRatio() == ratioBefore {
				t.Fatal("width cycle unchanged")
			}
			clickAction(closeAction)
			if _, err := xproto.GetInputFocus(client.Conn()).Reply(); err != nil {
				t.Fatal(err)
			}
			deletes := 0
			for {
				ev, err := client.Conn().PollForEvent()
				if err != nil {
					t.Fatal(err)
				}
				if ev == nil {
					break
				}
				if cm, ok := ev.(xproto.ClientMessageEvent); ok && cm.Window == f.ClientID && cm.Type == wm.wmProtocolsAtom && cm.Data.Data32[0] == uint32(wm.wmDeleteWindowAtom) {
					deletes++
				}
			}
			if deletes != 1 {
				t.Fatalf("close dispatched %d times", deletes)
			}
			// Synthetic ConfigureNotify must report root coordinates rather than client offsets.
			wm.sendSyntheticConfigure(f.ClientID)
			if _, err := xproto.GetInputFocus(X.Conn()).Reply(); err != nil {
				t.Fatal(err)
			}
			if _, err := xproto.GetInputFocus(client.Conn()).Reply(); err != nil {
				t.Fatal(err)
			}
			var notice *xproto.ConfigureNotifyEvent
			for {
				ev, err := client.Conn().PollForEvent()
				if err != nil {
					t.Fatal(err)
				}
				if ev == nil {
					break
				}
				if cm, ok := ev.(xproto.ConfigureNotifyEvent); ok && cm.Window == f.ClientID {
					copy := cm
					notice = &copy
				}
			}
			ex := wm.effectiveExtents(f)
			if notice == nil || int(notice.X) != f.X+ex.Left || int(notice.Y) != f.Y+ex.Top || int(notice.Width) != f.W-ex.Left-ex.Right {
				t.Fatalf("incorrect ConfigureNotify %+v", notice)
			}
			wm.setFullscreen(f.ClientID, true)
			themePump(t, X)
			assertThemeExtents(t, wm, f)
			fg, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(f.ClientID)).Reply()
			if err != nil {
				t.Fatal(err)
			}
			if fg.X != 0 || fg.Y != 0 || fg.Width != xvfbWidth || fg.Height != xvfbHeight || wm.frameHit(f, 0, 0) != noAction {
				t.Fatalf("fullscreen geometry %+v", fg)
			}
			wm.setFullscreen(f.ClientID, false)
			themePump(t, X)
			assertThemeExtents(t, wm, f)
			before := append([]xproto.Window(nil), wm.Windows...)
			ratio := wm.currentWidthRatio()
			frameID := f.FrameID
			for _, next := range []string{"papyr", "win31", "windowmaker", "fasttracker", "papyr"} {
				candidate := wm.Cfg
				candidate.Appearance = ConfigAppearance{Theme: next}
				if err := wm.applyConfig(candidate); err != nil {
					t.Fatal(err)
				}
				themePump(t, X)
				assertThemeExtents(t, wm, f)
				if !reflect.DeepEqual(wm.Windows, before) || wm.currentWidthRatio() != ratio || wm.Frames[f.ClientID].FrameID != frameID {
					t.Fatal("reload lost state")
				}
			}
			// Reload while collapsed/fullscreen/animating and with a pressed control.
			candidate := wm.Cfg
			candidate.Appearance = ConfigAppearance{Theme: "win31"}
			if err := wm.applyConfig(candidate); err != nil {
				t.Fatal(err)
			}
			b := wm.Theme.layout(f.W, f.H, false).Buttons[0].Rect
			if err := wm.pressFrame(f, b.X+1, b.Y+1, 1, 0); err != nil {
				t.Fatal(err)
			}
			candidate.Appearance = ConfigAppearance{Theme: "papyr"}
			if err := wm.applyConfig(candidate); err != nil {
				t.Fatal(err)
			}
			if wm.pressedFrame != nil || f.Pressed != noAction {
				t.Fatal("reload retained pressed state")
			}
			wm.toggleMinimize(f)
			wm.setFullscreen(f.ClientID, true)
			wm.animMu.Lock()
			wm.animating = true
			wm.animGen++
			gen := wm.animGen
			wm.animMu.Unlock()
			candidate.Appearance = ConfigAppearance{Theme: "win31"}
			if err := wm.applyConfig(candidate); err != nil {
				t.Fatal(err)
			}
			themePump(t, X)
			assertThemeExtents(t, wm, f)
			attrs, err := xproto.GetWindowAttributes(X.Conn(), f.ClientID).Reply()
			if err != nil {
				t.Fatal(err)
			}
			if attrs.MapState != xproto.MapStateViewable {
				t.Fatal("fullscreen client remained hidden after collapse")
			}
			if !f.Minimized || wm.FullscreenWin != f.ClientID || wm.animating || wm.animGen == gen {
				t.Fatal("reload changed fullscreen/minimized state or left stale animation")
			}
			wm.setFullscreen(f.ClientID, false)
			wm.toggleMinimize(f)
			themePump(t, X)
			assertThemeExtents(t, wm, f)
			// A failed font fit must leave the previous live configuration untouched.
			oldCfg, oldTheme := wm.Cfg, wm.Theme
			wm.titleFont.Ascent += 100
			if err := wm.applyConfig(candidate); err == nil {
				t.Fatal("font fit failure accepted")
			}
			wm.titleFont.Ascent -= 100
			if !reflect.DeepEqual(wm.Cfg, oldCfg) || wm.Theme != oldTheme {
				t.Fatal("failed preparation changed live theme")
			}
			assertFixturePixels()
			// No queued BadMatch/BadGC or other unchecked drawing errors.
			themePump(t, X)
			if len(xErrors) > 0 {
				t.Fatalf("X errors: %s", strings.Join(xErrors, "; "))
			}
		})
	}
}

func TestIntegration_ThemeDestroyCleanup(t *testing.T) {
	display, cleanup := startXvfb(t)
	defer cleanup()
	X, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatal(err)
	}
	defer X.Conn().Close()
	client, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Conn().Close()
	wm := newWM(X, DefaultConfig(), xvfbWidth, xvfbHeight)
	wm.internAtoms()
	defer wm.releaseDecorationResources()
	win, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	f, err := wm.createFrame(win.Id, 10, 20, 400, 300, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	b := wm.Theme.layout(f.W, f.H, false).Buttons[0].Rect
	if err := wm.pressFrame(f, b.X+1, b.Y+1, 1, 0); err != nil {
		t.Fatal(err)
	}
	wm.destroyFrame(f)
	if wm.pressedFrame != nil || f.Pressed != noAction {
		t.Fatal("destroy left pressed control")
	}
	if _, err := xproto.GetInputFocus(X.Conn()).Reply(); err != nil {
		t.Fatal(err)
	}
	r, err := xproto.GetProperty(client.Conn(), false, win.Id, wm.netFrameExtentsAtom, xproto.AtomCardinal, 0, 4).Reply()
	if err != nil {
		t.Fatal(err)
	}
	if r.Type != 0 {
		t.Fatal("withdrawn client retained frame extents")
	}
	grab, err := xproto.GrabPointer(client.Conn(), false, client.RootWin(), xproto.EventMaskButtonRelease, xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, 0).Reply()
	if err != nil {
		t.Fatal(err)
	}
	if grab.Status != xproto.GrabStatusSuccess {
		t.Fatalf("destroy leaked pointer grab: %d", grab.Status)
	}
	xproto.UngrabPointer(client.Conn(), 0)
	oldFont := wm.titleFont.ID
	cfg := wm.Cfg
	cfg.Appearance.Theme = "papyr"
	if err := wm.applyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := xproto.QueryFont(X.Conn(), xproto.Fontable(oldFont)).Reply(); err == nil {
		t.Fatal("unused title font not released")
	}
}
