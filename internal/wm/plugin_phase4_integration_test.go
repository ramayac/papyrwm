//go:build integration
// +build integration

package wm

import (
	"encoding/json"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/mousebind"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

func decodePNGFile(t *testing.T, path string) (int, int, uint32) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	b := img.Bounds()
	r, g, bl, _ := img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
	centerRGB := (r>>8)<<16 | (g>>8)<<8 | (bl >> 8)
	return b.Dx(), b.Dy(), centerRGB
}

func TestIntegration_ScreenshotsRootWindowAndPanorama(t *testing.T) {
	wm, client := pickerTestWM(t)
	shotsDir := t.TempDir()
	cfg := wm.Cfg
	cfg.Plugins = map[string]PluginConfig{
		pluginIDScreenshots: {Dir: shotsDir},
	}
	if err := wm.applyConfig(cfg); err != nil {
		t.Fatal(err)
	}

	w1, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	w2, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	_ = xproto.ChangeWindowAttributesChecked(client.Conn(), w1.Id, xproto.CwBackPixel, []uint32{0xffcc3333}).Check()
	_ = xproto.ChangeWindowAttributesChecked(client.Conn(), w2.Id, xproto.CwBackPixel, []uint32{0xff33aa44}).Check()
	_ = ewmh.WmNameSet(client, w1.Id, "Shot One")
	_ = ewmh.WmNameSet(client, w2.Id, "Shot Two")
	client.Sync()

	wm.manageWindow(w1.Id, true)
	wm.manageWindow(w2.Id, true)
	themePump(t, wm.X)

	sp := wm.plugins.byID[pluginIDScreenshots].plugin.(*screenshotsPlugin)

	rootRes, err := sp.captureAndSave(wm, screenshotModeRoot)
	if err != nil {
		t.Fatalf("capture root: %v", err)
	}
	rw, rh, rCenter := decodePNGFile(t, rootRes.Path)
	if rw != xvfbWidth || rh != xvfbHeight || rCenter != 0x33aa44 {
		t.Fatalf("root PNG = %dx%d center=%06x, want %dx%d 33aa44", rw, rh, rCenter, xvfbWidth, xvfbHeight)
	}

	winRes, err := sp.captureAndSave(wm, screenshotModeWindow)
	if err != nil {
		t.Fatalf("capture window: %v", err)
	}
	f2 := wm.Frames[w2.Id]
	ww, wh, wCenter := decodePNGFile(t, winRes.Path)
	if ww != f2.W || wh != f2.H || wCenter != 0x33aa44 {
		t.Fatalf("window PNG = %dx%d center=%06x, want %dx%d 33aa44", ww, wh, wCenter, f2.W, f2.H)
	}

	panoRes, err := sp.captureAndSave(wm, screenshotModePanorama)
	if err != nil {
		t.Fatalf("capture panorama: %v", err)
	}
	pw, ph, _ := decodePNGFile(t, panoRes.Path)
	wantPanoW := wm.windowOuterWidth(0) + wm.windowOuterWidth(1)
	if pw != wantPanoW || ph != xvfbHeight {
		t.Fatalf("panorama PNG = %dx%d, want %dx%d", pw, ph, wantPanoW, xvfbHeight)
	}

	w1.Unmap()
	w2.Unmap()
	themePump(t, wm.X)
	w1.Destroy()
	w2.Destroy()
	themePump(t, wm.X)
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}

func TestIntegration_EndToEndPluginCLISpawnSnapshotAndDrawer(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	home := withTempHome(t)
	runDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runDir)
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(home, ".config", "papyrwm", "config.json"))

	// Build papyr-mock onto PATH so spawn_test_windows launches a real child client.
	binDir := t.TempDir()
	mockBin := filepath.Join(binDir, "papyr-mock")
	buildCmd := exec.Command("go", "build", "-o", mockBin, repoRootPath(t, "cmd", "papyr-mock"))
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build papyr-mock: %v\n%s", err, out)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatal(err)
	}
	keybind.Initialize(X)
	mousebind.Initialize(X)

	shotsDir := t.TempDir()
	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	cfg.Plugins = map[string]PluginConfig{
		pluginIDScreenshots: {Dir: shotsDir},
	}
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.internAtoms()
	wm.initEWMH()
	wm.connectRootEvents()
	wm.initStartupTheme()
	wm.initStipple()
	wm.setupRootBackground()

	srv, err := StartIPC(wm, ipcSocketPath())
	if err != nil {
		t.Fatalf("StartIPC: %v", err)
	}
	wm.ipcServer = srv
	defer srv.Stop()

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		xevent.Main(X)
		wm.xDead.Store(true)
	}()
	defer func() {
		if !wm.xDead.Load() {
			xevent.Quit(X)
			<-loopDone
		}
		X.Conn().Close()
	}()

	ctl := func(args ...string) ipcResponse {
		t.Helper()
		cmd := exec.Command("sh", append([]string{repoRootPath(t, "papyrwm-ctl")}, args...)...)
		cmd.Env = os.Environ()
		out, err := cmd.CombinedOutput()
		var resp ipcResponse
		if jsonErr := json.Unmarshal(out, &resp); jsonErr != nil {
			t.Fatalf("papyrwm-ctl %v invalid JSON (err=%v): %s", args, err, out)
		}
		if err != nil && resp.OK {
			t.Fatalf("papyrwm-ctl %v exited non-zero despite ok=true: %v", args, err)
		}
		return resp
	}

	// 1. list-plugins reports all 8 registered plugins.
	listResp := ctl("list-plugins")
	if !listResp.OK || !strings.Contains(string(listResp.Data), `"total":8`) {
		t.Fatalf("list-plugins unexpected: %+v %s", listResp, listResp.Data)
	}

	// 2. Enable debug_session and spawn_test_windows over CLI.
	if r := ctl("enable-plugin", pluginIDDebugSession); !r.OK {
		t.Fatalf("enable debug_session failed: %s", r.Error)
	}
	if r := ctl("enable-plugin", pluginIDSpawnTestWindows); !r.OK {
		t.Fatalf("enable spawn_test_windows failed: %s", r.Error)
	}

	// 3. Spawn a real cyan test client via papyrwm-ctl spawn-test-window cyan.
	if r := ctl("spawn-test-window", "cyan"); !r.OK {
		t.Fatalf("spawn-test-window failed: %s", r.Error)
	}

	// Wait via lock-free list-windows until the spawned client is framed on workspace 1.
	deadline := time.Now().Add(4 * time.Second)
	managed := false
	for time.Now().Before(deadline) {
		r := ctl("list-windows")
		if r.OK && strings.Contains(string(r.Data), `"total":1`) {
			managed = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !managed {
		t.Fatal("spawned cyan test window was not managed within timeout")
	}

	// 4. Query debug-snapshot via CLI and verify cyan window appears in snapshot.
	snapResp := ctl("debug-snapshot")
	if !snapResp.OK {
		t.Fatalf("debug-snapshot failed: %s", snapResp.Error)
	}
	var snap DebugSnapshot
	if err := json.Unmarshal(snapResp.Data, &snap); err != nil {
		t.Fatalf("decode DebugSnapshot: %v", err)
	}
	if len(snap.Workspaces) == 0 || len(snap.Workspaces[0].Windows) != 1 || snap.Workspaces[0].Windows[0].Title != "cyan" {
		t.Fatalf("expected cyan in DebugSnapshot, got %+v", snap.Workspaces)
	}

	// 5. Open the 8-plugin Mod4-p popup via CLI and capture a screenshot via CLI!
	if r := ctl("plugins-popup"); !r.OK {
		t.Fatalf("plugins-popup failed: %s", r.Error)
	}
	shotResp := ctl("screenshot", "root")
	if !shotResp.OK {
		t.Fatalf("screenshot failed: %s", shotResp.Error)
	}
	var shot screenshotResult
	if err := json.Unmarshal(shotResp.Data, &shot); err != nil {
		t.Fatalf("decode screenshotResult: %v", err)
	}
	f, err := os.Open(shot.Path)
	if err != nil {
		t.Fatal(err)
	}
	drawerImg, err := png.Decode(f)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeArtifactPNG(drawerImg, "plugin-drawer-all8.png"); err != nil {
		t.Fatal(err)
	}

	// 6. Quit cleanly via CLI and verify WM event loop exits with clean state.
	if r := ctl("quit"); !r.OK {
		t.Fatalf("quit failed: %s", r.Error)
	}
	select {
	case <-loopDone:
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for WM event loop to quit")
	}
	assertCleanWMState(t, wm)
}

func TestIntegration_FastTrackerWithPluginsShowcase(t *testing.T) {
	wm, client := pickerTestWM(t)
	wm.initEWMH()

	tr := true
	cfg := wm.Cfg
	cfg.Appearance.Theme = styleFastTracker
	cfg.Appearance.Font = &ConfigFont{Enabled: &tr}
	if err := wm.applyConfig(cfg); err != nil {
		t.Fatalf("apply fasttracker theme: %v", err)
	}

	makeWin := func(title string, fill uint32) *xwindow.Window {
		w, err := xwindow.Create(client, client.RootWin())
		if err != nil {
			t.Fatal(err)
		}
		_ = xproto.ChangeWindowAttributesChecked(client.Conn(), w.Id, xproto.CwBackPixel, []uint32{fill}).Check()
		_ = ewmh.WmNameSet(client, w.Id, title)
		client.Sync()
		wm.manageWindow(w.Id, true)
		return w
	}

	w1 := makeWin("FT2 Pattern Editor [00:00]", 0xff1c2b4a)
	w2 := makeWin("Sample Editor - Kick909.wav", 0xff22382c)
	wm.MoveFocusedToWorkspace(2)
	w3 := makeWin("Instrument 01: Synth Lead.xi", 0xff243456)
	themePump(t, wm.X)

	// 1. Show Ribbon Minimap over FastTracker II theme.
	mm := wm.plugins.byID[pluginIDMinimap].plugin.(*minimapPlugin)
	if err := mm.toggleOrFlash(wm); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)
	path1, err := writeArtifactPNG(captureRoot(t, wm.X), "fasttracker-minimap-showcase.png")
	if err != nil {
		t.Fatal(err)
	}
	logLayoutMetadata(t, wm.X, wm, "fasttracker-minimap-showcase", "screenshot", path1, nil)
	assertLayoutClean(t, wm.X, wm)

	// 2. Open Mod4-p Plugins & Mods drawer over FastTracker II + Minimap.
	if err := wm.openPluginDrawer(); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)
	path2, err := writeArtifactPNG(captureRoot(t, wm.X), "fasttracker-plugins-drawer.png")
	if err != nil {
		t.Fatal(err)
	}
	logLayoutMetadata(t, wm.X, wm, "fasttracker-plugins-drawer", "screenshot", path2, nil)
	assertLayoutClean(t, wm.X, wm)

	// 3. Switch directly to Mod4-o Window Overview (verifying modal handoff with Minimap stacked underneath).
	ov := wm.plugins.byID[pluginIDWindowOverview].plugin.(*windowOverviewPlugin)
	if err := ov.openPopup(wm); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)
	if wm.drawer != nil {
		t.Fatal("opening overview did not close plugin drawer")
	}
	path3, err := writeArtifactPNG(captureRoot(t, wm.X), "fasttracker-window-overview.png")
	if err != nil {
		t.Fatal(err)
	}
	logLayoutMetadata(t, wm.X, wm, "fasttracker-window-overview", "screenshot", path3, nil)
	assertLayoutClean(t, wm.X, wm)
	ov.closePopup(wm, true)
	themePump(t, wm.X)

	wm.SwitchWorkspace(2)
	themePump(t, wm.X)
	w2.Unmap()
	themePump(t, wm.X)
	w2.Destroy()
	themePump(t, wm.X)
	wm.SwitchWorkspace(0)
	themePump(t, wm.X)
	for _, w := range []*xwindow.Window{w1, w3} {
		w.Unmap()
		themePump(t, wm.X)
		w.Destroy()
		themePump(t, wm.X)
	}
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}
