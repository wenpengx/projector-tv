package txtlist

import (
	"strings"
	"testing"

	"projectortv/internal/norm"
)

func TestInfo(t *testing.T) {
	cases := map[string]FileInfo{
		"/x/电影天堂采集DY.txt":  {"电影天堂", norm.CatMovie},
		"/x/黑木耳采集GCJ.txt":  {"黑木耳", norm.CatTV},
		"/x/电影天堂采集OMJ.txt": {"电影天堂", norm.CatTV},
		"索尼采集DY.txt":       {"索尼", norm.CatMovie},
	}
	for in, want := range cases {
		if got := Info(in); got != want {
			t.Errorf("Info(%q)=%+v want %+v", in, got, want)
		}
	}
}

func TestParseMovies(t *testing.T) {
	body := `电影天堂电影之1,#genre#
记录片-养虎为患第二季,https://vip.dytt-film.com/20250527/15166_1b8df7db/index.m3u8
动作片-大传说,https://vip.dytt-cine.com/20250526/25936_54f9eb2f/index.m3u8
动作片-黑客帝国国语,https://v8.qrssv.com/202408/21/rqgSrQQQSa14/video/index.m3u8
动作片-大传说,https://vip.dytt-cine.com/20250526/25936_54f9eb2f/index.m3u8
`
	items := Parse(strings.NewReader(body), norm.CatMovie)
	if len(items) != 3 {
		t.Fatalf("got %d items: %+v", len(items), items)
	}
	if items[0].Cat != norm.CatDoc || items[0].Name != "养虎为患第二季" {
		t.Errorf("doc: %+v", items[0])
	}
	if items[1].Cat != norm.CatMovie || items[1].Genre != "动作" || len(items[1].Eps) != 1 {
		t.Errorf("movie: %+v", items[1])
	}
}

func TestParseSeries(t *testing.T) {
	body := `后宫·甄嬛传,#genre#
后宫·甄嬛传 - 1,https://m3u8.hmrvideo.com/play/a.m3u8
后宫·甄嬛传 - 2,https://m3u8.hmrvideo.com/play/b.m3u8
警探维斯廷第五季,#genre#
警探维斯廷第五季 - 第01集,https://vip.dytt-cinema.com/1/index.m3u8
`
	items := Parse(strings.NewReader(body), norm.CatTV)
	if len(items) != 2 || len(items[0].Eps) != 2 || items[0].Eps[1].Name != "2" || items[1].Eps[0].Name != "第01集" {
		t.Fatalf("got %+v", items)
	}
	if !Looks([]byte(strings.Repeat("a - 1,http://x/1.m3u8\n", 25))) || Looks([]byte("hello\nworld")) {
		t.Fatal("Looks")
	}
	if Host("https://M3U8.hmrvideo.com/play/a.m3u8") != "m3u8.hmrvideo.com" {
		t.Fatal("Host")
	}
}
