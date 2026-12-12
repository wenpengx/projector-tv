// Package tvbox 解析 TVBox / 影视仓类配置：明文 JSON（可带注释、尾逗号）、
// 图片后面藏 base64（"xxxxxxxx**"）、"2423" 开头的 AES-CBC 加密（与 FongMi Decoder 同规则）、
// 多仓（urls / storeHouse）。只取能用的部分：type 0/1 苹果CMS站点和直播源。
package tvbox

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Site 是配置里的一个站点。
type Site struct {
	Key  string
	Name string
	API  string
	Type int
}

// Ref 是多仓配置里指向的另一个配置。
type Ref struct {
	Name string
	URL  string
}

// Live 是一个直播源。
type Live struct {
	Name string
	URL  string
}

// Config 是解析结果。
type Config struct {
	Sites []Site
	Lives []Live
	Refs  []Ref
}

// CMSSites 返回能直接对接的苹果CMS站点（type 0 = XML, 1 = JSON）。
func (c *Config) CMSSites() []Site {
	var out []Site
	for _, s := range c.Sites {
		if (s.Type == 0 || s.Type == 1) && (strings.HasPrefix(s.API, "http://") || strings.HasPrefix(s.API, "https://")) {
			out = append(out, s)
		}
	}
	return out
}

// Count 按 type 统计站点数，用于报告。
func (c *Config) Count() map[int]int {
	m := map[int]int{}
	for _, s := range c.Sites {
		m[s.Type]++
	}
	return m
}

var base64Prefix = regexp.MustCompile(`[A-Za-z0-9]{8}\*\*`)

// Text 把原始返回解码成 JSON 文本。
func Text(body []byte) (string, error) {
	data := strings.TrimPrefix(string(body), "\ufeff")
	if looksJSON(data) {
		return data, nil
	}
	if strings.Contains(data, "**") {
		if loc := base64Prefix.FindStringIndex(data); loc != nil && loc[1] < len(data) {
			enc := strings.TrimSpace(data[loc[1]:])
			dec, err := decodeB64(enc)
			if err == nil {
				data = string(dec)
			}
		}
	}
	trimmed := strings.Join(strings.Fields(data), "")
	if strings.HasPrefix(trimmed, "2423") {
		dec, err := cbc(trimmed)
		if err != nil {
			return "", err
		}
		data = dec
	}
	if !looksJSON(data) {
		return "", errors.New("不是 TVBox 配置")
	}
	return data, nil
}

func looksJSON(s string) bool {
	t := strings.TrimSpace(stripComments(s))
	return strings.HasPrefix(t, "{")
}

func decodeB64(s string) ([]byte, error) {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("base64 解码失败")
}

func padEnd(k string) string {
	if len(k) >= 16 {
		return k[:16]
	}
	return k + "0000000000000000"[len(k):]
}

// cbc 与 FongMi Decoder.cbc 相同：hex 解出明文里 "$#key#$"，末 13 位是 iv。
func cbc(data string) (string, error) {
	raw, err := hex.DecodeString(data)
	if err != nil {
		return "", err
	}
	decode := strings.ToLower(string(raw))
	i, j := strings.Index(decode, "$#"), strings.Index(decode, "#$")
	if i < 0 || j < i || len(decode) < 13 {
		return "", errors.New("加密配置格式不认识")
	}
	key := padEnd(decode[i+2 : j])
	iv := padEnd(decode[len(decode)-13:])
	k := strings.Index(data, "2324")
	if k < 0 || len(data)-26 <= k+4 {
		return "", errors.New("加密配置格式不认识")
	}
	ct, err := hex.DecodeString(data[k+4 : len(data)-26])
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", err
	}
	if len(ct)%aes.BlockSize != 0 {
		return "", errors.New("密文长度不对")
	}
	out := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, []byte(iv)).CryptBlocks(out, ct)
	if n := len(out); n > 0 {
		p := int(out[n-1])
		if p > 0 && p <= aes.BlockSize && p <= n {
			out = out[:n-p]
		}
	}
	return string(out), nil
}

// stripComments 去掉 // 行注释和 /* */ 块注释（不碰字符串里的 "http://"）。
func stripComments(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inStr, esc := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			b.WriteByte(c)
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			b.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '/' {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '*' {
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				break
			}
			i += end + 3
			continue
		}
		if c == '#' && (i == 0 || s[i-1] == '\n') {
			// 有的配置用 # 开头的行做注释
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

var trailingComma = regexp.MustCompile(`,(\s*[}\]])`)

// Parse 解析配置。baseURL 用来把 ./ 和 ../ 相对地址补成完整地址。
func Parse(body []byte, baseURL string) (*Config, error) {
	text, err := Text(body)
	if err != nil {
		return nil, err
	}
	text = stripComments(text)
	if i := strings.IndexByte(text, '{'); i > 0 {
		text = text[i:]
	}
	text = trailingComma.ReplaceAllString(text, "$1")
	var m map[string]any
	dec := json.NewDecoder(strings.NewReader(text))
	if err := dec.Decode(&m); err != nil {
		return nil, errors.New("配置 JSON 解析失败: " + err.Error())
	}
	cfg := &Config{}
	if arr, ok := m["sites"].([]any); ok {
		for _, it := range arr {
			sm, ok := it.(map[string]any)
			if !ok {
				continue
			}
			api := resolve(baseURL, str(sm["api"]))
			cfg.Sites = append(cfg.Sites, Site{Key: str(sm["key"]), Name: str(sm["name"]), API: api, Type: toInt(sm["type"])})
		}
	}
	if arr, ok := m["lives"].([]any); ok {
		for _, it := range arr {
			lm, ok := it.(map[string]any)
			if !ok {
				continue
			}
			name := str(lm["name"])
			if u := str(lm["url"]); u != "" {
				cfg.Lives = append(cfg.Lives, Live{Name: name, URL: resolve(baseURL, u)})
				continue
			}
			// 旧格式：{"group":"redirect","channels":[{"name":"live","urls":["proxy://do=live&type=txt&ext=base64"]}]}
			if chs, ok := lm["channels"].([]any); ok {
				for _, ch := range chs {
					cm, ok := ch.(map[string]any)
					if !ok {
						continue
					}
					urls, _ := cm["urls"].([]any)
					for _, u := range urls {
						if real := proxyLive(str(u)); real != "" {
							cfg.Lives = append(cfg.Lives, Live{Name: str(cm["name"]), URL: resolve(baseURL, real)})
						}
					}
				}
			}
		}
	}
	for _, key := range []string{"urls", "storeHouse"} {
		if arr, ok := m[key].([]any); ok {
			for _, it := range arr {
				rm, ok := it.(map[string]any)
				if !ok {
					continue
				}
				u := str(rm["url"])
				if u == "" {
					u = str(rm["sourceUrl"])
				}
				n := str(rm["name"])
				if n == "" {
					n = str(rm["sourceName"])
				}
				if u != "" {
					cfg.Refs = append(cfg.Refs, Ref{Name: n, URL: resolve(baseURL, u)})
				}
			}
		}
	}
	if len(cfg.Sites) == 0 && len(cfg.Lives) == 0 && len(cfg.Refs) == 0 {
		return nil, errors.New("配置里没有站点、直播或子仓")
	}
	return cfg, nil
}

func proxyLive(u string) string {
	if !strings.HasPrefix(u, "proxy://") {
		if strings.HasPrefix(u, "http") {
			return u
		}
		return ""
	}
	q, err := url.ParseQuery(strings.TrimPrefix(u, "proxy://"))
	if err != nil {
		return ""
	}
	ext := q.Get("ext")
	if ext == "" {
		return ""
	}
	if strings.HasPrefix(ext, "http") {
		return ext
	}
	b, err := decodeB64(ext)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func resolve(base, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref
	}
	if !strings.HasPrefix(ref, "./") && !strings.HasPrefix(ref, "../") && !strings.HasPrefix(ref, "/") {
		return ref
	}
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return b.ResolveReference(r).String()
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case nil:
		return ""
	}
	return ""
}

func toInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return -1
		}
		return n
	}
	return -1
}
