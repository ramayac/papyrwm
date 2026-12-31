package wm

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
)

func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }

func TestWindowRulesValidationAndMatching(t *testing.T) {
	invalidConfigs := []string{
		`{"rules":[{}]}`,
		`{"rules":[{"class":"Firefox"}]}`,
		`{"rules":[{"class":"Firefox","workspace":0}]}`,
		`{"workspaces":5,"rules":[{"class":"Firefox","workspace":6}]}`,
		`{"rules":[{"class":"Firefox","width_ratio":0}]}`,
		`{"rules":[{"class":"Firefox","width_ratio":1.5}]}`,
	}
	for _, raw := range invalidConfigs {
		if _, err := parseConfig([]byte(raw)); err == nil {
			t.Fatalf("expected parseConfig error for %s, got nil", raw)
		}
	}
	nanVal := math.NaN()
	if err := validateWindowRules([]WindowRule{{Class: "X", WidthRatio: &nanVal}}, 5); err == nil {
		t.Fatal("expected NaN width_ratio validation error")
	}

	rules := []WindowRule{
		{Class: "Firefox", Instance: "Navigator", Workspace: intPtr(3), WidthRatio: floatPtr(0.72)},
		{Class: "Firefox", Workspace: intPtr(2)},
		{Class: "copyq", Float: true},
	}
	ratios := []float64{0.25, 0.333, 0.50, 0.75}

	pl, ok := matchWindowRule(rules, "firefox", "navigator", ratios, 5)
	if !ok || !pl.HasWorkspace || pl.Workspace != 2 || !pl.HasRatioIdx || pl.RatioIdx != 3 || pl.Float {
		t.Fatalf("unexpected rule 0 match: %+v ok=%v", pl, ok)
	}
	pl2, ok := matchWindowRule(rules, "firefox", "dialog", ratios, 5)
	if !ok || pl2.Workspace != 1 {
		t.Fatalf("unexpected fallback Firefox match: %+v ok=%v", pl2, ok)
	}
	// When workspaces plugin is disabled (liveWorkspaces=1), target workspace clamps safely to 0.
	plClamped, ok := matchWindowRule(rules, "firefox", "navigator", ratios, 1)
	if !ok || plClamped.Workspace != 0 {
		t.Fatalf("expected workspace clamp to 0 when liveWorkspaces=1, got %+v", plClamped)
	}
	plFloat, ok := matchWindowRule(rules, "CopyQ", "copyq", ratios, 5)
	if !ok || !plFloat.Float {
		t.Fatalf("expected float match, got %+v ok=%v", plFloat, ok)
	}
	if _, ok := matchWindowRule(rules, "Alacritty", "alacritty", ratios, 5); ok {
		t.Fatal("unexpected match for Alacritty")
	}

	// Disabling window_rules bypasses rule matching without deleting rules from Config.
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	cfg := DefaultConfig()
	cfg.Rules = rules
	wm := newWM(nil, cfg, 1280, 720)
	if _, matched := wm.plugins.ResolvePlacement(wm, 1, "Firefox", "Navigator"); !matched {
		t.Fatal("expected enabled window_rules to match")
	}
	if _, err := wm.SetPluginEnabled(pluginIDWindowRules, false, false); err != nil {
		t.Fatal(err)
	}
	if _, matched := wm.plugins.ResolvePlacement(wm, 1, "Firefox", "Navigator"); matched {
		t.Fatal("disabled window_rules should not match")
	}
	if len(wm.Cfg.Rules) != 3 {
		t.Fatal("disabling window_rules should preserve configured rules slice")
	}
}

func TestWindowOverviewPureModelAndFiltering(t *testing.T) {
	ws0 := newWorkspace()
	ws0.Insert(10, 0, 2)
	ws0.Insert(11, 1, 2)
	ws0.FocusIdx = 1
	ws1 := newWorkspace() // empty workspace skipped
	ws2 := newWorkspace()
	ws2.Insert(20, 0, 2)

	titles := map[xproto.Window]string{
		10: "Alpha Browser",
		11: "Kitty Terminal",
		20: "FastTracker Studio",
		30: "CopyQ Clipboard",
	}
	minimized := map[xproto.Window]bool{20: true}
	floating := []overviewFloating{{WinID: 30, Workspace: 1}}

	rows, sel, initPos := buildOverviewRows([]*Workspace{ws0, ws1, ws2}, 0, titles, minimized, floating, 0, "")
	// Expect: [hdr ws1, win10, win11, hdr ws2, dlg30, hdr ws3, win20] => 7 rows, 4 selectable, initPos=1 (win11).
	if len(rows) != 7 || len(sel) != 4 || initPos != 1 {
		t.Fatalf("unexpected overview rows=%d sel=%d initPos=%d", len(rows), len(sel), initPos)
	}
	if !strings.Contains(rows[0].label, "(active)") || !strings.HasPrefix(rows[2].label, "* ") || !strings.Contains(rows[4].label, "[floating]") || !strings.Contains(rows[6].label, "[collapsed]") {
		t.Fatalf("unexpected row labels: %+v", rows)
	}

	// When a floating dialog is focused on the active workspace, initial selection points to it.
	_, _, dlgPos := buildOverviewRows([]*Workspace{ws0, ws1, ws2}, 1, titles, minimized, floating, 30, "")
	if dlgPos != 2 {
		t.Fatalf("expected initialSel=2 on focused floating dialog, got %d", dlgPos)
	}

	// Substring filter by title ("kitty") narrows to win11.
	fRows, fSel, _ := buildOverviewRows([]*Workspace{ws0, ws1, ws2}, 0, titles, minimized, floating, 0, "KITTY")
	if len(fSel) != 1 || fRows[fSel[0]].winID != 11 {
		t.Fatalf("title filter failed: rows=%+v sel=%v", fRows, fSel)
	}

	// Substring filter by "floating" narrows to CopyQ floating window.
	flRows, flSel, _ := buildOverviewRows([]*Workspace{ws0, ws1, ws2}, 0, titles, minimized, floating, 0, "floating")
	if len(flSel) != 1 || flRows[flSel[0]].winID != 30 || !flRows[flSel[0]].floating {
		t.Fatalf("floating filter failed: rows=%+v sel=%v", flRows, flSel)
	}

	// Substring filter by workspace number ("ws 3") narrows to workspace 3 windows.
	wRows, wSel, _ := buildOverviewRows([]*Workspace{ws0, ws1, ws2}, 0, titles, minimized, floating, 0, "ws 3")
	if len(wSel) != 1 || wRows[wSel[0]].winID != 20 {
		t.Fatalf("workspace filter failed: rows=%+v sel=%v", wRows, wSel)
	}

	// Non-matching filter returns empty slices cleanly.
	eRows, eSel, _ := buildOverviewRows([]*Workspace{ws0, ws1, ws2}, 0, titles, minimized, floating, 0, "nonexistent")
	if len(eRows) != 0 || len(eSel) != 0 {
		t.Fatalf("expected empty filter result, got %+v", eRows)
	}
}

func TestMinimapValidationAndGeometry(t *testing.T) {
	for _, bad := range []string{
		`{"plugins":{"minimap":{"mode":"blink"}}}`,
		`{"plugins":{"minimap":{"position":"middle"}}}`,
		`{"plugins":{"minimap":{"timeout_ms":10}}}`,
		`{"plugins":{"minimap":{"timeout_ms":20000}}}`,
	} {
		if _, err := parseConfig([]byte(bad)); err == nil {
			t.Fatalf("expected parseConfig error for %s", bad)
		}
	}
	if _, err := parseConfig([]byte(`{"plugins":{"minimap":{"mode":"auto","position":"bottom-left","timeout_ms":800}}}`)); err != nil {
		t.Fatalf("valid minimap config rejected: %v", err)
	}

	for _, pos := range []string{minimapPosTopRight, minimapPosBottomRight, minimapPosTopLeft, minimapPosBottomLeft} {
		g := computeMinimapGeometry(
			1280, 720, 16, pos,
			8, 2,
			[]bool{true, false, true, false, true, false, false, false},
			[]int{640, 320, 960},
			[]bool{false, true, false},
			1, 300, 16, 13,
		)
		if g.X < 0 || g.Y < 0 || g.X+g.W > 1280 || g.Y+g.H > 720 {
			t.Fatalf("pos %s out of screen bounds: %+v", pos, g)
		}
		// Rhythm gap after cell 3 when wsCount > 5.
		gap23 := g.Cells[3].Rect.X - (g.Cells[2].Rect.X + g.Cells[2].Rect.W)
		gap12 := g.Cells[2].Rect.X - (g.Cells[1].Rect.X + g.Cells[1].Rect.W)
		if gap23 <= gap12 {
			t.Fatalf("expected wider group rhythm gap after cell 3: gap23=%d gap12=%d", gap23, gap12)
		}
		for i, c := range g.Cells {
			if got := g.hitWorkspace(c.Rect.X+c.Rect.W/2, c.Rect.Y+c.Rect.H/2); got != i {
				t.Fatalf("hitWorkspace cell %d = %d", i, got)
			}
		}
		if g.hitWorkspace(0, 0) != -1 {
			t.Fatal("expected -1 on outer bevel")
		}
		if len(g.Strips) != 3 || !g.Strips[1].Focused || !g.Strips[1].Minimized {
			t.Fatalf("unexpected strips: %+v", g.Strips)
		}
	}
}

func FuzzMinimapGeometry(f *testing.F) {
	f.Add(1280, 720, 16, 0, 5, 2, 600, 300, 1, 200, 13)
	f.Add(80, 40, 8, 3, 10, 9, 52, 4000, 0, -500, 16)
	positions := []string{minimapPosTopRight, minimapPosBottomRight, minimapPosTopLeft, minimapPosBottomLeft}
	f.Fuzz(func(t *testing.T, sw, sh, gap, posIdx, wsCount, activeWS, w1, w2, focusIdx, camX, fontH int) {
		if sw < 1 || sw > 16384 || sh < 1 || sh > 16384 || wsCount < 1 || wsCount > 10 {
			return
		}
		if gap < 0 || gap > 256 || fontH < 6 || fontH > 48 || w1 < 1 || w1 > 16384 || w2 < 1 || w2 > 16384 {
			return
		}
		if camX < -100000 || camX > 100000 {
			return
		}
		pos := positions[((posIdx%len(positions))+len(positions))%len(positions)]
		activeWS = ((activeWS % wsCount) + wsCount) % wsCount
		focusIdx = ((focusIdx % 2) + 2) % 2
		g := computeMinimapGeometry(
			sw, sh, gap, pos, wsCount, activeWS,
			[]bool{true, false, true},
			[]int{w1, w2},
			[]bool{false, true},
			focusIdx, camX, gap, fontH,
		)
		if g.X < 0 || g.Y < 0 || g.W < 1 || g.H < 1 || g.X+g.W > sw || g.Y+g.H > sh {
			t.Fatalf("HUD bounds invalid for screen %dx%d: %+v", sw, sh, g)
		}
		if g.Viewport.W < 1 || g.Viewport.H < 1 {
			t.Fatalf("invalid viewport rect: %+v", g.Viewport)
		}
		for _, st := range g.Strips {
			if st.Rect.W < 1 || st.Rect.H < 1 {
				t.Fatalf("invalid strip rect: %+v", st)
			}
		}
	})
}
