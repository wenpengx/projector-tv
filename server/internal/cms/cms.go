// Package cms 对接苹果CMS v10 采集接口（JSON 和 XML 两种返回）。
//
// 接口地址写法五花八门：/api.php/provide/vod、/api.php/provide/vod/at/xml、/from/hym3u8、
// /cjapi/mc/vod/json.html、/api/maccms，还常带 ?ac=list。统一做法：去掉 ac/t/pg/wd/ids/h
// 这些查询参数作为基础地址，请求时再按需拼上。
package cms

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"projectortv/internal/fetch"
)

// Vod 是一条影片，字段对应苹果CMS的 vod_*。
type Vod struct {
	ID          string
	Name        string
	Pic         string
	TypeName    string
	Year        string
	Area        string
	Lang        string
	Director    string
	Actor       string
	Content     string
	Remarks     string
	Time        string
	Score       string
	DoubanScore string
	DoubanID    int64
	PlayFrom    string
	PlayURL     string
}

// Class 是站点的分类。
type Class struct {
	ID   string
	Name string
}

// Page 是一页结果。
type Page struct {
	Page      int
	PageCount int
	Total     int
	List      []Vod
	Class     []Class
}

// Format 是接口返回格式。
type Format int

const (
	FormatUnknown Format = iota
	FormatJSON
	FormatXML
)

func (f Format) String() string {
	switch f {
	case FormatJSON:
		return "json"
	case FormatXML:
		return "xml"
	}
	return "unknown"
}

// Client 是一个采集站。
type Client struct {
	Base   string // 已去掉控制参数的基础地址
	Format Format
}

var controlKeys = []string{"ac", "t", "pg", "wd", "ids", "h", "limit"}

// BaseURL 去掉控制参数，得到可复用的基础地址。
func BaseURL(raw string) (string, error) {
	n, err := fetch.NormalizeURL(raw)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(n)
	if err != nil {
		return "", err
	}
	q := u.Query()
	for _, k := range controlKeys {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	u.Fragment = ""
	return u.String(), nil
}

// Key 用于去重：协议无关、末尾斜杠无关、小写域名。
func Key(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return strings.ToLower(base)
	}
	p := strings.TrimRight(u.EscapedPath(), "/")
	k := strings.ToLower(u.Host) + p
	if u.RawQuery != "" {
		k += "?" + u.RawQuery
	}
	return k
}

// GuessFormat 根据地址猜格式（at/xml 一类写法是 XML）。
func GuessFormat(base string) Format {
	l := strings.ToLower(base)
	if strings.Contains(l, "/at/xml") || strings.Contains(l, "xml") {
		return FormatXML
	}
	return FormatJSON
}

func (c Client) build(params map[string]string) string {
	u, err := url.Parse(c.Base)
	if err != nil {
		return c.Base
	}
	q := u.Query()
	for k, v := range params {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (c Client) get(ctx context.Context, params map[string]string) (*Page, error) {
	body, err := fetch.Get(ctx, c.build(params), fetch.UABrowser, 16<<20)
	if err != nil {
		return nil, err
	}
	p, _, err := Parse(body)
	return p, err
}

// Classes 取分类和第一页简表（ac=list）。
func (c Client) Classes(ctx context.Context) (*Page, error) {
	return c.get(ctx, map[string]string{"ac": "list"})
}

// DetailPage 取一页带播放地址的详情。hours>0 时只要最近 hours 小时更新的。
func (c Client) DetailPage(ctx context.Context, pg, hours int) (*Page, error) {
	params := map[string]string{"pg": strconv.Itoa(pg)}
	if c.Format == FormatXML {
		params["ac"] = "videolist"
	} else {
		params["ac"] = "detail"
	}
	if hours > 0 {
		params["h"] = strconv.Itoa(hours)
	}
	return c.get(ctx, params)
}

// Detail 按 ID 取详情。
func (c Client) Detail(ctx context.Context, ids ...string) (*Page, error) {
	ac := "detail"
	if c.Format == FormatXML {
		ac = "videolist"
	}
	return c.get(ctx, map[string]string{"ac": ac, "ids": strings.Join(ids, ",")})
}

// Search 关键词搜索。
func (c Client) Search(ctx context.Context, wd string, pg int) (*Page, error) {
	ac := "detail"
	if c.Format == FormatXML {
		ac = "videolist"
	}
	return c.get(ctx, map[string]string{"ac": ac, "wd": wd, "pg": strconv.Itoa(pg)})
}

// Parse 自动识别 JSON / XML 并解析。
func Parse(body []byte) (*Page, Format, error) {
	t := bytes.TrimLeft(body, "\ufeff \r\n\t")
	if len(t) == 0 {
		return nil, FormatUnknown, errors.New("空响应")
	}
	switch t[0] {
	case '{':
		p, err := parseJSON(t)
		return p, FormatJSON, err
	case '<':
		p, err := parseXML(t)
		return p, FormatXML, err
	}
	// 有的站在 JSON 前面带了 BOM 以外的杂字符
	if i := bytes.IndexByte(t, '{'); i >= 0 && i < 64 {
		p, err := parseJSON(t[i:])
		return p, FormatJSON, err
	}
	return nil, FormatUnknown, errors.New("不是苹果CMS接口返回")
}

// ---------- JSON ----------

func str(m map[string]any, k string) string {
	v, ok := m[k]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func num(m map[string]any, k string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(str(m, k)))
	return n
}

func parseJSON(b []byte) (*Page, error) {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("JSON 解析失败: %w", err)
	}
	listRaw, hasList := m["list"]
	_, hasClass := m["class"]
	if !hasList && !hasClass {
		return nil, errors.New("JSON 里没有 list/class，不是苹果CMS接口")
	}
	p := &Page{Page: num(m, "page"), PageCount: num(m, "pagecount"), Total: num(m, "total")}
	if arr, ok := listRaw.([]any); ok {
		for _, it := range arr {
			vm, ok := it.(map[string]any)
			if !ok {
				continue
			}
			v := Vod{
				ID:          str(vm, "vod_id"),
				Name:        str(vm, "vod_name"),
				Pic:         str(vm, "vod_pic"),
				TypeName:    str(vm, "type_name"),
				Year:        str(vm, "vod_year"),
				Area:        str(vm, "vod_area"),
				Lang:        str(vm, "vod_lang"),
				Director:    str(vm, "vod_director"),
				Actor:       str(vm, "vod_actor"),
				Content:     str(vm, "vod_content"),
				Remarks:     str(vm, "vod_remarks"),
				Time:        str(vm, "vod_time"),
				Score:       str(vm, "vod_score"),
				DoubanScore: str(vm, "vod_douban_score"),
				PlayFrom:    str(vm, "vod_play_from"),
				PlayURL:     str(vm, "vod_play_url"),
			}
			if v.Content == "" {
				v.Content = str(vm, "vod_blurb")
			}
			if d, err := strconv.ParseInt(str(vm, "vod_douban_id"), 10, 64); err == nil {
				v.DoubanID = d
			}
			if v.ID != "" && v.Name != "" {
				p.List = append(p.List, v)
			}
		}
	}
	if arr, ok := m["class"].([]any); ok {
		for _, it := range arr {
			cm, ok := it.(map[string]any)
			if !ok {
				continue
			}
			p.Class = append(p.Class, Class{ID: str(cm, "type_id"), Name: str(cm, "type_name")})
		}
	}
	return p, nil
}

// ---------- XML ----------

type xmlRSS struct {
	List struct {
		Page      string     `xml:"page,attr"`
		PageCount string     `xml:"pagecount,attr"`
		Record    string     `xml:"recordcount,attr"`
		Videos    []xmlVideo `xml:"video"`
	} `xml:"list"`
	Class struct {
		Ty []struct {
			ID   string `xml:"id,attr"`
			Name string `xml:",chardata"`
		} `xml:"ty"`
	} `xml:"class"`
}

type xmlVideo struct {
	Last     string `xml:"last"`
	ID       string `xml:"id"`
	Name     string `xml:"name"`
	Type     string `xml:"type"`
	Pic      string `xml:"pic"`
	Lang     string `xml:"lang"`
	Area     string `xml:"area"`
	Year     string `xml:"year"`
	Note     string `xml:"note"`
	Actor    string `xml:"actor"`
	Director string `xml:"director"`
	Des      string `xml:"des"`
	DL       struct {
		DD []struct {
			Flag string `xml:"flag,attr"`
			URL  string `xml:",chardata"`
		} `xml:"dd"`
	} `xml:"dl"`
}

func parseXML(b []byte) (*Page, error) {
	var r xmlRSS
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.Strict = false
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("XML 解析失败: %w", err)
	}
	atoi := func(s string) int { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }
	p := &Page{Page: atoi(r.List.Page), PageCount: atoi(r.List.PageCount), Total: atoi(r.List.Record)}
	for _, v := range r.List.Videos {
		var froms, urls []string
		for _, dd := range v.DL.DD {
			froms = append(froms, strings.TrimSpace(dd.Flag))
			urls = append(urls, strings.TrimSpace(dd.URL))
		}
		vod := Vod{
			ID: strings.TrimSpace(v.ID), Name: strings.TrimSpace(v.Name), Pic: strings.TrimSpace(v.Pic),
			TypeName: strings.TrimSpace(v.Type), Year: strings.TrimSpace(v.Year), Area: strings.TrimSpace(v.Area),
			Lang: strings.TrimSpace(v.Lang), Director: strings.TrimSpace(v.Director), Actor: strings.TrimSpace(v.Actor),
			Content: strings.TrimSpace(v.Des), Remarks: strings.TrimSpace(v.Note), Time: strings.TrimSpace(v.Last),
			PlayFrom: strings.Join(froms, "$$$"), PlayURL: strings.Join(urls, "$$$"),
		}
		if vod.ID != "" && vod.Name != "" {
			p.List = append(p.List, vod)
		}
	}
	for _, t := range r.Class.Ty {
		p.Class = append(p.Class, Class{ID: strings.TrimSpace(t.ID), Name: strings.TrimSpace(t.Name)})
	}
	if p.List == nil && p.Class == nil && p.PageCount == 0 {
		return nil, errors.New("XML 里没有影片，不是苹果CMS接口")
	}
	return p, nil
}

// ---------- 播放地址 ----------

// Episode 是一集。
type Episode struct {
	Name string `json:"n"`
	URL  string `json:"u"`
}

// Group 是一条线路（一个播放器标识下的全部集）。
type Group struct {
	Flag string    `json:"f"`
	Eps  []Episode `json:"e"`
}

// IsDirect 判断是不是能直接播的地址（m3u8 / mp4 等），而不是需要解析的网页地址。
func IsDirect(u string) bool {
	l := strings.ToLower(u)
	if !strings.HasPrefix(l, "http://") && !strings.HasPrefix(l, "https://") {
		return false
	}
	if i := strings.IndexAny(l, "?#"); i >= 0 {
		l = l[:i]
	}
	for _, ext := range []string{".m3u8", ".mp4", ".flv", ".mkv", ".m4v", ".ts", ".mov"} {
		if strings.HasSuffix(l, ext) {
			return true
		}
	}
	return strings.Contains(l, ".m3u8") || strings.Contains(l, "/m3u8/")
}

// ParsePlay 拆分 vod_play_from / vod_play_url，只保留能直接播的线路。
// 第二个返回值是"有地址但都需要解析"的线路数，用于报告。
func ParsePlay(from, urls string) ([]Group, int) {
	if strings.TrimSpace(urls) == "" {
		return nil, 0
	}
	flags := strings.Split(from, "$$$")
	parts := strings.Split(urls, "$$$")
	var out []Group
	needParse := 0
	for i, part := range parts {
		flag := ""
		if i < len(flags) {
			flag = strings.TrimSpace(flags[i])
		}
		var eps []Episode
		seen := map[string]bool{}
		items := strings.Split(part, "#")
		total := 0
		for j, it := range items {
			it = strings.TrimSpace(it)
			if it == "" {
				continue
			}
			total++
			name, u := "", it
			if k := strings.LastIndex(it, "$"); k >= 0 {
				name, u = strings.TrimSpace(it[:k]), strings.TrimSpace(it[k+1:])
			}
			if !IsDirect(u) || seen[u] {
				continue
			}
			seen[u] = true
			if name == "" {
				name = fmt.Sprintf("第%d集", j+1)
			}
			eps = append(eps, Episode{Name: name, URL: u})
		}
		if len(eps) > 0 {
			out = append(out, Group{Flag: flag, Eps: eps})
		} else if total > 0 {
			needParse++
		}
	}
	return out, needParse
}
