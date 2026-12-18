package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"projectortv/internal/norm"
)

// Counts 统计站点验证结果。
type Counts struct {
	OK, NewOK, Recovered, Dead, Dup, NoPlay, Existing int
}

func (c *Counts) add(status string) {
	switch status {
	case "ok":
		c.OK++
	case "dup":
		c.Dup++
	case "noplay":
		c.NoPlay++
	default:
		c.Dead++
	}
}

// TXTResult 是一份直链清单的导入结果。
type TXTResult struct {
	File      string
	Site      string
	Items     int
	Links     int
	KeptItems int
	KeptLinks int
	Hosts     []string
}

// LiveResult 是直播刷新结果。
type LiveResult struct {
	OK, Dead, IPv6 int
	Channels       int
	Lines          []string
}

// Report 是一次导入或每日刷新的报告。
type Report struct {
	mu            sync.Mutex
	Kind          string
	Start, End    time.Time
	Files         []string
	Links         []string
	Sites         Counts
	SiteLines     []string
	SpiderSkipped int
	Live          *LiveResult
	NewLives      int
	TXT           []TXTResult
	Crawl         []string
	Dedup         string
	Errors        []string
}

func newReport(kind string) *Report { return &Report{Kind: kind, Start: time.Now()} }

func (r *Report) addLink(u, name, what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	label := u
	if name != "" {
		label = name + " " + u
	}
	r.Links = append(r.Links, fmt.Sprintf("%s → %s", label, what))
}

func (r *Report) finish() {
	r.End = time.Now()
	sort.Strings(r.Links)
	sort.Strings(r.SiteLines)
}

// Text 是给人看的报告。
func (r *Report) Text() string {
	var b strings.Builder
	loc := norm.Shanghai()
	fmt.Fprintf(&b, "【%s报告】%s，用时 %s\n", r.Kind, r.Start.In(loc).Format("2006-01-02 15:04"), r.End.Sub(r.Start).Round(time.Second))
	if len(r.Files) > 0 {
		b.WriteString("\n文件：\n")
		for _, f := range r.Files {
			b.WriteString("  " + f + "\n")
		}
	}
	if len(r.Links) > 0 {
		b.WriteString("\n地址识别：\n")
		for _, l := range r.Links {
			b.WriteString("  " + l + "\n")
		}
	}
	s := r.Sites
	if s.OK+s.Dead+s.Dup+s.NoPlay+s.Existing > 0 || len(r.SiteLines) > 0 {
		fmt.Fprintf(&b, "\n采集站：新增可用 %d、恢复可用 %d、总可用 %d、失效 %d、需解析 %d、重复镜像 %d、已有 %d；TVBox 爬虫站 %d 个不支持\n",
			s.NewOK, s.Recovered, s.OK, s.Dead, s.NoPlay, s.Dup, s.Existing, r.SpiderSkipped)
		for _, l := range r.SiteLines {
			b.WriteString("  " + l + "\n")
		}
	}
	if r.NewLives > 0 {
		fmt.Fprintf(&b, "\n新增直播源：%d 个\n", r.NewLives)
	}
	if r.Live != nil {
		fmt.Fprintf(&b, "\n直播：列表可用 %d、失效 %d、IPv6 未验证 %d；合并后 %d 个频道\n", r.Live.OK, r.Live.Dead, r.Live.IPv6, r.Live.Channels)
		for _, l := range r.Live.Lines {
			b.WriteString("  " + l + "\n")
		}
	}
	for _, t := range r.TXT {
		fmt.Fprintf(&b, "\n直链清单 %s（%s）：%d 部 / %d 条链接，可用 %d 部 / %d 条\n", t.File, t.Site, t.Items, t.Links, t.KeptItems, t.KeptLinks)
		for _, h := range t.Hosts {
			b.WriteString("  " + h + "\n")
		}
	}
	if len(r.Crawl) > 0 {
		b.WriteString("\n增量采集：\n")
		for _, c := range r.Crawl {
			b.WriteString("  " + c + "\n")
		}
	}
	if r.Dedup != "" {
		b.WriteString("\n去重整理：\n  " + r.Dedup + "\n")
	}
	if len(r.Errors) > 0 {
		b.WriteString("\n出错：\n")
		for _, e := range r.Errors {
			b.WriteString("  " + e + "\n")
		}
	}
	return b.String()
}

func (im *Importer) saveReport(ctx context.Context, r *Report) {
	body, _ := json.Marshal(map[string]any{"text": r.Text()})
	_, _ = im.Pool.Exec(ctx, `INSERT INTO reports (kind, body) VALUES ($1, $2)`, r.Kind, string(body))
	_, _ = im.Pool.Exec(ctx, `DELETE FROM reports WHERE id NOT IN (SELECT id FROM reports ORDER BY id DESC LIMIT 60)`)
}
