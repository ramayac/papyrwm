package wm

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/jezek/xgb/xproto"
)

const pluginIDDebugSession = "debug_session"

type debugSize struct {
	W int `json:"w"`
	H int `json:"h"`
}

type debugThemeInfo struct {
	Name        string `json:"name"`
	Style       string `json:"style"`
	FontBackend string `json:"font_backend"`
}

type debugWindowInfo struct {
	Index      int     `json:"index"`
	ID         uint32  `json:"id"`
	FrameID    uint32  `json:"frame_id,omitempty"`
	Title      string  `json:"title"`
	Focused    bool    `json:"focused"`
	Minimized  bool    `json:"minimized"`
	Fullscreen bool    `json:"fullscreen"`
	WidthRatio float64 `json:"width_ratio"`
	X          int     `json:"x"`
	Y          int     `json:"y"`
	W          int     `json:"w"`
	H          int     `json:"h"`
}

type debugWorkspaceInfo struct {
	Workspace     int               `json:"workspace"` // 1-based
	Active        bool              `json:"active"`
	FocusIdx      int               `json:"focus_idx"`
	FullscreenWin uint32            `json:"fullscreen_win,omitempty"`
	Windows       []debugWindowInfo `json:"windows"`
}

type debugDialogInfo struct {
	ID        uint32 `json:"id"`
	Parent    uint32 `json:"parent,omitempty"`
	Workspace int    `json:"workspace"` // 1-based
	Mapped    bool   `json:"mapped"`
	W         int    `json:"w"`
	H         int    `json:"h"`
}

type debugSessionFileInfo struct {
	Path            string `json:"path"`
	Exists          bool   `json:"exists"`
	Version         int    `json:"version,omitempty"`
	ActiveWorkspace int    `json:"active_workspace,omitempty"`
	SavedWindows    int    `json:"saved_windows"`
}

// DebugSnapshot is the deterministic JSON diagnostic report emitted by the
// debug_session plugin (inspired by Catacumba's debugSnapshot).
type DebugSnapshot struct {
	Timestamp       string               `json:"timestamp"`
	Version         string               `json:"version"`
	Commit          string               `json:"commit"`
	Screen          debugSize            `json:"screen"`
	Theme           debugThemeInfo       `json:"theme"`
	Gap             int                  `json:"gap"`
	BorderWidth     int                  `json:"border_width"`
	WidthRatios     []float64            `json:"width_ratios"`
	ActiveWorkspace int                  `json:"active_workspace"`
	CameraX         int                  `json:"camera_x"`
	Plugins         []PluginInfo         `json:"plugins"`
	Workspaces      []debugWorkspaceInfo `json:"workspaces"`
	Dialogs         []debugDialogInfo    `json:"dialogs,omitempty"`
	SessionFile     debugSessionFileInfo `json:"session_file"`
	SavedPath       string               `json:"saved_path,omitempty"`
}

func inspectSessionFileMetadata() debugSessionFileInfo {
	path := filepath.Join(configDir(), "session.json")
	info := debugSessionFileInfo{Path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		return info
	}
	info.Exists = true
	var sf SessionState
	if err := json.Unmarshal(data, &sf); err == nil && (sf.Version > 0 || len(sf.Workspaces) > 0) {
		info.Version = sf.Version
		info.ActiveWorkspace = sf.ActiveWorkspace + 1
		for _, ws := range sf.Workspaces {
			info.SavedWindows += len(ws.Windows)
		}
		return info
	}
	if len(sf.Windows) > 0 {
		info.Version = 1
		info.SavedWindows = len(sf.Windows)
		return info
	}
	var legacy []SavedWindow
	if err := json.Unmarshal(data, &legacy); err == nil {
		info.Version = 1
		info.SavedWindows = len(legacy)
	}
	return info
}

func buildDebugSnapshot(wm *PapyrWM) DebugSnapshot {
	wm.activeWS()
	t := wm.decorationTheme()
	ratios := wm.widthRatios()
	params := wm.layoutParams()

	workspaces := make([]debugWorkspaceInfo, 0, len(wm.Workspaces))
	for wsIdx, ws := range wm.Workspaces {
		camX := ws.CameraTarget(ws.FocusIdx, params)
		if wsIdx == wm.ActiveWS {
			camX = wm.cameraX()
		}
		placements := ws.ComputeLayout(params, camX)
		wins := make([]debugWindowInfo, 0, len(ws.Windows))
		for i, wid := range ws.Windows {
			ratioIdx := 0
			if len(ratios) > 0 {
				ratioIdx = ws.RatioIdx(i) % len(ratios)
			}
			dw := debugWindowInfo{
				Index:      i,
				ID:         uint32(wid),
				Focused:    i == ws.FocusIdx,
				Fullscreen: wid == ws.FullscreenWin && wid != 0,
				WidthRatio: ratios[ratioIdx],
			}
			if f := wm.Frames[wid]; f != nil {
				dw.FrameID = uint32(f.FrameID)
				dw.Title = f.Title
				dw.Minimized = f.Minimized
			}
			if i < len(placements) {
				dw.X, dw.Y, dw.W, dw.H = placements[i].X, placements[i].Y, placements[i].W, placements[i].H
			}
			wins = append(wins, dw)
		}
		workspaces = append(workspaces, debugWorkspaceInfo{
			Workspace:     wsIdx + 1,
			Active:        wsIdx == wm.ActiveWS,
			FocusIdx:      ws.FocusIdx,
			FullscreenWin: uint32(ws.FullscreenWin),
			Windows:       wins,
		})
	}

	var dialogs []debugDialogInfo
	if len(wm.dialogs) > 0 {
		ids := make([]xproto.Window, 0, len(wm.dialogs))
		for id := range wm.dialogs {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			d := wm.dialogs[id]
			dialogs = append(dialogs, debugDialogInfo{
				ID:        uint32(d.WinID),
				Parent:    uint32(d.Parent),
				Workspace: d.Workspace + 1,
				Mapped:    d.Mapped,
				W:         d.W,
				H:         d.H,
			})
		}
	}

	var plugins []PluginInfo
	if wm.plugins != nil {
		plugins = wm.plugins.Infos()
	}

	return DebugSnapshot{
		Timestamp:       time.Now().UTC().Format(time.RFC3339),
		Version:         Version,
		Commit:          Commit,
		Screen:          debugSize{W: wm.ScreenWidth, H: wm.ScreenHeight},
		Theme:           debugThemeInfo{Name: t.Name, Style: t.Style, FontBackend: t.Font.backend()},
		Gap:             wm.Cfg.Gap,
		BorderWidth:     wm.Cfg.BorderWidth,
		WidthRatios:     append([]float64(nil), ratios...),
		ActiveWorkspace: wm.ActiveWS + 1,
		CameraX:         wm.cameraX(),
		Plugins:         plugins,
		Workspaces:      workspaces,
		Dialogs:         dialogs,
		SessionFile:     inspectSessionFileMetadata(),
	}
}

func captureAndWriteDebugSnapshot(wm *PapyrWM) (DebugSnapshot, []byte, error) {
	snap := buildDebugSnapshot(wm)
	outPath := filepath.Join(configDir(), "debug-snapshot.json")
	snap.SavedPath = outPath
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return DebugSnapshot{}, nil, err
	}
	if err := writeFileAtomic(outPath, append(raw, '\n'), 0600); err != nil {
		return DebugSnapshot{}, nil, err
	}
	return snap, raw, nil
}

type debugSessionPlugin struct{}

func newDebugSessionPlugin() Plugin { return &debugSessionPlugin{} }

func (p *debugSessionPlugin) ID() string              { return pluginIDDebugSession }
func (p *debugSessionPlugin) Title() string           { return "Debug Session" }
func (p *debugSessionPlugin) Group() string           { return pluginGroupDebug }
func (p *debugSessionPlugin) DefaultEnabled() bool    { return false }
func (p *debugSessionPlugin) OnEnable(*PapyrWM) error { return nil }
func (p *debugSessionPlugin) OnDisable(*PapyrWM)      {}

func (p *debugSessionPlugin) KeyBindings(wm *PapyrWM) []PluginKeyBinding {
	return []PluginKeyBinding{
		{
			Name: "DebugSnapshot",
			Key:  wm.Cfg.Keys.DebugSnapshot,
			Run: func() {
				snap, _, err := captureAndWriteDebugSnapshot(wm)
				if err != nil {
					log.Printf("Debug snapshot failed: %v", err)
					return
				}
				log.Printf("Debug snapshot saved: %s", snap.SavedPath)
			},
		},
	}
}

func (p *debugSessionPlugin) IPCCommands() []PluginIPCCommand {
	return []PluginIPCCommand{
		{
			Name:     "debug-snapshot",
			ReadOnly: false,
			Run: func(wm *PapyrWM, _ ipcRequest) (json.RawMessage, error) {
				_, raw, err := captureAndWriteDebugSnapshot(wm)
				if err != nil {
					return nil, err
				}
				return raw, nil
			},
		},
	}
}
