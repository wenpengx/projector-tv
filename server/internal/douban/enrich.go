package douban

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"projectortv/internal/catalog"
	"projectortv/internal/fetch"
	"projectortv/internal/norm"
)

// Enricher 给片库补豆瓣评分（和豆瓣 ID）：后台按"最近更新的先查"慢慢查，
// 详情页打开时把那部片插到最前面。每次请求间隔几秒，被限流就歇半小时。
type Enricher struct {
	Pool     *pgxpool.Pool
	Store    *catalog.Store
	Interval time.Duration

	once   sync.Once
	urgent chan int64
	mu     sync.Mutex
	asked  map[int64]time.Time
}

var errLimited = errors.New("豆瓣限流")

func (e *Enricher) init() {
	e.once.Do(func() {
		e.urgent = make(chan int64, 64)
		e.asked = map[int64]time.Time{}
		if e.Interval <= 0 {
			e.Interval = 8 * time.Second // 快了豆瓣会限流（2.5 秒一次，十几次就 403）
		}
	})
}

// Want 让某部片尽快查一次（详情页调用，不阻塞）。
func (e *Enricher) Want(id int64) {
	e.init()
	e.mu.Lock()
	if t, ok := e.asked[id]; ok && time.Since(t) < 6*time.Hour {
		e.mu.Unlock()
		return
	}
	e.asked[id] = time.Now()
	if len(e.asked) > 5000 {
		e.asked = map[int64]time.Time{}
	}
	e.mu.Unlock()
	select {
	case e.urgent <- id:
	default:
	}
}

type todo struct {
	id       int64
	title    string
	normName string
	cat      string
	year     int
	doubanID int64
}

const todoCols = `id, title, norm, cat, year, douban_id`

func scanTodo(row interface{ Scan(...any) error }) (todo, error) {
	var t todo
	err := row.Scan(&t.id, &t.title, &t.normName, &t.cat, &t.year, &t.doubanID)
	return t, err
}

// Run 一直跑到 ctx 结束。
func (e *Enricher) Run(ctx context.Context) {
	e.init()
	lastRecheck := time.Time{}
	fails := 0 // 连续出错次数：连着错说明是豆瓣那边整体有问题，别把片子都标成"查过"
	for ctx.Err() == nil {
		if time.Since(lastRecheck) > 24*time.Hour {
			lastRecheck = time.Now()
			// 新片刚上时豆瓣常常还没有分，过一阵再查（跳过 18+ 分类）
			_, _ = e.Pool.Exec(ctx, `UPDATE titles SET douban_checked_at=NULL
WHERE douban_checked_at < now() - interval '15 days' AND score = 0 AND cat <> 'adult' AND year >= extract(year from now())::int - 1`)
		}
		var t todo
		var err error
		select {
		case id := <-e.urgent:
			if t, err = scanTodo(e.Pool.QueryRow(ctx, `SELECT `+todoCols+` FROM titles WHERE id=$1 AND cat <> 'adult' AND (douban_checked_at IS NULL OR score = 0)`, id)); err != nil {
				continue // 已经有分了
			}
		default:
			if t, err = scanTodo(e.Pool.QueryRow(ctx, `SELECT `+todoCols+` FROM titles WHERE douban_checked_at IS NULL AND cat <> 'adult' ORDER BY updated_at DESC LIMIT 1`)); err != nil {
				// 全查完了：等一会儿，有急的先处理
				select {
				case <-ctx.Done():
					return
				case id := <-e.urgent:
					e.urgent <- id
				case <-time.After(10 * time.Minute):
				}
				continue
			}
		}
		if err := e.one(ctx, t); errors.Is(err, errLimited) {
			log.Printf("豆瓣补分：%v，歇 30 分钟", err)
			sleep(ctx, 30*time.Minute)
			continue
		} else if err != nil && ctx.Err() == nil {
			fails++
			log.Printf("豆瓣补分 %s：%v", t.title, err)
			if fails >= 3 {
				log.Printf("豆瓣补分连续出错 %d 次，歇 30 分钟", fails)
				sleep(ctx, 30*time.Minute)
				continue
			}
			// 偶尔一条出错：标记为查过，免得卡在同一条上；15 天后会再查
			_, _ = e.Store.SetDouban(ctx, t.id, 0, 0)
		} else {
			fails = 0
		}
		sleep(ctx, e.Interval+time.Duration(rand.Int63n(int64(e.Interval/2))))
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (e *Enricher) one(ctx context.Context, t todo) error {
	if t.doubanID > 0 {
		score, err := subjectScore(ctx, t.doubanID)
		if err != nil {
			return err
		}
		if score == 0 {
			score = fallbackScore(ctx, t)
		}
		_, err = e.Store.SetDouban(ctx, t.id, t.doubanID, score)
		return err
	}
	did, score, err := search(ctx, t)
	if err != nil {
		// 豆瓣被限流时先不跳过，等冷却；非限流错误也尝试备用平台
		if errors.Is(err, errLimited) {
			return err
		}
		if fb := fallbackScore(ctx, t); fb > 0 {
			_, err = e.Store.SetDouban(ctx, t.id, 0, fb)
			return err
		}
		return err
	}
	if score == 0 {
		score = fallbackScore(ctx, t)
	}
	_, err = e.Store.SetDouban(ctx, t.id, did, score)
	return err
}

// fallbackScore 在豆瓣查不到或暂无评分时，按顺序从其他平台找评分：
// 猫眼（院线/国产影视）→ Bangumi（动漫/日韩亚洲剧影）→ TVMaze（欧美剧集）。
func fallbackScore(ctx context.Context, t todo) float64 {
	if t.cat == norm.CatAnime {
		if s := searchBangumi(ctx, t); s > 0 {
			return s
		}
		if s := searchMaoyan(ctx, t); s > 0 {
			return s
		}
		return searchTVMaze(ctx, t)
	}
	if s := searchMaoyan(ctx, t); s > 0 {
		return s
	}
	if s := searchBangumi(ctx, t); s > 0 {
		return s
	}
	if t.cat == norm.CatTV || t.cat == norm.CatDoc || t.cat == norm.CatVariety {
		return searchTVMaze(ctx, t)
	}
	return 0
}

func matchSimple(normName string, year int, name, dateStr string, score float64) bool {
	if score <= 0 || score >= 10 {
		return false
	}
	if norm.Title(name) != normName {
		return false
	}
	if year == 0 {
		return true
	}
	y := norm.Year(dateStr)
	return y == 0 || abs(y-year) <= 1
}

// searchMaoyan 从猫眼查评分（无需密钥）。
func searchMaoyan(ctx context.Context, t todo) float64 {
	var body struct {
		Movies struct {
			List []struct {
				NM string  `json:"nm"`
				RT string  `json:"rt"`
				SC float64 `json:"sc"`
			} `json:"list"`
		} `json:"movies"`
	}
	u := "https://m.maoyan.com/apollo/ajax/search?kw=" + url.QueryEscape(t.title) + "&cityId=1&stype=-1"
	if err := call(ctx, u, "https://m.maoyan.com/", &body); err != nil {
		return 0
	}
	for _, it := range body.Movies.List {
		if matchSimple(t.normName, t.year, it.NM, it.RT, it.SC) {
			return it.SC
		}
	}
	return 0
}

// searchBangumi 从 Bangumi 番组计划查评分（动漫、日剧、电影覆盖很好，无需密钥）。
func searchBangumi(ctx context.Context, t todo) float64 {
	payload, _ := json.Marshal(map[string]any{"keyword": t.title})
	cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, "https://api.bgm.tv/v0/search/subjects?limit=5", bytes.NewReader(payload))
	if err != nil {
		return 0
	}
	req.Header.Set("User-Agent", "projector-tv/0.5 (https://github.com/wenpengx/projector-tv)")
	req.Header.Set("Content-Type", "application/json")
	resp, err := fetch.Client.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0
	}
	var body struct {
		Data []struct {
			Name   string `json:"name"`
			NameCN string `json:"name_cn"`
			Date   string `json:"date"`
			Rating struct {
				Score float64 `json:"score"`
			} `json:"rating"`
		} `json:"data"`
	}
	if json.NewDecoder(resp.Body).Decode(&body) != nil {
		return 0
	}
	for _, it := range body.Data {
		if matchSimple(t.normName, t.year, it.NameCN, it.Date, it.Rating.Score) ||
			matchSimple(t.normName, t.year, it.Name, it.Date, it.Rating.Score) {
			return it.Rating.Score
		}
	}
	return 0
}

// searchTVMaze 从 TVMaze 查剧集评分（欧美剧覆盖很好，无需密钥）。
func searchTVMaze(ctx context.Context, t todo) float64 {
	var body []struct {
		Show struct {
			Name      string `json:"name"`
			Premiered string `json:"premiered"`
			Rating    struct {
				Average float64 `json:"average"`
			} `json:"rating"`
		} `json:"show"`
	}
	u := "https://api.tvmaze.com/search/shows?q=" + url.QueryEscape(strings.TrimSpace(t.title))
	if err := call(ctx, u, "https://api.tvmaze.com/", &body); err != nil {
		return 0
	}
	for _, it := range body {
		if matchSimple(t.normName, t.year, it.Show.Name, it.Show.Premiered, it.Show.Rating.Average) {
			return it.Show.Rating.Average
		}
	}
	return 0
}

func call(ctx context.Context, u, referer string, out any) error {
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, http.MethodGet, u, nil)
	req.Header.Set("User-Agent", fetch.UABrowser)
	req.Header.Set("Referer", referer) // 和豆瓣手机网页自己发的一样
	resp, err := fetch.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusTooManyRequests, 418:
		return fmt.Errorf("%w（HTTP %d）", errLimited, resp.StatusCode)
	case http.StatusNotFound:
		return nil
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

type rating struct {
	Value float64 `json:"value"`
}

func subjectScore(ctx context.Context, id int64) (float64, error) {
	var lastErr error
	for _, h := range hosts {
		var body struct {
			Rating *rating `json:"rating"`
		}
		err := call(ctx, fmt.Sprintf("%s/rexxar/api/v2/movie/%d", h, id), "https://m.douban.com/", &body)
		if err != nil {
			lastErr = err
			continue
		}
		if body.Rating == nil {
			return 0, nil
		}
		return body.Rating.Value, nil
	}
	return 0, lastErr
}

type hit struct {
	Layout     string `json:"layout"`
	TargetType string `json:"target_type"`
	Target     struct {
		ID     string  `json:"id"`
		Title  string  `json:"title"`
		Year   string  `json:"year"`
		Rating *rating `json:"rating"`
	} `json:"target"`
}

// search 按片名搜，只认"归一化后同名 + 类型对得上 + 年份差不超过 1"的结果。
func search(ctx context.Context, t todo) (int64, float64, error) {
	var lastErr error
	for _, h := range hosts {
		var body struct {
			Banned string `json:"banned"`
			Items  []hit  `json:"items"`
		}
		u := h + "/rexxar/api/v2/search/movie?count=10&q=" + url.QueryEscape(t.title)
		if err := call(ctx, u, "https://m.douban.com/search/", &body); err != nil {
			lastErr = err
			continue
		}
		if body.Banned != "" {
			lastErr = fmt.Errorf("%w（%s）", errLimited, body.Banned)
			continue
		}
		id, score := match(t.normName, t.cat, t.year, body.Items)
		return id, score, nil
	}
	return 0, 0, lastErr
}

// match 从搜索结果里挑出同一部片；挑不出返回 0。
func match(normName, cat string, year int, items []hit) (int64, float64) {
	type cand struct {
		id    int64
		score float64
		year  int
	}
	var cs []cand
	for _, it := range items {
		if it.Layout != "" && it.Layout != "subject" {
			continue
		}
		if !typeOK(cat, it.TargetType) || norm.Title(it.Target.Title) != normName {
			continue
		}
		id, _ := strconv.ParseInt(it.Target.ID, 10, 64)
		if id == 0 {
			continue
		}
		y, _ := strconv.Atoi(it.Target.Year)
		s := 0.0
		if it.Target.Rating != nil {
			s = it.Target.Rating.Value
		}
		cs = append(cs, cand{id, s, y})
	}
	if year == 0 {
		if len(cs) == 1 {
			return cs[0].id, cs[0].score
		}
		return 0, 0
	}
	var best *cand
	for i := range cs {
		c := &cs[i]
		if c.year == 0 || abs(c.year-year) > 1 {
			continue
		}
		if best == nil || abs(c.year-year) < abs(best.year-year) {
			best = c
		}
	}
	if best == nil {
		return 0, 0
	}
	return best.id, best.score
}

func typeOK(cat, t string) bool {
	switch cat {
	case norm.CatMovie:
		return t == "movie"
	case norm.CatTV, norm.CatVariety, norm.CatShort:
		return t == "tv"
	default:
		return t == "movie" || t == "tv"
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
