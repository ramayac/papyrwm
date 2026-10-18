//go:build integration
// +build integration

package wm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/icccm"

	"papyrwm/internal/mockcolors"
)

var (
	mockBinOnce sync.Once
	mockBinPath string
)

func getMockBinary(t *testing.T) string {
	mockBinOnce.Do(func() {
		bin := filepath.Join(os.TempDir(), fmt.Sprintf("papyr-mock-test-%d", os.Getpid()))
		cmd := exec.Command("go", "build", "-o", bin, repoRootPath(t, "cmd", "papyr-mock"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("failed to build papyr-mock for tests: %v\n%s", err, string(out))
		}
		mockBinPath = bin
	})
	return mockBinPath
}

// spawnMock builds (if needed) and starts a papyr-mock client on the current DISPLAY.
func spawnMock(t *testing.T, name string, flags ...string) *exec.Cmd {
	t.Helper()

	bin := getMockBinary(t)
	args := append([]string{"-name", name}, flags...)
	// Pass the colour explicitly so assertRibbonOrder checks exactly what the
	// mock painted. Names unknown to mockcolors render grey and fail colour checks.
	if !strings.Contains(strings.Join(flags, " "), "-color") {
		if hexCol, ok := mockcolors.Lookup(name); ok {
			args = append(args, "-color", hexCol)
		}
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = os.Environ()

	if err := cmd.Start(); err != nil {
		t.Fatalf("spawnMock failed to start %s: %v", name, err)
	}

	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})

	// Wait up to 2 seconds for the window to appear on the root window
	display := os.Getenv("DISPLAY")
	X, err := xgbutil.NewConnDisplay(display)
	if err == nil {
		defer X.Conn().Close()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			tree, err := xproto.QueryTree(X.Conn(), X.RootWin()).Reply()
			if err == nil {
				for _, child := range tree.Children {
					wmName, _ := icccm.WmNameGet(X, child)
					if wmName == name {
						return cmd
					}
					cls, _ := icccm.WmClassGet(X, child)
					if cls != nil && (cls.Class == name || cls.Instance == name) {
						return cmd
					}
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	return cmd
}

type windowPosition struct {
	name   string
	win    xproto.Window
	rootX  int16
	rootY  int16
	width  uint16
	height uint16
}

// assertRibbonOrder verifies that windows appear on screen in the expected left-to-right order.
// It checks root-relative X coordinates and pixel colours.
func assertRibbonOrder(t *testing.T, X *xgbutil.XUtil, expectedNames ...string) {
	t.Helper()

	tree, err := xproto.QueryTree(X.Conn(), X.RootWin()).Reply()
	if err != nil {
		t.Fatalf("assertRibbonOrder: QueryTree failed: %v", err)
	}

	var found []windowPosition
	for _, child := range tree.Children {
		geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(child)).Reply()
		if err != nil {
			continue
		}
		// Check for mock window directly or as framed child
		childTree, err := xproto.QueryTree(X.Conn(), child).Reply()
		targetWin := child
		mockName := ""

		if err == nil && len(childTree.Children) > 0 {
			for _, subChild := range childTree.Children {
				name, _ := icccm.WmNameGet(X, subChild)
				if name != "" {
					mockName = name
					targetWin = child // use frame geometry for positioning
					break
				}
			}
		}
		if mockName == "" {
			name, _ := icccm.WmNameGet(X, child)
			if name != "" {
				mockName = name
			}
		}

		matched := false
		for _, exp := range expectedNames {
			if mockName == exp {
				matched = true
				break
			}
		}
		if matched {
			trans, err := xproto.TranslateCoordinates(X.Conn(), targetWin, X.RootWin(), 0, 0).Reply()
			if err == nil {
				found = append(found, windowPosition{
					name:   mockName,
					win:    targetWin,
					rootX:  trans.DstX,
					rootY:  trans.DstY,
					width:  geom.Width,
					height: geom.Height,
				})
			}
		}
	}

	if len(found) != len(expectedNames) {
		t.Fatalf("assertRibbonOrder: found %d matching windows, expected %d", len(found), len(expectedNames))
	}

	sort.Slice(found, func(i, j int) bool {
		return found[i].rootX < found[j].rootX
	})

	for i, exp := range expectedNames {
		if found[i].name != exp {
			t.Errorf("assertRibbonOrder: window at index %d is %q (rootX=%d), expected %q",
				i, found[i].name, found[i].rootX, exp)
		}
	}

	// Verify pixel colors at center of each window
	for _, pos := range found {
		hexCol, ok := mockcolors.Lookup(pos.name)
		if !ok {
			t.Errorf("assertRibbonOrder: no colour for %q in internal/mockcolors", pos.name)
			continue
		}
		val, _ := strconv.ParseUint(hexCol, 16, 32)
		expectedR := byte((val >> 16) & 0xff)
		expectedG := byte((val >> 8) & 0xff)
		expectedB := byte(val & 0xff)

		centerX := pos.rootX + int16(pos.width/2)
		centerY := pos.rootY + int16(pos.height/2)
		if centerX >= 0 && centerY >= 0 && centerX < 1280 && centerY < 720 {
			img, err := xproto.GetImage(X.Conn(), xproto.ImageFormatZPixmap,
				xproto.Drawable(X.RootWin()), centerX, centerY, 1, 1, 0xffffffff).Reply()
			if err == nil && len(img.Data) >= 3 {
				// X11 ZPixmap 24/32-bit: B, G, R
				actualB := img.Data[0]
				actualG := img.Data[1]
				actualR := img.Data[2]

				// Allow small tolerance for antialiasing/rendering
				diffR := int(actualR) - int(expectedR)
				diffG := int(actualG) - int(expectedG)
				diffB := int(actualB) - int(expectedB)
				if diffR < 0 {
					diffR = -diffR
				}
				if diffG < 0 {
					diffG = -diffG
				}
				if diffB < 0 {
					diffB = -diffB
				}

				if diffR > 10 || diffG > 10 || diffB > 10 {
					t.Errorf("assertRibbonOrder: pixel check for %s at (%d,%d): got #%02x%02x%02x, expected #%02x%02x%02x",
						pos.name, centerX, centerY, actualR, actualG, actualB, expectedR, expectedG, expectedB)
				}
			}
		}
	}
}

func TestIntegration_MockRibbonOrder(t *testing.T) {
	display, cleanup := startXvfb(t)
	defer cleanup()

	X, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatalf("failed to connect to Xvfb %s: %v", display, err)
	}
	defer X.Conn().Close()

	// Spawn red, green, blue mocks
	spawnMock(t, "red")
	spawnMock(t, "green")
	spawnMock(t, "blue")

	// Query windows and arrange in mock WM
	time.Sleep(300 * time.Millisecond)

	tree, err := xproto.QueryTree(X.Conn(), X.RootWin()).Reply()
	if err != nil {
		t.Fatalf("QueryTree failed: %v", err)
	}

	var mockWins []xproto.Window
	nameMap := make(map[xproto.Window]string)
	for _, child := range tree.Children {
		name, _ := icccm.WmNameGet(X, child)
		if name == "red" || name == "green" || name == "blue" {
			mockWins = append(mockWins, child)
			nameMap[child] = name
		}
	}

	if len(mockWins) != 3 {
		t.Fatalf("expected 3 mock windows, found %d", len(mockWins))
	}

	// Order them red, green, blue
	order := []string{"red", "green", "blue"}
	var orderedWins []xproto.Window
	for _, name := range order {
		for _, w := range mockWins {
			if nameMap[w] == name {
				orderedWins = append(orderedWins, w)
				break
			}
		}
	}

	wm := &PapyrWM{
		X:              X,
		Cfg:            DefaultConfig(),
		ScreenWidth:    1280,
		ScreenHeight:   720,
		BgColor:        0x000000,
		BorderActive:   0xFFD700,
		BorderInactive: 0x996515,
		Windows:        orderedWins,
	}

	// Layout and position them
	wm.Relayout()
	time.Sleep(200 * time.Millisecond)

	assertRibbonOrder(t, X, "red", "green", "blue")
}
