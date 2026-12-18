// Package sources 负责资源的导入、识别、去重、验证和每日刷新。
//
// 输入可以是任何文件：直链清单（"标题,m3u8"）、或者一段夹杂着地址/域名的说明文字。
// 地址按内容识别：TVBox 配置（含多仓）、直播频道表（m3u/m3u8/txt/php 都按内容判断）、
// 苹果CMS 接口；网页地址或裸域名会探测常见接口路径。
package sources

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"projectortv/internal/catalog"
	"projectortv/internal/cms"
	"projectortv/internal/fetch"
	"projectortv/internal/livelist"
	"projectortv/internal/norm"
	"projectortv/internal/tvbox"
	"projectortv/internal/txtlist"
)

// Importer 是导入器。
type Importer struct {
	Pool  *pgxpool.Pool
	Store *catalog.Store
	Logf  func(format string, args ...any)
}

func (im *Importer) logf(format string, args ...any) {
	if im.Logf != nil {
		im.Logf(format, args...)
	}
}

// candidate 是一个待验证的苹果CMS站点。
type candidate struct {
	Base   string
	Name   string
	Origin string
	Format cms.Format
}

// work 收集一次导入/刷新过程中发现的东西。
type work struct {
	mu         sync.Mutex
	cands      map[string]*candidate // cms.Key -> 候选
	candOrder  []string
	tvbox      map[string]string // 订阅地址 -> 名字
	lives      map[string]string // 直播表地址 -> 名字
	seenURL    map[string]bool
	rep        *Report
	spiderSkip int
}

func newWork(rep *Report) *work {
	return &work{cands: map[string]*candidate{}, tvbox: map[string]string{}, lives: map[string]string{}, seenURL: map[string]bool{}, rep: rep}
}

func (w *work) addCand(api, name, origin string) {
	base, err := cms.BaseURL(api)
	if err != nil {
		return
	}
	k := cms.Key(base)
	w.mu.Lock()
	defer w.mu.Unlock()
	if c, ok := w.cands[k]; ok {
		if c.Name == "" {
			c.Name = name
		}
		return
	}
	w.cands[k] = &candidate{Base: base, Name: norm.SourceName(name), Origin: origin, Format: cms.GuessFormat(base)}
	w.candOrder = append(w.candOrder, k)
}

var (
	urlRe    = regexp.MustCompile(`https?://[^\s"'<>，,；;）)】\]]+`)
	domainRe = regexp.MustCompile(`(?i)\b(?:[a-z0-9\p{Han}-]+\.)+[a-z]{2,10}\b`)
)

// ImportFiles 导入本地文件（服务器上的路径）。
func (im *Importer) ImportFiles(ctx context.Context, paths []string) (*Report, error) {
	rep := newReport("导入")
	w := newWork(rep)
	var txtFiles []string
	var links []linkRef
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		name := filepath.Base(p)
		head := b
		if len(head) > 64<<10 {
			head = head[:64<<10]
		}
		lname := strings.ToLower(name)
		liveName := strings.Contains(lname, "直播") || strings.Contains(lname, "live") || strings.Contains(lname, "iptv")
		switch {
		case txtlist.Looks(head) && !liveName && !bytes.Contains(head, []byte("#EXTM3U")):
			txtFiles = append(txtFiles, p)
			rep.Files = append(rep.Files, name+"（直链清单）")
		default:
			found := extractLinks(string(b))
			for _, l := range found {
				l.origin = name
				links = append(links, l)
			}
			rep.Files = append(rep.Files, fmt.Sprintf("%s（说明文字，找到 %d 个地址/域名）", name, len(found)))
		}
	}
	im.discover(ctx, w, links)
	im.validateCands(ctx, w, true)
	im.saveSubscriptions(ctx, w)
	if len(w.lives) > 0 {
		if err := im.RefreshLive(ctx, rep); err != nil {
			rep.Errors = append(rep.Errors, "直播刷新: "+err.Error())
		}
	}
	for _, p := range txtFiles {
		im.importTXT(ctx, p, rep)
	}
	rep.finish()
	im.saveReport(ctx, rep)
	return rep, nil
}

type linkRef struct {
	url    string // http(s) 地址
	domain string // 裸域名（需要探测接口）
	name   string
	origin string
}

// extractLinks 从说明文字里抠出地址和"官方域名"一类的裸域名，并带上同一行的名字。
func extractLinks(text string) []linkRef {
	var out []linkRef
	seen := map[string]bool{}
	lastName := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name := ""
		if f := strings.FieldsFunc(line, func(r rune) bool { return r == '\t' || r == ':' || r == '：' }); len(f) > 0 && !strings.Contains(f[0], "http") {
			name = strings.TrimSpace(f[0])
		}
		// "官方域名: a.com b.com" 这种行，名字用上面最近一行的站名（如"虎牙资源全网首选"→"虎牙"）
		if name != "" {
			if i := strings.Index(name, "资源"); i > 0 {
				name = name[:i]
			}
			if isGenericName(name) {
				name = lastName
			} else {
				lastName = name
			}
		}
		urls := urlRe.FindAllString(line, -1)
		for _, u := range urls {
			u = strings.TrimRight(u, ".。")
			if seen[u] {
				continue
			}
			seen[u] = true
			out = append(out, linkRef{url: u, name: name})
		}
		if len(urls) == 0 && (strings.Contains(line, "域名") || strings.Contains(strings.ToLower(line), "api")) {
			for _, d := range domainRe.FindAllString(line, -1) {
				d = strings.ToLower(d)
				if seen[d] || strings.HasPrefix(d, "t.me") {
					continue
				}
				seen[d] = true
				out = append(out, linkRef{domain: d, name: name})
			}
		}
	}
	return out
}

// isGenericName：只是"域名""接口"这类说明词，不是站名。
func isGenericName(n string) bool {
	for _, w := range []string{"域名", "接口", "地址", "网址", "官网", "解析", "教程", "交流", "群"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

// discover 逐个识别地址：配置 / 直播表 / 采集接口 / 网页（探测接口）。
func (im *Importer) discover(ctx context.Context, w *work, links []linkRef) {
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for _, l := range links {
		l := l
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if l.domain != "" {
				im.probeDomain(ctx, w, l.domain, l.name, l.origin)
				return
			}
			im.classify(ctx, w, l.url, l.name, l.origin, 0)
		}()
	}
	wg.Wait()
}

func (im *Importer) classify(ctx context.Context, w *work, u, name, origin string, depth int) {
	w.mu.Lock()
	if w.seenURL[u] {
		w.mu.Unlock()
		return
	}
	w.seenURL[u] = true
	w.mu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	body, final, err := fetch.GetWithFinal(cctx, u, fetch.UABox, 16<<20)
	cancel()
	if err != nil {
		w.rep.addLink(u, name, "打不开: "+short(err))
		return
	}
	if cfg, err := tvbox.Parse(body, final); err == nil {
		sites := cfg.CMSSites()
		counts := cfg.Count()
		spiders := 0
		for t, n := range counts {
			if t != 0 && t != 1 {
				spiders += n
			}
		}
		w.mu.Lock()
		w.tvbox[u] = name
		w.spiderSkip += spiders
		w.mu.Unlock()
		for _, s := range sites {
			w.addCand(s.API, s.Name, "订阅 "+nameOr(name, u))
		}
		for _, lv := range cfg.Lives {
			if strings.HasPrefix(lv.URL, "http") {
				w.mu.Lock()
				if _, ok := w.lives[lv.URL]; !ok {
					w.lives[lv.URL] = nameOr(lv.Name, name)
				}
				w.mu.Unlock()
			}
		}
		w.rep.addLink(u, name, fmt.Sprintf("TVBox 配置：苹果CMS站 %d 个、直播 %d 个、子仓 %d 个、爬虫站 %d 个（不支持）", len(sites), len(cfg.Lives), len(cfg.Refs), spiders))
		if depth < 2 {
			for _, r := range cfg.Refs {
				im.classify(ctx, w, r.URL, r.Name, origin, depth+1)
			}
		}
		return
	}
	if p, f, err := cms.Parse(body); err == nil && (len(p.List) > 0 || len(p.Class) > 0) {
		w.addCand(u, name, origin)
		w.rep.addLink(u, name, "苹果CMS 接口（"+f.String()+"）")
		return
	}
	if r := livelist.Parse(body); r.IsStream || len(r.Channels) >= 3 {
		w.mu.Lock()
		w.lives[u] = name
		w.mu.Unlock()
		if r.IsStream {
			w.rep.addLink(u, name, "单路直播流")
		} else {
			w.rep.addLink(u, name, fmt.Sprintf("直播频道表：%d 个频道", len(r.Channels)))
		}
		return
	}
	// 网页：先看页面（或 /apidoc）里有没有写采集接口地址，再试同域名常见路径
	if im.probeHTML(ctx, w, body, final, name, origin) {
		return
	}
	pu, err := url.Parse(final)
	if err == nil && pu.Host != "" {
		if im.probeDomain(ctx, w, pu.Host, name, origin) {
			return
		}
	}
	w.rep.addLink(u, name, "网页，没找到可用的配置或接口")
}

var htmlAPIRe = regexp.MustCompile(`https?://[^\s"'<>]+/(?:api\.php/)?provide/vod[^\s"'<>?]*`)

// probeHTML 从采集站介绍页（以及 /apidoc）里找写出来的苹果CMS接口地址。
func (im *Importer) probeHTML(ctx context.Context, w *work, body []byte, final, name, origin string) bool {
	scan := func(b []byte) bool {
		seen := map[string]bool{}
		for _, m := range htmlAPIRe.FindAllString(string(b), 12) {
			m = strings.TrimRight(m, "/.,;)")
			if seen[m] || strings.Contains(m, "vip") {
				continue
			}
			seen[m] = true
			cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			pg, err := cms.Client{Base: m, Format: cms.GuessFormat(m)}.Classes(cctx)
			cancel()
			if err == nil && (len(pg.List) > 0 || len(pg.Class) > 0) {
				w.addCand(m, nameOr(name, m), origin)
				w.rep.addLink(final, name, "页面里找到采集接口 "+m)
				return true
			}
		}
		return false
	}
	if scan(body) {
		return true
	}
	if bytes.Contains(body, []byte("/apidoc")) {
		if pu, err := url.Parse(final); err == nil && pu.Host != "" {
			cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			doc, err := fetch.Get(cctx, pu.Scheme+"://"+pu.Host+"/apidoc", fetch.UABrowser, 2<<20)
			cancel()
			if err == nil && scan(doc) {
				return true
			}
		}
	}
	return false
}

var probePaths = []string{"/api.php/provide/vod/", "/api.php/provide/vod/at/json/", "/api.php/provide/vod/at/xml/"}

// probeDomain 在域名及常见子域名上探测苹果CMS接口。
func (im *Importer) probeDomain(ctx context.Context, w *work, domain, name, origin string) bool {
	domain = strings.TrimPrefix(strings.ToLower(domain), "www.")
	hosts := []string{domain, "www." + domain, "api." + domain, "caiji." + domain, "cj." + domain}
	for _, h := range hosts {
		for _, scheme := range []string{"https://", "http://"} {
			for _, p := range probePaths {
				u := scheme + h + p
				cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
				pg, err := cms.Client{Base: u, Format: cms.GuessFormat(u)}.Classes(cctx)
				cancel()
				if err == nil && (len(pg.List) > 0 || len(pg.Class) > 0) {
					w.addCand(u, nameOr(name, domain), origin)
					w.rep.addLink(domain, name, "探测到采集接口 "+u)
					return true
				}
			}
		}
	}
	w.rep.addLink(domain, name, "没探测到采集接口")
	return false
}

// validateCands 验证候选站点并写库。fresh=true 时已存在且正常的站不再重复验证；
// 若主站已失效，原本标记为 dup 的镜像站会自动重新验证并扶正。
func (im *Importer) validateCands(ctx context.Context, w *work, fresh bool) {
	existing := map[string]string{}
	existingFP := map[string]string{}
	fps := map[string]string{}
	rows, err := im.Pool.Query(ctx, `SELECT key, status, fingerprint FROM sources WHERE kind='cms'`)
	if err == nil {
		for rows.Next() {
			var k, st, fp string
			if rows.Scan(&k, &st, &fp) == nil {
				existing[k] = st
				existingFP[k] = fp
				if st == "ok" && fp != "" {
					fps[fp] = k
				}
			}
		}
		rows.Close()
	}
	// JSON 优先于 XML：同一站两种格式都有时留 JSON
	order := append([]string(nil), w.candOrder...)
	sort.SliceStable(order, func(i, j int) bool {
		return w.cands[order[i]].Format == cms.FormatJSON && w.cands[order[j]].Format != cms.FormatJSON
	})
	type res struct {
		key string
		c   *candidate
		v   Validation
	}
	var results []res
	var mu sync.Mutex
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, k := range order {
		if st, ok := existing[k]; ok && fresh {
			if st == "ok" {
				w.rep.Sites.Existing++
				continue
			}
			// 镜像站对应的主站仍在正常工作时跳过；主站挂了就放进复查扶正
			if st == "dup" && existingFP[k] != "" {
				if primary, ok := fps[existingFP[k]]; ok && primary != k {
					w.rep.Sites.Existing++
					continue
				}
			}
		}
		c := w.cands[k]
		k := k
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			v := ValidateCMS(ctx, c.Base, c.Format)
			mu.Lock()
			results = append(results, res{k, c, v})
			mu.Unlock()
		}()
	}
	wg.Wait()
	// 按候选原顺序处理，镜像站保留先出现的
	pos := map[string]int{}
	for i, k := range order {
		pos[k] = i
	}
	sort.Slice(results, func(i, j int) bool { return pos[results[i].key] < pos[results[j].key] })
	for _, r := range results {
		status, note := r.v.Status, r.v.Note
		if status == "ok" {
			if dupOf, ok := fps[r.v.Fingerprint]; ok && dupOf != r.key {
				status, note = "dup", "和 "+dupOf+" 内容相同"
			} else {
				fps[r.v.Fingerprint] = r.key
			}
		}
		w.rep.Sites.add(status)
		icon := statusIcon(status)
		if status == "ok" {
			if prev, existed := existing[r.key]; !existed {
				w.rep.Sites.NewOK++
				icon = "🆕"
			} else if prev != "ok" {
				w.rep.Sites.Recovered++
				icon = "🔄"
			}
		}
		name := r.c.Name
		if name == "" {
			if u, err := url.Parse(r.c.Base); err == nil {
				name = u.Hostname()
			}
		}
		w.rep.SiteLines = append(w.rep.SiteLines, fmt.Sprintf("%s %s  %s %s", icon, name, r.c.Base, note))
		_, err := im.Pool.Exec(ctx, `
INSERT INTO sources (key, kind, name, url, format, origin, status, note, fingerprint, latency_ms, total, page_count, adult, last_checked)
VALUES ($1,'cms',$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12, now())
ON CONFLICT (key) DO UPDATE SET status=EXCLUDED.status, note=EXCLUDED.note, fingerprint=EXCLUDED.fingerprint,
  latency_ms=EXCLUDED.latency_ms, total=EXCLUDED.total, page_count=EXCLUDED.page_count, format=EXCLUDED.format, adult=EXCLUDED.adult, last_checked=now()`,
			r.key, name, r.c.Base, r.v.Format.String(), r.c.Origin, status, note, r.v.Fingerprint, r.v.Latency.Milliseconds(), r.v.Total, r.v.PageCount, r.v.Adult)
		if err != nil {
			w.rep.Errors = append(w.rep.Errors, "保存站点失败: "+err.Error())
		}
	}
	w.rep.SpiderSkipped += w.spiderSkip
}

// Validation 是一个采集站的验证结果。
type Validation struct {
	Status      string // ok / dead / noplay
	Note        string
	Format      cms.Format
	Fingerprint string
	Latency     time.Duration
	Total       int
	PageCount   int
	Adult       bool
}

// ValidateCMS 验证采集站：能取到带播放地址的详情页，且抽样的直链真的能播。
func ValidateCMS(ctx context.Context, base string, guess cms.Format) Validation {
	formats := []cms.Format{guess}
	if guess == cms.FormatJSON {
		formats = append(formats, cms.FormatXML)
	} else {
		formats = append(formats, cms.FormatJSON)
	}
	var lastErr error
	for _, f := range formats {
		cl := cms.Client{Base: base, Format: f}
		start := time.Now()
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		p, err := cl.DetailPage(cctx, 1, 0)
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		if len(p.List) == 0 {
			lastErr = fmt.Errorf("没有影片")
			continue
		}
		apiLatency := time.Since(start)
		var urls []string
		var names []string
		needParse := 0
		for _, v := range p.List {
			names = append(names, v.Name)
			g, np := cms.ParsePlay(v.PlayFrom, v.PlayURL)
			needParse += np
			if len(g) > 0 && len(urls) < 4 {
				urls = append(urls, g[0].Eps[0].URL)
			}
		}
		if len(names) > 10 {
			names = names[:10]
		}
		h := sha1.Sum([]byte(strings.Join(names, "|") + fmt.Sprint(p.Total)))
		v := Validation{Format: f, Fingerprint: hex.EncodeToString(h[:8]), Total: p.Total, PageCount: p.PageCount}
		if len(urls) == 0 {
			v.Status, v.Note = "noplay", fmt.Sprintf("播放地址都需要解析（%d 条线路），暂不支持", needParse)
			return v
		}
		okCount := 0
		var probeTotal time.Duration
		var perr error
		for _, u := range urls[:min(3, len(urls))] {
			d, err := fetch.Probe(ctx, u)
			if err == nil {
				okCount++
				probeTotal += d
			} else {
				perr = err
			}
		}
		if okCount == 0 {
			v.Status, v.Note = "dead", "接口正常但视频打不开: "+short(perr)
			return v
		}
		v.Status = "ok"
		v.Latency = apiLatency/2 + probeTotal/time.Duration(okCount)
		v.Note = fmt.Sprintf("约 %d 部", p.Total)
		classes := p.Class
		if len(classes) == 0 {
			cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			if lp, err := cl.Classes(cctx); err == nil {
				classes = lp.Class
			}
			cancel()
		}
		var classNames []string
		for _, c := range classes {
			classNames = append(classNames, c.Name)
		}
		v.Adult = norm.IsAdultSite(classNames)
		if v.Adult {
			v.Note += "（18+）"
		}
		return v
	}
	return Validation{Status: "dead", Note: "接口打不开: " + short(lastErr), Format: guess}
}

func (im *Importer) saveSubscriptions(ctx context.Context, w *work) {
	for u, n := range w.tvbox {
		_, _ = im.Pool.Exec(ctx, `INSERT INTO subscriptions (url, kind, name, status, note, last_fetched) VALUES ($1,'tvbox',$2,'ok','',now())
ON CONFLICT (url) DO UPDATE SET status='ok', note='', last_fetched=now()`, u, n)
	}
	for u, n := range w.lives {
		tag, err := im.Pool.Exec(ctx, `INSERT INTO subscriptions (url, kind, name) VALUES ($1,'live',$2) ON CONFLICT (url) DO NOTHING`, u, n)
		if err == nil && tag.RowsAffected() > 0 && w.rep != nil {
			w.rep.NewLives++
		}
	}
}

// importTXT 导入一份直链清单：按域名抽样验证，能用的入库。
func (im *Importer) importTXT(ctx context.Context, path string, rep *Report) {
	info := txtlist.Info(path)
	f, err := os.Open(path)
	if err != nil {
		rep.Errors = append(rep.Errors, err.Error())
		return
	}
	items := txtlist.Parse(f, info.Cat)
	f.Close()
	byHost := map[string][]string{}
	links := 0
	for _, it := range items {
		for _, e := range it.Eps {
			h := txtlist.Host(e.URL)
			byHost[h] = append(byHost[h], e.URL)
			links++
		}
	}
	goodHost := map[string]bool{}
	var hostLines []string
	hosts := make([]string, 0, len(byHost))
	for h := range byHost {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, h := range hosts {
		h := h
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			urls := byHost[h]
			sample := pick(urls, 8)
			ok := 0
			for _, u := range sample {
				if _, err := fetch.Probe(ctx, u); err == nil {
					ok++
				}
			}
			good := ok*10 >= len(sample)*4 // >=40%
			mu.Lock()
			goodHost[h] = good
			hostLines = append(hostLines, fmt.Sprintf("%s %s：%d 条，抽查 %d/%d 能播", statusIcon(map[bool]string{true: "ok", false: "dead"}[good]), h, len(urls), ok, len(sample)))
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.Strings(hostLines)

	siteName := info.Site + "·直链"
	var srcID int
	err = im.Pool.QueryRow(ctx, `INSERT INTO sources (key, kind, name, url, origin, status, last_checked)
VALUES ($1,'txt',$2,$3,$4,'ok',now()) ON CONFLICT (key) DO UPDATE SET last_checked=now() RETURNING id`,
		"txt:"+info.Site, siteName, "file://"+info.Site, filepath.Base(path)).Scan(&srcID)
	if err != nil {
		rep.Errors = append(rep.Errors, "保存清单站点失败: "+err.Error())
		return
	}
	var batch []catalog.Entry
	kept, keptLinks := 0, 0
	flush := func() {
		if _, err := im.Store.Save(ctx, batch); err != nil {
			rep.Errors = append(rep.Errors, "清单入库失败: "+err.Error())
		}
		batch = batch[:0]
	}
	for _, it := range items {
		var eps []cms.Episode
		var latest time.Time
		for _, e := range it.Eps {
			if goodHost[txtlist.Host(e.URL)] {
				eps = append(eps, e)
				if d := catalog.DateFromURL(e.URL); d.After(latest) {
					latest = d
				}
			}
		}
		if len(eps) == 0 {
			continue
		}
		kept++
		keptLinks += len(eps)
		h := sha1.Sum([]byte(it.Cat + "|" + norm.Title(it.Name)))
		batch = append(batch, catalog.Entry{
			SourceID: srcID, VodID: hex.EncodeToString(h[:10]), Name: it.Name, Cat: it.Cat, Genre: it.Genre,
			Groups: []cms.Group{{Flag: "直链", Eps: eps}}, VodTime: latest,
			Remarks: remarksFor(it.Cat, len(eps)),
		})
		if len(batch) >= 300 {
			flush()
		}
	}
	flush()
	rep.TXT = append(rep.TXT, TXTResult{File: filepath.Base(path), Site: info.Site, Items: len(items), Links: links, KeptItems: kept, KeptLinks: keptLinks, Hosts: hostLines})
}

func remarksFor(cat string, eps int) string {
	if cat == norm.CatMovie || eps <= 1 {
		return ""
	}
	return fmt.Sprintf("%d集", eps)
}

func pick(list []string, n int) []string {
	if len(list) <= n {
		return list
	}
	r := rand.New(rand.NewSource(int64(len(list))))
	idx := r.Perm(len(list))[:n]
	out := make([]string, n)
	for i, j := range idx {
		out[i] = list[j]
	}
	return out
}

func nameOr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func short(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80]) + "…"
	}
	return s
}

func statusIcon(s string) string {
	switch s {
	case "ok":
		return "✅"
	case "dup":
		return "♻️"
	case "noplay":
		return "⚠️"
	}
	return "❌"
}
