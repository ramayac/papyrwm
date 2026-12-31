package wm

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/jezek/xgb/xproto"
)

const pluginIDThemePicker = "theme_picker"

type themePickerPlugin struct {
	picker *themePicker
}

func newThemePickerPlugin() Plugin { return &themePickerPlugin{} }

func (p *themePickerPlugin) ID() string           { return pluginIDThemePicker }
func (p *themePickerPlugin) Title() string        { return "Theme Picker" }
func (p *themePickerPlugin) Group() string        { return pluginGroupUI }
func (p *themePickerPlugin) DefaultEnabled() bool { return true }

func (p *themePickerPlugin) OnEnable(_ *PapyrWM) error { return nil }

func (p *themePickerPlugin) OnDisable(wm *PapyrWM) {
	p.closePopup(wm, true)
}

func (p *themePickerPlugin) KeyBindings(wm *PapyrWM) []PluginKeyBinding {
	return []PluginKeyBinding{
		{
			Name: "ThemePicker",
			Key:  wm.Cfg.Keys.ThemePicker,
			Run: func() {
				if err := p.openPopup(wm); err != nil {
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
				if err := p.openPopup(wm); err != nil {
					return nil, err
				}
				return nil, nil
			},
		},
	}
}

func (p *themePickerPlugin) OnRelayout(wm *PapyrWM) {
	p.refreshPopup(wm)
}
func (p *themePickerPlugin) OnWorkspaceChange(_ *PapyrWM, _, _ int) {}
func (p *themePickerPlugin) OnFullscreenChange(_ *PapyrWM, _ bool)  {}

func (p *themePickerPlugin) OwnsWindow(win xproto.Window) bool {
	return p.picker != nil && p.picker.window == win
}
func (p *themePickerPlugin) HasModalOpen() bool {
	return p.picker != nil
}
func (p *themePickerPlugin) CloseModal(wm *PapyrWM, restoreFocus bool) {
	p.closePopup(wm, restoreFocus)
}
func (p *themePickerPlugin) RaiseOverlay(wm *PapyrWM, modalTier bool) {
	if modalTier && p.picker != nil {
		p.picker.raise(wm)
	}
}
func (p *themePickerPlugin) PrepareFont(wm *PapyrWM, spec fontSpec) (*titleFont, error) {
	if p.picker == nil {
		return nil, nil
	}
	return p.picker.prepareFont(wm, spec)
}
func (p *themePickerPlugin) CommitFont(wm *PapyrWM, font *titleFont) {
	if p.picker == nil {
		wm.closeTextFont(font)
		return
	}
	p.picker.err = ""
	p.picker.commitFont(wm, font)
}
func (p *themePickerPlugin) ReleaseResources(wm *PapyrWM) {
	p.closePopup(wm, false)
}
func (p *themePickerPlugin) CleanErr() error {
	if p.picker != nil {
		return fmt.Errorf("theme_picker popup still open")
	}
	return nil
}
