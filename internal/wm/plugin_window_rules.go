package wm

import (
	"fmt"
	"math"
	"strings"

	"github.com/jezek/xgb/xproto"
)

const pluginIDWindowRules = "window_rules"

// WindowRule declaratively routes matching X11 clients by WM_CLASS / instance
// during manageWindow (when not already claimed by session restore).
type WindowRule struct {
	Class      string   `json:"class,omitempty"`
	Instance   string   `json:"instance,omitempty"`
	Workspace  *int     `json:"workspace,omitempty"`   // 1-based target workspace
	WidthRatio *float64 `json:"width_ratio,omitempty"` // matched to closest configured width_ratios preset
	Float      bool     `json:"float,omitempty"`
}

func validateWindowRules(rules []WindowRule, configuredWorkspaces int) error {
	maxWS := configuredWorkspaces
	if maxWS < minWorkspaceCount || maxWS > maxWorkspaceCount {
		maxWS = maxWorkspaceCount
	}
	for i, r := range rules {
		if strings.TrimSpace(r.Class) == "" && strings.TrimSpace(r.Instance) == "" {
			return fmt.Errorf("rules[%d]: must specify non-empty class or instance", i)
		}
		if r.Workspace == nil && r.WidthRatio == nil && !r.Float {
			return fmt.Errorf("rules[%d]: must specify at least one action (workspace, width_ratio, or float)", i)
		}
		if r.Workspace != nil {
			ws := *r.Workspace
			if ws < minWorkspaceCount || ws > maxWS {
				return fmt.Errorf("rules[%d]: workspace=%d out of range [%d, %d]", i, ws, minWorkspaceCount, maxWS)
			}
		}
		if r.WidthRatio != nil {
			ratio := *r.WidthRatio
			if ratio <= 0.0 || ratio > 1.0 || math.IsNaN(ratio) {
				return fmt.Errorf("rules[%d]: width_ratio=%.3f must be in (0.0, 1.0]", i, ratio)
			}
		}
	}
	return nil
}

func nearestWidthRatioIdx(ratios []float64, target float64) int {
	if len(ratios) == 0 {
		return 0
	}
	bestIdx := 0
	bestDiff := math.Abs(ratios[0] - target)
	for i := 1; i < len(ratios); i++ {
		if diff := math.Abs(ratios[i] - target); diff < bestDiff {
			bestDiff = diff
			bestIdx = i
		}
	}
	return bestIdx
}

// matchWindowRule evaluates rules in order against (class, instance) case-insensitively.
func matchWindowRule(rules []WindowRule, class, instance string, ratios []float64, liveWorkspaces int) (PluginPlacement, bool) {
	if len(rules) == 0 {
		return PluginPlacement{}, false
	}
	for _, r := range rules {
		if r.Class != "" && !strings.EqualFold(r.Class, class) {
			continue
		}
		if r.Instance != "" && !strings.EqualFold(r.Instance, instance) {
			continue
		}
		var out PluginPlacement
		out.Float = r.Float
		if r.Workspace != nil {
			wsCount := max(1, liveWorkspaces)
			out.HasWorkspace = true
			out.Workspace = max(0, min(wsCount-1, *r.Workspace-1))
		}
		if r.WidthRatio != nil && len(ratios) > 0 {
			out.HasRatioIdx = true
			out.RatioIdx = nearestWidthRatioIdx(ratios, *r.WidthRatio)
		}
		return out, true
	}
	return PluginPlacement{}, false
}

type windowRulesPlugin struct{}

func newWindowRulesPlugin() Plugin { return &windowRulesPlugin{} }

func (p *windowRulesPlugin) ID() string              { return pluginIDWindowRules }
func (p *windowRulesPlugin) Title() string           { return "Window Rules" }
func (p *windowRulesPlugin) Group() string           { return pluginGroupNavigation }
func (p *windowRulesPlugin) DefaultEnabled() bool    { return true }
func (p *windowRulesPlugin) OnEnable(*PapyrWM) error { return nil }
func (p *windowRulesPlugin) OnDisable(*PapyrWM)      {}

func (p *windowRulesPlugin) ResolveManagePlacement(wm *PapyrWM, _ xproto.Window, class, instance string) (PluginPlacement, bool) {
	return matchWindowRule(wm.Cfg.Rules, class, instance, wm.widthRatios(), len(wm.Workspaces))
}
