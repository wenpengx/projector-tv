package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"projectortv/internal/norm"
)

func TestWallQuery(t *testing.T) {
	f, o := wallQuery("1")
	if !strings.Contains(f, "score > 0") || !strings.Contains(o, "score DESC") {
		t.Errorf("有评分：%q %q", f, o)
	}
	f, o = wallQuery("0")
	if !strings.Contains(f, "score = 0") || strings.Contains(o, "score DESC") {
		t.Errorf("无评分：%q %q", f, o)
	}
	if f, _ = wallQuery(""); f != "" {
		t.Errorf("老版本不该筛选：%q", f)
	}
}

func TestAllowAdult(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/cats", nil)
	if allowAdult(r) {
		t.Error("default should disallow adult")
	}
	r2 := httptest.NewRequest("GET", "/api/cats?adult=1", nil)
	if !allowAdult(r2) {
		t.Error("query adult=1 should allow adult")
	}
	r3 := httptest.NewRequest("GET", "/api/cats", nil)
	r3.Header.Set("X-Adult", "1")
	if !allowAdult(r3) {
		t.Error("header X-Adult: 1 should allow adult")
	}
}

func TestBuildSeasons(t *testing.T) {
	// 1. 命名电影系列（无数字）：指环王三部曲按上映年份排序
	lotr := buildSeasons(1, "指环王：双塔奇兵", norm.CatMovie, "", 2002, []seasonCand{
		{2, "指环王：王者无敌", "", 2003},
		{3, "指环王：护戒使者", "", 2001},
		{4, "指环王：护戒使者(高清)", "", 2001}, // 重复应去重
	})
	if len(lotr) != 3 || lotr[0].Label != "护戒使者" || lotr[1].Label != "双塔奇兵" || !lotr[1].Current || lotr[2].Label != "王者无敌" {
		t.Fatalf("指环王系列不对: %+v", lotr)
	}

	// 2. 综艺年份分季：奔跑吧
	run := buildSeasons(10, "奔跑吧2024", norm.CatVariety, "", 2024, []seasonCand{
		{11, "奔跑吧2023", "", 2023},
		{12, "奔跑吧2025", "", 2025},
	})
	if len(run) != 3 || run[0].Label != "2023季" || run[1].Label != "2024季" || run[2].Label != "2025季" {
		t.Fatalf("综艺年份分季不对: %+v", run)
	}

	// 3. 混合电影系列：复仇者联盟1~4（含裸片名 + 带副标题续集）
	avg := buildSeasons(20, "复仇者联盟4：终局之战", norm.CatMovie, "", 2019, []seasonCand{
		{21, "复仇者联盟", "", 2012},
		{22, "复仇者联盟2：奥创纪元", "", 2015},
		{23, "复仇者联盟3：无限战争", "", 2018},
	})
	if len(avg) != 4 || avg[0].Label != "第1部" || avg[3].Label != "4 终局之战" || !avg[3].Current {
		t.Fatalf("复仇者联盟系列不对: %+v", avg)
	}

	// 4. 动漫多篇章：鬼灭之刃
	ds := buildSeasons(30, "鬼灭之刃 游郭篇", norm.CatAnime, "", 2021, []seasonCand{
		{31, "鬼灭之刃", "", 2019},
		{32, "鬼灭之刃 锻刀村篇", "", 2023},
	})
	if len(ds) != 3 || ds[0].Label != "第1季" || ds[1].Label != "游郭篇" || ds[2].Label != "锻刀村篇" {
		t.Fatalf("动漫篇章系列不对: %+v", ds)
	}
}
