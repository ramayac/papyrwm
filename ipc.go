package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xevent"
)

// ---------------------------------------------------------------------------
// IPC server (Unix domain socket)
// ---------------------------------------------------------------------------

// IPCServer listens on a Unix domain socket for control commands.
type IPCServer struct {
	listener net.Listener
	wm       *PapyrWM
	quitting atomic.Bool
}

// ipcRequest is the JSON structure for incoming IPC commands.
type ipcRequest struct {
	Command string `json:"command"`
}

// ipcResponse is the JSON structure for IPC responses.
type ipcResponse struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// ipcSocketPath returns the per-display Unix domain socket path for PapyrWM.
func ipcSocketPath() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = configDir()
	}
	d := strings.TrimPrefix(os.Getenv("DISPLAY"), ":")
	d, _, _ = strings.Cut(d, ".")
	if d == "" {
		d = "0"
	}
	return filepath.Join(dir, "papyrwm-"+d+".sock")
}

// StartIPC creates and starts the IPC server on the given socket path.
// A dial check determines if another instance is actively running;
// if not, any stale socket from a previous session is removed.
func StartIPC(wm *PapyrWM, socketPath string) (*IPCServer, error) {
	if conn, err := net.Dial("unix", socketPath); err == nil {
		conn.Close()
		return nil, fmt.Errorf("ipc: another instance is already listening on %s", socketPath)
	}
	_ = os.Remove(socketPath)

	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("ipc: listen on %s: %w", socketPath, err)
	}
	if err := os.Chmod(socketPath, 0600); err != nil {
		listener.Close()
		return nil, fmt.Errorf("ipc: chmod %s: %w", socketPath, err)
	}

	s := &IPCServer{
		listener: listener,
		wm:       wm,
	}
	go s.acceptLoop()

	wm.debugf("IPC: listening on %s", socketPath)
	return s, nil
}

// Stop shuts down the IPC server and removes the socket file.
func (s *IPCServer) Stop(socketPath string) {
	s.quitting.Store(true)
	if s.listener != nil {
		s.listener.Close()
	}
	os.Remove(socketPath)
}

// acceptLoop accepts incoming connections and spawns handlers.
// Implements exponential backoff on error to prevent spinning.
func (s *IPCServer) acceptLoop() {
	var backoff time.Duration
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			if s.quitting.Load() {
				return
			}
			if backoff == 0 {
				backoff = 50 * time.Millisecond
			} else {
				backoff *= 2
				if backoff > 1*time.Second {
					backoff = 1 * time.Second
				}
			}
			time.Sleep(backoff)
			continue
		}
		backoff = 0
		go s.handleConn(conn)
	}
}

// handleConn processes commands on a single IPC connection.
// Supports multiple commands per connection (newline-delimited JSON).
func (s *IPCServer) handleConn(conn net.Conn) {
	defer conn.Close()
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		resp := s.dispatch(scanner.Bytes())
		fmt.Fprintln(conn, resp)
	}
}

// dispatch routes an IPC command to the appropriate handler.
func (s *IPCServer) dispatch(raw []byte) string {
	var req ipcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return marshalResp(false, "invalid JSON: "+err.Error(), nil)
	}

	switch req.Command {
	// Read-only commands — read from atomic snapshot without locking.
	case "list-windows":
		return s.handleListWindows()
	case "get-focused":
		return s.handleGetFocused()

	// Mutating commands — post to main event loop via ClientMessage and wait for result.
	case "focus-left", "focus-right", "cycle-width", "close-window",
		"quit", "reload", "save-session", "clear-session":
		ok, errMsg := s.wm.postIPCCommand(req.Command)
		return marshalResp(ok, errMsg, nil)

	default:
		return marshalResp(false, "unknown command: "+req.Command, nil)
	}
}

// ---------------------------------------------------------------------------
// Read-only command handlers
// ---------------------------------------------------------------------------

func (s *IPCServer) handleListWindows() string {
	snap := s.wm.ipcSnap.Load()
	if snap == nil {
		snap = &ipcSnapshot{}
	}

	data, _ := json.Marshal(map[string]interface{}{
		"windows":     snap.Windows,
		"total":       len(snap.Windows),
		"focused_idx": snap.FocusIdx,
	})
	return marshalResp(true, "", data)
}

func (s *IPCServer) handleGetFocused() string {
	snap := s.wm.ipcSnap.Load()
	if snap == nil || snap.FocusIdx < 0 || snap.FocusIdx >= len(snap.Windows) {
		return marshalResp(false, "no window focused", nil)
	}

	w := snap.Windows[snap.FocusIdx]
	data, _ := json.Marshal(map[string]interface{}{
		"id":          w.ID,
		"idx":         snap.FocusIdx,
		"width_ratio": w.WidthRatio,
	})
	return marshalResp(true, "", data)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// marshalResp encodes a JSON IPC response.
func marshalResp(ok bool, errMsg string, data json.RawMessage) string {
	resp := ipcResponse{OK: ok, Error: errMsg, Data: data}
	b, _ := json.Marshal(resp)
	return string(b)
}

// postIPCCommand sends a mutating IPC command to the main event loop
// via a PAPYRWM_IPC_COMMAND ClientMessage, and waits up to 2 seconds for
// the event loop to execute the command and return its result.
func (wm *PapyrWM) postIPCCommand(cmd string) (bool, string) {
	if wm.xDead.Load() || wm.X == nil || wm.ipcCommandAtom == 0 {
		return false, "window manager is shutting down"
	}

	reqID := wm.ipcNextID.Add(1)
	if reqID == 0 {
		reqID = wm.ipcNextID.Add(1)
	}

	replyCh := make(chan ipcResult, 1)
	wm.ipcPending.Store(reqID, replyCh)
	defer wm.ipcPending.Delete(reqID)

	// Pack command name into data32[1..4] as byte sequence (up to 16 bytes).
	cmdBytes := []byte(cmd)
	if len(cmdBytes) > 16 {
		cmdBytes = cmdBytes[:16]
	}
	data := [5]uint32{reqID}
	for i, b := range cmdBytes {
		shift := (i % 4) * 8
		data[1+i/4] |= uint32(b) << shift
	}

	cm, err := xevent.NewClientMessage(32, wm.X.RootWin(), wm.ipcCommandAtom,
		int(data[0]), int(data[1]), int(data[2]), int(data[3]), int(data[4]))
	if err != nil {
		return false, err.Error()
	}

	err = xproto.SendEventChecked(wm.X.Conn(), false, wm.X.RootWin(),
		xproto.EventMaskSubstructureRedirect, string(cm.Bytes())).Check()
	if err != nil {
		return false, err.Error()
	}

	select {
	case res := <-replyCh:
		return res.ok, res.err
	case <-time.After(2 * time.Second):
		return false, "timeout waiting for event loop execution"
	}
}
