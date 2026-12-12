// Package douban 拉豆瓣热门榜，只保留片库里能匹配上（能播）的。拉不到就保留旧数据，
// 一直拉不到时首页的"热门"那一行不显示。
package douban

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"projectortv/internal/fetch"
	"projectortv/internal/norm"
)

type kind struct {
	code, path, category, typ string
	cats                      []string // 片库里匹配的大类
}

var kinds = []kind{
	{"movie", "movie", "热门", "全部", []string{norm.CatMovie, norm.CatAnime, norm.CatDoc}},
	{"tv", "tv", "tv", "tv", []string{norm.CatTV, norm.CatAnime}},
	{"variety", "tv", "show", "show", []string{norm.CatVariety}},
	{"anime", "tv", "tv", "tv_animation", []string{norm.CatAnime, norm.CatTV}},
}

// 先直连豆瓣，不行再用 LunaTV 也在用的公共镜像。
var hosts = []string{"https://m.douban.com", "https://m.douban.cmliussss.net"}

type item struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Rating *struct {
		Value float64 `json:"value"`
	} `json:"rating"`
	CardSubtitle string `json:"card_subtitle"`
}

func get(ctx context.Context, k kind) ([]item, error) {
	var lastErr error
	for _, h := range hosts {
		u := fmt.Sprintf("%s/rexxar/api/v2/subject/recent_hot/%s?start=0&limit=50&category=%s&type=%s",
			h, k.path, url.QueryEscape(k.category), url.QueryEscape(k.typ))
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		req.Header.Set("User-Agent", fetch.UABrowser)
		req.Header.Set("Referer", "https://movie.douban.com/")
		resp, err := fetch.Client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		var body struct {
			Items []item `json:"items"`
		}
		err = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			lastErr = fmt.Errorf("HTTP %d %v", resp.StatusCode, err)
			continue
		}
		if len(body.Items) > 0 {
			return body.Items, nil
		}
	}
	return nil, lastErr
}

// Refresh 拉一遍全部榜单并匹配片库。
func Refresh(ctx context.Context, pool *pgxpool.Pool) error {
	var firstErr error
	for _, k := range kinds {
		items, err := get(ctx, k)
		if err != nil || len(items) == 0 {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %v", k.code, err)
			}
			continue
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			return err
		}
		_, _ = tx.Exec(ctx, `DELETE FROM douban_hot WHERE kind=$1`, k.code)
		rank := 0
		for _, it := range items {
			var did int64
			fmt.Sscan(it.ID, &did)
			rate := 0.0
			if it.Rating != nil {
				rate = it.Rating.Value
			}
			year := norm.Year(it.CardSubtitle)
			var tid int64
			// 先按豆瓣 ID，再按片名+年份，最后只按片名
			err := tx.QueryRow(ctx, `SELECT id FROM titles WHERE douban_id=$1 AND douban_id>0 ORDER BY source_count DESC LIMIT 1`, did).Scan(&tid)
			if err != nil {
				err = tx.QueryRow(ctx, `SELECT id FROM titles WHERE norm=$1 AND cat = ANY($2) AND ($3 = 0 OR year = 0 OR abs(year - $3) <= 1)
ORDER BY (year = $3) DESC, source_count DESC, updated_at DESC LIMIT 1`, norm.Title(it.Title), k.cats, year).Scan(&tid)
			}
			if err != nil {
				continue
			}
			rank++
			if _, err := tx.Exec(ctx, `INSERT INTO douban_hot (kind, rank, douban_id, title, rate, title_id) VALUES ($1,$2,$3,$4,$5,$6)`,
				k.code, rank, did, it.Title, rate, tid); err != nil {
				_ = tx.Rollback(ctx)
				return err
			}
			if rate > 0 {
				_, _ = tx.Exec(ctx, `UPDATE titles SET score=$2, douban_id = CASE WHEN douban_id=0 THEN $3 ELSE douban_id END WHERE id=$1`, tid, rate, did)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		log.Printf("豆瓣[%s]: %d 条，匹配上 %d 条", k.code, len(items), rank)
	}
	return firstErr
}

// Loop 每 6 小时刷新一次。
func Loop(ctx context.Context, pool *pgxpool.Pool) {
	for {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		if err := Refresh(cctx, pool); err != nil {
			log.Printf("豆瓣刷新: %v", err)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(6 * time.Hour):
		}
	}
}
