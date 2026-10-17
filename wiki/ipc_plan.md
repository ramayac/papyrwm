# IPC / Control Socket Plan

**Status:** ✅ Implemented v1 | **Date:** 2026-10-16

## Motivation

PapyrWM provides an IPC mechanism to query and control the running window manager from external scripts, tools, and `papyrwm-ctl`.

| WM | IPC Mechanism |
|----|---------------|
| i3 | Unix socket at `~/.i3/ipc.sock` + `i3-msg` CLI |
| sway | Unix socket at `$SWAYSOCK` + `swaymsg` CLI |
| bspwm | Unix socket at `$BSPWM_SOCKET` + `bspc` CLI |
| herbstluftwm | Unix socket + `herbstclient` CLI |
| dwm | No built-in IPC (patches use X properties or FIFOs) |

## Design

### Transport: Unix domain socket

```
Socket path: ${XDG_RUNTIME_DIR}/papyrwm-<display>.sock
Fallback:    ~/.config/papyrwm/papyrwm-<display>.sock
Permissions: 0600 (user-only, same as config/session files)
Protocol:    Newline-delimited JSON (one JSON object per line)
```

### Protocol Schema

Every request is a single JSON object on one line:
`{"command":"<cmd>"}`

Every response is a single JSON object on one line:
`{"ok": <bool>, "error": "<string, optional>", "data": <object, optional>}`

Examples:
```
→ {"command":"focus-left"}
← {"ok":true}

→ {"command":"list-windows"}
← {"ok":true,"data":{"windows":[{"id":2097156,"focused":true,"width_ratio":0.5}],"total":1,"focused_idx":0}}

→ {"command":"reload"}
← {"ok":false,"error":"config.json:12: invalid character '}'"}
```

### Commands

| Command | Args | Response schema | Execution Model |
|---|---|---|---|
| `focus-left` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `focus-right` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `focus-workspace` | `n` (int) | `ok` | *(Future)* |
| `cycle-width` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `set-width` | `ratio` (float) | `ok` | *(Future)* |
| `close-window` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `quit` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `reload` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `save-session` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `clear-session` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `list-windows` | — | `ok`, `data: {windows, total, focused_idx}` | Lock-free atomic snapshot |
| `list-workspaces` | — | `ok`, `data: {workspaces[]}` | *(Future)* |
| `get-focused` | — | `ok`, `data: {id, idx, width_ratio}` | Lock-free atomic snapshot |

### Decision Records

- **#37 (Per-Display Socket Path):** Rather than a single fixed `ipc.sock` path that collides when multiple X displays run concurrently (e.g. Xephyr, Docker, multiple seats), the socket name incorporates the display number: `${XDG_RUNTIME_DIR}/papyrwm-<disp>.sock` (e.g., `papyrwm-0.sock`, `papyrwm-1.sock`). `StartIPC` checks if an existing socket is alive by dialing first before unlinking.
- **#4 (Lock-Free Snapshot vs `stateMu`):** Mutating state on the event loop while concurrently querying window lists from IPC goroutines previously led to data races and deadlocks. `stateMu` has been completely removed in favor of an `atomic.Pointer[ipcSnapshot]` (`publishIPCSnapshot`) published by the event loop at the end of each `Relayout`. Reader queries read the immutable snapshot with zero locks.
- **#38 (Synchronous Request-Reply for Mutating Commands):** Mutating commands (`reload`, `close-window`, etc.) pack a request ID into `data32[0]` of the `PAPYRWM_IPC_COMMAND` ClientMessage. The IPC goroutine registers a response channel in `ipcPending` and waits up to 2 seconds for execution to complete on the event loop, returning the actual success or failure to the client.

### Architecture

```go
// ipc.go

type IPCServer struct {
    listener net.Listener
    wm       *PapyrWM
    quitting atomic.Bool
}

func (s *IPCServer) Start(socketPath string) error {
    os.Remove(socketPath) // clean up stale socket from previous session
    listener, err := net.Listen("unix", socketPath)
    if err != nil {
        return fmt.Errorf("ipc: listen: %w", err)
    }
    if err := os.Chmod(socketPath, 0600); err != nil {
        return fmt.Errorf("ipc: chmod: %w", err)
    }
    s.listener = listener
    go s.acceptLoop()
    return nil
}

func (s *IPCServer) Stop() {
    s.quitting.Store(true)
    if s.listener != nil {
        s.listener.Close()
    }
}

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

func (s *IPCServer) handleConn(conn net.Conn) {
    defer conn.Close()
    scanner := bufio.NewScanner(conn)
    // Increase buffer for large list-windows responses.
    scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
    for scanner.Scan() {
        line := scanner.Bytes()
        var req struct {
            Command string          `json:"command"`
            Args    json.RawMessage `json:"args,omitempty"`
        }
        if err := json.Unmarshal(line, &req); err != nil {
            writeResponse(conn, false, "invalid JSON: "+err.Error(), nil)
            continue
        }
        resp := s.wm.handleIPCCommand(req.Command, req.Args)
        fmt.Fprintln(conn, resp)
    }
}
```

### Thread safety model

IPC commands that mutate WM state must execute on the **main event loop
thread** (same pattern as `PAPYRWM_ANIM_TICK`). We use a second custom
ClientMessage: `PAPYRWM_IPC_COMMAND`.

```
IPC goroutine → ClientMessage → main event loop → execute command → response channel
```

```go
// In main.go event loop:
xevent.ClientMessageFun(func(X *xgbutil.XUtil, e xevent.ClientMessageEvent) {
    if e.Type == wm.ipcCommandAtom {
        wm.handleIPCClientMessage(e)
    }
}).Connect(X, root.Id)
```

Read-only commands (`list-windows`, `list-workspaces`, `get-focused`)
can execute directly from the IPC goroutine since they only read state.
They hold `wm.stateMu.RLock()`:

```go
type PapyrWM struct {
    // ...
    stateMu sync.RWMutex // protects Windows, FocusIdx, Workspaces for IPC reads
}
```

### CLI client: `papyrwm-ctl`

A lightweight shell script (or Go subcommand):

```bash
#!/bin/sh
# papyrwm-ctl — send commands to running PapyrWM instance
SOCK="${HOME}/.config/papyrwm/ipc.sock"
if [ $# -eq 0 ]; then
    echo "Usage: papyrwm-ctl <command> [args...]"
    echo ""
    echo "Commands:"
    echo "  focus-left          Focus previous window"
    echo "  focus-right         Focus next window"
    echo "  cycle-width         Cycle window width ratio"
    echo "  close-window        Close focused window"
    echo "  reload              Reload configuration"
    echo "  save-session        Save current session"
    echo "  clear-session       Clear session and close all windows"
    echo "  list-windows        List all windows with classes and widths"
    echo "  list-workspaces     List all workspaces"
    echo "  get-focused         Show focused window info"
    echo "  quit                Quit PapyrWM"
    exit 1
fi

# Build JSON request.
CMD="$1"
shift
if [ $# -gt 0 ]; then
    printf '{"command":"%s","args":%s}\n' "$CMD" "$*" | nc -U "$SOCK"
else
    printf '{"command":"%s"}\n' "$CMD" | nc -U "$SOCK"
fi
```

Or as a Go subcommand built into the same binary:
```bash
papyrwm --ctl focus-left
papyrwm --ctl cycle-width
papyrwm --ctl list-windows
```

### Session lifecycle

- **Startup:** `IPCServer` is created in `main()` after the X connection is established. The socket path is `configDir()/ipc.sock`. Any stale socket from a previous session is removed before listening.
- **Shutdown:** `IPCServer.Stop()` is called in `Quit()` before `os.Exit(0)`. The socket file is removed on clean shutdown.
- **Crash recovery:** The `os.Remove(socketPath)` at startup handles stale sockets from crashes.

### Security

- Socket permissions: `0600` — only the owning user can connect.
- No network binding — Unix socket only, never listens on TCP.
- No authentication — same model as i3, sway, bspwm. If an attacker can write to your `~/.config`, you are already fully compromised (they could edit your `autostart` or `config.json`).
- Commands are validated before dispatch — unknown commands return `{"ok":false,"error":"unknown command"}`.
- Mutating commands post to the event loop thread — no concurrent modification of `wm.Windows`.

### Files to create/modify

| File | Change |
|---|---|
| `ipc.go` | New file — `IPCServer`, accept loop, read-only command handlers |
| `ipc_test.go` | New file — socket creation, command roundtrip, read-only queries |
| `main.go` | Start IPC server in `main()`, `handleIPCClientMessage()`, `PAPYRWM_IPC_COMMAND` atom |
| `wm_lifecycle.go` | `Quit()` stops IPC server, removes socket |
| `main_test.go` | IPC command tests (mocked socket, read-only) |
| `Makefile` | Install `papyrwm-ctl` alongside `papyrwm` |
| `README.md` | IPC/client documentation |

### Depends on

- A1 (code extraction) — keeps `main.go` manageable when adding IPC atom and handler.
- C1 (workspaces) — IPC should support workspace commands from day one.
- C3 (config reload) — IPC `reload` command is the primary reload trigger.

### Open questions

1. **Buffered vs. unbuffered?** Start with newline-delimited (easy to test with `nc -U`). Consider a length-prefixed binary protocol if performance becomes an issue (unlikely).
2. **Subscribe to events?** i3 supports event subscriptions (`-t subscribe`). For v1, polling `list-windows` is sufficient. Add subscriptions in v1.1 if needed.
3. **Multiple concurrent connections?** Yes — the accept loop handles multiple clients. Read-only commands are safe; mutating commands are serialized through the event loop.
