// Package httpapi 是给投影 App 用的接口。除健康检查和配对外都要凭证，见 auth。
package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"projectortv/internal/catalog"
	"projectortv/internal/fetch"
	"projectortv/internal/norm"
)

// Server 是 HTTP 接口。
type Server struct {
	Pool       *pgxpool.Pool
	Crawler    *catalog.Crawler
	Douban     interface{ Want(id int64) } // 详情页打开时优先补豆瓣分
	AppKey     string
	ReleaseDir string
	ImgDir     string

	cacheMu    sync.Mutex
	cache      map[string]cached
	devices    map[string]time.Time
	pairWindow time.Time
	pairFails  int
}

type cached struct {
	at  time.Time
	val any
}

func (s *Server) memo(key string, ttl time.Duration, f func() (any, error)) (any, error) {
	s.cacheMu.Lock()
	if s.cache == nil {
		s.cache = map[string]cached{}
	}
	if c, ok := s.cache[key]; ok && time.Since(c.at) < ttl {
		s.cacheMu.Unlock()
		return c.val, nil
	}
	s.cacheMu.Unlock()
	v, err := f()
	if err != nil {
		return nil, err
	}
	s.cacheMu.Lock()
	s.cache[key] = cached{time.Now(), v}
	s.cacheMu.Unlock()
	return v, nil
}

// Handler 返回路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("POST /api/pair", s.pair)
	mux.HandleFunc("GET /api/home", s.auth(s.home))
	mux.HandleFunc("GET /api/cats", s.auth(s.cats))
	mux.HandleFunc("GET /api/genres", s.auth(s.genres))
	mux.HandleFunc("GET /api/titles", s.auth(s.titles))
	mux.HandleFunc("GET /api/titles/{id}", s.auth(s.detail))
	mux.HandleFunc("POST /api/titles/{id}/refresh", s.auth(s.refreshTitle))
	mux.HandleFunc("GET /api/search", s.auth(s.search))
	mux.HandleFunc("GET /api/hot", s.auth(s.hot))
	mux.HandleFunc("GET /api/history", s.auth(s.historyList))
	mux.HandleFunc("POST /api/history", s.auth(s.historySave))
	mux.HandleFunc("DELETE /api/history/{id}", s.auth(s.historyDelete))
	mux.HandleFunc("GET /api/favorites", s.auth(s.favList))
	mux.HandleFunc("PUT /api/favorites/{id}", s.auth(s.favAdd))
	mux.HandleFunc("DELETE /api/favorites/{id}", s.auth(s.favDelete))
	mux.HandleFunc("PUT /api/skip/{id}", s.auth(s.skipSave))
	mux.HandleFunc("GET /api/live", s.auth(s.live))
	mux.HandleFunc("POST /api/crash", s.auth(s.crash))
	mux.HandleFunc("GET /api/sources", s.auth(s.sourcesStatus))
	mux.HandleFunc("GET /api/report", s.auth(s.report))
	mux.HandleFunc("GET /api/app/latest", s.auth(s.appLatest))
	mux.HandleFunc("GET /api/app/apk", s.auth(s.appAPK))
	mux.HandleFunc("GET /img", s.auth(s.img))
	return logRequests(mux)
}

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		if d := time.Since(start); d > 2*time.Second {
			log.Printf("慢请求 %s %s %s", r.Method, r.URL.Path, d.Round(time.Millisecond))
		}
	})
}

// auth 接受两种凭证：服务器本机用的 APP_KEY（X-App-Key），或投影配对后拿到的设备令牌
// （X-Device-Token；图片和安装包地址里用 ?t=）。
func (s *Server) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if k := r.Header.Get("X-App-Key"); k != "" && s.AppKey != "" && subtle.ConstantTimeCompare([]byte(k), []byte(s.AppKey)) == 1 {
			h(w, r)
			return
		}
		t := r.Header.Get("X-Device-Token")
		if t == "" {
			t = r.URL.Query().Get("t")
		}
		if t != "" && s.deviceOK(r.Context(), t) {
			h(w, r)
			return
		}
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func (s *Server) deviceOK(ctx context.Context, token string) bool {
	hash := hashToken(token)
	s.cacheMu.Lock()
	if s.devices == nil {
		s.devices = map[string]time.Time{}
	}
	at, ok := s.devices[hash]
	s.cacheMu.Unlock()
	if ok && time.Since(at) < 10*time.Minute {
		return true
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE devices SET last_seen=now() WHERE token_hash=$1`, hash)
	if err != nil || tag.RowsAffected() == 0 {
		return false
	}
	s.cacheMu.Lock()
	s.devices[hash] = time.Now()
	s.cacheMu.Unlock()
	return true
}

// pair 用一次性配对码换设备令牌。配对码由服务器上的 tv.sh pair 生成，10 分钟有效。
func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	s.cacheMu.Lock()
	if time.Since(s.pairWindow) > time.Minute {
		s.pairWindow, s.pairFails = time.Now(), 0
	}
	tooMany := s.pairFails >= 10
	s.cacheMu.Unlock()
	if tooMany {
		http.Error(w, "尝试次数太多，请一分钟后再试", http.StatusTooManyRequests)
		return
	}
	var in struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	tag, err := s.Pool.Exec(r.Context(), `DELETE FROM pair_codes WHERE code=$1 AND expires_at > now()`, strings.TrimSpace(in.Code))
	if err != nil || tag.RowsAffected() == 0 {
		s.cacheMu.Lock()
		s.pairFails++
		s.cacheMu.Unlock()
		http.Error(w, "配对码不对或已过期", http.StatusForbidden)
		return
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		fail(w, err)
		return
	}
	token := hex.EncodeToString(buf)
	name := strings.TrimSpace(in.Name)
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
	}
	if _, err := s.Pool.Exec(r.Context(), `INSERT INTO devices (token_hash, name) VALUES ($1,$2)`, hashToken(token), name); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"token": token})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	log.Printf("接口出错: %v", err)
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// allowAdult 返回当前请求是否打开了 18 禁开关（默认关）。
func allowAdult(r *http.Request) bool {
	return r.Header.Get("X-Adult") == "1" || r.URL.Query().Get("adult") == "1"
}

func adultFilter(adult bool) string {
	if adult {
		return ""
	}
	return " AND t.cat <> 'adult'"
}

// ---------- 卡片 ----------

// Progress 是观看进度。
type Progress struct {
	Ep     int    `json:"ep"`
	EpName string `json:"epName"`
	Pos    int64  `json:"pos"`
	Dur    int64  `json:"dur"`
}

// Card 是海报墙上的一张卡片。
type Card struct {
	ID       int64     `json:"id"`
	Title    string    `json:"title"`
	Year     int       `json:"year"`
	Cat      string    `json:"cat"`
	Genre    string    `json:"genre"`
	Area     string    `json:"area"`
	Poster   string    `json:"poster"`
	Score    float64   `json:"score"`
	Remarks  string    `json:"remarks"`
	Desc     string    `json:"desc"`
	Progress *Progress `json:"progress,omitempty"`
	Updated  bool      `json:"updated,omitempty"`
}

const cardCols = `t.id, t.title, t.year, t.cat, t.genre, t.area, t.poster, t.score, t.remarks, left(t.description, 90)`

func scanCards(rows pgx.Rows, extra func(c *Card) []any) ([]Card, error) {
	defer rows.Close()
	out := []Card{}
	for rows.Next() {
		var c Card
		var score float32
		dest := []any{&c.ID, &c.Title, &c.Year, &c.Cat, &c.Genre, &c.Area, &c.Poster, &score, &c.Remarks, &c.Desc}
		if extra != nil {
			dest = append(dest, extra(&c)...)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		c.Score = float64(int(score*10+0.5)) / 10
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Server) cards(ctx context.Context, q string, args ...any) ([]Card, error) {
	rows, err := s.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return scanCards(rows, nil)
}

// ---------- 首页 / 分类 ----------

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	var n int64
	_ = s.Pool.QueryRow(r.Context(), `SELECT count(*) FROM titles`).Scan(&n)
	writeJSON(w, map[string]any{"ok": true, "titles": n})
}

// Row 是首页的一行。
type Row struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Items []Card `json:"items"`
}

func (s *Server) continueRow(ctx context.Context, adult bool) ([]Card, error) {
	// 追剧有新集的排最前，然后是最近看过的
	rows, err := s.Pool.Query(ctx, `
SELECT `+cardCols+`, coalesce(h.ep_index,-1), coalesce(h.ep_name,''), coalesce(h.position_ms,0), coalesce(h.duration_ms,0),
       (f.title_id IS NOT NULL AND t.episodes > f.seen_episodes) AS upd
FROM titles t
LEFT JOIN history h ON h.title_id = t.id
LEFT JOIN favorites f ON f.title_id = t.id
WHERE (h.title_id IS NOT NULL OR (f.title_id IS NOT NULL AND t.episodes > f.seen_episodes))`+adultFilter(adult)+`
ORDER BY upd DESC, coalesce(h.updated_at, f.created_at) DESC
LIMIT 30`)
	if err != nil {
		return nil, err
	}
	return scanCards(rows, func(c *Card) []any {
		c.Progress = &Progress{}
		return []any{&c.Progress.Ep, &c.Progress.EpName, &c.Progress.Pos, &c.Progress.Dur, &c.Updated}
	})
}

func fixProgress(cs []Card) {
	for i := range cs {
		if cs[i].Progress != nil && cs[i].Progress.Ep < 0 {
			cs[i].Progress = nil
		}
	}
}

func (s *Server) hotCards(ctx context.Context, limit int, adult bool) ([]Card, error) {
	where := ""
	if !adult {
		where = " WHERE t.cat <> 'adult'"
	}
	return s.cards(ctx, `
SELECT `+cardCols+` FROM (
  SELECT DISTINCT ON (title_id) title_id, rank, kind FROM douban_hot WHERE title_id IS NOT NULL ORDER BY title_id, rank
) d JOIN titles t ON t.id = d.title_id`+where+`
ORDER BY d.rank, d.kind LIMIT $1`, limit)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	adult := allowAdult(r)
	cont, err := s.continueRow(ctx, adult)
	if err != nil {
		fail(w, err)
		return
	}
	fixProgress(cont)
	memoKey := "home:0"
	if adult {
		memoKey = "home:1"
	}
	v, err := s.memo(memoKey, 5*time.Minute, func() (any, error) {
		var rows []Row
		hot, err := s.hotCards(ctx, 30, adult)
		if err != nil {
			return nil, err
		}
		rows = append(rows, Row{"hot", "热门", hot})
		for _, c := range []struct{ cat, title string }{{norm.CatMovie, "最新电影"}, {norm.CatTV, "最新剧集"}} {
			items, err := s.cards(ctx, `SELECT `+cardCols+` FROM titles t WHERE t.cat=$1 AND t.poster<>'' ORDER BY t.updated_at DESC LIMIT 30`, c.cat)
			if err != nil {
				return nil, err
			}
			rows = append(rows, Row{c.cat, c.title, items})
		}
		return rows, nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	out := []Row{{"continue", "继续观看", cont}}
	for _, row := range v.([]Row) {
		if len(row.Items) > 0 {
			out = append(out, row)
		}
	}
	if len(cont) == 0 {
		out = out[1:]
	}
	writeJSON(w, map[string]any{"rows": out})
}

// Cat 是一个大类。
type Cat struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

func (s *Server) catList(ctx context.Context) ([]Cat, error) {
	v, err := s.memo("cats", 10*time.Minute, func() (any, error) {
		counts := map[string]int64{}
		rows, err := s.Pool.Query(ctx, `SELECT cat, count(*) FROM titles GROUP BY cat`)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var c string
			var n int64
			if rows.Scan(&c, &n) == nil {
				counts[c] = n
			}
		}
		rows.Close()
		var out []Cat
		for _, c := range norm.Cats {
			out = append(out, Cat{c.Code, c.Name, counts[c.Code]})
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return v.([]Cat), nil
}

func (s *Server) cats(w http.ResponseWriter, r *http.Request) {
	c, err := s.catList(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if !allowAdult(r) {
		filtered := make([]Cat, 0, len(c))
		for _, item := range c {
			if item.Code != norm.CatAdult {
				filtered = append(filtered, item)
			}
		}
		c = filtered
	}
	var lc int64
	_ = s.Pool.QueryRow(r.Context(), `SELECT count(*) FROM live_channels`).Scan(&lc)
	writeJSON(w, map[string]any{"cats": c, "liveChannels": lc})
}

// 海报墙的筛选和排序（和 schema.sql 里 titles_rated* / titles_unrated* 索引一致，改这里要一起改）：
// rated=1 只看有评分的，分数从高到低；rated=0 只看没评分的，有海报的在前、再按更新时间；
// 不带 rated（0.2.0 的老版本）：有评分的在前，没评分的在后。
func wallQuery(rated string) (filter, order string) {
	switch rated {
	case "1":
		return " AND t.score > 0", " ORDER BY t.score DESC, t.updated_at DESC"
	case "0":
		return " AND t.score = 0", " ORDER BY (t.poster = ''), t.updated_at DESC"
	}
	return "", " ORDER BY (t.score = 0), t.score DESC, (t.poster = ''), t.updated_at DESC"
}

func (s *Server) genres(w http.ResponseWriter, r *http.Request) {
	cat := r.URL.Query().Get("cat")
	if cat == norm.CatAdult && !allowAdult(r) {
		writeJSON(w, map[string]any{"genres": []string{}})
		return
	}
	v, err := s.memo("genres:"+cat, 10*time.Minute, func() (any, error) {
		rows, err := s.Pool.Query(r.Context(), `SELECT genre FROM titles WHERE cat=$1 AND genre<>'' GROUP BY genre HAVING count(*) >= 20 ORDER BY count(*) DESC LIMIT 14`, cat)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []string{}
		for rows.Next() {
			var g string
			if rows.Scan(&g) == nil {
				out = append(out, g)
			}
		}
		return out, nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"genres": v})
}

func intParam(r *http.Request, k string, def, lo, hi int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(k))
	if err != nil {
		return def
	}
	return max(lo, min(hi, n))
}

func (s *Server) titles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cat, genre := q.Get("cat"), q.Get("genre")
	page := intParam(r, "page", 1, 1, 10000)
	size := intParam(r, "size", 36, 6, 120)
	if cat == norm.CatAdult && !allowAdult(r) {
		writeJSON(w, map[string]any{"items": []Card{}, "page": page, "more": false})
		return
	}
	var items []Card
	var err error
	off := (page - 1) * size
	filter, order := wallQuery(q.Get("rated"))
	if genre == "" {
		items, err = s.cards(r.Context(), `SELECT `+cardCols+` FROM titles t WHERE t.cat=$1`+filter+order+` LIMIT $2 OFFSET $3`, cat, size+1, off)
	} else {
		items, err = s.cards(r.Context(), `SELECT `+cardCols+` FROM titles t WHERE t.cat=$1 AND t.genre=$2`+filter+order+` LIMIT $3 OFFSET $4`, cat, genre, size+1, off)
	}
	if err != nil {
		fail(w, err)
		return
	}
	more := len(items) > size
	if more {
		items = items[:size]
	}
	writeJSON(w, map[string]any{"items": items, "page": page, "more": more})
}

// ---------- 详情 ----------

// SourceOut 是详情里的一条播放源。
type SourceOut struct {
	SID      int             `json:"sid"`
	Name     string          `json:"name"`
	Latency  int             `json:"latency"`
	Remarks  string          `json:"remarks"`
	Episodes int             `json:"episodes"`
	Groups   json.RawMessage `json:"groups"`
}

// Season 是同一系列里的一季（一部）。
type Season struct {
	ID      int64  `json:"id"`
	Label   string `json:"label"`
	Title   string `json:"title"`
	Poster  string `json:"poster"`
	Current bool   `json:"current,omitempty"`
}

type seasonCand struct {
	id            int64
	title, poster string
	year          int
}

// seasons 找出和这部片同一系列的各季/各部（纸牌屋 第1~6季、奔跑吧 2023~2025、鬼灭之刃各篇、
// 唐人街探案 1~3、指环王/哈利波特/哪吒等命名电影系列），按编号或上映年份排；不成系列返回空。
func (s *Server) seasons(ctx context.Context, id int64, title, cat, poster string, year int) []Season {
	cur := norm.ParseSeries(title, cat)
	key := norm.Title(cur.Base)
	if len([]rune(key)) < 2 {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, title, poster, year FROM titles
WHERE cat=$1 AND id<>$2 AND norm LIKE $3 || '%' ORDER BY source_count DESC LIMIT 300`, cat, id, key)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var cands []seasonCand
	for rows.Next() {
		var c seasonCand
		if rows.Scan(&c.id, &c.title, &c.poster, &c.year) == nil {
			cands = append(cands, c)
		}
	}
	return buildSeasons(id, title, cat, poster, year, cands)
}

func buildSeasons(curID int64, curTitle, cat, curPoster string, curYear int, rawCands []seasonCand) []Season {
	curS := norm.ParseSeries(curTitle, cat)
	key := norm.Title(curS.Base)
	if len([]rune(key)) < 2 {
		return nil
	}
	type item struct {
		c seasonCand
		s norm.Series
	}
	all := []item{{seasonCand{curID, curTitle, curPoster, curYear}, curS}}
	hasNumbered := curS.Order > 0 && !curS.IsYear
	for _, c := range rawCands {
		ps := norm.ParseSeries(c.title, cat)
		if norm.Title(ps.Base) != key {
			continue
		}
		if ps.Order > 0 && !ps.IsYear {
			hasNumbered = true
		}
		all = append(all, item{c, ps})
	}
	// 按不同形态去重：同编号（庆余年2 / 庆余年第二季）留一条；命名副标题（指环王各部）各自保留
	dedup := make(map[string]item, len(all))
	var list []item
	for _, it := range all {
		var dk string
		switch {
		case it.s.IsYear:
			dk = "y:" + strconv.Itoa(it.s.Order)
		case it.s.Order > 0:
			dk = "n:" + strconv.Itoa(it.s.Order)
		case it.s.Sub != "":
			dk = "s:" + norm.Title(it.s.Sub)
		case hasNumbered:
			// 系列里有明确第2/3季（部）时，裸片名就是第1季（部）
			it.s.Order = 1
			dk = "n:1"
		default:
			dk = "base"
		}
		if _, exists := dedup[dk]; !exists {
			dedup[dk] = it
			list = append(list, it)
		}
	}
	if len(list) < 2 {
		return nil
	}
	// 排序：同为编号按编号排；同为年份按年份排；命名/混合系列优先按上映年份排，无年份按编号和片名排
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.s.IsYear && b.s.IsYear && a.s.Order != b.s.Order {
			return a.s.Order < b.s.Order
		}
		if !a.s.IsYear && !b.s.IsYear && a.s.Order > 0 && b.s.Order > 0 && a.s.Order != b.s.Order {
			return a.s.Order < b.s.Order
		}
		if a.c.year > 0 && b.c.year > 0 && a.c.year != b.c.year {
			return a.c.year < b.c.year
		}
		if (a.c.year > 0) != (b.c.year > 0) {
			return a.c.year > 0
		}
		aBase := a.s.Sub == "" && a.s.Order <= 1
		bBase := b.s.Sub == "" && b.s.Order <= 1
		if aBase != bBase {
			return aBase
		}
		if a.s.Order != b.s.Order {
			return a.s.Order < b.s.Order
		}
		return a.c.title < b.c.title
	})
	// 系列特别长（如柯南剧场版）时围绕当前影片最多保留 30 部
	if len(list) > 30 {
		curIdx := 0
		for i, it := range list {
			if it.c.id == curID {
				curIdx = i
				break
			}
		}
		start := max(0, curIdx-15)
		if start+30 > len(list) {
			start = len(list) - 30
		}
		list = list[start : start+30]
	}
	unit := "季"
	if cat == norm.CatMovie {
		unit = "部"
	}
	out := make([]Season, 0, len(list))
	for _, it := range list {
		out = append(out, Season{
			ID:      it.c.id,
			Label:   seasonLabel(it.s, it.c.title, unit),
			Title:   it.c.title,
			Poster:  it.c.poster,
			Current: it.c.id == curID,
		})
	}
	return out
}

func seasonLabel(s norm.Series, title, unit string) string {
	sub := shortSub(s.Sub, 7)
	switch {
	case s.IsYear:
		return strconv.Itoa(s.Order) + "季"
	case s.Order > 0 && sub != "":
		return strconv.Itoa(s.Order) + " " + sub
	case s.Order > 0:
		return "第" + strconv.Itoa(s.Order) + unit
	case sub != "":
		return sub
	default:
		if unit == "部" {
			return shortSub(s.Base, 7)
		}
		return "第1" + unit
	}
}

func shortSub(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "…"
}

// crash 收 App 闪退时记下的错误（下次打开时发上来），写进日志和 crashes 表，方便查原因。
func (s *Server) crash(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version string `json:"version"`
		Text    string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&in); err != nil || in.Text == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if len(in.Text) > 60000 {
		in.Text = in.Text[:60000]
	}
	log.Printf("App 闪退（%s）：%s", in.Version, strings.SplitN(in.Text, "\n", 2)[0])
	_, _ = s.Pool.Exec(r.Context(), `INSERT INTO crashes (version, body) VALUES ($1, $2)`, in.Version, in.Text)
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) detail(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	var d struct {
		Card
		Lang     string      `json:"lang"`
		Director string      `json:"director"`
		Actors   string      `json:"actors"`
		Episodes int         `json:"episodes"`
		Sources  []SourceOut `json:"sources"`
		Favorite bool        `json:"favorite"`
		Seasons  []Season    `json:"seasons,omitempty"`
		Skip     struct {
			Intro int `json:"intro"`
			Outro int `json:"outro"`
		} `json:"skip"`
	}
	var score float32
	err := s.Pool.QueryRow(ctx, `SELECT t.id, t.title, t.year, t.cat, t.genre, t.area, t.poster, t.score, t.remarks, t.description,
  t.lang, t.director, t.actors, t.episodes,
  (SELECT count(*) > 0 FROM favorites f WHERE f.title_id = t.id),
  coalesce((SELECT intro_s FROM skips k WHERE k.title_id = t.id), 0), coalesce((SELECT outro_s FROM skips k WHERE k.title_id = t.id), 0)
FROM titles t WHERE t.id=$1`, id).Scan(&d.ID, &d.Title, &d.Year, &d.Cat, &d.Genre, &d.Area, &d.Poster, &score, &d.Remarks, &d.Desc,
		&d.Lang, &d.Director, &d.Actors, &d.Episodes, &d.Favorite, &d.Skip.Intro, &d.Skip.Outro)
	if errors.Is(err, pgx.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	if d.Cat == norm.CatAdult && !allowAdult(r) {
		http.NotFound(w, r)
		return
	}
	d.Score = float64(int(score*10+0.5)) / 10
	d.Seasons = s.seasons(ctx, id, d.Title, d.Cat, d.Poster, d.Year)
	if d.Score == 0 && d.Cat != norm.CatAdult && s.Douban != nil {
		s.Douban.Want(id)
	}
	var p Progress
	if err := s.Pool.QueryRow(ctx, `SELECT ep_index, ep_name, position_ms, duration_ms FROM history WHERE title_id=$1`, id).Scan(&p.Ep, &p.EpName, &p.Pos, &p.Dur); err == nil {
		d.Progress = &p
	}
	// 线路排序：集数多的在前（更新快），同集数按速度
	rows, err := s.Pool.Query(ctx, `SELECT s.id, s.name, s.latency_ms, ts.remarks, ts.episodes, ts.play
FROM title_sources ts JOIN sources s ON s.id = ts.source_id
WHERE ts.title_id=$1 AND s.enabled AND s.status='ok'
ORDER BY ts.episodes DESC, (s.kind='txt'), CASE WHEN s.latency_ms > 0 THEN s.latency_ms ELSE 99999 END`, id)
	if err != nil {
		fail(w, err)
		return
	}
	d.Sources = []SourceOut{}
	for rows.Next() {
		var so SourceOut
		var play string
		if rows.Scan(&so.SID, &so.Name, &so.Latency, &so.Remarks, &so.Episodes, &play) == nil {
			so.Groups = json.RawMessage(play)
			d.Sources = append(d.Sources, so)
		}
	}
	rows.Close()
	if d.Favorite {
		_, _ = s.Pool.Exec(ctx, `UPDATE favorites SET seen_episodes=$2 WHERE title_id=$1`, id, d.Episodes)
	}
	writeJSON(w, d)
}

func (s *Server) refreshTitle(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok || s.Crawler == nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	n, err := s.Crawler.RefreshTitle(ctx, id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"updated": n})
}

// ---------- 搜索 / 热门 ----------

func isASCIIWord(q string) bool {
	for _, r := range q {
		if r > unicode.MaxASCII || !(unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return false
		}
	}
	return q != ""
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, map[string]any{"items": []Card{}})
		return
	}
	var items []Card
	var err error
	af := adultFilter(allowAdult(r))
	if isASCIIWord(q) {
		lq := strings.ToLower(q)
		items, err = s.cards(r.Context(), `SELECT `+cardCols+` FROM titles t
WHERE (t.initials LIKE $1 || '%' OR t.pinyin LIKE $1 || '%' OR (length($1) >= 3 AND t.norm LIKE '%' || $1 || '%'))`+af+`
ORDER BY (t.initials = $1 OR t.pinyin = $1) DESC, length(t.initials), t.source_count DESC, t.updated_at DESC LIMIT 60`, lq)
	} else {
		n := norm.Title(q)
		items, err = s.cards(r.Context(), `SELECT `+cardCols+` FROM titles t
WHERE (t.norm LIKE '%' || $1 || '%' OR t.title ILIKE '%' || $2 || '%')`+af+`
ORDER BY (t.norm = $1) DESC, (t.norm LIKE $1 || '%') DESC, t.source_count DESC, t.updated_at DESC LIMIT 60`, n, q)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"items": items})
}

func (s *Server) hot(w http.ResponseWriter, r *http.Request) {
	items, err := s.hotCards(r.Context(), 36, allowAdult(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"items": items})
}

// ---------- 记录 / 收藏 / 片头片尾 ----------

func (s *Server) historyList(w http.ResponseWriter, r *http.Request) {
	where := ""
	if !allowAdult(r) {
		where = " WHERE t.cat <> 'adult'"
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT `+cardCols+`, h.ep_index, h.ep_name, h.position_ms, h.duration_ms
FROM history h JOIN titles t ON t.id = h.title_id`+where+` ORDER BY h.updated_at DESC LIMIT 100`)
	if err != nil {
		fail(w, err)
		return
	}
	items, err := scanCards(rows, func(c *Card) []any {
		c.Progress = &Progress{}
		return []any{&c.Progress.Ep, &c.Progress.EpName, &c.Progress.Pos, &c.Progress.Dur}
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"items": items})
}

func (s *Server) historySave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID     int64  `json:"id"`
		Ep     int    `json:"ep"`
		EpName string `json:"epName"`
		Pos    int64  `json:"pos"`
		Dur    int64  `json:"dur"`
		SID    int    `json:"sid"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil || in.ID <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	_, err := s.Pool.Exec(r.Context(), `INSERT INTO history (title_id, ep_index, ep_name, position_ms, duration_ms, source_id, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,now())
ON CONFLICT (title_id) DO UPDATE SET ep_index=EXCLUDED.ep_index, ep_name=EXCLUDED.ep_name, position_ms=EXCLUDED.position_ms,
  duration_ms=EXCLUDED.duration_ms, source_id=EXCLUDED.source_id, updated_at=now()`, in.ID, in.Ep, in.EpName, in.Pos, in.Dur, in.SID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) historyDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM history WHERE title_id=$1`, id)
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) favList(w http.ResponseWriter, r *http.Request) {
	where := ""
	if !allowAdult(r) {
		where = " WHERE t.cat <> 'adult'"
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT `+cardCols+`, t.episodes > f.seen_episodes FROM favorites f JOIN titles t ON t.id = f.title_id`+where+`
ORDER BY (t.episodes > f.seen_episodes) DESC, f.created_at DESC`)
	if err != nil {
		fail(w, err)
		return
	}
	items, err := scanCards(rows, func(c *Card) []any { return []any{&c.Updated} })
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"items": items})
}

func (s *Server) favAdd(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	_, err := s.Pool.Exec(r.Context(), `INSERT INTO favorites (title_id, seen_episodes) SELECT id, episodes FROM titles WHERE id=$1 ON CONFLICT DO NOTHING`, id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) favDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM favorites WHERE title_id=$1`, id)
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) skipSave(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	var in struct {
		Intro int `json:"intro"`
		Outro int `json:"outro"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	_, err := s.Pool.Exec(r.Context(), `INSERT INTO skips (title_id, intro_s, outro_s) VALUES ($1,$2,$3)
ON CONFLICT (title_id) DO UPDATE SET intro_s=EXCLUDED.intro_s, outro_s=EXCLUDED.outro_s`, id, max(0, in.Intro), max(0, in.Outro))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- 直播 / 状态 ----------

func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT id, grp, name, logo, urls FROM live_channels ORDER BY sort`)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	type ch struct {
		ID   int             `json:"id"`
		Name string          `json:"name"`
		Logo string          `json:"logo"`
		URLs json.RawMessage `json:"urls"`
	}
	type group struct {
		Name     string `json:"name"`
		Channels []ch   `json:"channels"`
	}
	var groups []*group
	idx := map[string]*group{}
	for rows.Next() {
		var c ch
		var g, urls string
		if rows.Scan(&c.ID, &g, &c.Name, &c.Logo, &urls) != nil {
			continue
		}
		c.URLs = json.RawMessage(urls)
		gr, ok := idx[g]
		if !ok {
			gr = &group{Name: g}
			idx[g] = gr
			groups = append(groups, gr)
		}
		gr.Channels = append(gr.Channels, c)
	}
	writeJSON(w, map[string]any{"groups": groups})
}

func (s *Server) sourcesStatus(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT s.name, s.kind, s.status, s.note, s.latency_ms, s.full_done, s.crawl_page, s.page_count,
  (SELECT count(*) FROM title_sources ts WHERE ts.source_id = s.id)
FROM sources s ORDER BY (s.status='ok') DESC, s.kind, s.latency_ms`)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	type src struct {
		Name     string `json:"name"`
		Kind     string `json:"kind"`
		Status   string `json:"status"`
		Note     string `json:"note"`
		Latency  int    `json:"latency"`
		FullDone bool   `json:"fullDone"`
		Page     int    `json:"page"`
		Pages    int    `json:"pages"`
		Count    int64  `json:"count"`
	}
	out := []src{}
	for rows.Next() {
		var x src
		if rows.Scan(&x.Name, &x.Kind, &x.Status, &x.Note, &x.Latency, &x.FullDone, &x.Page, &x.Pages, &x.Count) == nil {
			out = append(out, x)
		}
	}
	writeJSON(w, map[string]any{"sources": out})
}

func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	var body string
	err := s.Pool.QueryRow(r.Context(), `SELECT body FROM reports ORDER BY id DESC LIMIT 1`).Scan(&body)
	if err != nil {
		writeJSON(w, map[string]any{"text": ""})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(body))
}

// ---------- 安装包 ----------

func (s *Server) appLatest(w http.ResponseWriter, r *http.Request) {
	b, err := os.ReadFile(filepath.Join(s.ReleaseDir, "latest.json"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(b)
}

func (s *Server) appAPK(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	http.ServeFile(w, r, filepath.Join(s.ReleaseDir, "app.apk"))
}

// ---------- 海报兜底代理 ----------

func (s *Server) img(w http.ResponseWriter, r *http.Request) {
	u := r.URL.Query().Get("u")
	pu, err := url.Parse(u)
	if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" {
		http.Error(w, "bad url", http.StatusBadRequest)
		return
	}
	h := sha1.Sum([]byte(u))
	name := hex.EncodeToString(h[:])
	path := filepath.Join(s.ImgDir, name[:2], name)
	if b, err := os.ReadFile(path); err == nil {
		w.Header().Set("Cache-Control", "public, max-age=2592000")
		w.Header().Set("Content-Type", http.DetectContentType(b))
		_, _ = w.Write(b)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("User-Agent", fetch.UABrowser)
	req.Header.Set("Referer", pu.Scheme+"://"+pu.Host+"/")
	resp, err := fetch.Client.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		http.Error(w, resp.Status, http.StatusBadGateway)
		return
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 3<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	ct := http.DetectContentType(b)
	if !strings.HasPrefix(ct, "image/") {
		http.Error(w, "not image", http.StatusBadGateway)
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
		_ = os.WriteFile(path, b, 0o644)
	}
	w.Header().Set("Cache-Control", "public, max-age=2592000")
	w.Header().Set("Content-Type", ct)
	_, _ = w.Write(b)
}
