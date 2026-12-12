package norm

import "testing"

func TestTitle(t *testing.T) {
	same := [][]string{
		{"黑客帝国", "黑客帝国国语", "黑客帝国（国语）", "黑客帝国 HD"},
		{"甄嬛传", "甄嬛传 ", "甄 嬛 传"},
		{"庆余年第二季", "庆余年第2季", "庆余年 第二季", "庆余年 Season 2"},
		{"三体", "三体第一季"},
		{"后宫·甄嬛传", "后宫甄嬛传"},
		{"ＡＢＣ", "abc"},
	}
	for _, g := range same {
		k := Title(g[0])
		for _, s := range g[1:] {
			if Title(s) != k {
				t.Errorf("Title(%q)=%q, Title(%q)=%q，应该相同", g[0], k, s, Title(s))
			}
		}
	}
	if Title("庆余年第二季") == Title("庆余年") {
		t.Error("不同季不能合并")
	}
	if Title("第十二季") != "第12季" {
		t.Errorf("中文数字: %q", Title("第十二季"))
	}
}

func TestCategory(t *testing.T) {
	cases := []struct{ typ, cat, genre string }{
		{"动作片", CatMovie, "动作"},
		{"国产剧", CatTV, "国产剧"},
		{"欧美剧", CatTV, "欧美剧"},
		{"伦理片", CatAdult, ""},
		{"短剧", CatShort, ""},
		{"日韩动漫", CatAnime, "日韩"},
		{"大陆综艺", CatVariety, "大陆"},
		{"内地剧", CatTV, "国产剧"},
		{"日本动漫", CatAnime, "日漫"},
		{"美国剧", CatTV, "欧美剧"},
		{"记录片", CatDoc, ""},
		{"电影", CatMovie, ""},
		{"连续剧", CatTV, ""},
		{"篮球", CatSports, "篮球"},
		{"电影/动作", CatMovie, "动作"},
		{"电视剧/国产剧", CatTV, "国产剧"},
		{"预告片", CatOther, "预告"},
		{"日剧", CatTV, "日剧"},
		{"AI漫剧", CatShort, "AI漫"},
		{"反转爽剧", CatShort, "反转爽"},
		{"古装仙侠短剧", CatShort, "古装仙侠"},
		{"ai短剧", CatShort, "AI"},
	}
	for _, c := range cases {
		cat, genre := Category(c.typ, "")
		if cat != c.cat || genre != c.genre {
			t.Errorf("Category(%q)=(%q,%q) want (%q,%q)", c.typ, cat, genre, c.cat, c.genre)
		}
	}
}

func TestPinyin(t *testing.T) {
	full, ini := Pinyin("西游记")
	if full != "xiyouji" || ini != "xyj" {
		t.Errorf("got %q %q", full, ini)
	}
	full, ini = Pinyin("流浪地球2")
	if ini != "lldq2" || full != "liulangdiqiu2" {
		t.Errorf("got %q %q", full, ini)
	}
}

func TestSourceName(t *testing.T) {
	cases := map[string]string{"🐉┃索尼┃高清": "索尼 高清", "影视 • 电影天堂": "电影天堂", "🥗┃非凡┃资源": "非凡", "影视 • 量子[直连]": "量子"}
	for in, want := range cases {
		if got := SourceName(in); got != want {
			t.Errorf("SourceName(%q)=%q want %q", in, got, want)
		}
	}
}

func TestTimeYear(t *testing.T) {
	if Time("2026-12-12 10:00:00").IsZero() || Year("2024年") != 2024 || Year("abc") != 0 {
		t.Fatal("time/year")
	}
}
