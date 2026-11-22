package wm

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestSanitizeDisplayName(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", "0"},
		{":0", "0"},
		{":0.0", "0"},
		{"localhost:12.1", "12"},
		{":wayland-0", "wayland-0"},
		{":../evil", "0"},
		{"host/../../tmp:0", "0"},
		{":0/../../etc/passwd", "0"},
	}
	for _, tc := range cases {
		if got := sanitizeDisplayName(tc.in); got != tc.want {
			t.Errorf("sanitizeDisplayName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRemoveSocketIfStaleRefusesRegularFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "not-a-socket")
	if err := os.WriteFile(p, []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := removeSocketIfStale(p); err == nil {
		t.Fatal("expected error refusing to remove non-socket file")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("regular file should still exist: %v", err)
	}
}

func TestIPCServer_PermissionsCapAndStop(t *testing.T) {
	base := runtime.NumGoroutine()
	defer assertNoGoroutineLeak(t, base)

	sock := filepath.Join(t.TempDir(), "papyrwm-test.sock")
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.publishIPCSnapshot()

	srv, err := StartIPC(wm, sock)
	if err != nil {
		t.Fatalf("StartIPC: %v", err)
	}
	defer srv.Stop()

	info, err := os.Lstat(sock)
	if err != nil {
		t.Fatalf("Lstat socket: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("socket perm = %o, want 0600", perm)
	}

	// Open maxIPCConns idle connections; Stop() must close them cleanly without leaking.
	conns := make([]net.Conn, 0, maxIPCConns)
	for i := 0; i < maxIPCConns; i++ {
		c, err := net.Dial("unix", sock)
		if err != nil {
			t.Fatalf("dial %d: %v", i, err)
		}
		conns = append(conns, c)
	}
	defer func() {
		for _, c := range conns {
			c.Close()
		}
	}()

	// The (maxIPCConns+1)th connection should receive a rejection response and close.
	extra, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial extra: %v", err)
	}
	defer extra.Close()
	buf := make([]byte, 256)
	n, _ := extra.Read(buf)
	if !strings.Contains(string(buf[:n]), "too many concurrent IPC connections") {
		t.Errorf("expected concurrency limit error, got %q", string(buf[:n]))
	}

	srv.Stop()
}

func TestJoinAndSplitCommandLineRoundTrip(t *testing.T) {
	cases := [][]string{
		{"xterm"},
		{"alacritty", "--title", "hello world"},
		{"sh", "-c", `echo "it's a \test" && café`},
		{"prog", `--arg=it's`, `foo"bar`, `back\slash`},
	}
	for _, args := range cases {
		joined := joinCommandLine(args)
		got, err := splitCommandLine(joined)
		if err != nil {
			t.Errorf("splitCommandLine(%q) failed: %v", joined, err)
			continue
		}
		if !slices.Equal(got, args) {
			t.Errorf("round-trip mismatch:\n  in:  %#v\n  cmd: %q\n  out: %#v", args, joined, got)
		}
	}
}

func TestValidateConfig_Bounds(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	cases := []struct {
		name string
		mut  func(*Config)
	}{
		{"negative gap", func(c *Config) { c.Gap = -1 }},
		{"huge gap", func(c *Config) { c.Gap = 300 }},
		{"negative border", func(c *Config) { c.BorderWidth = -1 }},
		{"huge border", func(c *Config) { c.BorderWidth = 100 }},
		{"negative anim", func(c *Config) { c.AnimationDurationMs = -5 }},
		{"huge anim", func(c *Config) { c.AnimationDurationMs = 9999 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			tc.mut(&cfg)
			data, _ := json.Marshal(cfg)
			if _, err := parseConfig(data); err == nil {
				t.Errorf("parseConfig should reject %s", tc.name)
			}
			if _, err := wm.prepareConfig(cfg); err == nil {
				t.Errorf("prepareConfig should reject %s", tc.name)
			}
		})
	}
}
