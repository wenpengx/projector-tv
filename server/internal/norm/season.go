package norm

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	seasonCN  = regexp.MustCompile(`\s*第\s*([0-9一二三四五六七八九十两零]+)\s*([季部])$`)
	seasonEN  = regexp.MustCompile(`(?i)(?:^|[^a-z])((?:season|s)\s*0*(\d{1,2}))$`)
	seasonNum = regexp.MustCompile(`([^\d\s])\s*0*(\d{1,2})$`)
	// 带副标题的续集：复仇者联盟4：终局之战、小时代3：刺金时代
	seasonSub = regexp.MustCompile(`^(.*[^\d\s])\s*0*(\d{1,2})\s*[:：]`)
)

// Season 从片名里拆出"系列名 + 第几季/第几部"：纸牌屋第二季 -> (纸牌屋, 2)，唐人街探案3 -> (唐人街探案, 3)。
// 看不出来的返回 (原名, 0)。
func Season(title string) (base string, n int) {
	t := strings.TrimSpace(Halfwidth(title))
	if m := seasonCN.FindStringSubmatchIndex(t); m != nil {
		if v, ok := cnNum(t[m[2]:m[3]]); ok && v > 0 {
			return trimBase(t[:m[0]]), v
		}
	}
	if m := seasonEN.FindStringSubmatchIndex(t); m != nil && m[2] > 0 {
		v, _ := strconv.Atoi(t[m[4]:m[5]])
		if v > 0 {
			return trimBase(t[:m[2]]), v
		}
	}
	// 结尾的小数字：唐人街探案3、好搭档2（前面得是字，不是数字，免得把 2012、1917 拆开）
	if m := seasonNum.FindStringSubmatchIndex(t); m != nil {
		v, _ := strconv.Atoi(t[m[4]:m[5]])
		base := trimBase(t[:m[3]])
		if v > 0 && v <= 30 && len([]rune(base)) >= 2 {
			return base, v
		}
	}
	if m := seasonSub.FindStringSubmatch(t); m != nil {
		v, _ := strconv.Atoi(m[2])
		base := trimBase(m[1])
		if v > 0 && v <= 30 && len([]rune(base)) >= 2 {
			return base, v
		}
	}
	return t, 0
}

func trimBase(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), " :：·-—_（(")
}
