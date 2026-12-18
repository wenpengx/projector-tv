package catalog

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"projectortv/internal/cms"
	"projectortv/internal/norm"
)

// Source 是一个可采集的站点。
type Source struct {
	ID        int
	Name      string
	URL       string
	Format    string
	PageCount int
	CrawlPage int
	Adult     bool
}

// Client 返回该站的采集客户端。
func (s Source) Client() cms.Client {
	f := cms.FormatJSON
	if s.Format == "xml" {
		f = cms.FormatXML
	}
	return cms.Client{Base: s.URL, Format: f}
}

// Crawler 在后台对新站做全量采集（可断点续采），每天对全部站做增量采集。
type Crawler struct {
	Pool     *pgxpool.Pool
	Store    *Store
	Interval time.Duration // 同一站两次请求的间隔
	MaxSites int           // 同时全量采集的站点数

	mu      sync.Mutex
	running map[int]bool
	wake    chan struct{}
}

// Wake 立刻唤醒后台采集器检查新加入的站点。
func (c *Crawler) Wake() {
	c.mu.Lock()
	ch := c.wake
	c.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// Run 每分钟检查一次有没有需要全量采集的站，也支持被 Wake 立刻唤醒。
func (c *Crawler) Run(ctx context.Context) {
	if c.Interval <= 0 {
		c.Interval = time.Second
	}
	if c.MaxSites <= 0 {
		c.MaxSites = 10
	}
	c.mu.Lock()
	c.running = map[int]bool{}
	c.wake = make(chan struct{}, 1)
	wake := c.wake
	c.mu.Unlock()
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		c.startPending(ctx)
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-t.C:
		}
	}
}

func (c *Crawler) startPending(ctx context.Context) {
	rows, err := c.Pool.Query(ctx, `SELECT id, name, url, format, page_count, crawl_page, adult FROM sources
WHERE kind='cms' AND status='ok' AND enabled AND NOT full_done ORDER BY latency_ms`)
	if err != nil {
		log.Printf("采集: 查站点失败: %v", err)
		return
	}
	var list []Source
	for rows.Next() {
		var s Source
		if err := rows.Scan(&s.ID, &s.Name, &s.URL, &s.Format, &s.PageCount, &s.CrawlPage, &s.Adult); err == nil {
			list = append(list, s)
		}
	}
	rows.Close()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range list {
		if c.running[s.ID] || len(c.running) >= c.MaxSites {
			continue
		}
		c.running[s.ID] = true
		go func(s Source) {
			defer func() {
				c.mu.Lock()
				delete(c.running, s.ID)
				c.mu.Unlock()
			}()
			c.full(ctx, s)
		}(s)
	}
}

// full 全量采集，从上次的页码接着往后。
func (c *Crawler) full(ctx context.Context, s Source) {
	cl := s.Client()
	pg := s.CrawlPage + 1
	pageCount := s.PageCount
	fails := 0
	saved := 0
	log.Printf("采集[%s]: 全量开始，第 %d 页起", s.Name, pg)
	for pageCount == 0 || pg <= pageCount {
		if ctx.Err() != nil {
			return
		}
		p, err := cl.DetailPage(ctx, pg, 0)
		if err != nil {
			fails++
			if fails >= 8 {
				log.Printf("采集[%s]: 第 %d 页连续失败，暂停到下一轮: %v", s.Name, pg, err)
				_, _ = c.Pool.Exec(ctx, `UPDATE sources SET fail_count = fail_count + 1, note = $2 WHERE id = $1`, s.ID, "采集中断: "+err.Error())
				return
			}
			sleep(ctx, time.Duration(fails)*5*time.Second)
			continue
		}
		fails = 0
		if p.PageCount > 0 {
			pageCount = p.PageCount
		}
		entries := make([]Entry, 0, len(p.List))
		for _, v := range p.List {
			if e, ok := FromVodSite(s.ID, s.Adult, v); ok {
				entries = append(entries, e)
			}
		}
		n, err := c.Store.Save(ctx, entries)
		if err != nil {
			log.Printf("采集[%s]: 第 %d 页入库失败: %v", s.Name, pg, err)
			sleep(ctx, 10*time.Second)
			continue
		}
		saved += n
		_, _ = c.Pool.Exec(ctx, `UPDATE sources SET crawl_page=$2, page_count=$3, fail_count=0 WHERE id=$1`, s.ID, pg, pageCount)
		if len(p.List) == 0 {
			break
		}
		pg++
		sleep(ctx, c.Interval)
	}
	_, _ = c.Pool.Exec(ctx, `UPDATE sources SET full_done=true, last_crawled=now(), note='' WHERE id=$1`, s.ID)
	log.Printf("采集[%s]: 全量完成，入库 %d 条", s.Name, saved)
}

// Incremental 增量采集最近 hours 小时更新的影片，返回入库条数。
func (c *Crawler) Incremental(ctx context.Context, s Source, hours int) (int, error) {
	cl := s.Client()
	cutoff := time.Now().Add(-time.Duration(hours+24) * time.Hour)
	saved := 0
	for pg := 1; pg <= 500; pg++ {
		p, err := cl.DetailPage(ctx, pg, hours)
		if err != nil {
			return saved, err
		}
		entries := make([]Entry, 0, len(p.List))
		allOld := len(p.List) > 0
		for _, v := range p.List {
			if t := norm.Time(v.Time); t.IsZero() || t.After(cutoff) {
				allOld = false
			}
			if e, ok := FromVodSite(s.ID, s.Adult, v); ok {
				entries = append(entries, e)
			}
		}
		n, err := c.Store.Save(ctx, entries)
		saved += n
		if err != nil {
			return saved, err
		}
		// 有的站不认 h 参数，会把全部影片返回：遇到整页都是旧片就停
		if len(p.List) == 0 || pg >= p.PageCount || allOld {
			break
		}
		sleep(ctx, c.Interval)
	}
	_, _ = c.Pool.Exec(ctx, `UPDATE sources SET last_crawled=now() WHERE id=$1`, s.ID)
	return saved, nil
}

// RefreshTitle 实时去各站重新取一部片的播放地址（全部线路都播不了时用）。
func (c *Crawler) RefreshTitle(ctx context.Context, titleID int64) (int, error) {
	rows, err := c.Pool.Query(ctx, `SELECT s.id, s.name, s.url, s.format, s.adult, ts.vod_id FROM title_sources ts JOIN sources s ON s.id = ts.source_id
WHERE ts.title_id=$1 AND s.kind='cms'`, titleID)
	if err != nil {
		return 0, err
	}
	type item struct {
		s  Source
		id string
	}
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.s.ID, &it.s.Name, &it.s.URL, &it.s.Format, &it.s.Adult, &it.id); err == nil {
			items = append(items, it)
		}
	}
	rows.Close()
	total := 0
	for _, it := range items {
		cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		p, err := it.s.Client().Detail(cctx, it.id)
		cancel()
		if err != nil || len(p.List) == 0 {
			continue
		}
		var entries []Entry
		for _, v := range p.List {
			if e, ok := FromVodSite(it.s.ID, it.s.Adult, v); ok {
				entries = append(entries, e)
			}
		}
		n, _ := c.Store.Save(ctx, entries)
		total += n
	}
	return total, nil
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
