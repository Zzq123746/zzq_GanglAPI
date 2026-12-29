package service

import (
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

const (
	qualityFP     = "fingerprint"
	qualityArt    = "pelican"
	qualityManual = "manual"
	qualityPrompt = "创建一个HTML，内容是SVG绘制一个鹈鹕骑自行车的2D动画，你不需要任何测试。"
)

type QualityModel struct {
	Model, Label, Prompt, Effort string
	Public                       bool
}
type QualityRule struct {
	Account, Group       int64
	Models               []string
	Fingerprint, Pelican int // minutes, zero disables the corresponding task
	Disabled             bool
}
type QualityConfig struct {
	FingerprintOrder                                                   []string
	Mode, Scope, Prompt                                                string
	Models                                                             []QualityModel
	Rules                                                              []QualityRule
	Fingerprint, Pelican, Retry, Recheck, Recover, Healthy, Confidence int
	Parallel, Generation, Rendering, Grading, Timeout, Limit           int
	Reserve, Slow, Busy, Critical, Breaker                             int
}

func defaultQualityConfig() QualityConfig {
	return QualityConfig{FingerprintOrder: []string{}, Mode: "off", Scope: "model", Prompt: qualityPrompt, Models: []QualityModel{{Model: "gpt-5.4", Public: true}}, Rules: []QualityRule{},
		Fingerprint: 180, Pelican: 180, Retry: 10, Recheck: 30, Recover: 2, Healthy: 80, Confidence: 90,
		Parallel: 5, Generation: 3, Rendering: 1, Grading: 1, Timeout: 360, Limit: 1000,
		Reserve: 10, Slow: 50, Busy: 75, Critical: 90, Breaker: 20}
}
func (c QualityConfig) model(name string) (QualityModel, bool) {
	for _, m := range c.Models {
		if m.Model == name {
			return m, true
		}
	}
	return QualityModel{}, false
}
func (c QualityConfig) validate() error {
	if !slices.Contains([]string{"off", "observe", "auto"}, c.Mode) || (c.Scope != "account" && c.Scope != "model") || len(c.Models) < 1 || len(c.Models) > 64 || len(c.Rules) > 10000 {
		return errors.New("请检查模式和模型列表")
	}
	if c.Confidence < 50 || c.Confidence > 100 || c.Healthy < 60 || c.Healthy > 100 || c.Recover < 1 || c.Recover > 10 || c.Timeout < 30 || c.Timeout > 1800 || c.Limit < 1 || c.Limit > 1000000 || c.Reserve < 0 || c.Reserve > 99 || c.Slow < 1 || c.Slow >= c.Busy || c.Busy >= c.Critical || c.Critical > 100 || c.Breaker < 0 || c.Breaker > 100 {
		return errors.New("请检查阈值、超时与每日请求上限")
	}
	if c.Retry < 1 || c.Recheck < 1 || c.Retry > 1440 || c.Recheck > 1440 || c.Rendering > 4 {
		return errors.New("复检时间应为 1–1440 分钟，渲染最多并发 4 个")
	}
	for _, v := range []int{c.Parallel, c.Generation, c.Rendering, c.Grading} {
		if v < 1 || v > 50 {
			return errors.New("并发范围为 1–50")
		}
	}
	if strings.TrimSpace(c.Prompt) == "" || len(c.Prompt) > 32000 {
		return errors.New("请填写测试提示词并检查文本长度")
	}
	if len(c.FingerprintOrder) == 1 || len(c.FingerprintOrder) > 256 {
		return errors.New("模型强弱顺序请留空或至少选择两个模型")
	}
	ranked := make(map[string]bool, len(c.FingerprintOrder))
	for _, model := range c.FingerprintOrder {
		name := qualityCanonical(model)
		if name == "" || len(model) > 180 || ranked[name] {
			return errors.New("模型强弱顺序中有空白、重复或等价的模型")
		}
		ranked[name] = true
	}
	seen := map[string]bool{}
	for _, m := range c.Models {
		if m.Model == "" || m.Model == "*" || strings.TrimSpace(m.Model) != m.Model || len(m.Model) > 180 || len(m.Label) > 180 || seen[m.Model] || len(m.Prompt) > 32000 || !slices.Contains([]string{"", "none", "low", "medium", "high", "xhigh"}, m.Effort) {
			return errors.New("模型名称、推理强度或专用提示词无效，请检查是否重复")
		}
		seen[m.Model] = true
	}
	keys := map[[2]int64]bool{}
	for i, r := range append([]QualityRule{{Fingerprint: c.Fingerprint, Pelican: c.Pelican}}, c.Rules...) {
		k := [2]int64{r.Account, r.Group}
		if i > 0 && (r.Group < 0 || r.Account < 0 || (r.Group == 0) == (r.Account == 0) || keys[k]) {
			return errors.New("每项规则选择一个不同的账号或分组")
		}
		keys[k] = true
		for _, m := range r.Models {
			if !seen[m] {
				return errors.New("规则包含未配置模型")
			}
		}
		for _, v := range []int{r.Fingerprint, r.Pelican} {
			if v < 0 || v > 10080 || v > 0 && v < 10 {
				return errors.New("定时间隔为 10–10080 分钟或 0 关闭")
			}
		}
	}
	return nil
}
func (c QualityConfig) rule(a *Account) QualityRule {
	r := QualityRule{Fingerprint: c.Fingerprint, Pelican: c.Pelican}
	matched := false
	for _, v := range c.Rules {
		if v.Account == a.ID {
			return v
		}
		if !matched && v.Group > 0 && slices.Contains(a.GroupIDs, v.Group) {
			r = v
			matched = true
		}
	}
	return r
}

type QualityKey struct {
	Account     int64
	Model, Kind string
}
type QualityResult struct {
	QualityKey
	Threshold                                                       int    `json:",omitempty"`
	Comparison                                                      string `json:",omitempty"`
	Upgraded                                                        bool   `json:",omitempty"`
	Batch, Verdict, Reason, Expected, Prediction, Evidence, Version string
	Confidence                                                      float64
	Valid, Score                                                    int
	Parts                                                           []int
	Judge                                                           int64
	JudgeModel                                                      string `json:",omitempty"`
	GradeRetry                                                      string `json:",omitempty"`
	Created                                                         time.Time
}
type QualityState struct {
	QualityResult
	Next                   time.Time
	GradeUntil             time.Time `json:",omitzero"`
	Baseline               *float64
	Bad, Good              int
	Blocked, Wide, Reduced bool
}

func (c QualityConfig) gradeValidity(interval int) time.Duration {
	// With periodic checks disabled, a manual fingerprint still needs a
	// finite lifetime. Never enable a scheduled probe as a side effect.
	if interval == 0 {
		interval = c.Fingerprint
	}
	if interval == 0 {
		interval = defaultQualityConfig().Fingerprint
	}
	return time.Duration(interval) * time.Minute
}

func (c QualityConfig) transition(old QualityState, r QualityResult, interval int) QualityState {
	now := r.Created
	d := time.Duration(max(interval, 1)) * time.Minute
	next := time.Unix(0, ((now.UnixNano()/int64(d))+1)*int64(d)).UTC()
	s := QualityState{QualityResult: r, Next: next, Blocked: old.Blocked, Wide: old.Wide, Reduced: old.Reduced, Bad: old.Bad, Good: old.Good}
	// Next aligns the whole pool to a scan boundary. A manual pass just
	// before the boundary must remain valid throughout its actual interval.
	if r.Kind == qualityFP && r.Verdict == "match" {
		s.GradeUntil = now.Add(c.gradeValidity(interval))
	}
	if r.Version != old.Version {
		s.Bad = 0
		s.Good = 0
		s.Reduced = false
	}
	healthy := r.Verdict == "match" || r.Verdict == "graded" && r.Score >= c.Healthy
	weak := r.Verdict == "graded" && r.Score < 60
	immediate := r.Verdict == "mismatch" || weak && r.Score < 40
	switch {
	case healthy:
		s.Bad = 0
		s.Reduced = false
		if old.Blocked {
			s.Good++
			if s.Good >= c.Recover {
				s.Blocked = false
				s.Wide = false
			}
		} else {
			s.Good = 0
		}
	case immediate || weak:
		s.Bad++
		s.Good = 0
		if c.Mode == "auto" {
			if immediate || s.Bad >= 3 {
				s.Blocked = true
				s.Wide = c.Scope == "account" || old.Wide
				s.Reduced = false
			} else if s.Bad >= 2 {
				s.Reduced = true
			}
		}
	case r.Verdict == "graded":
		s.Bad = 0
		s.Good = 0
		s.Reduced = false
	default:
		s.Good = 0
	}
	if s.Blocked && old.Blocked {
		s.Next = now.Add(time.Duration(c.Recheck) * time.Minute)
	} else if s.Blocked || weak || immediate || (!healthy && r.Verdict != "graded" && r.Verdict != "unsupported") {
		s.Next = now.Add(time.Duration(c.Retry) * time.Minute)
	}
	return s
}

// Immutable request-path snapshot. Never modify accounts.schedulable, quota or overload flags.
type qualityGate struct {
	account int64
	model   string
}
type qualityGates map[qualityGate]int

var activeQualityGates atomic.Pointer[qualityGates]

// Includes explicit account holds and derived holds on all monitored models.
func QualityPausedAccountIDs() []int64 {
	var ids []int64
	if gates := activeQualityGates.Load(); gates != nil {
		for key, level := range *gates {
			if key.model == "*" && level == 2 {
				ids = append(ids, key.account)
			}
		}
	}
	return ids
}

func (a *Account) QualityPaused() bool {
	return qualityRestriction(a, "") == 2
}

func qualityRestriction(a *Account, model string) int {
	g := activeQualityGates.Load()
	if g == nil || len(*g) == 0 || a == nil {
		return 0
	}
	return g.restriction(a, model)
}

func (g qualityGates) restriction(a *Account, model string) int {
	level := g[qualityGate{a.ID, "*"}]
	if model != "" {
		level = max(level, max(g[qualityGate{a.ID, model}], g[qualityGate{a.ID, qualityExpected(a, model)}]))
	}
	return level
}

// Evaluate the monitored set independently of transient quota and load.
// Derive the wildcard on each refresh so the first recovery removes it.
func (c QualityConfig) allMonitoredBlocked(a *Account, g qualityGates) bool {
	rule := c.rule(a)
	if c.Mode != "auto" || rule.Disabled || a.IsCredentialShadow() {
		return false
	}
	monitored := false
	for _, m := range c.Models {
		if len(rule.Models) > 0 && !slices.Contains(rule.Models, m.Model) || !a.IsModelSupported(m.Model) {
			continue
		}
		if g.restriction(a, m.Model) < 2 {
			return false
		}
		monitored = true
	}
	return monitored
}

func qualityPriority(a *Account, model string) *Account {
	if qualityRestriction(a, model) != 1 {
		return a
	}
	v := *a
	v.Priority += 1000
	return &v
}
