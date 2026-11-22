package wm

import (
	"encoding/binary"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/icccm"
)

func testWindowTypeAtoms() windowTypeAtoms {
	return windowTypeAtoms{
		Desktop:      101,
		Dock:         102,
		Toolbar:      103,
		Menu:         104,
		Utility:      105,
		Splash:       106,
		Dialog:       107,
		DropdownMenu: 108,
		PopupMenu:    109,
		Tooltip:      110,
		Notification: 111,
		Combo:        112,
		DND:          113,
	}
}

func TestClassifyWindow(t *testing.T) {
	atoms := testWindowTypeAtoms()
	const (
		winID    xproto.Window = 0x1000
		parentID xproto.Window = 0x2000
		normal   xproto.Atom   = 999
	)

	cases := []struct {
		name       string
		in         windowClassifyInput
		wantKind   windowKind
		wantParent xproto.Window
	}{
		{
			name:     "plain normal window",
			in:       windowClassifyInput{Window: winID, Width: 800, Height: 600, WindowTypes: []xproto.Atom{normal}},
			wantKind: windowManaged,
		},
		{
			name:     "bare 1x1 test window without client leader stays managed",
			in:       windowClassifyInput{Window: winID, Width: 1, Height: 1},
			wantKind: windowManaged,
		},
		{
			name:     "override-redirect passthrough",
			in:       windowClassifyInput{Window: winID, OverrideRedirect: true, Width: 200, Height: 30},
			wantKind: windowPassthrough,
		},
		{
			name:     "InputOnly passthrough",
			in:       windowClassifyInput{Window: winID, InputOnly: true, Width: 10, Height: 10},
			wantKind: windowPassthrough,
		},
		{
			name:     "tiny self-referencing group-leader helper passthrough",
			in:       windowClassifyInput{Window: winID, ClientLeader: winID, Width: 10, Height: 10, WindowTypes: []xproto.Atom{normal}},
			wantKind: windowPassthrough,
		},
		{
			name:     "normal-sized window with self client leader stays managed",
			in:       windowClassifyInput{Window: winID, ClientLeader: winID, Width: 640, Height: 480, WindowTypes: []xproto.Atom{normal}},
			wantKind: windowManaged,
		},
		{
			name:     "EWMH dock passthrough",
			in:       windowClassifyInput{Window: winID, Width: 1920, Height: 24, WindowTypes: []xproto.Atom{atoms.Dock}},
			wantKind: windowPassthrough,
		},
		{
			name:     "EWMH desktop passthrough",
			in:       windowClassifyInput{Window: winID, Width: 1920, Height: 1080, WindowTypes: []xproto.Atom{atoms.Desktop}},
			wantKind: windowPassthrough,
		},
		{
			name:     "EWMH popup menu does not steal focus even with WM_TRANSIENT_FOR",
			in:       windowClassifyInput{Window: winID, TransientFor: parentID, Width: 220, Height: 180, WindowTypes: []xproto.Atom{atoms.PopupMenu}},
			wantKind: windowPopup,
		},
		{
			name:     "EWMH dropdown menu popup",
			in:       windowClassifyInput{Window: winID, Width: 200, Height: 150, WindowTypes: []xproto.Atom{atoms.DropdownMenu}},
			wantKind: windowPopup,
		},
		{
			name:     "EWMH tooltip popup",
			in:       windowClassifyInput{Window: winID, Width: 120, Height: 24, WindowTypes: []xproto.Atom{atoms.Tooltip}},
			wantKind: windowPopup,
		},
		{
			name:     "EWMH notification popup",
			in:       windowClassifyInput{Window: winID, Width: 300, Height: 80, WindowTypes: []xproto.Atom{atoms.Notification}},
			wantKind: windowPopup,
		},
		{
			name:       "EWMH dialog without WM_TRANSIENT_FOR",
			in:         windowClassifyInput{Window: winID, Width: 400, Height: 300, WindowTypes: []xproto.Atom{atoms.Dialog}},
			wantKind:   windowDialog,
			wantParent: 0,
		},
		{
			name:       "EWMH utility with WM_TRANSIENT_FOR preserves parent",
			in:         windowClassifyInput{Window: winID, TransientFor: parentID, Width: 300, Height: 400, WindowTypes: []xproto.Atom{atoms.Utility}},
			wantKind:   windowDialog,
			wantParent: parentID,
		},
		{
			name:       "EWMH splash dialog",
			in:         windowClassifyInput{Window: winID, Width: 500, Height: 300, WindowTypes: []xproto.Atom{atoms.Splash}},
			wantKind:   windowDialog,
			wantParent: 0,
		},
		{
			name:       "ICCCM WM_TRANSIENT_FOR only",
			in:         windowClassifyInput{Window: winID, TransientFor: parentID, Width: 320, Height: 200},
			wantKind:   windowDialog,
			wantParent: parentID,
		},
		{
			name:       "fixed-size WM_NORMAL_HINTS floats as dialog",
			in:         windowClassifyInput{Window: winID, Width: 300, Height: 350, FixedSize: true},
			wantKind:   windowDialog,
			wantParent: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotKind, gotParent := classifyWindow(tc.in, atoms)
			if gotKind != tc.wantKind || gotParent != tc.wantParent {
				t.Fatalf("classifyWindow() = (%v, 0x%x), want (%v, 0x%x)", gotKind, gotParent, tc.wantKind, tc.wantParent)
			}
		})
	}
}

func makeSizeHintsReply(flags, minW, minH, maxW, maxH uint32) *xproto.GetPropertyReply {
	buf := make([]byte, 72)
	binary.LittleEndian.PutUint32(buf[0:4], flags)
	binary.LittleEndian.PutUint32(buf[20:24], minW)
	binary.LittleEndian.PutUint32(buf[24:28], minH)
	binary.LittleEndian.PutUint32(buf[28:32], maxW)
	binary.LittleEndian.PutUint32(buf[32:36], maxH)
	return &xproto.GetPropertyReply{Format: 32, Value: buf}
}

func TestIsFixedSizeHints(t *testing.T) {
	both := uint32(icccm.SizeHintPMinSize | icccm.SizeHintPMaxSize)
	cases := []struct {
		name  string
		reply *xproto.GetPropertyReply
		want  bool
	}{
		{"nil reply", nil, false},
		{"short reply", &xproto.GetPropertyReply{Format: 32, Value: make([]byte, 16)}, false},
		{"wrong format", &xproto.GetPropertyReply{Format: 8, Value: make([]byte, 72)}, false},
		{"only PMinSize", makeSizeHintsReply(icccm.SizeHintPMinSize, 300, 200, 300, 200), false},
		{"only PMaxSize", makeSizeHintsReply(icccm.SizeHintPMaxSize, 300, 200, 300, 200), false},
		{"resizable range", makeSizeHintsReply(both, 200, 150, 800, 600), false},
		{"zero dimensions", makeSizeHintsReply(both, 0, 0, 0, 0), false},
		{"exact fixed size", makeSizeHintsReply(both, 300, 350, 300, 350), true},
		{"legacy 9-word reply fixed size", &xproto.GetPropertyReply{
			Format: 32,
			Value:  makeSizeHintsReply(both, 400, 250, 400, 250).Value[:36],
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isFixedSizeHints(tc.reply); got != tc.want {
				t.Fatalf("isFixedSizeHints() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCenterDialogRect(t *testing.T) {
	cases := []struct {
		sw, sh, ww, wh int
		wantX, wantY   int
	}{
		{1280, 720, 400, 300, 440, 210},
		{1280, 720, 1400, 900, 0, 0}, // oversized clamps to origin
		{1280, 720, 0, 0, 639, 359},  // zero size clamped to 1x1
		{800, 600, 800, 600, 0, 0},   // exact match
	}
	for _, tc := range cases {
		gx, gy := centerDialogRect(tc.sw, tc.sh, tc.ww, tc.wh)
		if gx != tc.wantX || gy != tc.wantY {
			t.Errorf("centerDialogRect(%d,%d,%d,%d) = (%d,%d), want (%d,%d)",
				tc.sw, tc.sh, tc.ww, tc.wh, gx, gy, tc.wantX, tc.wantY)
		}
	}
}

func TestDialogWorkspaceResolution(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Workspaces[2].Insert(0x100, 0, defaultWidthRatioIdx)
	wm.dialogs[0x200] = &floatingDialog{WinID: 0x200, Parent: 0x100, Workspace: 2}

	if got := wm.dialogWorkspace(0x100); got != 2 {
		t.Errorf("dialogWorkspace(managed on ws 2) = %d, want 2", got)
	}
	if got := wm.dialogWorkspace(0x200); got != 2 {
		t.Errorf("dialogWorkspace(nested dialog on ws 2) = %d, want 2", got)
	}
	if got := wm.dialogWorkspace(0x999); got != 0 {
		t.Errorf("dialogWorkspace(unknown parent) = %d, want active ws 0", got)
	}
	if got := wm.dialogWorkspace(0); got != 0 {
		t.Errorf("dialogWorkspace(0) = %d, want active ws 0", got)
	}
}
