package wm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mockExecutor is a simple test double for the Executor interface.
type mockExecutor struct{}

func (mockExecutor) Exec(name string, args ...string) error { return nil }

// recordingExecutor records the last Exec call for assertions.
type recordingExecutor struct {
	calledName string
	calledArgs []string
	err        error
}

func (r *recordingExecutor) Exec(name string, args ...string) error {
	r.calledName = name
	r.calledArgs = args
	return r.err
}

func TestBuildSpawnEnv(t *testing.T) {
	parentEnv := []string{
		"HOME=/home/test",
		"PATH=/usr/bin",
		"DISPLAY=:0",
		"WAYLAND_DISPLAY=wayland-0",
		"DBUS_SESSION_BUS_ADDRESS=unix:path=/bus",
		"XDG_SESSION_TYPE=wayland",
		"WAYLAND_SOCKET=wayland-1",
		"EDITOR=vim",
	}

	env := buildSpawnEnv(parentEnv, ":1")

	// Should NOT contain leaky vars (except DBUS_SESSION_BUS_ADDRESS,
	// which is intentionally preserved for D-Bus-dependent apps).
	for _, e := range env {
		if strings.HasPrefix(e, "WAYLAND_DISPLAY=") {
			t.Errorf("WAYLAND_DISPLAY should be stripped, got %s", e)
		}
		if strings.HasPrefix(e, "XDG_SESSION_TYPE=") {
			t.Errorf("XDG_SESSION_TYPE should be stripped, got %s", e)
		}
		if strings.HasPrefix(e, "DISPLAY=") && e != "DISPLAY=:1" {
			t.Errorf("expected DISPLAY=:1, got %s", e)
		}
	}

	// DBUS_SESSION_BUS_ADDRESS should be PRESERVED (not stripped).
	// This is needed for Flatpak, notifications, file dialogs, and PolKit.
	foundDBus := false
	for _, e := range env {
		if strings.HasPrefix(e, "DBUS_SESSION_BUS_ADDRESS=") {
			foundDBus = true
		}
	}
	if !foundDBus {
		t.Error("DBUS_SESSION_BUS_ADDRESS should be preserved, but was stripped")
	}

	// Should contain the new DISPLAY.
	foundDisplay := false
	for _, e := range env {
		if e == "DISPLAY=:1" {
			foundDisplay = true
		}
	}
	if !foundDisplay {
		t.Error("DISPLAY=:1 not found in built env")
	}

	// Should contain MOZ_NO_REMOTE and ELECTRON_NO_ATTACH.
	foundMoz := false
	foundElectron := false
	for _, e := range env {
		if e == "MOZ_NO_REMOTE=1" {
			foundMoz = true
		}
		if e == "ELECTRON_NO_ATTACH=1" {
			foundElectron = true
		}
	}
	if !foundMoz {
		t.Error("MOZ_NO_REMOTE=1 not found")
	}
	if !foundElectron {
		t.Error("ELECTRON_NO_ATTACH=1 not found")
	}

	// Should preserve benign vars.
	foundHome := false
	foundPath := false
	foundEditor := false
	for _, e := range env {
		if e == "HOME=/home/test" {
			foundHome = true
		}
		if e == "PATH=/usr/bin" {
			foundPath = true
		}
		if e == "EDITOR=vim" {
			foundEditor = true
		}
	}
	if !foundHome {
		t.Error("HOME not preserved")
	}
	if !foundPath {
		t.Error("PATH not preserved")
	}
	if !foundEditor {
		t.Error("EDITOR not preserved")
	}
}

func TestBuildSpawnEnvEmptyDisplay(t *testing.T) {
	env := buildSpawnEnv([]string{"HOME=/tmp"}, "")
	found := false
	for _, e := range env {
		if e == "DISPLAY=" {
			found = true
		}
	}
	if !found {
		t.Error("DISPLAY= should be present even when empty")
	}
}

// TestRunAutostart checks runAutostart tolerates every file shape without
// panicking; nil content means the autostart file is absent.
func TestRunAutostart(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content *string
	}{
		{"commands", ptr("# comment line\n/bin/true\n/usr/bin/true\n")},
		{"no-file", nil},
		{"empty", ptr("")},
		{"only-comments", ptr("# comment\n  # indented comment\n\n")},
		{"with-args", ptr("/bin/echo hello world\n")},
		{"command-fails", ptr("/nonexistent/binary_xyzzy\n")},
		{"mixed", ptr("/bin/true\n/nonexistent/fail_cmd\n/bin/true\n")},
		{"blank-lines", ptr("   \n\t\n/bin/true\n  \t  \n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			if tc.content != nil {
				cfgDir := filepath.Join(home, ".config", "papyrwm")
				if err := os.MkdirAll(cfgDir, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(cfgDir, "autostart"), []byte(*tc.content), 0644); err != nil {
					t.Fatal(err)
				}
			}
			wm := &PapyrWM{Cfg: DefaultConfig(), Exec: mockExecutor{}}
			wm.runAutostart()
		})
	}
}

func TestSpawnWithMock(t *testing.T) {
	rec := &recordingExecutor{}
	wm := &PapyrWM{
		Cfg:  DefaultConfig(),
		Exec: rec,
	}
	err := wm.Exec.Exec("testapp", "--flag", "value")
	if err != nil {
		t.Errorf("mock Exec should not error: %v", err)
	}
	if rec.calledName != "testapp" {
		t.Errorf("expected 'testapp', got '%s'", rec.calledName)
	}
	if len(rec.calledArgs) != 2 || rec.calledArgs[0] != "--flag" || rec.calledArgs[1] != "value" {
		t.Errorf("unexpected args: %v", rec.calledArgs)
	}
}

func TestSpawnWithMockError(t *testing.T) {
	rec := &recordingExecutor{err: os.ErrNotExist}
	wm := &PapyrWM{
		Cfg:  DefaultConfig(),
		Exec: rec,
	}
	err := wm.Exec.Exec("missing")
	if err == nil {
		t.Error("expected error from mock Exec")
	}
}

func TestSplitCommandLine(t *testing.T) {
	tests := []struct {
		in      string
		want    []string
		wantErr bool
	}{
		{in: `rofi -show "run mode"`, want: []string{"rofi", "-show", "run mode"}},
		{in: `sh -c 'echo hello world'`, want: []string{"sh", "-c", "echo hello world"}},
		{in: `echo foo\ bar`, want: []string{"echo", "foo bar"}},
		{in: `   `, wantErr: true},
		{in: `echo "unterminated`, wantErr: true},
		{in: `echo trailing\`, wantErr: true},
	}
	for _, tc := range tests {
		got, err := splitCommandLine(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("splitCommandLine(%q): expected error, got %v", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("splitCommandLine(%q): unexpected error: %v", tc.in, err)
			continue
		}
		if len(got) != len(tc.want) {
			t.Errorf("splitCommandLine(%q) = %v, want %v", tc.in, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("splitCommandLine(%q)[%d] = %q, want %q", tc.in, i, got[i], tc.want[i])
			}
		}
	}
}
