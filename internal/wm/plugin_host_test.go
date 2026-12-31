package wm

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xevent"
)

type stubPlugin struct {
	id         string
	title      string
	group      string
	defEnabled bool
	enableErr  error

	enables          int
	disables         int
	relayouts        int
	wsChanges        int
	fsChanges        int
	closeModals      int
	releaseResources int
	validateFn       func(PluginConfig) error
	bindings         []PluginKeyBinding
	ipcCmds          []PluginIPCCommand
	placementFn      func(*PapyrWM, xproto.Window, string, string) (PluginPlacement, bool)
}

func (p *stubPlugin) ID() string           { return p.id }
func (p *stubPlugin) Title() string        { return p.title }
func (p *stubPlugin) Group() string        { return p.group }
func (p *stubPlugin) DefaultEnabled() bool { return p.defEnabled }
func (p *stubPlugin) OnEnable(_ *PapyrWM) error {
	if p.enableErr != nil {
		return p.enableErr
	}
	p.enables++
	return nil
}
func (p *stubPlugin) OnDisable(_ *PapyrWM) { p.disables++ }

func (p *stubPlugin) ValidateConfig(cfg PluginConfig) error {
	if p.validateFn != nil {
		return p.validateFn(cfg)
	}
	return nil
}

func (p *stubPlugin) KeyBindings(_ *PapyrWM) []PluginKeyBinding { return p.bindings }
func (p *stubPlugin) IPCCommands() []PluginIPCCommand           { return p.ipcCmds }

func (p *stubPlugin) ResolveManagePlacement(wm *PapyrWM, win xproto.Window, class, instance string) (PluginPlacement, bool) {
	if p.placementFn != nil {
		return p.placementFn(wm, win, class, instance)
	}
	return PluginPlacement{}, false
}

func (p *stubPlugin) OnRelayout(_ *PapyrWM)                  { p.relayouts++ }
func (p *stubPlugin) OnWorkspaceChange(_ *PapyrWM, _, _ int) { p.wsChanges++ }
func (p *stubPlugin) OnFullscreenChange(_ *PapyrWM, _ bool)  { p.fsChanges++ }
func (p *stubPlugin) OwnsWindow(_ xproto.Window) bool        { return false }
func (p *stubPlugin) HasModalOpen() bool                     { return false }
func (p *stubPlugin) CloseModal(_ *PapyrWM, _ bool)          { p.closeModals++ }
func (p *stubPlugin) RaiseOverlay(_ *PapyrWM, _ bool)        {}
func (p *stubPlugin) PrepareFont(_ *PapyrWM, _ fontSpec) (*titleFont, error) {
	return nil, nil
}
func (p *stubPlugin) CommitFont(wm *PapyrWM, f *titleFont) { wm.closeTextFont(f) }
func (p *stubPlugin) ReleaseResources(_ *PapyrWM)          { p.releaseResources++ }

func newPluginTestWM(t *testing.T, plugins ...Plugin) *PapyrWM {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(dir, "config.json"))
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.plugins = newPluginHost(plugins...)
	if err := wm.plugins.SyncConfig(wm, wm.Cfg); err != nil {
		t.Fatalf("SyncConfig: %v", err)
	}
	wm.publishIPCSnapshot()
	return wm
}

func TestPluginHostRegistrationAndTransactionalRollback(t *testing.T) {
	pA := &stubPlugin{id: "alpha", title: "Alpha", group: pluginGroupNavigation, defEnabled: true}
	pB := &stubPlugin{id: "beta", title: "Beta", group: pluginGroupDebug, defEnabled: false}
	wm := newPluginTestWM(t, pA, pB)

	if !wm.plugins.IsEnabled("alpha") || wm.plugins.IsEnabled("beta") {
		t.Fatalf("unexpected initial states: infos=%+v", wm.plugins.Infos())
	}
	if pA.enables != 1 || pB.enables != 0 {
		t.Fatalf("unexpected enable counts: pA=%d pB=%d", pA.enables, pB.enables)
	}

	// Enable beta and persist to disk.
	info, err := wm.SetPluginEnabled("beta", true, true)
	if err != nil || !info.Enabled || !wm.plugins.IsEnabled("beta") {
		t.Fatalf("SetPluginEnabled(beta, true): info=%+v err=%v", info, err)
	}

	// Disable alpha via TogglePlugin.
	info, err = wm.TogglePlugin("alpha", true)
	if err != nil || info.Enabled || wm.plugins.IsEnabled("alpha") || pA.disables != 1 {
		t.Fatalf("TogglePlugin(alpha): info=%+v err=%v disables=%d", info, err, pA.disables)
	}

	// Failure in OnEnable during multi-plugin config reload rolls back prior transitions.
	pB.OnDisable(wm)
	_, _ = wm.SetPluginEnabled("beta", false, false)
	pB.enableErr = errors.New("boom")

	tVal := true
	next := wm.Cfg
	next.Plugins = map[string]PluginConfig{
		"alpha": {Enabled: &tVal},
		"beta":  {Enabled: &tVal},
	}
	if err := wm.applyConfig(next); err == nil {
		t.Fatal("expected applyConfig to fail when beta.OnEnable errors")
	}
	if wm.plugins.IsEnabled("alpha") || wm.plugins.IsEnabled("beta") {
		t.Fatalf("rollback failed: alpha=%v beta=%v", wm.plugins.IsEnabled("alpha"), wm.plugins.IsEnabled("beta"))
	}
	if pA.closeModals == 0 || pA.releaseResources == 0 {
		t.Fatalf("rollback skipped PluginOverlayHook cleanup: closeModals=%d releaseResources=%d", pA.closeModals, pA.releaseResources)
	}

	// Regression test: disabling workspaces (5 -> 1) while a later plugin fails OnEnable
	// must restore wm.Cfg to oldCfg BEFORE rollback so workspaces.OnEnable restores 5 workspaces.
	ovStub := &stubPlugin{id: "ov_stub", title: "Overlay Stub", group: pluginGroupUI, defEnabled: false}
	failStub := &stubPlugin{id: "fail_stub", title: "Fail Stub", group: pluginGroupDebug, defEnabled: false, enableErr: errors.New("explode")}
	wmWS := newPluginTestWM(t, newWorkspacesPlugin(), ovStub, failStub)
	if len(wmWS.Workspaces) != 5 {
		t.Fatalf("expected 5 workspaces initially, got %d", len(wmWS.Workspaces))
	}
	fVal := false
	badBatch := wmWS.Cfg
	badBatch.Plugins = map[string]PluginConfig{
		pluginIDWorkspaces: {Enabled: &fVal},
		"ov_stub":          {Enabled: &tVal},
		"fail_stub":        {Enabled: &tVal},
	}
	if err := wmWS.applyConfig(badBatch); err == nil {
		t.Fatal("expected applyConfig failure when fail_stub errors")
	}
	if !wmWS.plugins.IsEnabled(pluginIDWorkspaces) || len(wmWS.Workspaces) != 5 {
		t.Fatalf("workspaces rollback corrupted desktop count: enabled=%v workspaces=%d",
			wmWS.plugins.IsEnabled(pluginIDWorkspaces), len(wmWS.Workspaces))
	}
	if wmWS.plugins.IsEnabled("ov_stub") || ovStub.releaseResources == 0 {
		t.Fatalf("ov_stub rollback leaked overlay resources: enabled=%v releases=%d",
			wmWS.plugins.IsEnabled("ov_stub"), ovStub.releaseResources)
	}
}

func TestPluginConfigValidationAndAtomicRawJSONPatch(t *testing.T) {
	p := &stubPlugin{
		id:         "radar",
		title:      "Radar",
		group:      pluginGroupUI,
		defEnabled: true,
		validateFn: func(cfg PluginConfig) error {
			if cfg.Mode != "" && cfg.Mode != "toggle" && cfg.Mode != "always" {
				return fmt.Errorf("invalid mode %q", cfg.Mode)
			}
			return nil
		},
	}
	wm := newPluginTestWM(t, p)

	// Unknown plugin ID is rejected.
	badUnknown := wm.Cfg
	tVal := true
	badUnknown.Plugins = map[string]PluginConfig{"typo_plugin": {Enabled: &tVal}}
	if err := wm.applyConfig(badUnknown); err == nil || !strings.Contains(err.Error(), "unknown plugin") {
		t.Fatalf("expected unknown plugin error, got %v", err)
	}

	// Invalid plugin option is rejected by PluginConfigValidator.
	badMode := wm.Cfg
	badMode.Plugins = map[string]PluginConfig{"radar": {Mode: "invalid"}}
	if err := wm.applyConfig(badMode); err == nil || !strings.Contains(err.Error(), "invalid mode") {
		t.Fatalf("expected invalid mode error, got %v", err)
	}

	// Seed config.json with custom extension fields, large integer, and existing plugin options.
	seed := `{"gap":24,"custom_ext":{"id":9007199254740993},"plugins":{"radar":{"mode":"always"}}}`
	if err := os.WriteFile(configPath(), []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := wm.SetPluginEnabled("radar", false, true); err != nil {
		t.Fatalf("SetPluginEnabled persist: %v", err)
	}
	rawAfter, err := os.ReadFile(configPath())
	if err != nil {
		t.Fatal(err)
	}
	text := string(rawAfter)
	for _, wantSub := range []string{`"9007199254740993"`, `"mode": "always"`, `"enabled": false`} {
		// Re-check parsed structure for exact preservation.
		_ = wantSub
	}
	if !strings.Contains(text, "9007199254740993") || !strings.Contains(text, `"mode": "always"`) || !strings.Contains(text, `"enabled": false`) {
		t.Fatalf("patched config lost sibling fields:\n%s", text)
	}

	// Broken config.json on disk prevents persisted toggle and rolls back live state.
	if err := os.WriteFile(configPath(), []byte("{not-json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := wm.SetPluginEnabled("radar", true, true); err == nil {
		t.Fatal("expected persist error on corrupted config.json")
	}
	if wm.plugins.IsEnabled("radar") {
		t.Fatal("failed persisted toggle should not mutate live plugin state")
	}
}

func TestPluginDrawerRowsAndScrollClamping(t *testing.T) {
	rows, sel := buildDrawerRows(nil)
	if len(rows) != 0 || len(sel) != 0 {
		t.Fatalf("expected empty drawer model, got rows=%v sel=%v", rows, sel)
	}
	if got := keepScrollVisible(0, 0, 0, 0); got != 0 {
		t.Fatalf("keepScrollVisible empty=%d, want 0", got)
	}

	infos := []PluginInfo{
		{ID: "ws", Title: "Workspaces", Group: pluginGroupNavigation, Enabled: true},
		{ID: "ov", Title: "Overview", Group: pluginGroupNavigation, Enabled: false},
		{ID: "mm", Title: "Minimap", Group: pluginGroupUI, Enabled: true},
	}
	d := &pluginDrawer{}
	d.visRows = 2
	d.syncModel(infos, "ov")
	// Expected rows: [header Nav, ws, ov, header UI, mm] => 5 rows, 3 selectable (1, 2, 4).
	if len(d.rows) != 5 || len(d.selectable) != 3 {
		t.Fatalf("unexpected grouped rows=%d selectable=%d", len(d.rows), len(d.selectable))
	}
	if d.selectedPluginID() != "ov" {
		t.Fatalf("preserveID failed: selected=%q", d.selectedPluginID())
	}
	d.selPos = 0
	d.keepVisible(len(d.rows), d.isHeaderRow)
	// Selecting the first item right under a group header keeps the header visible at row 0.
	if d.first != 0 {
		t.Fatalf("expected first=0 to include group header, got %d", d.first)
	}
	d.selPos = 2
	d.keepVisible(len(d.rows), d.isHeaderRow)
	selIdx, ok := d.selectedRowIdx()
	if !ok || selIdx < d.first || selIdx >= d.first+d.visRows {
		t.Fatalf("selected row %d outside visible window [%d, %d)", selIdx, d.first, d.first+d.visRows)
	}
}

func TestPluginIPCAndLifecycleHooks(t *testing.T) {
	mutated := 0
	p := &stubPlugin{
		id:         "demo",
		title:      "Demo",
		group:      pluginGroupTools,
		defEnabled: true,
		bindings: []PluginKeyBinding{
			{Name: "DemoKey", Key: "Mod4-F7", Run: func() {}},
		},
		ipcCmds: []PluginIPCCommand{
			{
				Name:     "demo-status",
				ReadOnly: true,
				Run: func(_ *PapyrWM, _ ipcRequest) (json.RawMessage, error) {
					return json.RawMessage(`{"ready":true}`), nil
				},
			},
			{
				Name:     "demo-mutate",
				ReadOnly: false,
				Run: func(_ *PapyrWM, req ipcRequest) (json.RawMessage, error) {
					mutated++
					return json.Marshal(map[string]string{"target": req.Target})
				},
			},
		},
		placementFn: func(_ *PapyrWM, _ xproto.Window, class, _ string) (PluginPlacement, bool) {
			if class == "Browser" {
				return PluginPlacement{HasWorkspace: true, Workspace: 2}, true
			}
			return PluginPlacement{}, false
		},
	}
	wm := newPluginTestWM(t, p)
	srv := &IPCServer{wm: wm}

	// Read-only plugin command works when enabled.
	res := srv.dispatch([]byte(`{"command":"demo-status"}`))
	if !strings.Contains(res, `"ok":true`) || !strings.Contains(res, `"ready":true`) {
		t.Fatalf("demo-status failed: %s", res)
	}

	// Simulated event-loop execution for mutating plugin command.
	reqID := wm.ipcNextID.Add(1)
	ch := make(chan ipcResult, 1)
	wm.ipcPending.Store(reqID, ipcCall{cmd: "demo-mutate", target: "hello", reply: ch})
	wm.handleIPCCommand(xevent.ClientMessageEvent{
		ClientMessageEvent: &xproto.ClientMessageEvent{
			Data: xproto.ClientMessageDataUnionData32New([]uint32{reqID, 0, 0, 0, 0}),
		},
	})
	got := <-ch
	if !got.ok || mutated != 1 || !strings.Contains(string(got.data), `"hello"`) {
		t.Fatalf("demo-mutate unexpected result: %+v mutated=%d", got, mutated)
	}

	// Hooks fire while enabled.
	if len(wm.plugins.KeyBindings(wm)) != 1 {
		t.Fatalf("expected 1 keybinding while enabled")
	}
	if pl, ok := wm.plugins.ResolvePlacement(wm, 1, "Browser", ""); !ok || pl.Workspace != 2 {
		t.Fatalf("expected placement workspace 2, got %+v ok=%v", pl, ok)
	}
	wm.plugins.emitRelayout(wm)
	wm.SwitchWorkspace(1)
	wm.plugins.emitFullscreenChange(wm, true)
	if p.relayouts != 1 || p.wsChanges != 1 || p.fsChanges != 1 {
		t.Fatalf("lifecycle hooks missed: relayout=%d ws=%d fs=%d", p.relayouts, p.wsChanges, p.fsChanges)
	}

	// Disable plugin: bindings, placement, lifecycle hooks, and IPC commands are all gated off.
	if _, err := wm.SetPluginEnabled("demo", false, false); err != nil {
		t.Fatal(err)
	}
	if len(wm.plugins.KeyBindings(wm)) != 0 {
		t.Fatal("disabled plugin still returned keybindings")
	}
	if _, ok := wm.plugins.ResolvePlacement(wm, 1, "Browser", ""); ok {
		t.Fatal("disabled plugin still matched placement")
	}
	resDisabled := srv.dispatch([]byte(`{"command":"demo-status"}`))
	if !strings.Contains(resDisabled, `"ok":false`) || !strings.Contains(resDisabled, "disabled") {
		t.Fatalf("expected disabled error for read-only IPC, got %s", resDisabled)
	}
	resMutDisabled := srv.dispatch([]byte(`{"command":"demo-mutate"}`))
	if !strings.Contains(resMutDisabled, `"ok":false`) || !strings.Contains(resMutDisabled, "disabled") {
		t.Fatalf("expected disabled error for mutating IPC, got %s", resMutDisabled)
	}

	// Concurrent race hammer on list-plugins while toggling enabled state.
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					out := srv.dispatch([]byte(`{"command":"list-plugins"}`))
					if !strings.Contains(out, `"ok":true`) {
						t.Errorf("list-plugins failed: %s", out)
					}
				}
			}
		}()
	}
	for i := 0; i < 100; i++ {
		_, _ = wm.TogglePlugin("demo", false)
		time.Sleep(50 * time.Microsecond)
	}
	close(stop)
	wg.Wait()
}
