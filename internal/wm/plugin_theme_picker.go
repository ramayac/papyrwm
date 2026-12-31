package wm

import (
	"encoding/json"
	"log"

	"github.com/jezek/xgb/xproto"
)

const pluginIDThemePicker = "theme_picker"

type themePickerPlugin struct{}

func newThemePickerPlugin() Plugin { return &themePickerPlugin{} }

func (p *themePickerPlugin) ID() string           { return pluginIDThemePicker }
func (p *themePickerPlugin) Title() string        { return "Theme Picker" }
func (p *themePickerPlugin) Group() string        { return pluginGroupUI }
func (p *themePickerPlugin) DefaultEnabled() bool { return true }

func (p *themePickerPlugin) OnEnable(_ *PapyrWM) error { return nil }

func (p *themePickerPlugin) OnDisable(wm *PapyrWM) {
	wm.closeThemePicker(true)
}

func (p *themePickerPlugin) KeyBindings(wm *PapyrWM) []PluginKeyBinding {
	return []PluginKeyBinding{
		{
			Name: "ThemePicker",
			Key:  wm.Cfg.Keys.ThemePicker,
			Run: func() {
				if err := wm.openThemePicker(); err != nil {
					log.Printf("Theme picker: %v", err)
				}
			},
		},
	}
}

func (p *themePickerPlugin) IPCCommands() []PluginIPCCommand {
	return []PluginIPCCommand{
		{
			Name:     "theme-picker",
			ReadOnly: false,
			Run: func(wm *PapyrWM, _ ipcRequest) (json.RawMessage, error) {
				if err := wm.openThemePicker(); err != nil {
					return nil, err
				}
				return nil, nil
			},
		},
	}
}

func (p *themePickerPlugin) OnRelayout(wm *PapyrWM)                 { wm.refreshThemePicker() }
func (p *themePickerPlugin) OnWorkspaceChange(_ *PapyrWM, _, _ int) {}
func (p *themePickerPlugin) OnFullscreenChange(_ *PapyrWM, _ bool)  {}

func (p *themePickerPlugin) OwnsWindow(_ xproto.Window) bool { return false }
func (p *themePickerPlugin) HasModalOpen() bool              { return false }
func (p *themePickerPlugin) CloseModal(wm *PapyrWM, restoreFocus bool) {
	wm.closeThemePicker(restoreFocus)
}
func (p *themePickerPlugin) RaiseOverlay(wm *PapyrWM, modalTier bool) {
	if modalTier {
		wm.raiseThemePicker()
	}
}
func (p *themePickerPlugin) PrepareFont(wm *PapyrWM, spec fontSpec) (*titleFont, error) {
	if wm.picker != nil && wm.picker.font != nil && wm.picker.font.spec != spec {
		return wm.openTextFont(spec)
	}
	return nil, nil
}
func (p *themePickerPlugin) CommitFont(wm *PapyrWM, font *titleFont) {
	if wm.picker != nil {
		wm.picker.err = ""
		if font != nil {
			wm.closeTextFont(wm.picker.font)
			wm.picker.setFont(font)
		}
		return
	}
	wm.closeTextFont(font)
}
func (p *themePickerPlugin) ReleaseResources(wm *PapyrWM) {
	wm.closeThemePicker(false)
}
