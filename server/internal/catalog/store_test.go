package catalog

import (
	"testing"

	"projectortv/internal/cms"
	"projectortv/internal/norm"
)

func TestFromVod(t *testing.T) {
	v := cms.Vod{ID: "1", Name: "情人与黑帮", TypeName: "国产剧", Year: "2024", Pic: "//img.x/a.jpg",
		Content: "<p>简介&nbsp;内容</p>", Score: "9", DoubanScore: "7.5", PlayFrom: "hym3u8", PlayURL: "第1集$https://a/1.m3u8#第2集$https://a/2.m3u8"}
	e, ok := FromVod(3, v)
	if !ok || e.Cat != norm.CatTV || e.Genre != "国产剧" || e.Year != 2024 || e.Episodes() != 2 || e.Poster != "https://img.x/a.jpg" || e.Desc != "简介 内容" || e.Score != 7.5 {
		t.Fatalf("got %+v", e)
	}
	if _, ok := FromVod(3, cms.Vod{ID: "2", Name: "x", PlayURL: "第1集$https://a/share/1"}); ok {
		t.Fatal("需要解析的片不应入库")
	}
}

func TestDateFromURL(t *testing.T) {
	if d := DateFromURL("https://vip.dytt-film.com/20250527/15166_1b8df7db/index.m3u8"); d.Year() != 2025 || d.Month() != 5 || d.Day() != 27 {
		t.Errorf("dytt: %v", d)
	}
	if d := DateFromURL("https://v8.qrssv.com/202408/22/JdUvwjzhHv14/video/index.m3u8"); d.Year() != 2024 || d.Month() != 8 || d.Day() != 22 {
		t.Errorf("suoni: %v", d)
	}
	if !DateFromURL("https://m3u8.hmrvideo.com/play/d2b31c37e4f54a59be83ff6d06c864c6.m3u8").IsZero() {
		t.Error("无日期的地址应返回零值")
	}
}
