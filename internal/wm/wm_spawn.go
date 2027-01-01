package wm

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// ---------------------------------------------------------------------------
// Process spawning
// ---------------------------------------------------------------------------

// Executor abstracts command execution for testability.
// The default implementation uses os/exec to spawn child processes with a
// sanitized environment.
type Executor interface {
	Exec(name string, args ...string) error
}

// OSExecutor is the default Executor that runs real commands.
type OSExecutor struct{}

// Exec runs the given command with a cleaned environment appropriate for
// child processes under the window manager.
func (OSExecutor) Exec(name string, args ...string) error {
	cmd := exec.Command(name, args...) // #nosec G204 -- intentional WM process launcher for user-configured commands
	cmd.Env = buildSpawnEnv(os.Environ(), os.Getenv("DISPLAY"))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// envVarStripped lists environment variable prefixes that are stripped from
// child process environments to prevent leaking the WM's display session.
// NOTE: DBUS_SESSION_BUS_ADDRESS is intentionally NOT stripped — many
// applications (Flatpak, notifications, file dialogs, PolKit) depend on it.
var envVarStripped = []string{
	"DISPLAY=",
	"WAYLAND_DISPLAY=",
	"WAYLAND_SOCKET=",
	"XDG_SESSION_TYPE=",
}

// buildSpawnEnv creates a sanitized environment for child processes.
// It strips WM-internal variables and adds the target DISPLAY along with
// flags to prevent shared-instance conflicts (MOZ_NO_REMOTE,
// ELECTRON_NO_ATTACH).
func buildSpawnEnv(parentEnv []string, targetDisplay string) []string {
	env := make([]string, 0, len(parentEnv))
	for _, e := range parentEnv {
		keep := true
		for _, p := range envVarStripped {
			if strings.HasPrefix(e, p) {
				keep = false
				break
			}
		}
		if keep {
			env = append(env, e)
		}
	}
	env = append(env, "DISPLAY="+targetDisplay)
	env = append(env, "MOZ_NO_REMOTE=1")
	env = append(env, "ELECTRON_NO_ATTACH=1")
	return env
}

func splitCommandLine(cmdline string) ([]string, error) {
	var parts []string
	var b strings.Builder
	var quote rune
	escaped := false
	for _, r := range cmdline {
		switch {
		case escaped:
			b.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t':
			if b.Len() > 0 {
				parts = append(parts, b.String())
				b.Reset()
			}
		default:
			b.WriteRune(r)
		}
	}
	if escaped || quote != 0 {
		return nil, fmt.Errorf("unterminated escape/quote in %q", cmdline)
	}
	if b.Len() > 0 {
		parts = append(parts, b.String())
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty command")
	}
	return parts, nil
}

func (wm *PapyrWM) launch(cmdline string) error {
	parts, err := splitCommandLine(cmdline)
	if err != nil {
		return err
	}
	return wm.Exec.Exec(parts[0], parts[1:]...)
}
