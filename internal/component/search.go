package component

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/hearthroom/cli/internal/gamecontract"
)

type LocalizedText map[string]string

func (l LocalizedText) Pick(lang string) string {
	if lang != "" {
		if v := l[lang]; v != "" {
			return v
		}
	}
	if v := l["zh-Hant"]; v != "" {
		return v
	}
	if v := l["en"]; v != "" {
		return v
	}
	for _, v := range l {
		if v != "" {
			return v
		}
	}
	return ""
}

type RecipeComponent struct {
	ID       string        `json:"id"`
	Role     LocalizedText `json:"role"`
	Optional bool          `json:"optional,omitempty"`
}

type Recipe struct {
	ID         string            `json:"id"`
	Title      LocalizedText     `json:"title"`
	Wish       LocalizedText     `json:"wish"`
	Engine     string            `json:"engine"`
	Keywords   []string          `json:"keywords"`
	Components []RecipeComponent `json:"components"`
	Wiring     LocalizedText     `json:"wiring"`
}

type RecipeCatalog struct {
	Version           int                 `json:"version"`
	ComponentKeywords map[string][]string `json:"componentKeywords,omitempty"`
	Recipes           []Recipe            `json:"recipes"`
}

type RecipeMatch struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Wish       string   `json:"wish"`
	Engine     string   `json:"engine"`
	GuideCmd   string   `json:"guideCmd"`
	Components []string `json:"components"`
	Score      int      `json:"score,omitempty"`
}

var loadRecipes = sync.OnceValues(func() (RecipeCatalog, error) {
	var cat RecipeCatalog
	err := json.Unmarshal(gamecontract.RecipesJSON(), &cat)
	return cat, err
})

// Recipes returns the canonical pinned recipe catalog from hearthroom/components.
func Recipes() (RecipeCatalog, error) {
	return loadRecipes()
}

// Common Simplified -> Traditional Chinese rune fold for gaming/authoring queries
// so authors writing in either zh-Hans or zh-Hant match the same keywords and recipes.
var simpToTrad = map[rune]rune{
	'摇': '搖', '杆': '桿', '动': '動', '龟': '龜', '汤': '湯', '视': '視', '觉': '覺',
	'绘': '繪', '档': '檔', '图': '圖', '鉴': '鑑', '音': '音', '乐': '樂', '随': '隨',
	'机': '機', '关': '關', '战': '戰', '拍': '拍', '卖': '賣', '决': '決', '斗': '鬥',
	'说': '說', '触': '觸', '键': '鍵', '盘': '盤', '观': '觀', '顶': '頂', '栏': '欄',
	'屉': '屜', '范': '範', '错': '錯', '误': '誤', '还': '還', '声': '聲', '转': '轉',
	'场': '場', '飘': '飄', '顿': '頓', '帧': '幀', '闪': '閃', '圆': '圓', '隐': '隱',
	'谜': '謎', '评': '評', '记': '記', '忆': '憶', '导': '導', '弹': '彈', '话': '話',
	'换': '換', '载': '載', '暂': '暫', '结': '結', '标': '標', '题': '題', '绑': '綁',
	'双': '雙', '连': '連', '击': '擊', '伤': '傷', '缩': '縮', '点': '點', '选': '選',
	'语': '語', '对': '對', '剧': '劇', '逻': '邏', '辑': '輯', '态': '態', '寻': '尋',
	'雾': '霧', '区': '區', '边': '邊', '签': '簽', '规': '規', '则': '則', '志': '誌',
	'录': '錄', '测': '測', '试': '試', '画': '畫', '镜': '鏡', '灯': '燈', '节': '節',
	'悬': '懸', '辩': '辯', '论': '論', '谎': '謊', '侦': '偵', '咏': '詠', '咒': '咒',
	'属': '屬', '资': '資', '难': '難', '经': '經', '营': '營', '拟': '擬', '恋': '戀',
	'爱': '愛', '择': '擇', '单': '單', '负': '負', '报': '報', '绩': '績', '锁': '鎖',
	'奖': '獎', '励': '勵', '装': '裝', '备': '備', '级': '級', '买': '買', '贸': '貿',
	'敌': '敵', '护': '護', '却': '卻', '计': '計', '时': '時', '币': '幣', '复': '復',
	'横': '橫', '脱': '脫', '鸽': '鴿', '扫': '掃', '种': '種', '钓': '釣', '网': '網',
	'页': '頁', '气': '氣', '线': '線', '骗': '騙', '盖': '蓋', '杀': '殺', '开': '開',
	'戏': '戲', '游': '遊', '组': '組', '厅': '廳', '数': '數', '给': '給', '让': '讓', '为': '為',
	'与': '與', '从': '從', '个': '個', '们': '們', '这': '這', '进': '進', '过': '過',
	'发': '發', '现': '現', '无': '無', '当': '當', '实': '實', '体': '體', '会': '會',
	'来': '來', '后': '後', '里': '裡', '样': '樣', '没': '沒', '头': '頭',
	'长': '長', '间': '間', '门': '門', '问': '問', '风': '風', '飞': '飛', '马': '馬',
	'鸟': '鳥', '鱼': '魚', '龙': '龍', '齐': '齊', '齿': '齒', '领': '領', '国': '國',
	'陆': '陸', '岛': '島', '铁': '鐵', '银': '銀', '铜': '銅', '钢': '鋼', '剑': '劍',
	'枪': '槍', '炮': '砲', '药': '藥', '术': '術', '万': '萬', '亿': '億', '宝': '寶',
	'贝': '貝', '财': '財', '货': '貨', '赌': '賭', '赢': '贏', '阶': '階', '层': '層',
	'阵': '陣', '条': '條', '块': '塊', '积': '積', '拼': '拼', '搜': '搜', '查': '查',
	'写': '寫', '读': '讀', '传': '傳', '输': '輸', '证': '證', '审': '審', '核': '核',
	'验': '驗', '确': '確', '设': '設',
}

// NormalizeQuery lowercases text and folds common Simplified Chinese runes to Traditional Chinese.
func NormalizeQuery(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if mapped, ok := simpToTrad[r]; ok {
			b.WriteRune(mapped)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func isASCIIAlphaNum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}

// containsTerm checks whether haystack contains needle, applying word-boundary guards
// for short ASCII terms so "ai" or "2d" does not falsely match inside unrelated English words.
func containsTerm(haystack, needle string) bool {
	if needle == "" || haystack == "" {
		return false
	}
	asciiOnly := true
	for _, r := range needle {
		if r > 127 {
			asciiOnly = false
			break
		}
	}
	if !asciiOnly || len(needle) > 3 {
		return strings.Contains(haystack, needle)
	}
	start := 0
	for {
		idx := strings.Index(haystack[start:], needle)
		if idx < 0 {
			return false
		}
		abs := start + idx
		leftOK := abs == 0
		if !leftOK {
			r, _ := utf8.DecodeLastRuneInString(haystack[:abs])
			leftOK = !isASCIIAlphaNum(r)
		}
		end := abs + len(needle)
		rightOK := end == len(haystack)
		if !rightOK {
			r, _ := utf8.DecodeRuneInString(haystack[end:])
			rightOK = !isASCIIAlphaNum(r)
		}
		if leftOK && rightOK {
			return true
		}
		start = abs + 1
	}
}

var stopBigrams = map[string]bool{
	"我要": true, "我想": true, "幫我": true, "做個": true, "一個": true, "要有": true,
	"可以": true, "怎麼": true, "這個": true, "那個": true, "什麼": true, "能夠": true,
	"使用": true, "需要": true, "想要": true, "一種": true, "那種": true, "一樣": true,
	"遊戲": true, "小遊": true, "戲要": true, "玩家": true, "時候": true,
}

func extractTokens(norm string) (words []string, bigrams []string) {
	seenW := map[string]bool{}
	seenB := map[string]bool{}
	var asciiBuf strings.Builder
	var cjkRunes []rune
	flushASCII := func() {
		if asciiBuf.Len() == 0 {
			return
		}
		w := asciiBuf.String()
		asciiBuf.Reset()
		if len(w) >= 2 && !seenW[w] {
			seenW[w] = true
			words = append(words, w)
		}
	}
	flushCJK := func() {
		if len(cjkRunes) >= 2 {
			for i := 0; i+1 < len(cjkRunes); i++ {
				bg := string(cjkRunes[i : i+2])
				if !stopBigrams[bg] && !seenB[bg] {
					seenB[bg] = true
					bigrams = append(bigrams, bg)
				}
			}
		}
		cjkRunes = cjkRunes[:0]
	}
	for _, r := range norm {
		switch {
		case isASCIIAlphaNum(r) || r == '-' || r == '_':
			flushCJK()
			asciiBuf.WriteRune(r)
		case isCJK(r):
			flushASCII()
			cjkRunes = append(cjkRunes, r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return words, bigrams
}

func scoreTextFields(normQ string, words, bigrams []string, id string, keywords []string, title, summary string) int {
	score := 0
	normID := strings.ToLower(id)
	shortID := normID
	if _, name, ok := strings.Cut(normID, "/"); ok {
		shortID = name
	}
	if normQ == normID || normQ == shortID {
		score += 1000
	} else if len(normQ) >= 2 && strings.Contains(normID, normQ) {
		score += 450
	}

	normTitle := NormalizeQuery(title)
	normSummary := NormalizeQuery(summary)
	if len(normQ) >= 2 {
		if containsTerm(normTitle, normQ) {
			score += 320
		}
		if containsTerm(normSummary, normQ) {
			score += 200
		}
	}

	kwMatched := 0
	for _, rawKw := range keywords {
		kw := NormalizeQuery(rawKw)
		runes := utf8.RuneCountInString(kw)
		if runes < 2 {
			continue
		}
		if normQ == kw {
			score += 420
			kwMatched++
			continue
		}
		if containsTerm(normQ, kw) {
			score += 150 + 25*min(runes, 6)
			kwMatched++
			continue
		}
		if utf8.RuneCountInString(normQ) >= 2 && containsTerm(kw, normQ) {
			score += 220
			kwMatched++
		}
	}

	tokenScore := 0
	for _, w := range words {
		if containsTerm(normID, w) {
			tokenScore += 140
		} else if containsTerm(normTitle, w) {
			tokenScore += 100
		} else if containsTerm(normSummary, w) {
			tokenScore += 60
		} else {
			for _, rawKw := range keywords {
				if containsTerm(NormalizeQuery(rawKw), w) {
					tokenScore += 110
					break
				}
			}
		}
	}
	for _, bg := range bigrams {
		if strings.Contains(normTitle, bg) {
			tokenScore += 65
		} else if strings.Contains(normSummary, bg) {
			tokenScore += 40
		} else {
			for _, rawKw := range keywords {
				if strings.Contains(NormalizeQuery(rawKw), bg) {
					tokenScore += 75
					break
				}
			}
		}
	}
	score += min(tokenScore, 480)
	_ = kwMatched
	return score
}

// MatchRecipes scores canonical recipes against a natural-language wish, genre, or recipe ID.
func MatchRecipes(query string, limit int, lang string) []RecipeMatch {
	cat, err := Recipes()
	if err != nil || strings.TrimSpace(query) == "" {
		return nil
	}
	normQ := NormalizeQuery(query)
	words, bigrams := extractTokens(normQ)

	type scored struct {
		match RecipeMatch
	}
	var out []scored
	for _, r := range cat.Recipes {
		title := r.Title.Pick(lang)
		wish := r.Wish.Pick(lang)
		wiring := r.Wiring.Pick(lang)
		allTitles := r.Title["zh-Hant"] + " " + r.Title["en"]
		allText := r.Wish["zh-Hant"] + " " + r.Wish["en"] + " " + wiring
		s := scoreTextFields(normQ, words, bigrams, r.ID, r.Keywords, allTitles, allText)
		if s < 140 {
			continue
		}
		compIDs := make([]string, 0, len(r.Components))
		for _, c := range r.Components {
			compIDs = append(compIDs, c.ID)
		}
		out = append(out, scored{match: RecipeMatch{
			ID:         r.ID,
			Title:      title,
			Wish:       wish,
			Engine:     r.Engine,
			GuideCmd:   "hearthroom component guide " + r.ID,
			Components: compIDs,
			Score:      s,
		}})
	}
	slices.SortFunc(out, func(a, b scored) int {
		if a.match.Score != b.match.Score {
			return b.match.Score - a.match.Score
		}
		return strings.Compare(a.match.ID, b.match.ID)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	res := make([]RecipeMatch, len(out))
	for i, item := range out {
		res[i] = item.match
	}
	return res
}

// ScoreEntry computes the relevance of a catalog entry to a natural-language query.
func ScoreEntry(query string, entry CatalogEntry, extraKeywords []string, recipeBoost int) int {
	normQ := NormalizeQuery(query)
	if normQ == "" {
		return 0
	}
	words, bigrams := extractTokens(normQ)
	keywords := mergeKeywords(entry.Keywords, extraKeywords)
	base := scoreTextFields(normQ, words, bigrams, entry.ID, keywords, entry.Title, entry.Summary)
	if base == 0 && recipeBoost == 0 {
		return 0
	}
	return base + recipeBoost
}

func mergeKeywords(a, b []string) []string {
	if len(b) == 0 {
		return a
	}
	if len(a) == 0 {
		return b
	}
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, kw := range list {
			k := NormalizeQuery(kw)
			if k != "" && !seen[k] {
				seen[k] = true
				out = append(out, kw)
			}
		}
	}
	return out
}

// RankSearch ranks catalog entries against a natural-language query using live keywords,
// pinned fallback keywords, and matched recipes.
func RankSearch(query string, items []CatalogEntry, recipes []RecipeMatch, limit, offset int, warnings []string) CatalogPage {
	cat, _ := Recipes()
	boosts := map[string]int{}
	for idx, rm := range recipes {
		for _, r := range cat.Recipes {
			if r.ID != rm.ID {
				continue
			}
			for _, rc := range r.Components {
				b := 110
				if rc.Optional {
					b = 55
				}
				if idx > 0 {
					b = b / 2
				}
				if b > boosts[rc.ID] {
					boosts[rc.ID] = b
				}
			}
		}
	}

	type scored struct {
		entry CatalogEntry
		score int
	}
	ranked := make([]scored, 0, len(items))
	for _, item := range items {
		s := ScoreEntry(query, item, cat.ComponentKeywords[item.ID], boosts[item.ID])
		if s > 0 {
			ranked = append(ranked, scored{entry: item, score: s})
		}
	}
	slices.SortFunc(ranked, func(a, b scored) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.entry.ID, b.entry.ID)
	})
	if offset < 0 {
		offset = 0
	}
	if offset > len(ranked) {
		offset = len(ranked)
	}
	ranked = ranked[offset:]
	hasNext := false
	if limit > 0 && len(ranked) > limit {
		ranked = ranked[:limit]
		hasNext = true
	}
	out := make([]CatalogEntry, len(ranked))
	for i, r := range ranked {
		out[i] = r.entry
	}
	return CatalogPage{
		Items:    out,
		Recipes:  recipes,
		Limit:    limit,
		Offset:   offset,
		HasNext:  hasNext,
		Warnings: warnings,
	}
}

func parseLimit(raw string, fallback int) int {
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return n
	}
	return fallback
}

func parseOffset(raw string) int {
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return n
	}
	return 0
}
