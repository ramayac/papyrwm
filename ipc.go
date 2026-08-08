package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"sync/atomic"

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
	Command string          `json:"command"`
	Args    json.RawMessage `json:"args,omitempty"`
}

// ipcResponse is the JSON structure for IPC responses.
type ipcResponse struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// StartIPC creates and starts the IPC server on the given socket path.
// Any stale socket from a previous session is removed before listening.
func StartIPC(wm *PapyrWM, socketPath string) (*IPCServer, error) {
	os.Remove(socketPath) // clean up stale socket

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
func (s *IPCServer) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			if s.quitting.Load() {
				return
			}
			continue
		}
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
	// Read-only commands — execute directly with a read lock.
	case "list-windows":
		return s.handleListWindows()
	case "get-focused":
		return s.handleGetFocused()

	// Mutating commands — post to main event loop via ClientMessage.
	case "focus-left", "focus-right", "cycle-width", "close-window",
		"quit", "reload", "save-session", "clear-session":
		s.wm.postIPCCommand(req.Command, req.Args)
		return marshalResp(true, "", nil)

	default:
		return marshalResp(false, "unknown command: "+req.Command, nil)
	}
}

// ---------------------------------------------------------------------------
// Read-only command handlers
// ---------------------------------------------------------------------------

func (s *IPCServer) handleListWindows() string {
	s.wm.stateMu.RLock()
	defer s.wm.stateMu.RUnlock()

	type winInfo struct {
		ID         xproto.Window `json:"id"`
		Focused    bool          `json:"focused"`
		WidthRatio float64       `json:"width_ratio"`
	}

	windows := make([]winInfo, 0, len(s.wm.Windows))
	for i, winID := range s.wm.Windows {
		ratios := s.wm.widthRatios()
		ratioIdx := s.wm.windowRatioIdx(i) % len(ratios)
		windows = append(windows, winInfo{
			ID:         winID,
			Focused:    i == s.wm.FocusIdx,
			WidthRatio: ratios[ratioIdx],
		})
	}

	data, _ := json.Marshal(map[string]interface{}{
		"windows":     windows,
		"total":       len(windows),
		"focused_idx": s.wm.FocusIdx,
	})
	return marshalResp(true, "", data)
}

func (s *IPCServer) handleGetFocused() string {
	s.wm.stateMu.RLock()
	defer s.wm.stateMu.RUnlock()

	if s.wm.FocusIdx < 0 || s.wm.FocusIdx >= len(s.wm.Windows) {
		return marshalResp(false, "no window focused", nil)
	}

	ratios := s.wm.widthRatios()
	ratioIdx := s.wm.windowRatioIdx(s.wm.FocusIdx) % len(ratios)
	data, _ := json.Marshal(map[string]interface{}{
		"id":          s.wm.Windows[s.wm.FocusIdx],
		"idx":         s.wm.FocusIdx,
		"width_ratio": ratios[ratioIdx],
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
// via a PAPYRWM_IPC_COMMAND ClientMessage. The command name and serialized
// args are packed into the 32-bit data fields.
func (wm *PapyrWM) postIPCCommand(cmd string, args json.RawMessage) {
	if wm.xDead.Load() || wm.X == nil || wm.ipcCommandAtom == 0 {
		return
	}
	// Pack command name into data32[0..4] as byte sequence.
	cmdBytes := []byte(cmd)
	if len(cmdBytes) > 20 {
		cmdBytes = cmdBytes[:20] // truncate — commands are short ASCII
	}
	data := [5]uint32{}
	for i, b := range cmdBytes {
		shift := (i % 4) * 8
		data[i/4] |= uint32(b) << shift
	}

	cm, err := xevent.NewClientMessage(32, wm.X.RootWin(), wm.ipcCommandAtom,
		int(data[0]), int(data[1]), int(data[2]), int(data[3]), int(data[4]))
	if err == nil {
		_ = xproto.SendEvent(wm.X.Conn(), false, wm.X.RootWin(),
			xproto.EventMaskSubstructureRedirect, string(cm.Bytes()))
	}
}
