// Package norm 负责"放在一起"的规则：片名归一、大类映射、拼音、站点名清洗。
package norm

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

// 大类代码。顺序就是 App 顶部栏/「更多」里的顺序。
const (
	CatMovie   = "movie"
	CatTV      = "tv"
	CatVariety = "variety"
	CatAnime   = "anime"
	CatDoc     = "doc"
	CatShort   = "short"
	CatSports  = "sports"
	CatAdult   = "adult"
	CatOther   = "other"
)

// Cats 是全部大类及中文名。
var Cats = []struct{ Code, Name string }{
	{CatMovie, "电影"}, {CatTV, "电视剧"}, {CatVariety, "综艺"}, {CatAnime, "动漫"},
	{CatDoc, "纪录片"}, {CatShort, "短剧"}, {CatSports, "体育"}, {CatAdult, "伦理"}, {CatOther, "其他"},
}

// CatName 返回大类中文名。
func CatName(code string) string {
	for _, c := range Cats {
		if c.Code == code {
			return c.Name
		}
	}
	return "其他"
}

// Halfwidth 全角转半角。
func Halfwidth(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == 0x3000:
			r = ' '
		case r >= 0xFF01 && r <= 0xFF5E:
			r -= 0xFEE0
		}
		b.WriteRune(r)
	}
	return b.String()
}

var cnDigits = map[rune]int{'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}

// cnNum 把"十二""二十三""三"这类中文数字转成阿拉伯数字（1~99）。
func cnNum(s string) (int, bool) {
	rs := []rune(s)
	if len(rs) == 0 {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	n := 0
	if i := strings.IndexRune(s, '十'); i >= 0 {
		left := []rune(s[:i])
		right := []rune(s[i+len("十"):])
		tens := 1
		if len(left) == 1 {
			v, ok := cnDigits[left[0]]
			if !ok {
				return 0, false
			}
			tens = v
		} else if len(left) > 1 {
			return 0, false
		}
		n = tens * 10
		if len(right) == 1 {
			v, ok := cnDigits[right[0]]
			if !ok {
				return 0, false
			}
			n += v
		} else if len(right) > 1 {
			return 0, false
		}
		return n, true
	}
	if len(rs) == 1 {
		v, ok := cnDigits[rs[0]]
		return v, ok
	}
	return 0, false
}

var (
	reBracket = regexp.MustCompile(`[\(\[【（〔［][^\)\]】）〕］]*[\)\]】）〕］]`)
	reSeason  = regexp.MustCompile(`第([0-9零〇一二两三四五六七八九十]+)([季部])`)
	reSeasonE = regexp.MustCompile(`(?i)\bs(?:eason)?\s*0*([0-9]{1,2})\b`)
	// 版本/画质/语言后缀，对合并没有意义
	noise = []string{
		"国粤双语", "国英双语", "中英双字", "中英字幕", "中文字幕", "双语字幕", "未删减版", "无删减版", "导演剪辑版",
		"抢先版", "完整版", "加长版", "未删减", "无删减", "高清版", "蓝光版", "原声版", "国语版", "粤语版",
		"普通话", "国语", "粤语", "双语", "中字", "原声", "高清", "超清", "蓝光",
	}
	reASCIINoise = regexp.MustCompile(`\b(1080p|720p|2160p|4k|hdtc|hd|tc|bd|dvd)\b`)
)

// Title 把片名归一成合并用的键：全角转半角、小写、去括号内容、去版本/语言后缀、
// "第二季"统一成"第2季"、去掉空格和标点。保留季数，避免不同季被合并。
func Title(s string) string {
	s = strings.ToLower(Halfwidth(strings.TrimSpace(s)))
	s = reBracket.ReplaceAllString(s, "")
	s = reSeason.ReplaceAllStringFunc(s, func(m string) string {
		sm := reSeason.FindStringSubmatch(m)
		if n, ok := cnNum(sm[1]); ok {
			return "第" + strconv.Itoa(n) + "季"
		}
		return m
	})
	s = reSeasonE.ReplaceAllString(s, "第${1}季")
	s = strings.ReplaceAll(s, "第1季", "")
	for _, n := range noise {
		s = strings.ReplaceAll(s, n, "")
	}
	s = reASCIINoise.ReplaceAllString(s, "")
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return strings.ToLower(strings.TrimSpace(s))
	}
	return out
}

var generic = map[string]bool{
	"电影": true, "电影片": true, "电视剧": true, "连续剧": true, "剧集": true, "综艺": true, "动漫": true, "动画": true,
	"短剧": true, "纪录片": true, "记录片": true, "体育": true, "伦理": true, "伦理片": true, "其他": true, "全部": true,
}

var adultWords = []string{
	"伦理", "福利", "写真", "情色", "三级", "里番", "成人", "激情", "美女", "擦边", "性感", "倫理",
	"av", "无码", "有码", "麻豆", "传媒", "自拍", "偷拍", "探花", "sm", "调教", "乱伦",
	"丝袜", "制服", "口交", "自慰", "群交", "多p", "h漫", "网黄", "暗网", "黑料",
	"强奸", "迷奸", "人兽", "色情", "诱惑", "女优",
}

var normalSiteClasses = []string{
	"动作片", "喜剧片", "爱情片", "科幻片", "恐怖片", "剧情片", "战争片",
	"国产剧", "欧美剧", "大陆综艺", "国产动漫", "纪录片", "记录片",
}

// IsAdultType 判断站点分类名是否属于 18+ 成人分类。
func IsAdultType(typeName string) bool {
	lt := strings.ToLower(strings.TrimSpace(Halfwidth(typeName)))
	for _, w := range adultWords {
		if strings.Contains(lt, w) {
			return true
		}
	}
	return false
}

// IsAdultSite 根据站点的分类列表判断该站是否为成人专用站。
func IsAdultSite(classes []string) bool {
	if len(classes) == 0 {
		return false
	}
	adultHits, normalHits := 0, 0
	for _, c := range classes {
		if IsAdultType(c) {
			adultHits++
		}
		hc := strings.TrimSpace(Halfwidth(c))
		for _, n := range normalSiteClasses {
			if hc == n {
				normalHits++
				break
			}
		}
	}
	if adultHits >= 2 && normalHits == 0 {
		return true
	}
	return adultHits*5 >= len(classes)*2
}

// AdultGenre 从成人站的分类名里提取干净的小类型。
func AdultGenre(typeName string) string {
	t := strings.TrimSpace(Halfwidth(typeName))
	if parts := strings.FieldsFunc(t, func(r rune) bool { return r == '/' || r == '／' || r == '>' || r == '-' }); len(parts) > 1 {
		t = strings.TrimSpace(parts[len(parts)-1])
	}
	if generic[t] || t == CatName(CatAdult) || len([]rune(t)) > 6 {
		return ""
	}
	return t
}

// Category 根据站点分类名（type_name）和片名猜大类，并给出用于筛选的小类型。
func Category(typeName, name string) (cat, genre string) {
	t := strings.TrimSpace(Halfwidth(typeName))
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(t, w) {
				return true
			}
		}
		return false
	}
	switch {
	case IsAdultType(t):
		cat = CatAdult
	case has("预告", "花絮", "解说"):
		cat = CatOther // 预告片/花絮不是正片，别混进电影
	case has("短剧", "短劇", "爽文", "微剧", "爽剧", "漫剧", "反转", "逆袭", "霸总", "战神", "赘婿"):
		cat = CatShort
	case has("纪录", "记录", "紀錄"):
		cat = CatDoc
	case has("动漫", "动画", "番剧", "国漫", "日漫", "美漫", "卡通", "動漫", "動畫"):
		cat = CatAnime
	case has("综艺", "真人秀", "晚会", "脱口秀", "选秀", "綜藝"):
		cat = CatVariety
	case has("体育", "赛事", "篮球", "足球", "NBA", "体坛", "體育"):
		cat = CatSports
	case has("剧", "劇"):
		cat = CatTV
	case has("片", "电影", "電影", "影院"):
		cat = CatMovie
	default:
		cat = CatOther
	}
	genre = ""
	// "电影/动作" 这种带上级分类的写法，只取最后一段
	if parts := strings.FieldsFunc(t, func(r rune) bool { return r == '/' || r == '／' || r == '>' }); len(parts) > 1 {
		t = strings.TrimSpace(parts[len(parts)-1])
	}
	if !generic[t] && t != CatName(cat) {
		genre = t
		for _, suf := range []string{"电影", "片", "剧", "劇", "动漫", "综艺", "节目"} {
			// "动作片"→"动作"，但"日剧""韩剧"这种去掉后只剩一个字的保留原样
			if strings.HasSuffix(genre, suf) && len([]rune(genre))-len([]rune(suf)) >= 2 {
				genre = strings.TrimSuffix(genre, suf)
				break
			}
		}
		if len([]rune(genre)) > 6 {
			genre = ""
		}
	}
	return cat, CanonGenre(cat, genre)
}

// 各站对地区的叫法五花八门（内地/大陆/国产、日本/日剧……），统一成一种，筛选条才干净。
var regionAlias = map[string]string{
	"国产": "国产", "内地": "国产", "大陆": "国产", "中国大陆": "国产", "华语": "国产", "国语": "国产", "中国": "国产", "国剧": "国产",
	"香港": "港台", "港": "港台", "台湾": "港台", "台": "港台", "港台": "港台", "港澳": "港台", "港剧": "港台", "台剧": "港台", "粤语": "港台", "港澳台": "港台",
	"日本": "日本", "日剧": "日本", "日": "日本", "韩国": "韩国", "韩剧": "韩国", "韩": "韩国", "日韩": "日韩",
	"欧美": "欧美", "美国": "欧美", "英国": "欧美", "美剧": "欧美", "英剧": "欧美", "欧洲": "欧美", "美": "欧美", "欧": "欧美",
	"泰国": "泰国", "泰剧": "泰国", "泰": "泰国", "马泰": "泰国",
	"海外": "海外", "其他国家": "海外", "其它": "海外",
}

var canonByCat = map[string]map[string]string{
	CatTV:      {"国产": "国产剧", "港台": "港台剧", "日本": "日剧", "韩国": "韩剧", "日韩": "日韩剧", "欧美": "欧美剧", "泰国": "泰剧", "海外": "海外剧"},
	CatAnime:   {"国产": "国漫", "港台": "港台", "日本": "日漫", "韩国": "日韩", "日韩": "日韩", "欧美": "欧美", "泰国": "海外", "海外": "海外"},
	CatVariety: {"国产": "大陆", "港台": "港台", "日本": "日韩", "韩国": "日韩", "日韩": "日韩", "欧美": "欧美", "泰国": "海外", "海外": "海外"},
}

// CanonGenre 把小类型名统一（主要是地区）。不认识的原样返回。
func CanonGenre(cat, g string) string {
	if cat == CatShort {
		// 「古装仙侠短剧」去掉「剧」后剩「古装仙侠短」：短剧分类下再去掉「短」
		if t := strings.TrimSuffix(g, "短"); t != g && len([]rune(t)) >= 2 {
			g = t
		}
		if strings.EqualFold(g, "ai") {
			g = "AI"
		}
		return g
	}
	r, ok := regionAlias[g]
	if !ok {
		return g
	}
	if m := canonByCat[cat]; m != nil {
		if v := m[r]; v != "" {
			return v
		}
	}
	return r
}

var pyArgs = func() pinyin.Args {
	a := pinyin.NewArgs()
	a.Style = pinyin.Normal
	a.Fallback = func(r rune, _ pinyin.Args) []string {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return []string{strings.ToLower(string(r))}
		}
		return nil
	}
	return a
}()

// Pinyin 返回全拼（无空格）和首字母，例如 西游记 -> xiyouji, xyj。
func Pinyin(s string) (full, initials string) {
	var fb, ib strings.Builder
	for _, syl := range pinyin.Pinyin(Halfwidth(s), pyArgs) {
		if len(syl) == 0 || syl[0] == "" {
			continue
		}
		fb.WriteString(syl[0])
		ib.WriteByte(syl[0][0])
	}
	return fb.String(), ib.String()
}

var reYear = regexp.MustCompile(`(19|20)\d{2}`)

// Year 从任意字符串里取年份。
func Year(s string) int {
	if m := reYear.FindString(s); m != "" {
		y, _ := strconv.Atoi(m)
		if y >= 1900 && y <= time.Now().Year()+2 {
			return y
		}
	}
	return 0
}

var shanghai = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return l
	}
	return time.FixedZone("CST", 8*3600)
}()

// Shanghai 返回北京时间时区。
func Shanghai() *time.Location { return shanghai }

// Time 解析采集站的 vod_time（北京时间），也接受秒级时间戳。
func Time(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02", "2006/01/02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, shanghai); err == nil {
			return t
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 1e9 && n < 1e10 {
		return time.Unix(n, 0)
	}
	return time.Time{}
}

// Score 解析评分（0~10）。
func Score(vals ...string) float64 {
	for _, v := range vals {
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err == nil && f > 0 && f <= 10 {
			return f
		}
	}
	return 0
}

// SourceName 清洗站点名：去 emoji 和装饰符、去"影视/资源/采集/直连"等字眼。
func SourceName(s string) string {
	var b strings.Builder
	for _, r := range Halfwidth(s) {
		switch {
		case unicode.Is(unicode.Han, r), unicode.IsLetter(r), unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	out := b.String()
	for _, w := range []string{"影视", "资源", "采集", "直连", "接口", "官方"} {
		out = strings.ReplaceAll(out, w, " ")
	}
	out = strings.Join(strings.Fields(out), " ")
	if out == "" {
		return strings.TrimSpace(s)
	}
	return out
}

// Clean 去掉简介里的 HTML 标签和多余空白。
func Clean(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
			b.WriteRune(' ')
		case !in:
			b.WriteRune(r)
		}
	}
	out := b.String()
	for _, e := range [][2]string{{"&nbsp;", " "}, {"&amp;", "&"}, {"&lt;", "<"}, {"&gt;", ">"}, {"&quot;", "\""}, {"&#39;", "'"}, {"&ldquo;", "“"}, {"&rdquo;", "”"}, {"&hellip;", "…"}, {"&mdash;", "—"}} {
		out = strings.ReplaceAll(out, e[0], e[1])
	}
	return strings.Join(strings.Fields(out), " ")
}
