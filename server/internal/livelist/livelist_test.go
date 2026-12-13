package livelist

import "testing"

func TestM3UList(t *testing.T) {
	body := `#EXTM3U x-tvg-url="a"
#EXTINF:-1 group-title="湖南台" tvg-id="湖南爱晚" tvg-logo="https://l/1.png",湖南爱晚
http://phoneal.qing.mgtv.com/nn_live/a/HNGGMPP360.m3u8
#EXTINF:-1 tvg-name="CCTV1" group-title="央视",CCTV-1 综合
http://a.com/cctv1.m3u8$线路1
`
	r := Parse([]byte(body))
	if r.IsStream || len(r.Channels) != 2 {
		t.Fatalf("got %+v", r)
	}
	if r.Channels[0].Group != "湖南台" || r.Channels[0].Logo == "" || r.Channels[1].URLs[0] != "http://a.com/cctv1.m3u8" {
		t.Fatalf("got %+v", r.Channels)
	}
}

func TestM3U8Stream(t *testing.T) {
	r := Parse([]byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:10\n#EXTINF:10,\nseg1.ts\n"))
	if !r.IsStream {
		t.Fatal("应识别为单路直播流")
	}
}

func TestTXT(t *testing.T) {
	body := "央视频道,#genre#\nCCTV1,http://a/1.m3u8#http://b/1.m3u8\nCCTV2,http://a/2.m3u8\n卫视,#genre#\n湖南卫视,http://a/hn.m3u8\n"
	r := Parse([]byte(body))
	if len(r.Channels) != 3 || len(r.Channels[0].URLs) != 2 || r.Channels[2].Group != "卫视" {
		t.Fatalf("got %+v", r.Channels)
	}
}

func TestKey(t *testing.T) {
	for _, n := range []string{"CCTV-1综合", "CCTV1", "cctv1 高清", "CCTV-1 HD"} {
		if Key(n) != "CCTV1" {
			t.Errorf("Key(%q)=%q", n, Key(n))
		}
	}
	if Key("CCTV-5+") != "CCTV5+" || Key("湖南卫视高清") != "湖南卫视" {
		t.Error(Key("CCTV-5+"), Key("湖南卫视高清"))
	}
	if GroupFor("CCTV-13", "") != "央视" || GroupFor("湖南卫视", "地方") != "卫视" {
		t.Error("group")
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{"Hebei TV (2160p)": "Hebei TV", "Baicheng TV [Geo-blocked]": "Baicheng TV", "湖南卫视": "湖南卫视", "(1080p)": "(1080p)"} {
		if got := CleanName(in); got != want {
			t.Errorf("CleanName(%q)=%q 想要 %q", in, got, want)
		}
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		name, orig, want string
		ok               bool
	}{
		{"CCTV-1 综合", "", "央视", true},
		{"湖南卫视高清", "地方", "卫视", true},
		{"翡翠台", "", "港澳台", true},
		{"BBC News", "General", "国际", true},
		{"河南新闻频道", "☘️河南", "地方", true},
		{"2008春晚", "历年春晚", "", false},
		{"慢摇DJ", "DJ音乐", "", false},
		{"甄嬛传", "电视剧", "", false},
		{"寻秦记", "港剧", "", false},
		{"第一财经", "", "其他", true},
	}
	for _, c := range cases {
		g, ok := Classify(c.name, c.orig)
		if g != c.want || ok != c.ok {
			t.Errorf("Classify(%q,%q)=%q,%v 想要 %q,%v", c.name, c.orig, g, ok, c.want, c.ok)
		}
	}
	if !(Rank("央视", "CCTV5") < Rank("央视", "CCTV5+") && Rank("央视", "CCTV5+") < Rank("央视", "CCTV13")) {
		t.Error("CCTV 顺序不对")
	}
	if Rank("卫视", "湖南卫视") >= Rank("卫视", "西藏卫视") {
		t.Error("卫视顺序不对")
	}
}
