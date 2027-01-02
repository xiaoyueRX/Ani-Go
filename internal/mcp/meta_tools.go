package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"unicode"
)

const (
	defaultSearchToolsLimit = 8
	maxSearchToolsLimit     = 15
)

var (
	metaToolsOnce     sync.Once
	metaToolsCached   []Tool
	metaTokensCached  int
	synonymLookupOnce sync.Once
	synonymLookupMap  map[string][]string
)

// synonymGroups 纯本地中文/英文同义词与触发词组（零外部向量/AI 依赖）
var synonymGroups = [][]string{
	{"报错", "错误", "异常", "故障", "失败", "崩溃", "日志", "log", "logs", "error", "排查", "诊断"},
	{"下不动", "卡住", "停滞", "超时", "没速度", "慢种", "死种", "stall", "stalled", "slow"},
	{"清种", "清理种子", "孤儿", "孤儿种子", "无主", "残留种子", "做种", "旧种", "orphan", "seed", "cleanup"},
	{"洗版", "画质", "画质升级", "升级画质", "重下", "清晰度", "4k", "1080p", "hevc", "wash", "upgrade"},
	{"网盘", "云盘", "115", "离线", "离线下载", "导链", "直链", "strm", "挂载", "cloud115"},
	{"备份", "快照", "导出数据库", "backup"},
	{"还原", "恢复", "回滚", "恢复备份", "restore"},
	{"告警", "报警", "通知", "推送", "提醒", "渠道", "webhook", "冷却", "去重", "静默", "alert", "notify", "notification"},
	{"模板", "文案", "通知模板", "消息模板", "template"},
	{"正则", "解析", "标题", "匹配", "regex"},
	{"镜像", "测速", "换源", "域名", "延迟", "mirror"},
	{"字幕组", "发布组", "汉化组", "蜜柑", "mikan", "subgroup"},
	{"追番", "订阅", "番剧", "动漫", "新番", "subscription", "anime"},
	{"回收站", "已删除", "软删除", "恢复订阅", "撤销删除"},
	{"归档", "完结", "已完结", "停用", "archive"},
	{"时间表", "番表", "放送表", "周表", "排期", "schedule", "yuc"},
	{"剧集", "分集", "集数", "单集", "episode"},
	{"整理", "刮削", "重命名", "硬链接", "入库", "organize", "hardlink"},
	{"媒体库", "审计", "重复文件", "孤儿文件", "磁盘占用", "空间", "audit"},
	{"中转", "远程", "远端", "relay"},
	{"同步", "双向同步", "emby", "jellyfin", "plex", "mediasync"},
	{"bangumi", "bgm", "令牌", "授权", "token"},
	{"插件", "扩展", "面板", "plugin", "plugins"},
	{"更新", "升级", "新版本", "版本", "update"},
	{"健康", "体检", "巡检", "状态", "监控", "health", "status"},
	{"缓存", "命中率", "熔断", "cache"},
	{"下载器", "qb", "qbittorrent", "aria2", "transmission", "downloader"},
	{"合集", "系列", "多季", "归并", "tmdb", "collection"},
	{"封面", "海报", "图片", "cover"},
	{"预览", "模拟", "试算", "dryrun", "preview"},
}

func getSynonymLookup() map[string][]string {
	synonymLookupOnce.Do(func() {
		m := make(map[string][]string)
		for _, grp := range synonymGroups {
			normGrp := make([]string, 0, len(grp))
			for _, term := range grp {
				nt := strings.ToLower(strings.TrimSpace(term))
				if nt != "" {
					normGrp = append(normGrp, nt)
				}
			}
			for _, term := range normGrp {
				m[term] = append(m[term], normGrp...)
			}
		}
		synonymLookupMap = m
	})
	return synonymLookupMap
}

func buildMetaTools() []Tool {
	metaToolsOnce.Do(func() {
		cats := make([]string, 0, len(categoryCatalog))
		for _, c := range categoryCatalog {
			cats = append(cats, c.Key)
		}
		minLimit := 1.0
		maxLimit := float64(maxSearchToolsLimit)
		metaToolsCached = []Tool{
			{
				Name:        MetaToolSearchTools,
				Description: "按中英文自然语言意图或同义词检索已启用但未直出的 Ani-Go MCP 工具（纯本地检索，返回名称、分类、描述、参数提示）。找到后使用 call_tool 调用。",
				InputSchema: InputSchema{
					Type: "object",
					Properties: map[string]Property{
						"query": {
							Type:        "string",
							Description: "自然语言搜索词，支持中文同义词与英文关键词（如：报错/日志、网盘/strm、洗版/画质、孤儿/清种、字幕组）",
						},
						"category": {
							Type:        "string",
							Description: "可选分类过滤",
							Enum:        cats,
						},
						"limit": {
							Type:        "integer",
							Description: "返回结果上限（默认 8，最大 15）",
							Default:     defaultSearchToolsLimit,
							Minimum:     &minLimit,
							Maximum:     &maxLimit,
						},
						"include_direct": {
							Type:        "boolean",
							Description: "是否同时搜索已直出在 tools/list 中的工具（默认 false）",
							Default:     false,
						},
					},
					Required: []string{"query"},
				},
			},
			{
				Name:        MetaToolCallTool,
				Description: "调用通过 search_tools 发现的已启用工具。自动复用原工具 handler 与禁用/参数安全拦截；禁止递归调用 search_tools 或 call_tool。",
				InputSchema: InputSchema{
					Type: "object",
					Properties: map[string]Property{
						"name": {
							Type:        "string",
							Description: "要调用的目标工具精确名称",
						},
						"arguments": {
							Type:        "object",
							Description: "传递给目标工具的参数对象（可选）",
						},
					},
					Required: []string{"name"},
				},
			},
		}
		total := 0
		for _, t := range metaToolsCached {
			total += EstimateToolTokens(t)
		}
		metaTokensCached = total
	})
	return metaToolsCached
}

func metaToolsList() []Tool {
	src := buildMetaTools()
	out := make([]Tool, len(src))
	copy(out, src)
	return out
}

func metaToolsEstimatedTokens() int {
	buildMetaTools()
	return metaTokensCached
}

func (s *Server) isMetaToolAvailable(name string) bool {
	if !IsMetaTool(name) {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.shouldExposeMetaToolsLocked()
}

func (s *Server) isToolEnabled(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isToolEnabledLocked(name)
}

func (s *Server) handleMetaTool(ctx context.Context, name string, args map[string]interface{}) (*ToolCallResult, error) {
	switch name {
	case MetaToolSearchTools:
		return s.handleSearchTools(args), nil
	case MetaToolCallTool:
		return s.handleCallToolMeta(ctx, args)
	default:
		return ErrorResult(fmt.Sprintf("未找到名为 %q 的元工具", name)), nil
	}
}

type searchToolResultItem struct {
	Name          string   `json:"name"`
	Category      string   `json:"category"`
	CategoryLabel string   `json:"category_label"`
	Description   string   `json:"description"`
	Direct        bool     `json:"direct"`
	RequiredArgs  []string `json:"required_args"`
	OptionalArgs  []string `json:"optional_args,omitempty"`
	UsageHint     string   `json:"usage_hint"`
	Score         float64  `json:"score"`
}

func (s *Server) handleSearchTools(args map[string]interface{}) *ToolCallResult {
	query := strings.TrimSpace(asString(args["query"]))
	category := strings.ToLower(strings.TrimSpace(asString(args["category"])))
	includeDirect := asBool(args["include_direct"])
	limit := defaultSearchToolsLimit
	if v, ok := asInt(args["limit"]); ok {
		if v < 1 {
			v = 1
		}
		if v > maxSearchToolsLimit {
			v = maxSearchToolsLimit
		}
		limit = v
	}

	if query == "" {
		return ErrorResult("缺少必填参数 query")
	}

	s.mu.RLock()
	type candidate struct {
		tool   Tool
		meta   ToolMeta
		direct bool
	}
	candidates := make([]candidate, 0, len(s.tools))
	for name, entry := range s.tools {
		enabled := true
		direct := true
		if s.policyEnabled {
			enabled, direct = s.compiledPolicy.evalTool(name)
		}
		if !enabled {
			// 严禁检索出已禁用工具
			continue
		}
		if direct && !includeDirect {
			continue
		}
		meta := GetToolMeta(entry.tool)
		if category != "" && !strings.EqualFold(meta.Category, category) {
			continue
		}
		candidates = append(candidates, candidate{
			tool:   entry.tool,
			meta:   meta,
			direct: direct,
		})
	}
	s.mu.RUnlock()

	if len(candidates) == 0 {
		payload := map[string]interface{}{
			"query":            query,
			"category":         category,
			"total_candidates": 0,
			"matched_count":    0,
			"results":          []searchToolResultItem{},
			"hint":             "当前筛选条件下没有可检索工具，可尝试去掉 category 或设置 include_direct=true",
		}
		return jsonTextResult(payload)
	}

	docs := make([]searchDoc, len(candidates))
	for i, c := range candidates {
		docs[i] = buildSearchDoc(c.tool, c.meta)
	}
	scores := scoreSearchDocs(query, docs)

	type ranked struct {
		idx   int
		score float64
	}
	rankedList := make([]ranked, 0, len(candidates))
	for i, sc := range scores {
		if sc > 0 {
			rankedList = append(rankedList, ranked{idx: i, score: sc})
		}
	}
	sort.Slice(rankedList, func(i, j int) bool {
		if rankedList[i].score != rankedList[j].score {
			return rankedList[i].score > rankedList[j].score
		}
		return candidates[rankedList[i].idx].tool.Name < candidates[rankedList[j].idx].tool.Name
	})

	if len(rankedList) > limit {
		rankedList = rankedList[:limit]
	}

	results := make([]searchToolResultItem, 0, len(rankedList))
	for _, r := range rankedList {
		c := candidates[r.idx]
		reqArgs, optArgs := splitSchemaArgs(c.tool.InputSchema)
		hint := fmt.Sprintf(`使用 call_tool 调用: {"name":%q,"arguments":{...}}`, c.tool.Name)
		if len(reqArgs) > 0 {
			hint = fmt.Sprintf(`使用 call_tool 调用（必填: %s）: {"name":%q,"arguments":{...}}`, strings.Join(reqArgs, ", "), c.tool.Name)
		}
		results = append(results, searchToolResultItem{
			Name:          c.tool.Name,
			Category:      c.meta.Category,
			CategoryLabel: c.meta.CategoryLabel,
			Description:   c.meta.Description,
			Direct:        c.direct,
			RequiredArgs:  reqArgs,
			OptionalArgs:  optArgs,
			UsageHint:     hint,
			Score:         math.Round(r.score*100) / 100,
		})
	}

	payload := map[string]interface{}{
		"query":            query,
		"category":         category,
		"total_candidates": len(candidates),
		"matched_count":    len(results),
		"results":          results,
	}
	if len(results) == 0 {
		payload["hint"] = "未命中匹配工具，请尝试更通用的中英文关键词（如：日志、清种、洗版、115、备份、通知、正则、镜像）"
	}
	return jsonTextResult(payload)
}

func (s *Server) handleCallToolMeta(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
	targetName := strings.TrimSpace(asString(args["name"]))
	if targetName == "" {
		return ErrorResult("缺少必填参数 name"), nil
	}
	if IsMetaTool(targetName) {
		return ErrorResult(fmt.Sprintf("禁止通过 %s 递归调用元工具 %s", MetaToolCallTool, targetName)), nil
	}

	var targetArgs map[string]interface{}
	if raw, ok := args["arguments"]; ok && raw != nil {
		switch v := raw.(type) {
		case map[string]interface{}:
			targetArgs = v
		case string:
			trimmed := strings.TrimSpace(v)
			if trimmed != "" {
				var parsed map[string]interface{}
				if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
					return ErrorResult(fmt.Sprintf("参数 arguments JSON 解析失败: %v", err)), nil
				}
				targetArgs = parsed
			}
		default:
			return ErrorResult("参数 arguments 必须是对象"), nil
		}
	}
	if targetArgs == nil {
		targetArgs = map[string]interface{}{}
	}

	s.mu.RLock()
	entry, exists := s.tools[targetName]
	enabled := s.isToolEnabledLocked(targetName)
	s.mu.RUnlock()

	if !exists || entry.handler == nil {
		return ErrorResult(fmt.Sprintf("未找到名为 %q 的工具", targetName)), nil
	}
	if !enabled {
		return ErrorResult(fmt.Sprintf("工具 %s 已在 MCP 设置中禁用", targetName)), nil
	}

	return s.invokeToolHandler(ctx, targetName, entry.handler, targetArgs), nil
}

// ============================================================
// 纯 Go 本地 BM25 + 中文 Bigram + 同义词加权检索引擎
// ============================================================

type searchDoc struct {
	nameLower     string
	catLower      string
	catLabelLower string
	keywordsLower []string
	descLower     string

	nameTF map[string]int
	kwTF   map[string]int
	descTF map[string]int
	nameDL int
	kwDL   int
	descDL int
}

func buildSearchDoc(t Tool, meta ToolMeta) searchDoc {
	doc := searchDoc{
		nameLower:     strings.ToLower(t.Name),
		catLower:      strings.ToLower(meta.Category),
		catLabelLower: strings.ToLower(meta.CategoryLabel),
		descLower:     strings.ToLower(meta.Description),
		keywordsLower: make([]string, 0, len(meta.Keywords)),
		nameTF:        make(map[string]int),
		kwTF:          make(map[string]int),
		descTF:        make(map[string]int),
	}
	for _, kw := range meta.Keywords {
		lk := strings.ToLower(strings.TrimSpace(kw))
		if lk != "" {
			doc.keywordsLower = append(doc.keywordsLower, lk)
			for _, tok := range tokenizeSearchText(lk) {
				doc.kwTF[tok]++
				doc.kwDL++
			}
		}
	}
	for _, tok := range tokenizeSearchText(doc.nameLower) {
		doc.nameTF[tok]++
		doc.nameDL++
	}
	for _, tok := range tokenizeSearchText(doc.catLower + " " + doc.catLabelLower) {
		doc.kwTF[tok]++
		doc.kwDL++
	}
	for _, tok := range tokenizeSearchText(doc.descLower) {
		doc.descTF[tok]++
		doc.descDL++
	}
	return doc
}

func scoreSearchDocs(query string, docs []searchDoc) []float64 {
	n := len(docs)
	scores := make([]float64, n)
	if n == 0 {
		return scores
	}

	rawTerms := splitQueryTerms(query)
	if len(rawTerms) == 0 {
		return scores
	}
	// token -> best weight (direct query term=1.0, synonym expansion=0.72)
	termWeights := make(map[string]float64)
	synLookup := getSynonymLookup()

	addToken := func(tok string, w float64) {
		if tok == "" {
			return
		}
		if prev, ok := termWeights[tok]; !ok || w > prev {
			termWeights[tok] = w
		}
	}

	expandedPhrases := make(map[string]float64)
	addPhrase := func(p string, w float64) {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			return
		}
		if prev, ok := expandedPhrases[p]; !ok || w > prev {
			expandedPhrases[p] = w
		}
	}

	queryLower := strings.ToLower(strings.TrimSpace(query))
	addPhrase(queryLower, 1.0)

	// Collect tokens and expand synonyms
	for _, qt := range rawTerms {
		addPhrase(qt, 1.0)
		toks := tokenizeSearchText(qt)
		for _, tok := range toks {
			// Single CJK rune is noisier than bigram/ascii token
			if isSingleCJKRune(tok) {
				addToken(tok, 0.35)
			} else {
				addToken(tok, 1.0)
			}
			// Check exact synonym hits on token
			if syns, ok := synLookup[tok]; ok {
				for _, syn := range syns {
					addPhrase(syn, 0.72)
					for _, st := range tokenizeSearchText(syn) {
						if isSingleCJKRune(st) {
							addToken(st, 0.22)
						} else {
							addToken(st, 0.72)
						}
					}
				}
			}
		}
		// Check exact synonym hits on full query segment
		if syns, ok := synLookup[qt]; ok {
			for _, syn := range syns {
				addPhrase(syn, 0.72)
				for _, st := range tokenizeSearchText(syn) {
					if isSingleCJKRune(st) {
						addToken(st, 0.22)
					} else {
						addToken(st, 0.72)
					}
				}
			}
		}
	}

	// Compute average field lengths & DF for BM25
	var sumName, sumKw, sumDesc float64
	dfName := make(map[string]int, len(termWeights))
	dfKw := make(map[string]int, len(termWeights))
	dfDesc := make(map[string]int, len(termWeights))

	for i := range docs {
		d := &docs[i]
		sumName += float64(d.nameDL)
		sumKw += float64(d.kwDL)
		sumDesc += float64(d.descDL)
		for tok := range termWeights {
			if d.nameTF[tok] > 0 {
				dfName[tok]++
			}
			if d.kwTF[tok] > 0 {
				dfKw[tok]++
			}
			if d.descTF[tok] > 0 {
				dfDesc[tok]++
			}
		}
	}
	avgName := maxFloat(1.0, sumName/float64(n))
	avgKw := maxFloat(1.0, sumKw/float64(n))
	avgDesc := maxFloat(1.0, sumDesc/float64(n))

	for i := range docs {
		d := &docs[i]
		var total float64

		// 1. Exact / prefix / substring boosts on phrases (direct + synonym)
		for phrase, pw := range expandedPhrases {
			if phrase == "" {
				continue
			}
			if d.nameLower == phrase {
				total += 25.0 * pw
			} else if strings.HasPrefix(d.nameLower, phrase) {
				total += 12.0 * pw
			} else if strings.Contains(d.nameLower, phrase) && len([]rune(phrase)) >= 2 {
				total += 8.0 * pw
			}

			bestKW := 0.0
			for _, kw := range d.keywordsLower {
				if kw == phrase {
					if 14.0*pw > bestKW {
						bestKW = 14.0 * pw
					}
				} else if strings.Contains(kw, phrase) && len([]rune(phrase)) >= 2 {
					if 6.5*pw > bestKW {
						bestKW = 6.5 * pw
					}
				}
			}
			total += bestKW

			if d.catLower == phrase || d.catLabelLower == phrase {
				total += 8.0 * pw
			} else if len([]rune(phrase)) >= 2 && strings.Contains(d.catLabelLower, phrase) {
				total += 4.5 * pw
			}

			if len([]rune(phrase)) >= 2 && strings.Contains(d.descLower, phrase) {
				total += 3.2 * pw
			}
		}

		// 2. BM25 weighted field scores
		for tok, tw := range termWeights {
			if tf := d.nameTF[tok]; tf > 0 {
				total += 4.0 * tw * bm25(tf, d.nameDL, avgName, dfName[tok], n)
			}
			if tf := d.kwTF[tok]; tf > 0 {
				total += 3.2 * tw * bm25(tf, d.kwDL, avgKw, dfKw[tok], n)
			}
			if tf := d.descTF[tok]; tf > 0 {
				total += 1.8 * tw * bm25(tf, d.descDL, avgDesc, dfDesc[tok], n)
			}
		}

		scores[i] = total
	}

	return scores
}

func bm25(tf, dl int, avgdl float64, df, totalDocs int) float64 {
	const k1 = 1.2
	const b = 0.75
	idf := math.Log(1.0 + (float64(totalDocs-df)+0.5)/(float64(df)+0.5))
	tfFloat := float64(tf)
	denom := tfFloat + k1*(1.0-b+b*(float64(dl)/avgdl))
	if denom <= 0 {
		return 0
	}
	return idf * (tfFloat * (k1 + 1.0)) / denom
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func splitQueryTerms(query string) []string {
	f := func(r rune) bool {
		return unicode.IsSpace(r) || r == '/' || r == '、' || r == ',' || r == '，' || r == ';' || r == '；' || r == '|' || r == '｜'
	}
	parts := strings.FieldsFunc(strings.ToLower(strings.TrimSpace(query)), f)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.Trim(p, `"'`+"`()（）[]【】:：。!?！？")
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// tokenizeSearchText 中英文混合分词：ASCII 按单词/下划线切分，连续中文输出单字 + 二元 bigram + 短词
func tokenizeSearchText(text string) []string {
	if text == "" {
		return nil
	}
	runes := []rune(strings.ToLower(text))
	var tokens []string
	var asciiBuf []rune
	var cjkBuf []rune

	flushASCII := func() {
		if len(asciiBuf) == 0 {
			return
		}
		word := string(asciiBuf)
		tokens = append(tokens, word)
		if strings.ContainsRune(word, '_') {
			for _, sub := range strings.Split(word, "_") {
				if sub != "" {
					tokens = append(tokens, sub)
				}
			}
		}
		asciiBuf = asciiBuf[:0]
	}

	flushCJK := func() {
		n := len(cjkBuf)
		if n == 0 {
			return
		}
		for i := 0; i < n; i++ {
			tokens = append(tokens, string(cjkBuf[i]))
			if i+1 < n {
				tokens = append(tokens, string(cjkBuf[i:i+2]))
			}
		}
		if n >= 3 && n <= 6 {
			tokens = append(tokens, string(cjkBuf))
		}
		cjkBuf = cjkBuf[:0]
	}

	for _, r := range runes {
		switch {
		case r == '_' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			flushCJK()
			asciiBuf = append(asciiBuf, r)
		case unicode.Is(unicode.Han, r):
			flushASCII()
			cjkBuf = append(cjkBuf, r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return tokens
}

func isSingleCJKRune(tok string) bool {
	r := []rune(tok)
	return len(r) == 1 && unicode.Is(unicode.Han, r[0])
}

func splitSchemaArgs(schema InputSchema) (required []string, optional []string) {
	reqSet := make(map[string]bool, len(schema.Required))
	required = make([]string, 0, len(schema.Required))
	for _, k := range schema.Required {
		if !reqSet[k] {
			reqSet[k] = true
			required = append(required, k)
		}
	}
	sort.Strings(required)

	for k := range schema.Properties {
		if !reqSet[k] {
			optional = append(optional, k)
		}
	}
	sort.Strings(optional)
	return required, optional
}

func jsonTextResult(v interface{}) *ToolCallResult {
	b, err := json.Marshal(v)
	if err != nil {
		return ErrorResult(fmt.Sprintf("结果编码失败: %v", err))
	}
	return TextResult(string(b))
}

func asString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asBool(v interface{}) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func asInt(v interface{}) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	default:
		return 0, false
	}
}
