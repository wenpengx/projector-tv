package cms

import "testing"

func TestBaseURLAndKey(t *testing.T) {
	cases := []struct{ in, base, key string }{
		{"https://suoniapi.com/api.php/provide/vod/?ac=list", "https://suoniapi.com/api.php/provide/vod/", "suoniapi.com/api.php/provide/vod"},
		{"http://ffzy1.tv/api.php/provide/vod/", "http://ffzy1.tv/api.php/provide/vod/", "ffzy1.tv/api.php/provide/vod"},
		{"https://www.huyaapi.com/api.php/provide/vod/from/hym3u8", "https://www.huyaapi.com/api.php/provide/vod/from/hym3u8", "www.huyaapi.com/api.php/provide/vod/from/hym3u8"},
		{"http://c.小胡.icu/api.php/provide/vod/", "http://c.xn--yetu07f.icu/api.php/provide/vod/", "c.xn--yetu07f.icu/api.php/provide/vod"},
	}
	for _, c := range cases {
		b, err := BaseURL(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if b != c.base {
			t.Errorf("BaseURL(%q)=%q want %q", c.in, b, c.base)
		}
		if k := Key(b); k != c.key {
			t.Errorf("Key(%q)=%q want %q", b, k, c.key)
		}
	}
	if GuessFormat("https://suoniapi.com/api.php/provide/vod/at/xml/") != FormatXML {
		t.Error("at/xml 应识别为 XML")
	}
}

func TestParseJSON(t *testing.T) {
	body := []byte(`{"code":1,"page":"1","pagecount":5987,"total":119726,"list":[{"vod_id":123,"vod_name":"情人与黑帮","type_name":"国产剧","vod_pic":"https://x/a.jpg","vod_year":"2024","vod_remarks":"更新至4集","vod_time":"2026-12-12 10:00:00","vod_douban_id":0,"vod_play_from":"hym3u8$$$huyayun","vod_play_url":"第1集$https://1080p.huyall.com/play/a/index.m3u8#第2集$https://1080p.huyall.com/play/b/index.m3u8$$$第1集$https://huyall.com/share/abc"}]}`)
	p, f, err := Parse(body)
	if err != nil || f != FormatJSON {
		t.Fatalf("parse: %v %v", f, err)
	}
	if p.PageCount != 5987 || len(p.List) != 1 || p.List[0].ID != "123" {
		t.Fatalf("bad page %+v", p)
	}
	g, need := ParsePlay(p.List[0].PlayFrom, p.List[0].PlayURL)
	if len(g) != 1 || len(g[0].Eps) != 2 || g[0].Flag != "hym3u8" || need != 1 {
		t.Fatalf("bad groups %+v need=%d", g, need)
	}
}

func TestParseXML(t *testing.T) {
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><rss version="5.1"><list page="1" pagecount="10" pagesize="20" recordcount="200"><video><last>2026-12-01 10:00:00</last><id>9</id><tid>6</tid><name><![CDATA[开拓者]]></name><type>动作片</type><pic>https://p/1.jpg</pic><lang>英语</lang><area>美国</area><year>2024</year><note><![CDATA[HD]]></note><actor><![CDATA[某某]]></actor><director><![CDATA[某导]]></director><dl><dd flag="suonim3u8"><![CDATA[正片$https://v8.qrssv.com/202408/22/x/video/index.m3u8]]></dd></dl><des><![CDATA[简介]]></des></video></list><class><ty id="6">动作片</ty></class></rss>`)
	p, f, err := Parse(body)
	if err != nil || f != FormatXML {
		t.Fatalf("parse: %v %v", f, err)
	}
	if p.PageCount != 10 || len(p.List) != 1 || p.List[0].Name != "开拓者" || len(p.Class) != 1 {
		t.Fatalf("bad page %+v", p)
	}
	g, _ := ParsePlay(p.List[0].PlayFrom, p.List[0].PlayURL)
	if len(g) != 1 || g[0].Eps[0].Name != "正片" {
		t.Fatalf("bad groups %+v", g)
	}
}

func TestIsDirect(t *testing.T) {
	if !IsDirect("https://a.com/x/index.m3u8?sign=1") || IsDirect("https://a.com/share/abc") || IsDirect("ftp://a/b.mp4") {
		t.Fatal("IsDirect 判断错误")
	}
}
