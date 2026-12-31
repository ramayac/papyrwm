package wm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"papyrwm/internal/mockcolors"
)

func TestCaptureZPixmapAndScreenshotConfig(t *testing.T) {
	if _, err := zPixmapToImage(nil, 0, 10); err == nil {
		t.Fatal("expected error on 0 width")
	}
	if _, err := zPixmapToImage([]byte{1, 2}, 1, 1); err == nil {
		t.Fatal("expected error on <3 bpp")
	}
	// 1x1 32-bit BGRA pixel: B=0x11, G=0x22, R=0x33, A=0xff.
	img, err := zPixmapToImage([]byte{0x11, 0x22, 0x33, 0xff}, 1, 1)
	if err != nil {
		t.Fatalf("zPixmapToImage: %v", err)
	}
	c := img.RGBAAt(0, 0)
	if c.R != 0x33 || c.G != 0x22 || c.B != 0x11 || c.A != 0xff {
		t.Fatalf("unexpected RGBA pixel: %+v", c)
	}

	for _, tc := range []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", screenshotModeRoot, false},
		{"ROOT", screenshotModeRoot, false},
		{"window", screenshotModeWindow, false},
		{"panorama", screenshotModePanorama, false},
		{"mp4", "", true},
	} {
		got, err := normalizeScreenshotMode(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Fatalf("normalizeScreenshotMode(%q) = (%q, %v), want (%q, err=%v)", tc.in, got, err, tc.want, tc.wantErr)
		}
	}

	if _, err := parseConfig([]byte(`{"plugins":{"screenshots":{"mode":"bad"}}}`)); err == nil {
		t.Fatal("expected invalid screenshots mode to fail validation")
	}
	sp := &screenshotsPlugin{}
	if err := sp.ValidateConfig(PluginConfig{Dir: "bad\x00dir"}); err == nil {
		t.Fatal("expected NUL byte in dir to fail validation")
	}

	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	if got := sp.outputDir(wm); got != filepath.Join(xdg, "papyrwm", "screenshots") {
		t.Fatalf("unexpected XDG outputDir: %s", got)
	}
	wm.Cfg.Plugins = map[string]PluginConfig{pluginIDScreenshots: {Dir: "/custom/shots"}}
	if got := sp.outputDir(wm); got != "/custom/shots" {
		t.Fatalf("unexpected custom outputDir: %s", got)
	}
}

func TestDebugSessionDefaultOffAndSnapshotContents(t *testing.T) {
	home := withTempHome(t)
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(home, ".config", "papyrwm", "config.json"))

	wm := newWM(nil, DefaultConfig(), 1280, 720)
	if len(wm.plugins.Infos()) != 8 {
		t.Fatalf("expected 8 registered default plugins, got %d", len(wm.plugins.Infos()))
	}
	if wm.plugins.IsEnabled(pluginIDDebugSession) {
		t.Fatal("debug_session must default to disabled")
	}
	srv := &IPCServer{wm: wm}
	if resp := srv.dispatch([]byte(`{"command":"debug-snapshot"}`)); !strings.Contains(resp, "disabled") {
		t.Fatalf("expected disabled response for debug-snapshot, got %s", resp)
	}

	wm.Workspaces[0].Insert(101, 0, 2)
	wm.Frames[101] = &Frame{ClientID: 101, FrameID: 201, Title: "Tracker Main"}
	wm.Workspaces[2].Insert(102, 0, 3)
	wm.Frames[102] = &Frame{ClientID: 102, FrameID: 202, Title: "Notes", Minimized: true}
	if err := wm.SaveSession(); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	if _, err := wm.SetPluginEnabled(pluginIDDebugSession, true, false); err != nil {
		t.Fatal(err)
	}
	snap, raw, err := captureAndWriteDebugSnapshot(wm)
	if err != nil {
		t.Fatalf("captureAndWriteDebugSnapshot: %v", err)
	}
	if snap.Screen.W != 1280 || snap.Screen.H != 720 || len(snap.Plugins) != 8 || len(snap.Workspaces) != 5 {
		t.Fatalf("unexpected snapshot header: %+v", snap)
	}
	if len(snap.Workspaces[0].Windows) != 1 || snap.Workspaces[0].Windows[0].Title != "Tracker Main" {
		t.Fatalf("unexpected ws 1 windows: %+v", snap.Workspaces[0].Windows)
	}
	if !snap.Workspaces[2].Windows[0].Minimized {
		t.Fatalf("expected ws 3 window minimized in snapshot")
	}
	if !snap.SessionFile.Exists {
		t.Fatalf("expected session.json metadata in snapshot: %+v", snap.SessionFile)
	}
	info, err := os.Stat(snap.SavedPath)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 debug-snapshot.json, got info=%v err=%v", info, err)
	}
	var decoded DebugSnapshot
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded.Theme.Name != defaultThemeName {
		t.Fatalf("snapshot JSON roundtrip failed: err=%v theme=%+v", err, decoded.Theme)
	}
}

func TestSpawnTestWindowsSequenceAndExecutor(t *testing.T) {
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	rec := &recordingExecutor{}
	wm.Exec = rec

	if wm.plugins.IsEnabled(pluginIDSpawnTestWindows) {
		t.Fatal("spawn_test_windows must default to disabled")
	}
	srv := &IPCServer{wm: wm}
	if resp := srv.dispatch([]byte(`{"command":"spawn-test-window"}`)); !strings.Contains(resp, "disabled") {
		t.Fatalf("expected disabled response for spawn-test-window, got %s", resp)
	}

	// Verify colour sequence wraparound, named colour, hex colour, and invalid label rejection.
	n0, c0, err := nextTestWindowSpec(0, "")
	if err != nil || n0 != "red" || c0 != "ff0000" {
		t.Fatalf("seq 0 = (%q, %q, %v)", n0, c0, err)
	}
	nWrap, cWrap, err := nextTestWindowSpec(len(mockcolors.Sequence), "")
	if err != nil || nWrap != "red-2" || cWrap != "ff0000" {
		t.Fatalf("seq wrap = (%q, %q, %v)", nWrap, cWrap, err)
	}
	nHex, cHex, err := nextTestWindowSpec(0, "12abef")
	if err != nil || nHex != "hex-12abef" || cHex != "12abef" {
		t.Fatalf("hex spec = (%q, %q, %v)", nHex, cHex, err)
	}
	if _, _, err := nextTestWindowSpec(0, "bad;cmd"); err == nil {
		t.Fatal("expected error for unsafe characters in target")
	}

	if _, err := wm.SetPluginEnabled(pluginIDSpawnTestWindows, true, false); err != nil {
		t.Fatal(err)
	}
	sp := wm.plugins.byID[pluginIDSpawnTestWindows].plugin.(*spawnTestWindowsPlugin)
	res1, err := sp.spawnOne(wm, "")
	if err != nil || res1.Name != "red" || rec.calledName == "" {
		t.Fatalf("spawnOne default: res=%+v err=%v called=%q", res1, err, rec.calledName)
	}
	res2, err := sp.spawnOne(wm, "cyan")
	if err != nil || res2.Name != "cyan" || res2.Color != "00ffff" || len(rec.calledArgs) < 4 {
		t.Fatalf("spawnOne cyan: res=%+v err=%v args=%v", res2, err, rec.calledArgs)
	}

	// Internal --internal-test-window flag delegates directly to mockclient.Run flag parser.
	if err := run([]string{internalTestWindowFlag, "-bad-flag-xyz"}, "dev", "abc", "now"); err == nil {
		t.Fatal("expected flag error from internalTestWindowFlag")
	}
}
