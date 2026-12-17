package douban

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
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
		_, err = e.Store.SetDouban(ctx, t.id, t.doubanID, score)
		return err
	}
	did, score, err := search(ctx, t)
	if err != nil {
		return err
	}
	_, err = e.Store.SetDouban(ctx, t.id, did, score)
	return err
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
	var body struct {
		Rating *rating `json:"rating"`
	}
	if err := call(ctx, fmt.Sprintf("https://m.douban.com/rexxar/api/v2/movie/%d", id), "https://m.douban.com/", &body); err != nil {
		return 0, err
	}
	if body.Rating == nil {
		return 0, nil
	}
	return body.Rating.Value, nil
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
	var body struct {
		Banned string `json:"banned"`
		Items  []hit  `json:"items"`
	}
	u := "https://m.douban.com/rexxar/api/v2/search/movie?count=10&q=" + url.QueryEscape(t.title)
	if err := call(ctx, u, "https://m.douban.com/search/", &body); err != nil {
		return 0, 0, err
	}
	if body.Banned != "" {
		return 0, 0, fmt.Errorf("%w（%s）", errLimited, body.Banned)
	}
	id, score := match(t.normName, t.cat, t.year, body.Items)
	return id, score, nil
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
