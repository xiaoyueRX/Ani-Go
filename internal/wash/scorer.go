package wash

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var reVersionSuffix = regexp.MustCompile(`(?i)(?:^|[\s\d\[【_\-.])[vV]([2-9])(?:$|[\s\]】\)_\-.])`)

// Candidate 表示参与画质与字幕组评分的候选项（已有剧集或新 RSS 种子）。
type Candidate struct {
	Title      string `json:"title"`
	GroupName  string `json:"group_name,omitempty"`
	Resolution string `json:"resolution,omitempty"`
}

// DimensionMatch 记录某一评分维度的命中明细。
type DimensionMatch struct {
	Dimension string `json:"dimension"`
	RuleName  string `json:"rule_name,omitempty"`
	MatchedBy string `json:"matched_by,omitempty"`
	Score     int    `json:"score"`
}

// ScoreBreakdown 记录完整打分明细，供日志审计与前端试算面板展示。
type ScoreBreakdown struct {
	Title        string           `json:"title"`
	TotalScore   int              `json:"total_score"`
	Subgroup     DimensionMatch   `json:"subgroup"`
	Source       DimensionMatch   `json:"source"`
	Resolution   DimensionMatch   `json:"resolution"`
	Codec        DimensionMatch   `json:"codec"`
	Subtitle     DimensionMatch   `json:"subtitle"`
	Version      int              `json:"version"`
	VersionBonus int              `json:"version_bonus"`
	Matches      []DimensionMatch `json:"matches"`
}

// Decision 描述新旧版本对比后的洗版决策结果。
type Decision struct {
	ShouldUpgrade bool           `json:"should_upgrade"`
	DryRun        bool           `json:"dry_run"`
	Old           ScoreBreakdown `json:"old"`
	New           ScoreBreakdown `json:"new"`
	ScoreDelta    int            `json:"score_delta"`
	MinScoreDelta int            `json:"min_score_delta"`
	Reason        string         `json:"reason"`
}

// ScoreCandidate 按配置对候选标题进行多维度打分，返回总分与逐维命中明细。
func ScoreCandidate(cfg Config, cand Candidate) ScoreBreakdown {
	cfg = NormalizeConfig(cfg)
	title := strings.TrimSpace(cand.Title)
	groupText := strings.TrimSpace(cand.GroupName)
	resText := strings.TrimSpace(cand.Resolution)

	// 字幕组维度优先检查显式 group_name，同时也检查标题中的字幕组标签。
	subgroupSearch := title
	if groupText != "" {
		subgroupSearch = "[" + groupText + "] " + title
	}
	subgroup := matchBestRule("subgroup", cfg.SubgroupWeights, subgroupSearch)

	// 来源、编码与字幕语言检查完整标题。
	source := matchBestRule("source", cfg.SourceWeights, title)

	// 分辨率维度融合显式 resolution 与标题。
	resSearch := title
	if resText != "" {
		resSearch = "[" + resText + "] " + title
	}
	resolution := matchBestRule("resolution", cfg.ResolutionWeights, resSearch)

	codec := matchBestRule("codec", cfg.CodecWeights, title)
	subtitle := matchBestRule("subtitle", cfg.SubtitleWeights, title)

	version := extractRevision(title)
	versionBonus := 0
	if version > 1 && cfg.VersionStepScore > 0 {
		versionBonus = (version - 1) * cfg.VersionStepScore
	}

	total := subgroup.Score + source.Score + resolution.Score + codec.Score + subtitle.Score + versionBonus
	matches := make([]DimensionMatch, 0, 6)
	for _, m := range []DimensionMatch{subgroup, source, resolution, codec, subtitle} {
		if m.RuleName != "" {
			matches = append(matches, m)
		}
	}
	if versionBonus != 0 {
		matches = append(matches, DimensionMatch{
			Dimension: "version",
			RuleName:  fmt.Sprintf("v%d", version),
			MatchedBy: fmt.Sprintf("v%d", version),
			Score:     versionBonus,
		})
	}

	return ScoreBreakdown{
		Title:        title,
		TotalScore:   total,
		Subgroup:     subgroup,
		Source:       source,
		Resolution:   resolution,
		Codec:        codec,
		Subtitle:     subtitle,
		Version:      version,
		VersionBonus: versionBonus,
		Matches:      matches,
	}
}

// EvaluateUpgrade 比较已有版本与新候选版本，结合开关与 min_score_delta 给出洗版决策。
func EvaluateUpgrade(cfg Config, oldCand, newCand Candidate) Decision {
	cfg = NormalizeConfig(cfg)
	oldScore := ScoreCandidate(cfg, oldCand)
	newScore := ScoreCandidate(cfg, newCand)
	delta := newScore.TotalScore - oldScore.TotalScore

	decision := Decision{
		DryRun:        cfg.DryRun,
		Old:           oldScore,
		New:           newScore,
		ScoreDelta:    delta,
		MinScoreDelta: cfg.MinScoreDelta,
	}

	if !cfg.Enabled {
		decision.Reason = "自动洗版未启用"
		return decision
	}
	if delta <= 0 {
		decision.Reason = fmt.Sprintf("新版本评分 (%d) 未高于当前版本 (%d)", newScore.TotalScore, oldScore.TotalScore)
		return decision
	}
	if delta < cfg.MinScoreDelta {
		decision.Reason = fmt.Sprintf("提分 +%d 未达到最小洗版阈值 %d", delta, cfg.MinScoreDelta)
		return decision
	}

	decision.ShouldUpgrade = true
	if cfg.DryRun {
		decision.Reason = fmt.Sprintf("满足洗版条件（+%d >= %d），当前为 Dry-Run 预演模式", delta, cfg.MinScoreDelta)
	} else {
		decision.Reason = fmt.Sprintf("满足洗版条件（+%d >= %d）", delta, cfg.MinScoreDelta)
	}
	return decision
}

func matchBestRule(dimension string, rules []WeightedRule, text string) DimensionMatch {
	best := DimensionMatch{Dimension: dimension}
	matched := false
	for _, rule := range rules {
		hitBy, ok := matchRule(rule, text)
		if !ok {
			continue
		}
		if !matched || rule.Score > best.Score {
			matched = true
			best = DimensionMatch{
				Dimension: dimension,
				RuleName:  rule.Name,
				MatchedBy: hitBy,
				Score:     rule.Score,
			}
		}
	}
	return best
}

func matchRule(rule WeightedRule, text string) (string, bool) {
	if strings.TrimSpace(text) == "" {
		return "", false
	}
	// 1. 先检查规则名称及别名（任意命中即可）。
	candidates := make([]string, 0, 1+len(rule.Aliases))
	if name := strings.TrimSpace(rule.Name); name != "" {
		candidates = append(candidates, name)
	}
	candidates = append(candidates, rule.Aliases...)
	for _, kw := range candidates {
		if kw == "" {
			continue
		}
		if containsToken(text, kw) {
			return kw, true
		}
	}

	// 2. 检查组合必选条件（如 HEVC + 10bit 或 简繁 + 内封）。
	if len(rule.AllKeywords) > 0 {
		hits := make([]string, 0, len(rule.AllKeywords))
		for _, expr := range rule.AllKeywords {
			groupHit := ""
			for _, alt := range strings.Split(expr, "|") {
				alt = strings.TrimSpace(alt)
				if alt != "" && containsToken(text, alt) {
					groupHit = alt
					break
				}
			}
			if groupHit == "" {
				return "", false
			}
			hits = append(hits, groupHit)
		}
		return strings.Join(hits, " + "), true
	}

	return "", false
}

// containsToken 对纯 ASCII 词项执行边界匹配（避免 "SC" 误匹配 "Escalation"、"ANi" 误匹配 "Anime"），
// 对包含非 ASCII（如中文/日文）的词项执行大小写无关子串匹配。
func containsToken(text, token string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	lowerText := strings.ToLower(text)
	lowerTok := strings.ToLower(token)

	if hasNonASCII(lowerTok) {
		return strings.Contains(lowerText, lowerTok)
	}

	start := 0
	for start <= len(lowerText)-len(lowerTok) {
		idx := strings.Index(lowerText[start:], lowerTok)
		if idx < 0 {
			return false
		}
		absStart := start + idx
		absEnd := absStart + len(lowerTok)
		leftOK := absStart == 0 || !isASCIITokenChar(lowerText[absStart-1])
		rightOK := absEnd == len(lowerText) || !isASCIITokenChar(lowerText[absEnd])
		if leftOK && rightOK {
			return true
		}
		start = absStart + 1
	}
	return false
}

func hasNonASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return true
		}
	}
	return false
}

func isASCIITokenChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func extractRevision(title string) int {
	m := reVersionSuffix.FindStringSubmatch(title)
	if len(m) < 2 {
		return 1
	}
	v, err := strconv.Atoi(m[1])
	if err != nil || v < 1 {
		return 1
	}
	return v
}
