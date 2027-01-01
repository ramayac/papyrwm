---
status: current
description: "Unix-socket IPC and papyrwm-ctl commands (implemented v1)."
created: 2026-08-08
updated: 2026-12-31
tags: [ipc, papyrwm-ctl]
---
# IPC / Control Socket Plan

**Status:** ✅ Implemented | **Updated:** 2026-12-31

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
`{"command":"<cmd>"}` (with optional `"arg":<int>` or `"target":"<string>"`).

Every response is a single JSON object on one line:
`{"ok": <bool>, "error": "<string, optional>", "data": <object, optional>}`

Examples:
```
→ {"command":"focus-left"}
← {"ok":true}

→ {"command":"workspace","arg":2}
← {"ok":true}

→ {"command":"list-windows"}
← {"ok":true,"data":{"active_workspace":1,"focused_idx":0,"total":1,"total_workspaces":5,"windows":[{"id":2097156,"focused":true,"width_ratio":0.5}]}}

→ {"command":"reload"}
← {"ok":false,"error":"config.json:12: invalid character '}'"}
```

### Commands

| Command | Args | Response schema | Execution Model |
|---|---|---|---|
| `focus-left` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `focus-right` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `pan-left` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `pan-right` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `pan-home` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `pan-end` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `move-left` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `move-right` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `workspace` | `arg` (1-based int) | `ok`, `error?` | Event loop (ClientMessage) |
| `move-to-workspace` | `arg` (1-based int) | `ok`, `error?` | Event loop (ClientMessage) |
| `cycle-width` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `set-width` | `ratio` (float) | `ok` | *(Future)* |
| `close-window` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `quit` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `reload` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `restart` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `save-session` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `clear-session` | — | `ok`, `error?` | Event loop (ClientMessage) |
| `list-windows` | — | `ok`, `data: {windows, total, focused_idx, camera_idx, camera_detached, active_workspace, total_workspaces}` | Lock-free atomic snapshot |
| `get-focused` | — | `ok`, `data: {id, idx, width_ratio}` | Lock-free atomic snapshot |
| `list-plugins` | — | `ok`, `data: {plugins[], total}` | Lock-free atomic snapshot |
| `enable-plugin` | `target` (plugin ID) | `ok`, `data: PluginInfo`, `error?` | Event loop + atomic `config.json` save |
| `disable-plugin` | `target` (plugin ID) | `ok`, `data: PluginInfo`, `error?` | Event loop + atomic `config.json` save |
| `toggle-plugin` | `target` (plugin ID) | `ok`, `data: PluginInfo`, `error?` | Event loop + atomic `config.json` save |
| `plugins-popup` | — | `ok`, `error?` | Event loop (`Mod4-p` drawer) |
| `theme-picker` | — | `ok`, `error?` | Event loop (`theme_picker` plugin) |
| `overview` | — | `ok`, `error?` | Event loop (`window_overview` plugin) |
| `minimap` | — | `ok`, `data: {visible}`, `error?` | Event loop (`minimap` plugin) |
| `screenshot` | `target?` (`root`\|`window`\|`panorama`) | `ok`, `data: {path, mode, width, height}`, `error?` | Event loop (`screenshots` plugin) |
| `debug-snapshot` | — | `ok`, `data: DebugSnapshot`, `error?` | Event loop (`debug_session` plugin) |
| `spawn-test-window` | `target?` (color/label) | `ok`, `data: {name, color, binary}`, `error?` | Event loop (`spawn_test_windows` plugin) |
| `ui-test` | — | `ok`, `data: {visible}`, `error?` | Event loop (`ui_test_window` plugin) |

### Decision Records

- **#37 (Per-Display Socket Path):** Rather than a single fixed `ipc.sock` path that collides when multiple X displays run concurrently (e.g. Xephyr, Docker, multiple seats), the socket name incorporates the display number: `${XDG_RUNTIME_DIR}/papyrwm-<disp>.sock` (e.g., `papyrwm-0.sock`, `papyrwm-1.sock`). `StartIPC` checks if an existing socket is alive by dialing first before unlinking.
- **#4 (Lock-Free Snapshot vs `stateMu`):** Mutating state on the event loop while concurrently querying window lists from IPC goroutines previously led to data races and deadlocks. `stateMu` has been completely removed in favor of an `atomic.Pointer[ipcSnapshot]` (`publishIPCSnapshot`) published by the event loop at the end of each `Relayout`. Reader queries read the immutable snapshot with zero locks.
- **#38 (Synchronous Request-Reply for Mutating Commands):** Mutating commands (`reload`, `close-window`, etc.) pack a request ID into `data32[0]` of the `PAPYRWM_IPC_COMMAND` ClientMessage. The IPC goroutine registers a response channel in `ipcPending` and waits up to 2 seconds for execution to complete on the event loop, returning the actual success or failure to the client.

### Architecture

```go
// ipc.go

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

func StartIPC(wm *PapyrWM, socketPath string) (*IPCServer, error) {
    // 1. Dial-check existing socket; unlink stale socket only if fs.ModeSocket.
    // 2. Listen inside a 0700 temp dir, chmod 0600, and atomically rename.
    // 3. Start acceptLoop() bounded to 16 concurrent connections.
    ...
}

func (s *IPCServer) Stop() {
    // Closes listener, closes all active client connections, waits on wg,
    // and removes s.socketPath if it is a socket.
}

func (s *IPCServer) handleConn(conn net.Conn) {
    // Reads newline-delimited JSON with 5s read/write deadlines (64 KiB-1 MiB buffer)
    // and dispatches read-only queries or mutating ClientMessage commands.
}
```

### Thread safety model

Mutating IPC commands execute on the **main event loop thread** via
`PAPYRWM_IPC_COMMAND` and return completion over a per-request channel.

```
IPC goroutine → ClientMessage(reqID+command) → event loop executes → response channel
```

Read-only commands (`list-windows`, `get-focused`) do not lock live WM state.
They read an immutable `atomic.Pointer[ipcSnapshot]` published by the event
loop (`publishIPCSnapshot`) after relayout and focus changes.

### CLI client: `papyrwm-ctl`

The project ships a shell client script at [`papyrwm-ctl`](../papyrwm-ctl).
It derives the socket from `DISPLAY` and prefers:

1. `${XDG_RUNTIME_DIR}/papyrwm-<display>.sock`
2. `~/.config/papyrwm/papyrwm-<display>.sock`
3. legacy fallback `~/.config/papyrwm/ipc.sock` (compat)

It validates commands before socket I/O, connects via `socat`, `nc`, or `python3` stdlib `AF_UNIX`, sends a one-line JSON request, and exits non-zero when reply includes `"ok":false`.

### Session lifecycle

- **Startup:** `main()` computes `ipcSocketPath()` from `DISPLAY` and starts
  `IPCServer` on that per-display path.
- **Shutdown:** `Quit()` stops IPC via `wm.ipcServer.Stop()` during teardown.
- **Crash recovery:** startup first dials the socket; if no listener answers,
  stale socket files are removed before binding.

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

## Related

- [plugin-system.md](plugin-system.md) — plugin-contributed IPC commands and disabled-plugin gating
- [keyboard-mappings.md](keyboard-mappings.md) — keyboard equivalents of IPC commands
- [functional_core_plan.md](functional_core_plan.md) — workspace IPC commands and E2E tests
