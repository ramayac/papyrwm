package wm

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xevent"
)

// ---------------------------------------------------------------------------
// IPC server (Unix domain socket)
// ---------------------------------------------------------------------------

const (
	maxIPCConns  = 16
	ipcIOTimeout = 5 * time.Second
)

// IPCServer listens on a Unix domain socket for control commands.
type IPCServer struct {
	listener   net.Listener
	socketPath string
	wm         *PapyrWM
	quitting   atomic.Bool
	sem        chan struct{}
	connsMu    sync.Mutex
	conns      map[net.Conn]bool // true while dispatching an in-flight command
	wg         sync.WaitGroup
}

// ipcRequest is the JSON structure for incoming IPC commands.
type ipcRequest struct {
	Command string `json:"command"`
	Arg     int    `json:"arg,omitempty"`
	Target  string `json:"target,omitempty"`
}

// ipcResponse is the JSON structure for IPC responses.
type ipcResponse struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

func isASCIIIdentChar(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
}

// sanitizeDisplayName extracts the display identifier after the last ':' and
// before '.', restricting it strictly to [A-Za-z0-9_-] to prevent path traversal.
func sanitizeDisplayName(raw string) string {
	d := raw
	if idx := strings.LastIndexByte(d, ':'); idx >= 0 {
		d = d[idx+1:]
	}
	d, _, _ = strings.Cut(d, ".")
	if d == "" {
		return "0"
	}
	for _, r := range d {
		if !isASCIIIdentChar(r) {
			return "0"
		}
	}
	return d
}

// removeSocketIfStale removes path only if it does not exist or is a Unix socket.
func removeSocketIfStale(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&fs.ModeSocket == 0 {
		return fmt.Errorf("ipc: %s exists and is not a socket", path)
	}
	return os.Remove(path)
}

// ipcSocketPath returns the per-display Unix domain socket path for PapyrWM.
func ipcSocketPath() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = configDir()
	}
	return filepath.Join(dir, "papyrwm-"+sanitizeDisplayName(os.Getenv("DISPLAY"))+".sock")
}

// StartIPC creates and starts the IPC server on the given socket path.
// A dial check determines if another instance is actively running;
// if not, any stale socket from a previous session is removed.
// The socket is created inside a 0700 temporary directory, chmodded to 0600,
// and atomically renamed into place to avoid a permission race window.
func StartIPC(wm *PapyrWM, socketPath string) (*IPCServer, error) {
	if conn, err := net.DialTimeout("unix", socketPath, time.Second); err == nil {
		conn.Close()
		return nil, fmt.Errorf("ipc: another instance is already listening on %s", socketPath)
	}
	if err := removeSocketIfStale(socketPath); err != nil {
		return nil, err
	}

	dir := filepath.Dir(socketPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("ipc: mkdir %s: %w", dir, err)
	}
	tmpDir, err := os.MkdirTemp(dir, ".papyrwm-ipc-*")
	if err != nil {
		return nil, fmt.Errorf("ipc: tempdir in %s: %w", dir, err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tmpSock := filepath.Join(tmpDir, "s.sock")
	listener, err := net.Listen("unix", tmpSock)
	if err != nil {
		return nil, fmt.Errorf("ipc: listen on %s: %w", socketPath, err)
	}
	if err := os.Chmod(tmpSock, 0600); err != nil {
		listener.Close()
		return nil, fmt.Errorf("ipc: chmod %s: %w", socketPath, err)
	}
	if err := os.Rename(tmpSock, socketPath); err != nil {
		listener.Close()
		return nil, fmt.Errorf("ipc: rename %s -> %s: %w", tmpSock, socketPath, err)
	}

	s := &IPCServer{
		listener:   listener,
		socketPath: socketPath,
		wm:         wm,
		sem:        make(chan struct{}, maxIPCConns),
		conns:      make(map[net.Conn]bool),
	}
	go s.acceptLoop()

	wm.debugf("IPC: listening on %s", socketPath)
	return s, nil
}

// Stop shuts down the IPC server, closes idle connections immediately (while
// allowing an in-flight command such as "quit" to send its reply), and removes
// the socket file. Safe to call multiple times.
func (s *IPCServer) Stop() {
	if !s.quitting.CompareAndSwap(false, true) {
		return
	}
	if s.listener != nil {
		s.listener.Close()
	}
	hasBusy := false
	s.connsMu.Lock()
	for conn, busy := range s.conns {
		if busy {
			hasBusy = true
			continue
		}
		conn.Close()
	}
	s.connsMu.Unlock()

	if !hasBusy {
		done := make(chan struct{})
		go func() {
			s.wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(1 * time.Second):
		}
	}

	if s.socketPath != "" {
		_ = removeSocketIfStale(s.socketPath)
	}
}

// WaitStopped waits up to timeout for any in-flight IPC handler goroutines
// (such as "restart" flushing its reply) to exit.
func (s *IPCServer) WaitStopped(timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

// acceptLoop accepts incoming connections and spawns bounded handlers.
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

		select {
		case s.sem <- struct{}{}:
		default:
			_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
			_, _ = fmt.Fprintln(conn, marshalResp(false, "too many concurrent IPC connections", nil))
			conn.Close()
			continue
		}

		s.connsMu.Lock()
		if s.quitting.Load() {
			s.connsMu.Unlock()
			conn.Close()
			<-s.sem
			return
		}
		s.conns[conn] = false
		s.connsMu.Unlock()

		s.wg.Add(1)
		go s.handleConn(conn)
	}
}

// handleConn processes commands on a single IPC connection.
// Supports multiple commands per connection (newline-delimited JSON).
func (s *IPCServer) handleConn(conn net.Conn) {
	defer func() {
		s.connsMu.Lock()
		delete(s.conns, conn)
		s.connsMu.Unlock()
		conn.Close()
		<-s.sem
		s.wg.Done()
	}()
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for {
		if s.quitting.Load() {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(ipcIOTimeout))
		if !scanner.Scan() {
			return
		}
		s.connsMu.Lock()
		if _, ok := s.conns[conn]; ok {
			s.conns[conn] = true
		}
		s.connsMu.Unlock()

		resp := s.dispatch(scanner.Bytes())
		_ = conn.SetWriteDeadline(time.Now().Add(ipcIOTimeout))
		_, writeErr := fmt.Fprintln(conn, resp)

		s.connsMu.Lock()
		if _, ok := s.conns[conn]; ok {
			s.conns[conn] = false
		}
		s.connsMu.Unlock()

		if writeErr != nil || s.quitting.Load() {
			return
		}
	}
}

// dispatch routes an IPC command to the appropriate handler.
func (s *IPCServer) dispatch(raw []byte) string {
	var req ipcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return marshalResp(false, "invalid JSON: "+err.Error(), nil)
	}

	// Plugin-owned commands take precedence and enforce plugin enabled state.
	if s.wm.plugins != nil {
		if entry, cmd, ok := s.wm.plugins.lookupIPCCommand(req.Command); ok {
			if !entry.enabled.Load() {
				return marshalResp(false, fmt.Sprintf("plugin %q is disabled", entry.plugin.ID()), nil)
			}
			if cmd.ReadOnly {
				data, err := cmd.Run(s.wm, req)
				if err != nil {
					return marshalResp(false, err.Error(), nil)
				}
				return marshalResp(true, "", data)
			}
			res := s.wm.postIPCRequest(req)
			return marshalResp(res.ok, res.err, res.data)
		}
	}

	switch req.Command {
	// Read-only commands — read from atomic snapshot without locking.
	case "list-windows":
		return s.handleListWindows()
	case "get-focused":
		return s.handleGetFocused()
	case "list-plugins":
		return s.handleListPlugins()

	case "enable-plugin", "disable-plugin", "toggle-plugin":
		if strings.TrimSpace(req.Target) == "" {
			return marshalResp(false, req.Command+" requires a target plugin ID", nil)
		}
		res := s.wm.postIPCRequest(req)
		return marshalResp(res.ok, res.err, res.data)

	// Mutating commands — post to main event loop via ClientMessage and wait for result.
	case "plugins-popup", "focus-left", "focus-right", "pan-left", "pan-right", "pan-home", "pan-end",
		"move-left", "move-right", "cycle-width", "close-window",
		"quit", "reload", "restart", "save-session", "clear-session":
		res := s.wm.postIPCRequest(req)
		return marshalResp(res.ok, res.err, res.data)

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
		"windows":          snap.Windows,
		"total":            len(snap.Windows),
		"focused_idx":      snap.FocusIdx,
		"camera_idx":       snap.CameraIdx,
		"camera_detached":  snap.CameraDetached,
		"active_workspace": snap.ActiveWorkspace,
		"total_workspaces": snap.TotalWorkspaces,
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

func (s *IPCServer) handleListPlugins() string {
	snap := s.wm.ipcSnap.Load()
	var plugins []PluginInfo
	if snap != nil && snap.Plugins != nil {
		plugins = snap.Plugins
	} else {
		plugins = []PluginInfo{}
	}
	data, _ := json.Marshal(map[string]interface{}{
		"plugins": plugins,
		"total":   len(plugins),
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

type winInfo struct {
	ID         xproto.Window `json:"id"`
	Focused    bool          `json:"focused"`
	WidthRatio float64       `json:"width_ratio"`
}

type ipcSnapshot struct {
	Windows         []winInfo
	FocusIdx        int
	CameraIdx       int
	CameraDetached  bool
	ActiveWorkspace int
	TotalWorkspaces int
	Plugins         []PluginInfo
}

type ipcResult struct {
	ok   bool
	err  string
	data json.RawMessage
}

type ipcCall struct {
	cmd    string
	arg    int
	target string
	reply  chan ipcResult
}

// publishIPCSnapshot publishes an immutable snapshot of window and plugin state
// to be safely consumed by concurrent IPC reader queries without locks.
func (wm *PapyrWM) publishIPCSnapshot() {
	ws := wm.activeWS()
	ratios := wm.widthRatios()
	wins := make([]winInfo, 0, len(ws.Windows))
	for i, winID := range ws.Windows {
		wins = append(wins, winInfo{
			ID:         winID,
			Focused:    i == ws.FocusIdx,
			WidthRatio: ws.WindowWidthRatio(i, ratios),
		})
	}
	var plugins []PluginInfo
	if wm.plugins != nil {
		plugins = wm.plugins.Infos()
	}
	wm.ipcSnap.Store(&ipcSnapshot{
		Windows:         wins,
		FocusIdx:        ws.FocusIdx,
		CameraIdx:       ws.EffectiveCameraIdx(),
		CameraDetached:  ws.CameraDetached,
		ActiveWorkspace: wm.ActiveWS + 1, // 1-based for user/CLI display
		TotalWorkspaces: len(wm.Workspaces),
		Plugins:         plugins,
	})
}

// postIPCCommand sends a mutating IPC command with no argument.
func (wm *PapyrWM) postIPCCommand(cmd string) (bool, string) {
	res := wm.postIPCRequest(ipcRequest{Command: cmd})
	return res.ok, res.err
}

// postIPCRequest sends a mutating IPC command to the main event loop via a
// PAPYRWM_IPC_COMMAND ClientMessage carrying only the request ID, and waits up
// to 2 seconds for the event loop to execute it.
func (wm *PapyrWM) postIPCRequest(req ipcRequest) ipcResult {
	if wm.xDead.Load() || wm.X == nil || wm.ipcCommandAtom == 0 {
		return ipcResult{ok: false, err: "window manager is shutting down"}
	}

	reqID := wm.ipcNextID.Add(1)
	if reqID == 0 {
		reqID = wm.ipcNextID.Add(1)
	}

	replyCh := make(chan ipcResult, 1)
	wm.ipcPending.Store(reqID, ipcCall{
		cmd:    req.Command,
		arg:    req.Arg,
		target: req.Target,
		reply:  replyCh,
	})
	defer wm.ipcPending.Delete(reqID)

	cm, err := xevent.NewClientMessage(32, wm.X.RootWin(), wm.ipcCommandAtom, int(reqID))
	if err != nil {
		return ipcResult{ok: false, err: err.Error()}
	}

	err = xproto.SendEventChecked(wm.X.Conn(), false, wm.X.RootWin(),
		xproto.EventMaskSubstructureRedirect, string(cm.Bytes())).Check()
	if err != nil {
		return ipcResult{ok: false, err: err.Error()}
	}

	select {
	case res := <-replyCh:
		return res
	case <-time.After(2 * time.Second):
		return ipcResult{ok: false, err: "timeout waiting for event loop execution"}
	}
}

// handleIPCCommand looks up the pending IPC call by request ID in data32[0]
// and executes the mutating command on the main event loop thread.
func (wm *PapyrWM) handleIPCCommand(e xevent.ClientMessageEvent) {
	reqID := e.Data.Data32[0]
	callVal, ok := wm.ipcPending.Load(reqID)
	if !ok {
		return
	}
	call, ok := callVal.(ipcCall)
	if !ok {
		return
	}
	wm.debugf("IPC command: %s (reqID=%d)", call.cmd, reqID)

	var (
		cmdData json.RawMessage
		cmdErr  error
	)
	if wm.plugins != nil {
		if entry, cmd, found := wm.plugins.lookupIPCCommand(call.cmd); found {
			if !entry.enabled.Load() {
				call.reply <- ipcResult{ok: false, err: fmt.Sprintf("plugin %q is disabled", entry.plugin.ID())}
				return
			}
			cmdData, cmdErr = cmd.Run(wm, ipcRequest{Command: call.cmd, Arg: call.arg, Target: call.target})
			if cmdErr != nil {
				call.reply <- ipcResult{ok: false, err: cmdErr.Error()}
			} else {
				call.reply <- ipcResult{ok: true, data: cmdData}
			}
			return
		}
	}

	switch call.cmd {
	case "plugins-popup":
		cmdErr = wm.openPluginDrawer()
	case "enable-plugin", "disable-plugin", "toggle-plugin":
		var info PluginInfo
		switch call.cmd {
		case "enable-plugin":
			info, cmdErr = wm.SetPluginEnabled(call.target, true, true)
		case "disable-plugin":
			info, cmdErr = wm.SetPluginEnabled(call.target, false, true)
		case "toggle-plugin":
			info, cmdErr = wm.TogglePlugin(call.target, true)
		}
		if cmdErr == nil {
			cmdData, _ = json.Marshal(info)
		}
	case "focus-left":
		wm.ScrollLeft()
	case "focus-right":
		wm.ScrollRight()
	case "pan-left":
		wm.PanLeft()
	case "pan-right":
		wm.PanRight()
	case "pan-home":
		wm.PanHome()
	case "pan-end":
		wm.PanEnd()
	case "move-left":
		wm.MoveFocusedLeft()
	case "move-right":
		wm.MoveFocusedRight()
	case "cycle-width":
		wm.CycleWidth()
	case "close-window":
		wm.CloseFocusedWindow()
	case "quit":
		wm.Quit()
	case "reload":
		cmdErr = wm.reloadConfigFromDisk()
	case "restart":
		wm.Restart()
	case "save-session":
		if err := wm.SaveSession(); err != nil {
			cmdErr = err
		}
	case "clear-session":
		wm.ClearSession()
	default:
		wm.debugf("IPC: unknown command: %s", call.cmd)
		cmdErr = fmt.Errorf("unknown command: %s", call.cmd)
	}

	if cmdErr != nil {
		call.reply <- ipcResult{ok: false, err: cmdErr.Error()}
	} else {
		call.reply <- ipcResult{ok: true, data: cmdData}
	}
}
