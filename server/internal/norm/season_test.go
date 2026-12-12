package norm

import "testing"

func TestSeason(t *testing.T) {
	cases := []struct {
		in   string
		base string
		n    int
	}{
		{"纸牌屋第二季", "纸牌屋", 2},
		{"纸牌屋 第6季", "纸牌屋", 6},
		{"纸牌屋", "纸牌屋", 0},
		{"唐人街探案3", "唐人街探案", 3},
		{"家有儿女第二部", "家有儿女", 2},
		{"爱情公寓第十一季", "爱情公寓", 11},
		{"Friends Season 3", "Friends", 3},
		{"2012", "2012", 0},
		{"1917", "1917", 0},
		{"好搭档2", "好搭档", 2},
		{"Pirates 3", "Pirates", 3},
		{"老友记S3", "老友记", 3},
		{"心跳失格2026", "心跳失格2026", 0},
		{"唐人街探案03", "唐人街探案", 3},
		{"复仇者联盟4：终局之战", "复仇者联盟", 4},
		{"小时代3:刺金时代", "小时代", 3},
		{"爱情公寓 第五季", "爱情公寓", 5},
		{"新闻联播第2期", "新闻联播第2期", 0},
	}
	for _, c := range cases {
		b, n := Season(c.in)
		if b != c.base || n != c.n {
			t.Errorf("Season(%q) = %q,%d 想要 %q,%d", c.in, b, n, c.base, c.n)
		}
	}
}
