package sources

import (
	"strings"
	"testing"
)

const other = ` 虎牙资源全网首选: 高清画质
 m3u8解析接口: https://huyajx.com/play?url=
 官方域名: huyazy.net huyaziyuan.net huyazy.cc
虎牙资源TG 交流群：https://t.me/jinyingzy
 YanG-1989	https://tv.iill.top/m3u/Gather	IPV4	✔️	✔️
饭太硬	1. http://www.饭太硬.cc/tv 2. http://fty.xxooo.cf/tv	源
liucn	https://raw.liucn.cc/box/m.json	源
http://yingshi.fongmi.eu.org
`

func TestExtractLinks(t *testing.T) {
	links := extractLinks(other)
	var urls, domains []string
	for _, l := range links {
		if l.url != "" {
			urls = append(urls, l.url)
		} else {
			domains = append(domains, l.domain)
		}
	}
	joined := strings.Join(urls, " ")
	for _, want := range []string{"https://tv.iill.top/m3u/Gather", "http://www.饭太硬.cc/tv", "http://fty.xxooo.cf/tv", "https://raw.liucn.cc/box/m.json", "http://yingshi.fongmi.eu.org"} {
		if !strings.Contains(joined, want) {
			t.Errorf("缺少地址 %s，得到 %v", want, urls)
		}
	}
	if len(domains) != 3 || domains[0] != "huyazy.net" {
		t.Errorf("域名: %v", domains)
	}
	for _, l := range links {
		if l.domain != "" && l.name != "虎牙" {
			t.Errorf("域名 %s 的站名应为 虎牙，得到 %q", l.domain, l.name)
		}
	}
	for _, l := range links {
		if l.url == "https://raw.liucn.cc/box/m.json" && l.name != "liucn" {
			t.Errorf("名字: %q", l.name)
		}
	}
}
