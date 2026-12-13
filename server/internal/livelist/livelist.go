// Package livelist 解析直播频道列表：m3u / m3u8 频道表（#EXTINF + 地址）和
// txt 格式（"分组,#genre#" + "频道,地址1#地址2"）。按内容判断，不看后缀；
// 如果 m3u8 本身就是一路直播流（#EXT-X-TARGETDURATION / #EXT-X-STREAM-INF），返回 IsStream。
package livelist

import (
	"bufio"
	"bytes"
	"regexp"
	"strconv"
	"strings"

	"projectortv/internal/norm"
)

// Channel 是一个频道（同名频道的多个地址合在一起）。
type Channel struct {
	Group string
	Name  string
	Logo  string
	URLs  []string
}

// Result 是解析结果。
type Result struct {
	Channels []Channel
	IsStream bool // 这个地址本身就是一路流，不是频道表
}

var attrRe = regexp.MustCompile(`([a-zA-Z-]+)="([^"]*)"`)

// Parse 按内容识别格式并解析。
func Parse(body []byte) Result {
	text := string(bytes.TrimPrefix(body, []byte("\ufeff")))
	head := strings.TrimSpace(text)
	if strings.HasPrefix(head, "#EXTM3U") || strings.Contains(head[:min(len(head), 2048)], "#EXTINF") {
		if strings.Contains(text, "#EXT-X-TARGETDURATION") || strings.Contains(text, "#EXT-X-STREAM-INF") || strings.Contains(text, "#EXT-X-MEDIA-SEQUENCE") {
			return Result{IsStream: true}
		}
		return Result{Channels: parseM3U(text)}
	}
	return Result{Channels: parseTXT(text)}
}

func parseM3U(text string) []Channel {
	var out []Channel
	var cur *Channel
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "#EXTINF"):
			c := Channel{}
			for _, m := range attrRe.FindAllStringSubmatch(line, -1) {
				switch strings.ToLower(m[1]) {
				case "group-title":
					c.Group = strings.TrimSpace(m[2])
				case "tvg-logo":
					c.Logo = strings.TrimSpace(m[2])
				case "tvg-name":
					if c.Name == "" {
						c.Name = strings.TrimSpace(m[2])
					}
				}
			}
			if i := strings.LastIndex(line, ","); i >= 0 && strings.TrimSpace(line[i+1:]) != "" {
				c.Name = strings.TrimSpace(line[i+1:])
			}
			cur = &c
		case line == "" || strings.HasPrefix(line, "#"):
		case cur != nil && isURL(line):
			cur.URLs = append(cur.URLs, cleanURL(line))
			if cur.Name != "" {
				out = append(out, *cur)
			}
			cur = nil
		}
	}
	return out
}

func parseTXT(text string) []Channel {
	var out []Channel
	group := ""
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		i := strings.Index(line, ",")
		if i < 0 {
			continue
		}
		name, rest := strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
		if rest == "#genre#" {
			group = name
			continue
		}
		c := Channel{Group: group, Name: name}
		for _, u := range strings.Split(rest, "#") {
			u = strings.TrimSpace(u)
			if isURL(u) {
				c.URLs = append(c.URLs, cleanURL(u))
			}
		}
		if name != "" && len(c.URLs) > 0 {
			out = append(out, c)
		}
	}
	return out
}

func isURL(s string) bool {
	l := strings.ToLower(s)
	for _, p := range []string{"http://", "https://", "rtmp://", "rtsp://", "rtp://", "udp://", "p2p://", "mitv://"} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}

// cleanURL 去掉 "地址$线路名" 里的 $ 后缀。
func cleanURL(u string) string {
	if i := strings.LastIndex(u, "$"); i > 8 {
		return strings.TrimSpace(u[:i])
	}
	return u
}

// Playable 只要 http(s) 地址（投影上的播放器只认这些）。
func Playable(u string) bool {
	l := strings.ToLower(u)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

var (
	cctvRe = regexp.MustCompile(`^CCTV-?(\d{1,2}\+?|5\+)`)
	suffix = []string{"超高清", "高清", "标清", "超清", "蓝光", "频道", "HD", "FHD", "UHD", "4K", "8K", "1080P", "720P", "(备)", "[备]", "备用", "测试"}
)

// Key 把频道名归一，用来合并同一频道：CCTV-1综合 / CCTV1 / cctv1 高清 -> CCTV1。
func Key(name string) string {
	s := strings.ToUpper(norm.Halfwidth(strings.TrimSpace(name)))
	s = strings.NewReplacer(" ", "", "_", "-", "－", "-").Replace(s)
	if m := cctvRe.FindStringSubmatch(s); m != nil {
		return "CCTV" + m[1]
	}
	for _, x := range suffix {
		s = strings.ReplaceAll(s, x, "")
	}
	s = strings.Trim(s, "-·•|")
	return s
}

// GroupFor 给合并后的频道一个统一分组：央视 / 卫视 / 其他按原分组。
func GroupFor(name, orig string) string {
	k := Key(name)
	switch {
	case strings.HasPrefix(k, "CCTV") || strings.HasPrefix(k, "CGTN") || strings.Contains(orig, "央视"):
		return "央视"
	case strings.Contains(k, "卫视"):
		return "卫视"
	case orig == "":
		return "其他"
	}
	g := strings.TrimSpace(orig)
	for _, x := range []string{"频道", "📺", "🌊", "|"} {
		g = strings.ReplaceAll(g, x, "")
	}
	if g == "" {
		return "其他"
	}
	return g
}

// 直播分组：只要电视台，按 央视 / 卫视 / 地方 / 港澳台 / 国际 / 其他 排。
var Groups = []string{"央视", "卫视", "地方", "港澳台", "国际", "其他"}

var (
	hkTWWords = []string{"TVB", "翡翠", "明珠", "凤凰", "鳳凰", "香港", "澳门", "澳門", "澳视", "澳視", "台湾", "臺灣", "台视", "台視",
		"中天", "东森", "東森", "民视", "民視", "华视", "華視", "三立", "纬来", "緯來", "八大", "RTHK", "VIUTV", "有线", "有線",
		"星空", "澳亚", "澳亞", "港台", "港澳", "寰宇", "年代", "TVBS", "公视", "公視", "无线", "無綫", "无线新闻", "明珠台"}
	intlWords = []string{"BBC", "CNN", "NHK", "BLOOMBERG", "FOX", "HBO", "CNBC", "DW", "FRANCE", "ARIRANG", "KBS", "SBS", "MBC",
		"ALJAZEERA", "AL JAZEERA", "EURONEWS", "ABC", "NBC", "CBS", "SKY", "国际", "國際", "INTERNATIONAL", "WORLD"}
	// 不是电视台的：轮播的剧/电影/春晚回放、音乐、游戏和赛事临时流、景区摄像头……
	junkWords = []string{"春晚", "DJ", "音乐", "MUSIC", "轮播", "轮回", "电影", "电视剧", "剧场", "动漫", "动画", "短剧", "游戏", "斗鱼",
		"虎牙", "B站", "哔哩", "熊猫", "直播中国", "咪咕", "咪视界", "赛事", "UNDEFINED", "测试", "解说", "相声", "小品", "戏曲", "电台",
		"广播", "FM", "收音", "回看", "点播", "MV", "演唱会", "儿童", "少儿动画", "云游", "景区", "监控", "4K测试"}
	regionWords = []string{"地方", "北京", "天津", "上海", "重庆", "河北", "山西", "辽宁", "吉林", "黑龙江", "江苏", "浙江", "安徽", "福建",
		"江西", "山东", "河南", "湖北", "湖南", "广东", "海南", "四川", "贵州", "云南", "陕西", "甘肃", "青海", "内蒙", "广西", "西藏",
		"宁夏", "新疆", "深圳", "广州", "杭州", "南京", "武汉", "成都", "西安", "苏州", "厦门", "青岛", "大连", "宁波", "沈阳", "长沙",
		"郑州", "济南", "哈尔滨", "长春", "石家庄", "太原", "合肥", "福州", "南昌", "南宁", "昆明", "贵阳", "兰州", "西宁", "银川",
		"乌鲁木齐", "拉萨", "呼和浩特", "海口", "三亚", "汕头", "佛山", "东莞", "珠海", "温州", "无锡", "常州", "徐州", "烟台", "潍坊",
		"洛阳", "宜昌", "襄阳", "绵阳", "泉州", "金华", "台州", "绍兴", "嘉兴", "湖州", "扬州", "南通", "盐城", "淮安", "镇江", "泰州",
		"省", "市", "县", "区", "都市", "新闻综合", "公共", "生活", "经济", "影视", "教育", "科教", "文旅", "农村", "法治"}
)

func hasAny(s string, words []string) bool {
	u := strings.ToUpper(s)
	for _, w := range words {
		if strings.Contains(u, w) {
			return true
		}
	}
	return false
}

// Classify 给频道一个分组；不是电视台的（ok=false）就不要了。
func Classify(name, orig string) (group string, ok bool) {
	k := Key(name)
	o := strings.TrimSpace(orig)
	switch {
	case strings.HasPrefix(k, "CCTV") || strings.HasPrefix(k, "CGTN") || strings.Contains(k, "央视"):
		return "央视", true
	case strings.Contains(k, "卫视") || strings.Contains(k, "衛視"):
		return "卫视", true
	case hasAny(k, junkWords) || hasAny(o, junkWords):
		return "", false
	case hasAny(k, hkTWWords) || hasAny(o, hkTWWords):
		return "港澳台", true
	case hasAny(k, intlWords) || hasAny(o, intlWords):
		return "国际", true
	case hasAny(k, regionWords) || hasAny(o, regionWords):
		return "地方", true
	}
	if !hasAny(k, stationWords) {
		return "", false // 像「寻秦记」「鹿鼎记」这种轮播剧，不是电视台
	}
	return "其他", true
}

var tagRe = regexp.MustCompile(`\s*[\(\[（【][^\)\]）】]*[\)\]）】]`)

// CleanName 去掉名字里的「(1080p)」「[Geo-blocked]」「[Not 24/7]」这类标注，只留台名。
func CleanName(name string) string {
	s := strings.TrimSpace(tagRe.ReplaceAllString(name, ""))
	if s == "" {
		return strings.TrimSpace(name)
	}
	return s
}

// stationWords 是「其他」组里电视台名字常带的字眼，没有这些字的多半是轮播剧。
var stationWords = []string{"台", "频道", "TV", "新闻", "财经", "体育", "纪实", "少儿", "卡通", "卡酷", "炫动", "金鹰", "嘉佳",
	"教育", "综合", "影院", "影视", "文化", "科教", "生活", "农业", "购物", "都市", "公共", "经济", "法治", "国际", "CHC", "CETV", "第一"}

// 卫视按大家熟悉的顺序排。
var satOrder = []string{"湖南", "浙江", "东方", "江苏", "北京", "深圳", "广东", "山东", "安徽", "天津", "湖北", "河南", "四川", "重庆",
	"东南", "江西", "辽宁", "黑龙江", "吉林", "河北", "山西", "广西", "云南", "贵州", "陕西", "甘肃", "青海", "宁夏", "新疆", "西藏",
	"内蒙古", "海南", "兵团", "厦门", "三沙", "大湾区", "山东教育", "康巴", "安多", "延边", "农林", "海峡"}

var cctvNum = regexp.MustCompile(`^CCTV(\d{1,2})(\+?)`)

// Rank 是频道在分组里的位置（小的在前）：CCTV 按台号，卫视按常见顺序，其他按名字。
func Rank(group, key string) int {
	switch group {
	case "央视":
		if m := cctvNum.FindStringSubmatch(key); m != nil {
			n, _ := strconv.Atoi(m[1])
			r := n * 10
			if m[2] != "" {
				r += 5 // CCTV5+ 排在 CCTV5 后面
			}
			return r
		}
		if strings.HasPrefix(key, "CGTN") {
			return 500
		}
		return 900
	case "卫视":
		for i, s := range satOrder {
			if strings.HasPrefix(key, s) {
				return i * 10
			}
		}
		return 900
	}
	return 1000
}
