package wm

import (
	"bufio"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
)

// TestGuardrail_DependencyBudget enforces PapyrWM's minimalist dependency budget:
// at most 3 direct Go modules in go.mod.
func TestGuardrail_DependencyBudget(t *testing.T) {
	const maxDirectDeps = 3

	f, err := os.Open(repoRootPath(t, "go.mod"))
	if err != nil {
		t.Fatalf("open go.mod: %v", err)
	}
	defer f.Close()

	var direct []string
	inRequire := false
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "require (") {
			inRequire = true
			continue
		}
		if inRequire && line == ")" {
			inRequire = false
			continue
		}
		if inRequire {
			if !strings.Contains(line, "// indirect") {
				direct = append(direct, strings.Fields(line)[0])
			}
			continue
		}
		if strings.HasPrefix(line, "require ") && !strings.Contains(line, "// indirect") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				direct = append(direct, fields[1])
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	if len(direct) > maxDirectDeps {
		t.Fatalf("direct dependency budget exceeded: got %d (%v), max %d", len(direct), direct, maxDirectDeps)
	}
}

// TestGuardrail_ZeroCGo verifies no Go source file in the repository imports "C".
func TestGuardrail_ZeroCGo(t *testing.T) {
	root := repoRoot()
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "bin" || name == "test-artifacts" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range file.Imports {
			if imp.Path.Value == `"C"` {
				t.Errorf("CGo import \"C\" found in %s", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
}

// TestGuardrail_CleanWMStateAfterRelease checks that releasing decoration
// resources and unmanaging all windows leaves no leftover WM state.
func TestGuardrail_CleanWMStateAfterRelease(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	win := xproto.Window(0x42)
	frame := &Frame{FrameID: 0x100, ClientID: win}
	wm.Windows = []xproto.Window{win}
	wm.Frames[win] = frame
	wm.frameToClient[frame.FrameID] = win
	wm.suppressUnmap[win] = 1
	wm.pressedFrame = frame
	wm.titleFont = &titleFont{}

	wm.unmanage(win)
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}

// TestGuardrail_SignalShutdownNoGoroutineLeak verifies installSignalShutdown
// exits its goroutine cleanly when stopped.
func TestGuardrail_SignalShutdownNoGoroutineLeak(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	// Warm up Go's one-time os/signal.loop() runtime goroutine before measuring.
	wm.installSignalShutdown()()
	before := runtime.NumGoroutine()
	stop := wm.installSignalShutdown()
	stop()
	assertNoGoroutineLeak(t, before)
}

// TestGuardrail_IPCServerNoGoroutineLeak verifies StartIPC + Stop cleans up
// both the acceptLoop goroutine and the Unix socket file.
func TestGuardrail_IPCServerNoGoroutineLeak(t *testing.T) {
	before := runtime.NumGoroutine()
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	sock := filepath.Join(t.TempDir(), "papyrwm-test.sock")

	s, err := StartIPC(wm, sock)
	if err != nil {
		t.Fatalf("StartIPC: %v", err)
	}
	s.Stop()
	s.Stop() // idempotent

	if _, err := os.Stat(sock); !os.IsNotExist(err) {
		t.Errorf("socket file still exists after Stop(): %v", err)
	}
	assertNoGoroutineLeak(t, before)
}
