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

func TestIsAdultSite(t *testing.T) {
	xj := []string{"国产自拍", "日韩AV", "欧美精品", "动漫专栏", "SM调教", "中文字幕", "其他"}
	if !IsAdultSite(xj) {
		t.Error("xjzy should be detected as adult site")
	}
	souav := []string{"中文传媒", "国产", "欧美AV", "日本AV", "传媒-麻豆传媒", "国产-自拍", "动漫"}
	if !IsAdultSite(souav) {
		t.Error("souav should be detected as adult site")
	}
	lz := []string{"电影片", "连续剧", "动作片", "喜剧片", "国产剧", "大陆综艺", "国产动漫", "伦理片"}
	if IsAdultSite(lz) {
		t.Error("lzzy should NOT be detected as adult site")
	}
	if g := AdultGenre("传媒-麻豆传媒"); g != "麻豆传媒" {
		t.Errorf("AdultGenre=%q want 麻豆传媒", g)
	}
	if g := AdultGenre("其他"); g != "" {
		t.Errorf("AdultGenre(其他)=%q want empty", g)
	}
	if Title("無間道") != Title("无间道") {
		t.Errorf("繁简应归一相同: %q vs %q", Title("無間道"), Title("无间道"))
	}
	if cat, _ := Category("动作", ""); cat != CatMovie {
		t.Errorf("Category(动作)=%q want movie", cat)
	}
	if cat, _ := Category("国产", ""); cat != CatTV {
		t.Errorf("Category(国产)=%q want tv", cat)
	}
}
