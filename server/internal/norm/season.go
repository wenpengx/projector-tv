package norm

import (
	"regexp"
	"strconv"
	"strings"
)

// Series 是从片名里解析出的系列/分季信息。
type Series struct {
	Base    string // 系列主名（用于归一组）
	Order   int    // 排序编号：1..30 表示第几季/部；1990..2099 表示年份分季；0 表示无编号副标题
	Sub     string // 副标题或篇章名，如 "护戒使者"、"终局之战"、"游郭篇"、"最终季"
	IsYear  bool   // 是否按年份分季（如 奔跑吧2024）
	Matched bool   // 是否明确匹配到系列特征
}

var (
	seasonCN      = regexp.MustCompile(`^(.*?)\s*第\s*([0-9一二三四五六七八九十两零]+)\s*([季部辑弹篇章])(?:\s*[:：\-—·]\s*(.+))?$`)
	seasonENWord  = regexp.MustCompile(`(?i)^(.*?)\s*(?:season|part)\s*0*(\d{1,2})(?:\s*[:：\-—·]\s*(.+))?$`)
	seasonENShort = regexp.MustCompile(`(?i)^(.*?[^a-zA-Z0-9])\s*s\s*0*(\d{1,2})(?:\s*[:：\-—·]\s*(.+))?$`)
	seasonSubNum  = regexp.MustCompile(`^(.*[^\d\s])\s*0*(\d{1,2})\s*[:：]\s*(.+)$`)
	seasonYearRe  = regexp.MustCompile(`^(.*?[^\d\s])\s*(199\d|20[0-3]\d)(?:\s*季)?$`)
	seasonNum     = regexp.MustCompile(`([^\d\s])\s*0*(\d{1,2})$`)
	seasonRoman   = regexp.MustCompile(`^(.*[^\sA-Za-z0-9])\s*(II|III|IV|V|VI|VII|VIII|IX|X)(?:\s*[:：]\s*(.+))?$`)
	seasonArc     = regexp.MustCompile(`^(.+?)\s*(最终季|完结篇|特别篇|前篇|后篇|剧场版|[^\s:：·]{2,4}篇)$`)
	seasonColon   = regexp.MustCompile(`^(.+?)\s*[:：]\s*(.+)$`)
)

var romanMap = map[string]int{
	"II": 2, "III": 3, "IV": 4, "V": 5, "VI": 6, "VII": 7, "VIII": 8, "IX": 9, "X": 10,
}

// cleanSeriesTitle 去掉括号内容与尾部画质/语言噪声，保留冒号与系列结构。
func cleanSeriesTitle(title string) string {
	t := strings.TrimSpace(toSimplified(Halfwidth(title)))
	t = reBracket.ReplaceAllString(t, "")
	t = strings.TrimSpace(t)
	for _, w := range []string{"未删减版", "无删减版", "高清版", "蓝光版", "国语版", "粤语版", "抢先版", "中字版", "高清", "超清", "蓝光", "国语", "粤语", "中字"} {
		t = strings.TrimSuffix(t, w)
		t = strings.TrimSpace(t)
	}
	return t
}

// ParseSeries 解析片名的系列/分季信息：支持剧集、综艺（含年份季）、动漫（含篇章/最终季）与电影系列（含编号、罗马数字、冒号副标题、之/与连接）。
func ParseSeries(title, cat string) Series {
	t := cleanSeriesTitle(title)
	if t == "" {
		return Series{Base: strings.TrimSpace(title)}
	}
	// 1. 中文序数（支持带副标题：封神第一部：朝歌风云、纸牌屋第二季）
	if m := seasonCN.FindStringSubmatch(t); m != nil {
		if v, ok := cnNum(m[2]); ok && v > 0 {
			base := trimBase(m[1])
			if len([]rune(base)) >= 2 {
				return Series{Base: base, Order: v, Sub: strings.TrimSpace(m[4]), Matched: true}
			}
		}
	}
	// 2. 英文 Season / Part / S3
	if m := seasonENWord.FindStringSubmatch(t); m != nil {
		v, _ := strconv.Atoi(m[2])
		base := trimBase(m[1])
		if v > 0 && v <= 30 && len([]rune(base)) >= 2 {
			return Series{Base: base, Order: v, Sub: strings.TrimSpace(m[3]), Matched: true}
		}
	}
	if m := seasonENShort.FindStringSubmatch(t); m != nil {
		v, _ := strconv.Atoi(m[2])
		base := trimBase(m[1])
		if v > 0 && v <= 30 && len([]rune(base)) >= 2 {
			return Series{Base: base, Order: v, Sub: strings.TrimSpace(m[3]), Matched: true}
		}
	}
	// 3. 带副标题的数字续集：复仇者联盟4：终局之战、小时代3:刺金时代
	if m := seasonSubNum.FindStringSubmatch(t); m != nil {
		v, _ := strconv.Atoi(m[2])
		base := trimBase(m[1])
		if v > 0 && v <= 30 && len([]rune(base)) >= 2 {
			return Series{Base: base, Order: v, Sub: strings.TrimSpace(m[3]), Matched: true}
		}
	}
	// 4. 年份分季（主要针对综艺、剧集、动漫：奔跑吧2024、歌手2025）
	if cat == CatVariety || cat == CatTV || cat == CatAnime {
		if m := seasonYearRe.FindStringSubmatch(t); m != nil {
			y, _ := strconv.Atoi(m[2])
			base := trimBase(m[1])
			if y >= 1995 && y <= 2035 && len([]rune(base)) >= 2 {
				return Series{Base: base, Order: y, IsYear: true, Matched: true}
			}
		}
	}
	// 5. 结尾小数字：唐人街探案3、好搭档2（避免把 2012、1917 拆开）
	if m := seasonNum.FindStringSubmatchIndex(t); m != nil {
		v, _ := strconv.Atoi(t[m[4]:m[5]])
		base := trimBase(t[:m[3]])
		if v > 0 && v <= 30 && len([]rune(base)) >= 2 {
			return Series{Base: base, Order: v, Matched: true}
		}
	}
	// 6. 罗马数字续集：教父II、终结者III
	if m := seasonRoman.FindStringSubmatch(t); m != nil {
		if v := romanMap[m[2]]; v > 0 {
			base := trimBase(m[1])
			if len([]rune(base)) >= 2 {
				return Series{Base: base, Order: v, Sub: strings.TrimSpace(m[3]), Matched: true}
			}
		}
	}
	// 7. 篇章后缀：进击的巨人 最终季、鬼灭之刃 游郭篇
	if m := seasonArc.FindStringSubmatch(t); m != nil {
		base := trimBase(m[1])
		sub := strings.TrimSpace(m[2])
		if len([]rune(base)) >= 2 {
			return Series{Base: base, Sub: sub, Matched: true}
		}
	}
	// 8. 冒号副标题系列：指环王：护戒使者、白蛇：缘起、007：大破天幕杀机
	if m := seasonColon.FindStringSubmatch(t); m != nil {
		base := trimBase(m[1])
		sub := strings.TrimSpace(m[2])
		if len([]rune(base)) >= 2 && len([]rune(sub)) >= 1 {
			return Series{Base: base, Sub: sub, Matched: true}
		}
	}
	// 9. 「之」/「与」连接的命名系列：哈利·波特与魔法石、哪吒之魔童降世、大话西游之月光宝盒
	for _, sep := range []string{"之", "与"} {
		if i := strings.Index(t, sep); i > 0 {
			base := trimBase(t[:i])
			sub := strings.TrimSpace(t[i+len(sep):])
			if len([]rune(base)) >= 2 && len([]rune(sub)) >= 2 {
				return Series{Base: base, Sub: sub, Matched: true}
			}
		}
	}
	return Series{Base: t}
}

// Season 从片名里拆出"系列名 + 第几季/第几部"：纸牌屋第二季 -> (纸牌屋, 2)，唐人街探案3 -> (唐人街探案, 3)。
// 看不出来的返回 (原名, 0)。
func Season(title string) (base string, n int) {
	s := ParseSeries(title, "")
	if s.Order > 0 && !s.IsYear {
		return s.Base, s.Order
	}
	return strings.TrimSpace(Halfwidth(title)), 0
}

func trimBase(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), " :：·-—_（(")
}
