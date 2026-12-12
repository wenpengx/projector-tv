// Package txtlist 解析用户导出的直链清单（"分组,#genre#" + "标题,m3u8"）。
// 电影：  "动作片-片名,地址"
// 剧集：  "剧名 - 第01集,地址"（分组行通常就是剧名）
package txtlist

import (
	"bufio"
	"io"
	"path/filepath"
	"regexp"
	"strings"

	"projectortv/internal/cms"
	"projectortv/internal/norm"
)

// Item 是一部片（剧集已按剧名合并）。
type Item struct {
	Name  string
	Cat   string
	Genre string
	Eps   []cms.Episode
}

// FileInfo 是从文件名里猜出来的信息。
type FileInfo struct {
	Site string // 站点名，如"电影天堂"
	Cat  string // 文件默认大类
}

var suffixCat = []struct {
	re  *regexp.Regexp
	cat string
}{
	{regexp.MustCompile(`(?i)(DY|电影)$`), norm.CatMovie},
	{regexp.MustCompile(`(?i)(DM|动漫|动画)$`), norm.CatAnime},
	{regexp.MustCompile(`(?i)(ZY|综艺)$`), norm.CatVariety},
	{regexp.MustCompile(`(?i)(JLP|纪录片|记录片)$`), norm.CatDoc},
	{regexp.MustCompile(`(?i)(DJ|短剧)$`), norm.CatShort},
	{regexp.MustCompile(`(?i)(J|剧)$`), norm.CatTV},
}

// Info 从文件名猜站点和大类：电影天堂采集GCJ.txt -> 电影天堂, 电视剧。
func Info(path string) FileInfo {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	site, tag := base, ""
	if i := strings.Index(base, "采集"); i >= 0 {
		site, tag = base[:i], base[i+len("采集"):]
	}
	fi := FileInfo{Site: strings.TrimSpace(site), Cat: ""}
	tag = strings.TrimSpace(tag)
	for _, s := range suffixCat {
		if s.re.MatchString(tag) {
			fi.Cat = s.cat
			break
		}
	}
	if fi.Site == "" {
		fi.Site = base
	}
	return fi
}

// Looks 判断一段文本是不是这种清单（至少 20 行 "标题,http..."）。
func Looks(head []byte) bool {
	n := 0
	for _, line := range strings.Split(string(head), "\n") {
		if i := strings.Index(line, ","); i > 0 && strings.HasPrefix(strings.TrimSpace(line[i+1:]), "http") {
			n++
			if n >= 20 {
				return true
			}
		}
	}
	return false
}

var (
	epSep       = regexp.MustCompile(`\s+-\s+`)
	genrePrefix = regexp.MustCompile(`^([\p{Han}]{1,4}[片剧])-(.+)$`)
)

// Parse 读整份清单。defCat 是文件默认大类（可为空，空时按内容猜）。
func Parse(r io.Reader, defCat string) []Item {
	type key struct{ name, cat string }
	idx := map[key]int{}
	seenURL := map[string]bool{}
	var items []Item
	group := ""
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		i := strings.LastIndex(line, ",")
		if i <= 0 {
			continue
		}
		title, u := strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
		if u == "#genre#" {
			group = title
			continue
		}
		if !cms.IsDirect(u) || seenURL[u] {
			continue
		}
		seenURL[u] = true

		name, ep, cat, genre := title, "正片", defCat, ""
		if parts := epSep.Split(title, 2); len(parts) == 2 {
			name, ep = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
			if cat == "" || cat == norm.CatMovie {
				cat = norm.CatTV
			}
		} else if m := genrePrefix.FindStringSubmatch(title); m != nil {
			c, g := norm.Category(m[1], "")
			name, genre = strings.TrimSpace(m[2]), g
			if c != norm.CatOther {
				cat = c
			}
		} else if cat == norm.CatTV && group != "" && !strings.Contains(group, "之") {
			name, ep = group, title
		}
		if cat == "" {
			cat = norm.CatMovie
		}
		k := key{norm.Title(name), cat}
		j, ok := idx[k]
		if !ok {
			j = len(items)
			idx[k] = j
			items = append(items, Item{Name: name, Cat: cat, Genre: genre})
		}
		items[j].Eps = append(items[j].Eps, cms.Episode{Name: ep, URL: u})
	}
	return items
}

// Host 取地址的域名，用于按域名抽样验证。
func Host(u string) string {
	s := u
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	return strings.ToLower(s)
}
