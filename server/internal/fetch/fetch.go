// Package fetch 是访问各采集站、订阅、直播源用的 HTTP 客户端。
// 这些都是公开数据，很多站证书过期或自签，所以不校验证书；只读不写。
package fetch

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

const (
	// UABox 是 TVBox 类客户端的 UA，部分配置只对它返回正文。
	UABox = "okhttp/3.15"
	// UABrowser 用于采集接口和直链探测。
	UABrowser = "Mozilla/5.0 (Linux; Android 10) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Mobile Safari/537.36"
)

var transport = &http.Transport{
	Proxy:                 nil,
	TLSClientConfig:       &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // 公开数据，大量站点证书不规范
	DialContext:           (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   8 * time.Second,
	ResponseHeaderTimeout: 15 * time.Second,
	MaxIdleConns:          200,
	MaxIdleConnsPerHost:   4,
	IdleConnTimeout:       60 * time.Second,
}

// Client 默认 25 秒总超时。
var Client = &http.Client{Timeout: 25 * time.Second, Transport: transport}

// ErrStatus 表示对方返回了非 2xx。
type ErrStatus struct{ Code int }

func (e ErrStatus) Error() string { return fmt.Sprintf("HTTP %d", e.Code) }

// NormalizeURL 把中文域名转成 punycode，去掉首尾空白。
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("不支持的协议: %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return "", errors.New("没有域名")
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		ascii, err = idna.Punycode.ToASCII(host)
		if err != nil {
			return "", err
		}
	}
	if ascii != host {
		if p := u.Port(); p != "" {
			u.Host = ascii + ":" + p
		} else {
			u.Host = ascii
		}
	}
	return u.String(), nil
}

// Get 取一个地址的正文，最多读 limit 字节（<=0 表示 32MB）。
func Get(ctx context.Context, rawURL, ua string, limit int64) ([]byte, error) {
	body, _, err := GetWithFinal(ctx, rawURL, ua, limit)
	return body, err
}

// GetWithFinal 同 Get，另外返回跳转后的最终地址（用于解析相对路径）。
func GetWithFinal(ctx context.Context, rawURL, ua string, limit int64) ([]byte, string, error) {
	u, err := NormalizeURL(rawURL)
	if err != nil {
		return nil, rawURL, err
	}
	if limit <= 0 {
		limit = 32 << 20
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, u, err
	}
	if ua == "" {
		ua = UABrowser
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "*/*")
	resp, err := Client.Do(req)
	if err != nil {
		return nil, u, err
	}
	defer resp.Body.Close()
	final := resp.Request.URL.String()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, final, ErrStatus{resp.StatusCode}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	return b, final, err
}

// Probe 探测一个直链能不能播：m3u8 要以 #EXTM3U 开头，mp4 等返回 2xx 且是视频/二进制即可。
// 返回耗时。
func Probe(ctx context.Context, rawURL string) (time.Duration, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	u, err := NormalizeURL(rawURL)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", UABrowser)
	req.Header.Set("Range", "bytes=0-4095")
	resp, err := Client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return 0, ErrStatus{resp.StatusCode}
	}
	head, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	text := strings.TrimLeft(string(head), "\ufeff \r\n\t")
	switch {
	case strings.HasPrefix(text, "#EXTM3U"):
	case strings.Contains(ct, "video/") || strings.Contains(ct, "octet-stream") || strings.Contains(ct, "mp2t"):
	case len(head) > 8 && (string(head[4:8]) == "ftyp" || head[0] == 0x47):
	default:
		return 0, errors.New("返回的不是视频")
	}
	return time.Since(start), nil
}
