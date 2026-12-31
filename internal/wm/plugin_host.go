package wm

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xevent"
)

// Canonical plugin group titles displayed in the Mod4-p Plugins drawer.
const (
	pluginGroupNavigation = "Navigation & Layout"
	pluginGroupUI         = "UI & Overlays"
	pluginGroupTools      = "Tools & Capture"
	pluginGroupDebug      = "Debug & Testing"
)

// PluginConfig holds common and plugin-specific settings under config.json "plugins.<id>".
// Options stores arbitrary plugin-defined JSON keys so future plugins never require
// schema edits to Config.
type PluginConfig struct {
	Enabled   *bool                      `json:"enabled,omitempty"`
	Mode      string                     `json:"mode,omitempty"`
	Position  string                     `json:"position,omitempty"`
	TimeoutMs *int                       `json:"timeout_ms,omitempty"`
	Dir       string                     `json:"dir,omitempty"`
	Options   map[string]json.RawMessage `json:"options,omitempty"`
}

// PluginInfo is the immutable snapshot descriptor of a registered plugin,
// published via ipcSnapshot and rendered in the Mod4-p Plugins drawer.
type PluginInfo struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Group          string `json:"group"`
	Enabled        bool   `json:"enabled"`
	DefaultEnabled bool   `json:"default_enabled"`
}

// Plugin is the minimal contract implemented by every PapyrWM plugin.
// Additional capabilities are discovered via narrow opt-in hook interfaces.
type Plugin interface {
	ID() string
	Title() string
	Group() string
	DefaultEnabled() bool
	OnEnable(wm *PapyrWM) error
	OnDisable(wm *PapyrWM)
}

// PluginConfigValidator is an optional hook allowing a plugin to validate its
// PluginConfig block during config load and hot-reload.
type PluginConfigValidator interface {
	ValidateConfig(cfg PluginConfig) error
}

// PluginKeyBinding describes a root keyboard shortcut contributed by an enabled plugin.
type PluginKeyBinding struct {
	Name string
	Key  string
	Run  func()
}

// PluginBindingProvider is an optional hook for plugins that register root shortcuts.
type PluginBindingProvider interface {
	KeyBindings(wm *PapyrWM) []PluginKeyBinding
}

// PluginIPCCommand describes an IPC command contributed by a plugin.
// ReadOnly handlers execute directly on the IPC connection goroutine (reading
// atomic snapshots only); non-ReadOnly handlers run serialized on xevent.Main().
type PluginIPCCommand struct {
	Name     string
	ReadOnly bool
	Run      func(wm *PapyrWM, req ipcRequest) (json.RawMessage, error)
}

// PluginIPCProvider is an optional hook for plugins that expose IPC commands.
type PluginIPCProvider interface {
	IPCCommands() []PluginIPCCommand
}

// PluginPlacement carries optional window-management overrides returned by
// PluginPlacementHook during manageWindow.
type PluginPlacement struct {
	HasWorkspace bool
	Workspace    int // 0-based workspace index
	HasRatioIdx  bool
	RatioIdx     int
	Float        bool
}

// PluginPlacementHook is an optional hook evaluated during manageWindow (after
// session restore matching) to route a client to a workspace, width, or floating layer.
type PluginPlacementHook interface {
	ResolveManagePlacement(wm *PapyrWM, win xproto.Window, class, instance string) (PluginPlacement, bool)
}

// PluginLifecycleHook is an optional hook notified on layout, workspace, and
// fullscreen transitions on the main X11 event-loop thread.
type PluginLifecycleHook interface {
	OnRelayout(wm *PapyrWM)
	OnWorkspaceChange(wm *PapyrWM, from, to int)
	OnFullscreenChange(wm *PapyrWM, active bool)
}

// PluginOverlayHook is an optional hook for plugins that own X11 popup or HUD
// windows and independent *titleFont instances.
type PluginOverlayHook interface {
	OwnsWindow(win xproto.Window) bool
	HasModalOpen() bool
	CloseModal(wm *PapyrWM, restoreFocus bool)
	RaiseOverlay(wm *PapyrWM, modalTier bool)
	PrepareFont(wm *PapyrWM, spec fontSpec) (*titleFont, error)
	CommitFont(wm *PapyrWM, font *titleFont)
	ReleaseResources(wm *PapyrWM)
}

// PluginClientMessageHook is an optional hook allowing plugins to process
// custom root ClientMessage events (such as background timer notifications)
// on the single X11 event-loop thread.
type PluginClientMessageHook interface {
	HandleClientMessage(wm *PapyrWM, e xevent.ClientMessageEvent) bool
}

// PluginCleanAsserter is an optional test-invariant hook verifying zero leaked
// resources after releaseDecorationResources().
type PluginCleanAsserter interface {
	CleanErr() error
}

type pluginEntry struct {
	plugin  Plugin
	enabled atomic.Bool
}

// PluginHost manages plugin registration, enable/disable state transitions,
// configuration validation, and opt-in hook dispatch on the main event loop.
type PluginHost struct {
	entries []*pluginEntry
	byID    map[string]*pluginEntry
}

func newPluginHost(plugins ...Plugin) *PluginHost {
	h := &PluginHost{
		byID: make(map[string]*pluginEntry, len(plugins)),
	}
	for _, p := range plugins {
		h.Register(p)
	}
	return h
}

func defaultPlugins() []Plugin {
	return []Plugin{
		newWorkspacesPlugin(),
		newWindowOverviewPlugin(),
		newWindowRulesPlugin(),
		newThemePickerPlugin(),
		newMinimapPlugin(),
		newScreenshotsPlugin(),
		newDebugSessionPlugin(),
		newSpawnTestWindowsPlugin(),
	}
}

func (h *PluginHost) hasPlugin(id string) bool {
	if h == nil {
		return false
	}
	_, ok := h.byID[id]
	return ok
}

func newDefaultPluginHost() *PluginHost {
	return newPluginHost(defaultPlugins()...)
}

// Register adds p to the host in deterministic registration order.
func (h *PluginHost) Register(p Plugin) {
	if p == nil {
		return
	}
	id := p.ID()
	if _, exists := h.byID[id]; exists {
		panic("duplicate plugin ID: " + id)
	}
	entry := &pluginEntry{plugin: p}
	h.entries = append(h.entries, entry)
	h.byID[id] = entry
}

func (h *PluginHost) knownIDs() string {
	ids := make([]string, 0, len(h.entries))
	for _, e := range h.entries {
		ids = append(ids, e.plugin.ID())
	}
	slices.Sort(ids)
	if len(ids) == 0 {
		return "none"
	}
	return strings.Join(ids, ", ")
}

// ValidateConfigs checks every configured plugin entry against registered plugins
// and invokes each plugin's optional PluginConfigValidator.
func (h *PluginHost) ValidateConfigs(configs map[string]PluginConfig) error {
	if len(configs) == 0 {
		return nil
	}
	for id, pc := range configs {
		entry, ok := h.byID[id]
		if !ok {
			return fmt.Errorf("plugins.%s: unknown plugin (registered: %s)", id, h.knownIDs())
		}
		if v, ok := entry.plugin.(PluginConfigValidator); ok {
			if err := v.ValidateConfig(pc); err != nil {
				return fmt.Errorf("plugins.%s: %w", id, err)
			}
		}
	}
	return nil
}

func (cfg Config) pluginEnabled(p Plugin) bool {
	if cfg.Plugins != nil {
		if pc, ok := cfg.Plugins[p.ID()]; ok && pc.Enabled != nil {
			return *pc.Enabled
		}
	}
	return p.DefaultEnabled()
}

// SyncConfig reconciles every registered plugin's live enabled state with wm.Cfg.
// If any newly enabled plugin returns an error from OnEnable, already-toggled
// plugins in this batch are rolled back and the error is returned.
func (h *PluginHost) SyncConfig(wm *PapyrWM) error {
	if h == nil {
		return nil
	}
	type transition struct {
		entry *pluginEntry
		prev  bool
	}
	var applied []transition
	for _, entry := range h.entries {
		want := wm.Cfg.pluginEnabled(entry.plugin)
		cur := entry.enabled.Load()
		if want == cur {
			continue
		}
		prev := cur
		if want {
			entry.enabled.Store(true)
			if err := entry.plugin.OnEnable(wm); err != nil {
				entry.enabled.Store(false)
				for i := len(applied) - 1; i >= 0; i-- {
					tr := applied[i]
					tr.entry.enabled.Store(tr.prev)
					if tr.prev {
						_ = tr.entry.plugin.OnEnable(wm)
					} else {
						tr.entry.plugin.OnDisable(wm)
					}
				}
				return fmt.Errorf("enable plugin %q: %w", entry.plugin.ID(), err)
			}
		} else {
			if ov, ok := entry.plugin.(PluginOverlayHook); ok {
				ov.CloseModal(wm, true)
				ov.ReleaseResources(wm)
			}
			entry.plugin.OnDisable(wm)
			entry.enabled.Store(false)
		}
		applied = append(applied, transition{entry: entry, prev: prev})
	}
	return nil
}

// IsEnabled reports whether the plugin with id is currently active.
func (h *PluginHost) IsEnabled(id string) bool {
	if h == nil {
		return false
	}
	e, ok := h.byID[id]
	return ok && e.enabled.Load()
}

// Infos returns an immutable slice of PluginInfo in registration order.
func (h *PluginHost) Infos() []PluginInfo {
	if h == nil || len(h.entries) == 0 {
		return nil
	}
	out := make([]PluginInfo, 0, len(h.entries))
	for _, e := range h.entries {
		out = append(out, PluginInfo{
			ID:             e.plugin.ID(),
			Title:          e.plugin.Title(),
			Group:          e.plugin.Group(),
			Enabled:        e.enabled.Load(),
			DefaultEnabled: e.plugin.DefaultEnabled(),
		})
	}
	return out
}

// KeyBindings collects root keyboard shortcuts from all enabled plugins.
func (h *PluginHost) KeyBindings(wm *PapyrWM) []PluginKeyBinding {
	if h == nil {
		return nil
	}
	var out []PluginKeyBinding
	for _, e := range h.entries {
		if !e.enabled.Load() {
			continue
		}
		if bp, ok := e.plugin.(PluginBindingProvider); ok {
			for _, kb := range bp.KeyBindings(wm) {
				if kb.Key != "" && kb.Run != nil {
					out = append(out, kb)
				}
			}
		}
	}
	return out
}

func (h *PluginHost) lookupIPCCommand(name string) (*pluginEntry, PluginIPCCommand, bool) {
	if h == nil {
		return nil, PluginIPCCommand{}, false
	}
	for _, e := range h.entries {
		ip, ok := e.plugin.(PluginIPCProvider)
		if !ok {
			continue
		}
		for _, cmd := range ip.IPCCommands() {
			if cmd.Name == name {
				return e, cmd, true
			}
		}
	}
	return nil, PluginIPCCommand{}, false
}

// ResolvePlacement queries enabled PluginPlacementHooks in registration order,
// returning the first matching placement decision.
func (h *PluginHost) ResolvePlacement(wm *PapyrWM, win xproto.Window, class, instance string) (PluginPlacement, bool) {
	if h == nil {
		return PluginPlacement{}, false
	}
	for _, e := range h.entries {
		if !e.enabled.Load() {
			continue
		}
		if ph, ok := e.plugin.(PluginPlacementHook); ok {
			if decision, matched := ph.ResolveManagePlacement(wm, win, class, instance); matched {
				return decision, true
			}
		}
	}
	return PluginPlacement{}, false
}

func (h *PluginHost) emitRelayout(wm *PapyrWM) {
	if h == nil {
		return
	}
	for _, e := range h.entries {
		if !e.enabled.Load() {
			continue
		}
		if lh, ok := e.plugin.(PluginLifecycleHook); ok {
			lh.OnRelayout(wm)
		}
	}
}

func (h *PluginHost) emitWorkspaceChange(wm *PapyrWM, from, to int) {
	if h == nil {
		return
	}
	for _, e := range h.entries {
		if !e.enabled.Load() {
			continue
		}
		if lh, ok := e.plugin.(PluginLifecycleHook); ok {
			lh.OnWorkspaceChange(wm, from, to)
		}
	}
}

func (h *PluginHost) emitFullscreenChange(wm *PapyrWM, active bool) {
	if h == nil {
		return
	}
	for _, e := range h.entries {
		if !e.enabled.Load() {
			continue
		}
		if lh, ok := e.plugin.(PluginLifecycleHook); ok {
			lh.OnFullscreenChange(wm, active)
		}
	}
}

func (h *PluginHost) handleClientMessage(wm *PapyrWM, ev xevent.ClientMessageEvent) bool {
	if h == nil {
		return false
	}
	for _, e := range h.entries {
		if !e.enabled.Load() {
			continue
		}
		if ch, ok := e.plugin.(PluginClientMessageHook); ok && ch.HandleClientMessage(wm, ev) {
			return true
		}
	}
	return false
}

func (h *PluginHost) ownsWindow(win xproto.Window) bool {
	if h == nil || win == 0 {
		return false
	}
	for _, e := range h.entries {
		if ov, ok := e.plugin.(PluginOverlayHook); ok && ov.OwnsWindow(win) {
			return true
		}
	}
	return false
}

func (h *PluginHost) hasModalOpen() bool {
	if h == nil {
		return false
	}
	for _, e := range h.entries {
		if ov, ok := e.plugin.(PluginOverlayHook); ok && ov.HasModalOpen() {
			return true
		}
	}
	return false
}

func (h *PluginHost) closeModalsExcept(wm *PapyrWM, keepID string, restoreFocus bool) {
	if h == nil {
		return
	}
	for _, e := range h.entries {
		if e.plugin.ID() == keepID {
			continue
		}
		if ov, ok := e.plugin.(PluginOverlayHook); ok && ov.HasModalOpen() {
			ov.CloseModal(wm, restoreFocus)
		}
	}
}

func (h *PluginHost) raiseOverlays(wm *PapyrWM, modalTier bool) {
	if h == nil {
		return
	}
	for _, e := range h.entries {
		if !e.enabled.Load() {
			continue
		}
		if ov, ok := e.plugin.(PluginOverlayHook); ok {
			ov.RaiseOverlay(wm, modalTier)
		}
	}
}

func (h *PluginHost) prepareFonts(wm *PapyrWM, spec fontSpec) (map[string]*titleFont, error) {
	if h == nil {
		return nil, nil
	}
	var fonts map[string]*titleFont
	for _, e := range h.entries {
		if !e.enabled.Load() {
			continue
		}
		ov, ok := e.plugin.(PluginOverlayHook)
		if !ok {
			continue
		}
		f, err := ov.PrepareFont(wm, spec)
		if err != nil {
			h.releasePreparedFonts(wm, fonts)
			return nil, err
		}
		if f != nil {
			if fonts == nil {
				fonts = make(map[string]*titleFont)
			}
			fonts[e.plugin.ID()] = f
		}
	}
	return fonts, nil
}

func (h *PluginHost) commitFonts(wm *PapyrWM, fonts map[string]*titleFont) {
	if h == nil || len(fonts) == 0 {
		return
	}
	for id, f := range fonts {
		if e, ok := h.byID[id]; ok {
			if ov, ok := e.plugin.(PluginOverlayHook); ok {
				ov.CommitFont(wm, f)
				continue
			}
		}
		wm.closeTextFont(f)
	}
}

func (h *PluginHost) releasePreparedFonts(wm *PapyrWM, fonts map[string]*titleFont) {
	for _, f := range fonts {
		wm.closeTextFont(f)
	}
}

func (h *PluginHost) releaseAll(wm *PapyrWM) {
	if h == nil {
		return
	}
	for _, e := range h.entries {
		if ov, ok := e.plugin.(PluginOverlayHook); ok {
			ov.ReleaseResources(wm)
		}
	}
}

// clonePluginsMap returns a shallow copy of src suitable for transactional config mutation.
func clonePluginsMap(src map[string]PluginConfig) map[string]PluginConfig {
	out := make(map[string]PluginConfig, len(src)+1)
	for k, v := range src {
		out[k] = v
	}
	return out
}

// SetPluginEnabled enables or disables plugin id transactionally, optionally
// persisting the change to config.json before committing live state.
func (wm *PapyrWM) SetPluginEnabled(id string, enabled bool, persist bool) (PluginInfo, error) {
	if wm.plugins == nil {
		return PluginInfo{}, fmt.Errorf("plugin host is not initialized")
	}
	entry, ok := wm.plugins.byID[id]
	if !ok {
		return PluginInfo{}, fmt.Errorf("unknown plugin %q (registered: %s)", id, wm.plugins.knownIDs())
	}

	nextCfg := wm.Cfg
	nextCfg.Plugins = clonePluginsMap(wm.Cfg.Plugins)
	pc := nextCfg.Plugins[id]
	val := enabled
	pc.Enabled = &val
	nextCfg.Plugins[id] = pc

	prepared, err := wm.prepareConfig(nextCfg)
	if err != nil {
		return PluginInfo{}, err
	}
	if persist {
		if err := wm.savePluginEnabled(id, enabled); err != nil {
			prepared.release(wm)
			return PluginInfo{}, err
		}
	}
	if err := wm.commitConfigChecked(prepared); err != nil {
		return PluginInfo{}, err
	}
	return PluginInfo{
		ID:             entry.plugin.ID(),
		Title:          entry.plugin.Title(),
		Group:          entry.plugin.Group(),
		Enabled:        entry.enabled.Load(),
		DefaultEnabled: entry.plugin.DefaultEnabled(),
	}, nil
}

// TogglePlugin flips plugin id's live enabled state and optionally persists it.
func (wm *PapyrWM) TogglePlugin(id string, persist bool) (PluginInfo, error) {
	if wm.plugins == nil {
		return PluginInfo{}, fmt.Errorf("plugin host is not initialized")
	}
	entry, ok := wm.plugins.byID[id]
	if !ok {
		return PluginInfo{}, fmt.Errorf("unknown plugin %q (registered: %s)", id, wm.plugins.knownIDs())
	}
	return wm.SetPluginEnabled(id, !entry.enabled.Load(), persist)
}
