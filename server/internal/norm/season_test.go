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

func TestParseSeries(t *testing.T) {
	cases := []struct {
		in, cat string
		base    string
		order   int
		sub     string
		isYear  bool
	}{
		{"纸牌屋第二季(中字)", CatTV, "纸牌屋", 2, "", false},
		{"封神第一部：朝歌风云", CatMovie, "封神", 1, "朝歌风云", false},
		{"奔跑吧2024", CatVariety, "奔跑吧", 2024, "", true},
		{"歌手2025", CatVariety, "歌手", 2025, "", true},
		{"教父II", CatMovie, "教父", 2, "", false},
		{"进击的巨人 最终季", CatAnime, "进击的巨人", 0, "最终季", false},
		{"鬼灭之刃 游郭篇", CatAnime, "鬼灭之刃", 0, "游郭篇", false},
		{"指环王：护戒使者", CatMovie, "指环王", 0, "护戒使者", false},
		{"指环王：双塔奇兵", CatMovie, "指环王", 0, "双塔奇兵", false},
		{"哈利·波特与魔法石", CatMovie, "哈利·波特", 0, "魔法石", false},
		{"哪吒之魔童降世", CatMovie, "哪吒", 0, "魔童降世", false},
		{"哪吒之魔童闹海", CatMovie, "哪吒", 0, "魔童闹海", false},
		{"大话西游之月光宝盒", CatMovie, "大话西游", 0, "月光宝盒", false},
		{"长津湖之水门桥", CatMovie, "长津湖", 0, "水门桥", false},
		{"白蛇：缘起", CatMovie, "白蛇", 0, "缘起", false},
		{"白蛇2：青蛇劫起", CatMovie, "白蛇", 2, "青蛇劫起", false},
		{"007：大破天幕杀机", CatMovie, "007", 0, "大破天幕杀机", false},
	}
	for _, c := range cases {
		s := ParseSeries(c.in, c.cat)
		if s.Base != c.base || s.Order != c.order || s.Sub != c.sub || s.IsYear != c.isYear {
			t.Errorf("ParseSeries(%q,%q) = (%q,%d,%q,%v) want (%q,%d,%q,%v)",
				c.in, c.cat, s.Base, s.Order, s.Sub, s.IsYear, c.base, c.order, c.sub, c.isYear)
		}
	}
}
