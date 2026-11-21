package wm

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xevent"
)

// TestIPC_HelpCommand verifies finding #44:
// Running papyrwm-ctl --help outputs usage directly to stdout without attempting
// to connect to any IPC socket.
func TestIPC_HelpCommand(t *testing.T) {
	cmd := exec.Command("sh", repoRootPath(t, "papyrwm-ctl"), "--help")
	out, err := cmd.CombinedOutput()
	// Should exit non-zero (usage exit 1)
	if err == nil {
		t.Errorf("expected non-zero exit code for --help, got 0")
	}
	output := string(out)
	if !strings.Contains(output, "Usage: papyrwm-ctl") {
		t.Errorf("expected usage message, got:\n%s", output)
	}
	if strings.Contains(output, "Cannot connect to PapyrWM IPC socket") {
		t.Errorf("help piped to socket instead of displaying usage:\n%s", output)
	}
}

// TestIPC_SocketPerDisplay verifies finding #37:
// Socket path contains display identifier.
func TestIPC_SocketPerDisplay(t *testing.T) {
	origDisp := os.Getenv("DISPLAY")
	defer os.Setenv("DISPLAY", origDisp)

	os.Setenv("DISPLAY", ":42.0")
	p1 := ipcSocketPath()
	if !strings.Contains(p1, "papyrwm-42.sock") {
		t.Errorf("expected papyrwm-42.sock in path, got: %s", p1)
	}

	os.Setenv("DISPLAY", ":1")
	p2 := ipcSocketPath()
	if !strings.Contains(p2, "papyrwm-1.sock") {
		t.Errorf("expected papyrwm-1.sock in path, got: %s", p2)
	}
}

// TestIPC_HammerListWindowsRace verifies finding #4:
// IPC readers read from an immutable atomic snapshot published by the event loop.
// Mutating WM state while multiple goroutines query list-windows must not race or panic.
func TestIPC_HammerListWindowsRace(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	server := &IPCServer{wm: wm}

	var wg sync.WaitGroup
	stop := make(chan struct{})

	// 4 reader goroutines hammering list-windows and get-focused
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					res1 := server.dispatch([]byte(`{"command":"list-windows"}`))
					if !strings.Contains(res1, `"ok":true`) {
						t.Errorf("list-windows failed: %s", res1)
					}
					_ = server.dispatch([]byte(`{"command":"get-focused"}`))
				}
			}
		}()
	}

	// Main goroutine simulates event-loop state mutations and publishes snapshots
	for cycle := 0; cycle < 500; cycle++ {
		count := (cycle % 10) + 1
		wm.Windows = make([]xproto.Window, count)
		for i := 0; i < count; i++ {
			wm.Windows[i] = xproto.Window(100 + i)
		}
		wm.FocusIdx = cycle % count
		wm.publishIPCSnapshot()
		time.Sleep(100 * time.Microsecond)
	}

	close(stop)
	wg.Wait()
}

// TestIPC_RequestReply verifies that handleIPCCommand resolves a pending
// request ID stored in ipcPending without byte-packing limits.
func TestIPC_RequestReply(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)

	reqID := wm.ipcNextID.Add(1)
	ch := make(chan ipcResult, 1)
	wm.ipcPending.Store(reqID, ipcCall{cmd: "cycle-width", reply: ch})
	defer wm.ipcPending.Delete(reqID)

	ev := xevent.ClientMessageEvent{
		ClientMessageEvent: &xproto.ClientMessageEvent{
			Data: xproto.ClientMessageDataUnionData32New([]uint32{reqID, 0, 0, 0, 0}),
		},
	}
	wm.handleIPCCommand(ev)

	select {
	case res := <-ch:
		if !res.ok {
			t.Fatalf("expected ok result, got err=%q", res.err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for handleIPCCommand reply")
	}
}

// TestIPC_InvalidJSON verifies error response for invalid JSON input.
func TestIPC_InvalidJSON(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	server := &IPCServer{wm: wm}

	resp := server.dispatch([]byte(`{not json`))
	var r ipcResponse
	if err := json.Unmarshal([]byte(resp), &r); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if r.OK {
		t.Errorf("expected OK=false for invalid JSON")
	}
	if !strings.Contains(r.Error, "invalid JSON") {
		t.Errorf("expected error message mentioning invalid JSON, got: %s", r.Error)
	}
}
