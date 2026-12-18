package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"projectortv/internal/catalog"
	"projectortv/internal/fetch"
	"projectortv/internal/livelist"
)

// RefreshLive 重新拉全部直播列表（列表里的地址常带过期参数，要定时刷新），
// 抽样验证后按频道名合并，整体替换频道表。
func (im *Importer) RefreshLive(ctx context.Context, rep *Report) error {
	rows, err := im.Pool.Query(ctx, `SELECT id, url, name FROM subscriptions WHERE kind='live' ORDER BY id`)
	if err != nil {
		return err
	}
	type sub struct {
		id        int
		url, name string
		channels  []livelist.Channel
		status    string
		note      string
	}
	var subs []*sub
	for rows.Next() {
		s := &sub{}
		if rows.Scan(&s.id, &s.url, &s.name) == nil {
			subs = append(subs, s)
		}
	}
	rows.Close()

	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, s := range subs {
		s := s
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			body, err := fetch.Get(cctx, s.url, fetch.UABox, 16<<20)
			cancel()
			if err != nil {
				s.status, s.note = "dead", "打不开: "+short(err)
				return
			}
			r := livelist.Parse(body)
			if r.IsStream {
				r.Channels = []livelist.Channel{{Name: nameOr(s.name, "直播"), URLs: []string{s.url}}}
			}
			var chs []livelist.Channel
			for _, c := range r.Channels {
				var us []string
				for _, u := range c.URLs {
					if livelist.Playable(u) {
						us = append(us, u)
					}
				}
				if len(us) > 0 {
					c.URLs = us
					chs = append(chs, c)
				}
			}
			if len(chs) == 0 {
				s.status, s.note = "dead", "没有可用频道"
				return
			}
			s.channels = chs
			if isIPv6List(s.url, s.name, chs) {
				s.status, s.note = "ipv6", fmt.Sprintf("%d 个频道，IPv6 地址服务器测不了，投影能连 IPv6 才能看", len(chs))
				return
			}
			var sample []string
			for _, c := range chs {
				sample = append(sample, c.URLs[0])
			}
			sample = pick(sample, 8)
			ok := 0
			for _, u := range sample {
				if _, err := fetch.Probe(ctx, u); err == nil {
					ok++
				}
			}
			if ok >= 2 || ok*4 >= len(sample) && ok > 0 {
				s.status, s.note = "ok", fmt.Sprintf("%d 个频道，抽查 %d/%d 能播", len(chs), ok, len(sample))
			} else {
				s.status, s.note = "dead", fmt.Sprintf("%d 个频道，抽查 %d/%d 能播", len(chs), ok, len(sample))
			}
		}()
	}
	wg.Wait()

	type merged struct {
		key, grp, name, logo string
		urls                 []string
		seen                 map[string]bool
		order                int
	}
	byKey := map[string]*merged{}
	var order []*merged
	add := func(s *sub) {
		for _, c := range s.channels {
			k := livelist.Key(c.Name)
			if k == "" {
				continue
			}
			m, ok := byKey[k]
			if !ok {
				grp, keep := livelist.Classify(c.Name, c.Group)
				if !keep {
					continue // 不是电视台（轮播剧、春晚回放、音乐、赛事临时流……）
				}
				m = &merged{key: k, grp: grp, name: livelist.CleanName(c.Name), logo: c.Logo, seen: map[string]bool{}, order: len(order)}
				byKey[k] = m
				order = append(order, m)
			}
			if m.logo == "" {
				m.logo = c.Logo
			}
			if cn := livelist.CleanName(c.Name); len([]rune(cn)) < len([]rune(m.name)) && cn != "" {
				m.name = cn
			}
			for _, u := range c.URLs {
				if !m.seen[u] && len(m.urls) < 48 { // 先多收，试过之后每台只留能播的
					m.seen[u] = true
					m.urls = append(m.urls, u)
				}
			}
		}
	}
	lr := &LiveResult{}
	for _, s := range subs {
		if s.status == "ok" {
			add(s)
		}
	}
	for _, s := range subs {
		if s.status == "ipv6" {
			add(s)
		}
	}
	for _, s := range subs {
		switch s.status {
		case "ok":
			lr.OK++
		case "ipv6":
			lr.IPv6++
		default:
			lr.Dead++
		}
		icon := statusIcon(s.status)
		if s.status == "ipv6" {
			icon = "⚠️"
		}
		lr.Lines = append(lr.Lines, fmt.Sprintf("%s %s %s %s", icon, s.name, s.url, s.note))
		_, _ = im.Pool.Exec(ctx, `UPDATE subscriptions SET status=$2, note=$3, last_fetched=now() WHERE id=$1`, s.id, s.status, s.note)
	}
	probeChannels(ctx, order, func(m *merged) *[]string { return &m.urls })
	groupRank := func(g string) int {
		for i, x := range livelist.Groups {
			if x == g {
				return i
			}
		}
		return len(livelist.Groups)
	}
	tx, err := im.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if len(order) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM live_channels`); err != nil {
			return err
		}
		for _, m := range order {
			if len(m.urls) == 0 {
				continue // 一个能播的地址都没有
			}
			lr.Channels++
			urls, _ := json.Marshal(m.urls)
			sortKey := groupRank(m.grp)*100_000_000 + livelist.Rank(m.grp, m.key)*10_000 + m.order%10_000
			if _, err := tx.Exec(ctx, `INSERT INTO live_channels (key, grp, name, logo, urls, sort) VALUES ($1,$2,$3,$4,$5,$6)`,
				m.key, m.grp, m.name, m.logo, string(urls), sortKey); err != nil {
				return err
			}
		}
	}
	if rep != nil {
		rep.Live = lr
	}
	return tx.Commit(ctx)
}

// probeChannels 从服务器把每个频道的地址试一遍：能播的按打开速度排在前面（每台最多留 6 条），
// 打不开的去掉；IPv6 地址服务器试不了，放在最后留给投影自己试。
// 同一个台的地址每次并排试 6 条，试够 6 条能播的就停。
func probeChannels[T any](ctx context.Context, chs []T, urlsOf func(T) *[]string) {
	const keep, batch = 6, 6
	var wg sync.WaitGroup
	sem := make(chan struct{}, 32)
	for _, c := range chs {
		us := urlsOf(c)
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			type ok struct {
				u string
				d time.Duration
			}
			var good []ok
			var v4, v6 []string
			for _, u := range *us {
				if pu, err := url.Parse(u); err == nil && strings.Contains(pu.Host, "[") {
					v6 = append(v6, u)
				} else {
					v4 = append(v4, u)
				}
			}
			for start := 0; start < len(v4) && len(good) < keep && ctx.Err() == nil; start += batch {
				end := min(start+batch, len(v4))
				res := make([]time.Duration, end-start)
				var bw sync.WaitGroup
				for i := start; i < end; i++ {
					bw.Add(1)
					go func() {
						defer bw.Done()
						pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
						defer cancel()
						d, err := fetch.Probe(pctx, v4[i])
						if err != nil {
							d = -1
						}
						res[i-start] = d
					}()
				}
				bw.Wait()
				for i, d := range res {
					if d >= 0 {
						good = append(good, ok{v4[start+i], d})
					}
				}
			}
			sort.SliceStable(good, func(i, j int) bool { return good[i].d < good[j].d })
			if len(good) > keep {
				good = good[:keep]
			}
			out := make([]string, 0, len(good)+len(v6))
			for _, g := range good {
				out = append(out, g.u)
			}
			*us = append(out, v6...)
		}()
	}
	wg.Wait()
}

func isIPv6List(u, name string, chs []livelist.Channel) bool {
	l := strings.ToLower(u + " " + name)
	if strings.Contains(l, "ipv6") || strings.Contains(l, "/v6") {
		return true
	}
	v6 := 0
	for _, c := range chs {
		if pu, err := url.Parse(c.URLs[0]); err == nil && strings.Contains(pu.Host, "[") {
			v6++
		}
	}
	return v6*2 > len(chs)
}

// RefreshSubscriptions 重新拉 TVBox 订阅，发现新站点与直播源就验证后加入；
// 同时复查失效站点，以及主站失效后可顶上的备用镜像站。
func (im *Importer) RefreshSubscriptions(ctx context.Context, rep *Report) {
	w := newWork(rep)
	var tvboxURLs []string
	rows, err := im.Pool.Query(ctx, `SELECT url, name FROM subscriptions WHERE kind='tvbox' ORDER BY id`)
	if err == nil {
		var links []linkRef
		for rows.Next() {
			var l linkRef
			if rows.Scan(&l.url, &l.name) == nil {
				l.origin = "订阅"
				links = append(links, l)
				tvboxURLs = append(tvboxURLs, l.url)
			}
		}
		rows.Close()
		im.discover(ctx, w, links)
	}
	// 之前失效/需解析的站，以及主站已失效的备用镜像站，重新放进来验证
	rows, err = im.Pool.Query(ctx, `SELECT url, name, origin FROM sources WHERE kind='cms' AND (
  status IN ('dead','noplay','new')
  OR (status='dup' AND (fingerprint='' OR fingerprint NOT IN (SELECT fingerprint FROM sources WHERE kind='cms' AND status='ok' AND fingerprint<>'')))
)`)
	if err == nil {
		for rows.Next() {
			var u, n, o string
			if rows.Scan(&u, &n, &o) == nil {
				w.addCand(u, n, o)
			}
		}
		rows.Close()
	}
	im.validateCands(ctx, w, true)
	im.saveSubscriptions(ctx, w)
	// 本轮未成功解析的 TVBox 订阅标记为 dead，方便排查
	for _, u := range tvboxURLs {
		if _, ok := w.tvbox[u]; !ok {
			_, _ = im.Pool.Exec(ctx, `UPDATE subscriptions SET status='dead', note='最近一次扫描未能解析', last_fetched=now() WHERE url=$1`, u)
		}
	}
}

// Scan 仅扫描订阅与站点新增渠道（复查失效与镜像站），不跑全站增量。
func (im *Importer) Scan(ctx context.Context) *Report {
	rep := newReport("渠道扫描")
	im.RefreshSubscriptions(ctx, rep)
	rep.finish()
	im.saveReport(ctx, rep)
	return rep
}

// Daily 每日任务：订阅找新渠道 → 全站增量采集（含未全量采完的大站）→ 刷新直播 → 去重整理 → 写报告。
func (im *Importer) Daily(ctx context.Context, cr *catalog.Crawler) *Report {
	rep := newReport("每日刷新")
	im.RefreshSubscriptions(ctx, rep)
	if cr != nil && (rep.Sites.NewOK > 0 || rep.Sites.Recovered > 0) {
		cr.Wake()
	}

	rows, err := im.Pool.Query(ctx, `SELECT id, name, url, format, page_count, crawl_page, adult FROM sources WHERE kind='cms' AND status='ok' AND enabled ORDER BY id`)
	if err == nil {
		var list []catalog.Source
		for rows.Next() {
			var s catalog.Source
			if rows.Scan(&s.ID, &s.Name, &s.URL, &s.Format, &s.PageCount, &s.CrawlPage, &s.Adult) == nil {
				list = append(list, s)
			}
		}
		rows.Close()
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 6)
		for _, s := range list {
			s := s
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				n, err := cr.Incremental(ctx, s, 26)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					rep.Crawl = append(rep.Crawl, fmt.Sprintf("❌ %s：%s（已更新 %d 部）", s.Name, short(err), n))
					_, _ = im.Pool.Exec(ctx, `UPDATE sources SET fail_count = fail_count + 1,
status = CASE WHEN fail_count + 1 >= 3 THEN 'dead' ELSE status END, note=$2 WHERE id=$1`, s.ID, "增量采集失败: "+short(err))
					return
				}
				rep.Crawl = append(rep.Crawl, fmt.Sprintf("✅ %s：更新 %d 部", s.Name, n))
				_, _ = im.Pool.Exec(ctx, `UPDATE sources SET fail_count=0 WHERE id=$1`, s.ID)
			}()
		}
		wg.Wait()
	}
	if err := im.RefreshLive(ctx, rep); err != nil {
		rep.Errors = append(rep.Errors, "直播刷新: "+err.Error())
	}
	if im.Store != nil {
		if rn, dm, err := im.Store.Dedup(ctx); err != nil {
			rep.Errors = append(rep.Errors, "去重整理: "+err.Error())
		} else if rn > 0 || dm > 0 {
			rep.Dedup = fmt.Sprintf("重算片名 %d 部，合并重复 %d 部", rn, dm)
		}
	}
	rep.finish()
	im.saveReport(ctx, rep)
	return rep
}
