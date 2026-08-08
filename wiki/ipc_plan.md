# IPC / Control Socket Plan

**Status:** 🔲 Planned | **Target:** Phase 1 (gold release) | **Date:** 2026-08-08

## Motivation

PapyrWM has no way to query or control the running WM from outside.
Every mainstream WM provides an IPC mechanism:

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
Socket path: ~/.config/papyrwm/ipc.sock
Permissions: 0600 (user-only, same as config/session files)
Protocol:    Newline-delimited JSON (one JSON object per line)
```

### Protocol

Every request is a single JSON object on one line. Every response is a
single JSON object on one line. The connection stays open for multiple
commands (like i3).

```
→ {"command":"focus-left"}
← {"ok":true}

→ {"command":"cycle-width"}
← {"ok":true,"ratio":0.75}

→ {"command":"list-windows"}
← {"ok":true,"windows":[{"class":"Konsole","width_ratio":0.50},...]}

→ {"command":"quit"}
← {"ok":true}
(server closes connection)
```

### Commands

| Command | Args | Response fields | Thread-safe? |
|---|---|---|---|
| `focus-left` | — | `ok` | Posts to event loop |
| `focus-right` | — | `ok` | Posts to event loop |
| `focus-workspace` | `n` (int) | `ok` | Posts to event loop |
| `cycle-width` | — | `ok`, `ratio` | Posts to event loop |
| `set-width` | `ratio` (float) | `ok` | Posts to event loop |
| `close-window` | — | `ok` | Posts to event loop |
| `quit` | — | `ok` | Posts to event loop |
| `reload` | — | `ok` | Posts to event loop |
| `save-session` | — | `ok` | Posts to event loop |
| `clear-session` | — | `ok` | Posts to event loop |
| `list-windows` | — | `ok`, `windows[]` | Read-only |
| `list-workspaces` | — | `ok`, `workspaces[]` | Read-only |
| `get-focused` | — | `ok`, `idx`, `class` | Read-only |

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
