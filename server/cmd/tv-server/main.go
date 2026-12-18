// tv-server：投影影视的片库服务器。
//
//	tv-server serve              启动接口 + 后台采集 + 定时任务
//	tv-server import 文件...     导入资源文件（直链清单 / 写着地址和域名的说明文字）
//	tv-server refresh            立刻跑一遍每日刷新（订阅找新站、增量采集、直播）
//	tv-server live               只刷新直播
//	tv-server report             打印最近一次报告
//	tv-server stats              片库统计
//	tv-server pair               生成投影配对码
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"projectortv/internal/catalog"
	"projectortv/internal/db"
	"projectortv/internal/douban"
	"projectortv/internal/httpapi"
	"projectortv/internal/norm"
	"projectortv/internal/sources"
)

func randInt(n int64) int64 {
	v, err := rand.Int(rand.Reader, big.NewInt(n))
	if err != nil {
		log.Fatal(err)
	}
	return v.Int64()
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	log.SetFlags(log.LstdFlags)
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "用法: tv-server serve|import 文件...|scan|refresh|live|report|stats|pair|regenre|recat|dedup")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, env("DATABASE_URL", "postgres://tv@127.0.0.1:5432/tv?sslmode=disable"))
	if err != nil {
		log.Fatalf("数据库: %v", err)
	}
	defer pool.Close()
	store := &catalog.Store{Pool: pool}
	interval, _ := time.ParseDuration(env("CRAWL_INTERVAL", "1s"))
	crawler := &catalog.Crawler{Pool: pool, Store: store, Interval: interval}
	im := &sources.Importer{Pool: pool, Store: store, Logf: log.Printf}

	switch os.Args[1] {
	case "serve":
		serve(ctx, pool, crawler, im)
	case "import":
		if len(os.Args) < 3 {
			log.Fatal("用法: tv-server import 文件...")
		}
		rep, err := im.ImportFiles(ctx, os.Args[2:])
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(rep.Text())
	case "scan":
		fmt.Println(im.Scan(ctx).Text())
	case "refresh":
		fmt.Println(im.Daily(ctx, crawler).Text())
	case "live":
		if err := im.RefreshLive(ctx, nil); err != nil {
			log.Fatal(err)
		}
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM live_channels`).Scan(&n)
		fmt.Printf("直播频道：%d 个\n", n)
	case "report":
		var body string
		if err := pool.QueryRow(ctx, `SELECT body FROM reports ORDER BY id DESC LIMIT 1`).Scan(&body); err != nil {
			log.Fatal("还没有报告")
		}
		var m map[string]string
		_ = json.Unmarshal([]byte(body), &m)
		fmt.Println(m["text"])
	case "stats":
		stats(ctx, pool)
	case "recat":
		// 1. 成人专用站来源的影片归入 adult；
		// 2. 「其他」里的影片重新按规则分类，仍归不进去的按集数分：多集放电视剧，单集放电影；
		// 3. 大类和合并键对不上的、电视剧里混进来的短剧一并整理；
		// 4. 最后执行一遍去重。
		rows, err := pool.Query(ctx, `
SELECT t.id, t.cat, t.genre, t.title, t.episodes,
       (EXISTS (SELECT 1 FROM title_sources ts JOIN sources s ON s.id = ts.source_id WHERE ts.title_id = t.id AND s.adult)
        AND NOT EXISTS (SELECT 1 FROM title_sources ts JOIN sources s ON s.id = ts.source_id WHERE ts.title_id = t.id AND NOT s.adult)) AS only_adult,
       (t.cat <> split_part(t.merge_key, '|', 2)) AS key_mismatch
FROM titles t
WHERE t.cat = 'other'
   OR t.cat <> split_part(t.merge_key, '|', 2)
   OR (t.cat = 'tv' AND t.genre ~ '(爽|漫剧|AI漫|反转|逆袭|霸总|战神|赘婿)')
   OR (t.cat <> 'adult' AND EXISTS (SELECT 1 FROM title_sources ts JOIN sources s ON s.id = ts.source_id WHERE ts.title_id = t.id AND s.adult))`)
		if err != nil {
			log.Fatal(err)
		}
		type job struct {
			id  int64
			cat string
		}
		var jobs []job
		for rows.Next() {
			var id int64
			var cat, genre, title string
			var eps int
			var onlyAdult, keyMismatch bool
			if rows.Scan(&id, &cat, &genre, &title, &eps, &onlyAdult, &keyMismatch) != nil {
				continue
			}
			target := cat
			switch {
			case onlyAdult || norm.IsAdultType(genre):
				target = norm.CatAdult
			case cat == norm.CatOther:
				nc, _ := norm.Category(genre, title)
				if nc != norm.CatOther {
					target = nc
				} else if eps >= 2 {
					target = norm.CatTV
				} else {
					target = norm.CatMovie
				}
			case cat == norm.CatTV:
				if nc, _ := norm.Category(genre, title); nc == norm.CatShort {
					target = norm.CatShort
				}
			}
			if target != cat || keyMismatch {
				jobs = append(jobs, job{id, target})
			}
		}
		rows.Close()
		moved, merged := 0, 0
		for _, j := range jobs {
			m, err := store.Recat(ctx, j.id, j.cat)
			if err != nil {
				log.Printf("改大类 %d：%v", j.id, err)
				continue
			}
			if m {
				merged++
			} else {
				moved++
			}
		}
		fmt.Printf("改大类：%d 部改好，%d 部是重复的已合并\n", moved, merged)
		renormed, dmerged, err := store.Dedup(ctx)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("去重：重算片名 %d 部，合并重复 %d 部\n", renormed, dmerged)
	case "dedup":
		renormed, dmerged, err := store.Dedup(ctx)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("去重：重算片名 %d 部，合并重复 %d 部\n", renormed, dmerged)
	case "regenre":
		// 按新规则统一已入库影片的小类型名
		rows, err := pool.Query(ctx, `SELECT DISTINCT cat, genre FROM titles WHERE genre <> ''`)
		if err != nil {
			log.Fatal(err)
		}
		type pair struct{ cat, genre string }
		var ps []pair
		for rows.Next() {
			var p pair
			if rows.Scan(&p.cat, &p.genre) == nil {
				ps = append(ps, p)
			}
		}
		rows.Close()
		changed := int64(0)
		for _, p := range ps {
			if g := norm.CanonGenre(p.cat, p.genre); g != p.genre {
				tag, err := pool.Exec(ctx, `UPDATE titles SET genre=$3 WHERE cat=$1 AND genre=$2`, p.cat, p.genre, g)
				if err != nil {
					log.Fatal(err)
				}
				changed += tag.RowsAffected()
			}
		}
		fmt.Printf("小类型统一：改了 %d 部\n", changed)
	case "pair":
		code := fmt.Sprintf("%06d", randInt(1000000))
		if _, err := pool.Exec(ctx, `DELETE FROM pair_codes WHERE expires_at < now()`); err != nil {
			log.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO pair_codes (code, expires_at) VALUES ($1, now() + interval '10 minutes') ON CONFLICT (code) DO UPDATE SET expires_at = EXCLUDED.expires_at`, code); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("配对码：%s（10 分钟内在投影上输入，只能用一次）\n", code)
	default:
		log.Fatalf("不认识的命令 %q", os.Args[1])
	}
}

func serve(ctx context.Context, pool *pgxpool.Pool, crawler *catalog.Crawler, im *sources.Importer) {
	maxSites, _ := strconv.Atoi(env("CRAWL_MAX_SITES", "10"))
	crawler.MaxSites = maxSites
	go crawler.Run(ctx)
	go douban.Loop(ctx, pool)
	enricher := &douban.Enricher{Pool: pool, Store: crawler.Store}
	go enricher.Run(ctx)
	go dailyLoop(ctx, im, crawler)
	go liveLoop(ctx, im)

	dataDir := env("DATA_DIR", "/var/lib/projector-tv")
	api := &httpapi.Server{
		Pool: pool, Crawler: crawler, Douban: enricher, AppKey: os.Getenv("APP_KEY"),
		ReleaseDir: env("RELEASE_DIR", filepath.Join(dataDir, "releases")),
		ImgDir:     filepath.Join(dataDir, "img"),
	}
	if api.AppKey == "" {
		log.Fatal("没有配置 APP_KEY")
	}
	srv := &http.Server{
		Addr:              env("LISTEN_ADDR", ":443"),
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	cert, key := os.Getenv("TLS_CERT_FILE"), os.Getenv("TLS_KEY_FILE")
	log.Printf("启动 %s", srv.Addr)
	var err error
	if cert != "" && key != "" {
		err = srv.ListenAndServeTLS(cert, key)
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

// dailyLoop 每天定时（默认北京时间 4 点，可用 DAILY_HOUR 配置）跑一次每日扫描与刷新。
func dailyLoop(ctx context.Context, im *sources.Importer, cr *catalog.Crawler) {
	hour, err := strconv.Atoi(env("DAILY_HOUR", "4"))
	if err != nil || hour < 0 || hour > 23 {
		hour = 4
	}
	for {
		now := time.Now().In(norm.Shanghai())
		next := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, norm.Shanghai())
		if !next.After(now) {
			next = next.Add(24 * time.Hour)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
		log.Printf("每日刷新开始")
		rep := im.Daily(ctx, cr)
		log.Printf("每日刷新结束:\n%s", rep.Text())
	}
}

// liveLoop 每 4 小时刷新直播（地址带过期参数）。
func liveLoop(ctx context.Context, im *sources.Importer) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(4 * time.Hour):
		}
		if err := im.RefreshLive(ctx, nil); err != nil {
			log.Printf("直播刷新: %v", err)
		}
	}
}

func stats(ctx context.Context, pool *pgxpool.Pool) {
	rows, err := pool.Query(ctx, `SELECT cat, count(*), count(*) FILTER (WHERE poster<>''), count(*) FILTER (WHERE source_count>1) FROM titles GROUP BY cat ORDER BY count(*) DESC`)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("大类      影片数   有海报   多个源")
	var total int64
	for rows.Next() {
		var c string
		var n, p, m int64
		if rows.Scan(&c, &n, &p, &m) == nil {
			total += n
			fmt.Printf("%-6s %9d %8d %8d\n", norm.CatName(c), n, p, m)
		}
	}
	rows.Close()
	fmt.Printf("合计 %d 部\n\n", total)
	rows, err = pool.Query(ctx, `SELECT s.name, s.status, s.full_done, s.crawl_page, s.page_count, s.total, s.latency_ms,
  (SELECT count(*) FROM title_sources ts WHERE ts.source_id=s.id) FROM sources s WHERE s.status='ok' ORDER BY s.kind, s.latency_ms`)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("站点                进度              已入库   延迟")
	for rows.Next() {
		var name, st string
		var done bool
		var pg, pc, tot, lat int
		var n int64
		if rows.Scan(&name, &st, &done, &pg, &pc, &tot, &lat, &n) == nil {
			prog := "完成"
			if !done {
				prog = fmt.Sprintf("%d/%d 页", pg, pc)
			}
			fmt.Printf("%-18s %-16s %8d %5dms\n", name, prog, n, lat)
		}
	}
	rows.Close()
	var size string
	_ = pool.QueryRow(ctx, `SELECT pg_size_pretty(pg_database_size(current_database()))`).Scan(&size)
	var lc int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM live_channels`).Scan(&lc)
	fmt.Printf("\n直播频道 %d 个，数据库占用 %s\n", lc, size)
}
