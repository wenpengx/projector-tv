// Package livelist 解析直播频道列表：m3u / m3u8 频道表（#EXTINF + 地址）和
// txt 格式（"分组,#genre#" + "频道,地址1#地址2"）。按内容判断，不看后缀；
// 如果 m3u8 本身就是一路直播流（#EXT-X-TARGETDURATION / #EXT-X-STREAM-INF），返回 IsStream。
package livelist

import (
	"bufio"
	"bytes"
	"regexp"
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
