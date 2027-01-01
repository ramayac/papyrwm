package wm

import (
	"encoding/json"
	"fmt"
)

const pluginIDWorkspaces = "workspaces"

type workspacesPlugin struct{}

func newWorkspacesPlugin() Plugin { return &workspacesPlugin{} }

func (p *workspacesPlugin) ID() string           { return pluginIDWorkspaces }
func (p *workspacesPlugin) Title() string        { return "Workspaces" }
func (p *workspacesPlugin) Group() string        { return pluginGroupNavigation }
func (p *workspacesPlugin) DefaultEnabled() bool { return true }

func (p *workspacesPlugin) OnEnable(wm *PapyrWM) error {
	wm.resizeWorkspaces(wm.effectiveWorkspaceCount(wm.Cfg))
	return nil
}

func (p *workspacesPlugin) OnDisable(wm *PapyrWM) {
	// Consolidate open windows and floating dialogs onto workspace 1 (index 0)
	// so disabling multi-workspaces leaves zero stranded off-workspace clients.
	wm.resizeWorkspaces(1)
}

func (p *workspacesPlugin) KeyBindings(wm *PapyrWM) []PluginKeyBinding {
	wsKeys := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "0"}
	wsCount := len(wm.Workspaces)
	if wsCount == 0 {
		wsCount = wm.effectiveWorkspaceCount(wm.Cfg)
	}
	bindings := make([]PluginKeyBinding, 0, min(wsCount, len(wsKeys))*2+4)
	for i := 0; i < wsCount && i < len(wsKeys); i++ {
		idx := i
		bindings = append(bindings,
			PluginKeyBinding{
				Name: fmt.Sprintf("SwitchWorkspace%d", idx+1),
				Key:  "Mod4-" + wsKeys[i],
				Run:  func() { wm.SwitchWorkspace(idx) },
			},
			PluginKeyBinding{
				Name: fmt.Sprintf("MoveToWorkspace%d", idx+1),
				Key:  "Mod4-Shift-" + wsKeys[i],
				Run:  func() { wm.MoveFocusedToWorkspace(idx) },
			},
		)
	}
	for _, b := range []PluginKeyBinding{
		{Name: "WorkspacePrev", Key: wm.Cfg.Keys.WorkspacePrev, Run: func() { wm.SwitchWorkspaceRelative(-1) }},
		{Name: "WorkspaceNext", Key: wm.Cfg.Keys.WorkspaceNext, Run: func() { wm.SwitchWorkspaceRelative(1) }},
		{Name: "MoveWorkspacePrev", Key: wm.Cfg.Keys.MoveWorkspacePrev, Run: func() { wm.MoveFocusedToWorkspaceRelative(-1) }},
		{Name: "MoveWorkspaceNext", Key: wm.Cfg.Keys.MoveWorkspaceNext, Run: func() { wm.MoveFocusedToWorkspaceRelative(1) }},
	} {
		if b.Key != "" {
			bindings = append(bindings, b)
		}
	}
	return bindings
}

func validateWorkspaceArg(wm *PapyrWM, arg int) (int, error) {
	target := arg - 1
	if target < 0 || target >= len(wm.Workspaces) {
		return -1, fmt.Errorf("workspace %d out of range [1, %d]", arg, len(wm.Workspaces))
	}
	return target, nil
}

func (p *workspacesPlugin) IPCCommands() []PluginIPCCommand {
	return []PluginIPCCommand{
		{
			Name:     "workspace",
			ReadOnly: false,
			Run: func(wm *PapyrWM, req ipcRequest) (json.RawMessage, error) {
				target, err := validateWorkspaceArg(wm, req.Arg)
				if err != nil {
					return nil, err
				}
				wm.SwitchWorkspace(target)
				return nil, nil
			},
		},
		{
			Name:     "move-to-workspace",
			ReadOnly: false,
			Run: func(wm *PapyrWM, req ipcRequest) (json.RawMessage, error) {
				target, err := validateWorkspaceArg(wm, req.Arg)
				if err != nil {
					return nil, err
				}
				wm.MoveFocusedToWorkspace(target)
				return nil, nil
			},
		},
	}
}
