// Package catalog 是片库：把各站的影片合并成"一部片一条"，并负责采集。
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"projectortv/internal/cms"
	"projectortv/internal/norm"
)

// Entry 是某个站点上的一部片，入库前的统一形态。
type Entry struct {
	SourceID int
	VodID    string
	Name     string
	Cat      string
	Genre    string
	Year     int
	Area     string
	Lang     string
	Director string
	Actors   string
	Desc     string
	Poster   string
	Score    float64
	Remarks  string
	DoubanID int64
	Groups   []cms.Group
	VodTime  time.Time
}

// Episodes 是线路里最多的集数。
func (e Entry) Episodes() int {
	n := 0
	for _, g := range e.Groups {
		if len(g.Eps) > n {
			n = len(g.Eps)
		}
	}
	return n
}

// FromVod 把采集站的一条转成 Entry；没有能直接播的地址时返回 false。
func FromVod(sourceID int, v cms.Vod) (Entry, bool) {
	return FromVodSite(sourceID, false, v)
}

// FromVodSite 把采集站的一条转成 Entry；adultSite 为 true 时强制归入 adult 分类。
func FromVodSite(sourceID int, adultSite bool, v cms.Vod) (Entry, bool) {
	groups, _ := cms.ParsePlay(v.PlayFrom, v.PlayURL)
	if len(groups) == 0 {
		return Entry{}, false
	}
	cat, genre := norm.Category(v.TypeName, v.Name)
	if adultSite {
		cat = norm.CatAdult
		genre = norm.AdultGenre(v.TypeName)
	} else if cat == norm.CatOther && !isTrailer(v.TypeName) {
		// 站点没标清楚是电影还是剧的，按集数归类：多集放电视剧，单集放电影
		eps := 0
		for _, g := range groups {
			if len(g.Eps) > eps {
				eps = len(g.Eps)
			}
		}
		if eps >= 2 {
			cat = norm.CatTV
		} else {
			cat = norm.CatMovie
		}
	}
	// 很多站的 vod_score 是随机整数（大量 10/9/8 分），只信豆瓣分
	score := norm.Score(v.DoubanScore)
	if score >= 10 {
		score = 0
	}
	e := Entry{
		SourceID: sourceID, VodID: v.ID, Name: strings.TrimSpace(v.Name), Cat: cat, Genre: genre,
		Year: norm.Year(v.Year), Area: trimList(v.Area), Lang: trimList(v.Lang),
		Director: trimList(v.Director), Actors: trimList(v.Actor), Desc: norm.Clean(v.Content),
		Poster: strings.TrimSpace(v.Pic), Score: score, Remarks: strings.TrimSpace(v.Remarks),
		DoubanID: v.DoubanID, Groups: groups, VodTime: norm.Time(v.Time),
	}
	if e.Poster != "" && strings.HasPrefix(e.Poster, "//") {
		e.Poster = "https:" + e.Poster
	}
	if !strings.HasPrefix(e.Poster, "http") {
		e.Poster = ""
	}
	return e, true
}

func isTrailer(typeName string) bool {
	return strings.Contains(typeName, "预告") || strings.Contains(typeName, "花絮") || strings.Contains(typeName, "解说")
}

func trimList(s string) string {
	s = strings.TrimSpace(norm.Clean(s))
	s = strings.Trim(s, ",，/ ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return s
}

var urlDate = regexp.MustCompile(`/(20\d{2})(\d{2})(\d{2})?/(\d{2})?`)

// DateFromURL 从直链路径里猜上架日期（/20250527/ 或 /202408/22/），清单导入时用作更新时间。
func DateFromURL(u string) time.Time {
	m := urlDate.FindStringSubmatch(u)
	if m == nil {
		return time.Time{}
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d := 1
	if m[3] != "" {
		d, _ = strconv.Atoi(m[3])
	} else if m[4] != "" {
		d, _ = strconv.Atoi(m[4])
	}
	if mo < 1 || mo > 12 || d < 1 || d > 31 || y > time.Now().Year() {
		return time.Time{}
	}
	return time.Date(y, time.Month(mo), d, 12, 0, 0, 0, norm.Shanghai())
}

// Store 负责把 Entry 合并进片库。所有写入串行执行，合并规则才不会互相打架。
type Store struct {
	Pool *pgxpool.Pool
	mu   sync.Mutex
}

// MergeKey 是合并键：归一片名 + 大类 + 年份。
func MergeKey(n, cat string, year int) string {
	return n + "|" + cat + "|" + strconv.Itoa(year)
}

// Save 把一批 Entry 合并入库，返回成功条数。
func (s *Store) Save(ctx context.Context, entries []Entry) (int, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	n := 0
	for _, e := range entries {
		if err := saveOne(ctx, tx, e); err != nil {
			if errors.Is(err, errSkip) {
				continue
			}
			return n, err
		}
		n++
	}
	return n, tx.Commit(ctx)
}

var errSkip = errors.New("skip")

func findID(ctx context.Context, tx pgx.Tx, q string, args ...any) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, q, args...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func saveOne(ctx context.Context, tx pgx.Tx, e Entry) error {
	n := norm.Title(e.Name)
	if n == "" || e.VodID == "" || len(e.Groups) == 0 {
		return errSkip
	}
	if e.VodTime.IsZero() || e.VodTime.After(time.Now().Add(48*time.Hour)) {
		e.VodTime = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	key := MergeKey(n, e.Cat, e.Year)
	var id int64
	var err error
	if e.DoubanID > 0 {
		if id, err = findID(ctx, tx, `SELECT id FROM titles WHERE douban_id=$1 ORDER BY id LIMIT 1`, e.DoubanID); err != nil {
			return err
		}
	}
	if id == 0 {
		if id, err = findID(ctx, tx, `SELECT id FROM titles WHERE merge_key=$1 UNION ALL SELECT title_id FROM title_alias WHERE merge_key=$1 LIMIT 1`, key); err != nil {
			return err
		}
	}
	if id == 0 && e.Year > 0 {
		// 先前只有清单导入、不知道年份的同名片，补上年份后合并
		if id, err = findID(ctx, tx, `UPDATE titles SET merge_key=$1, year=$2 WHERE merge_key=$3 RETURNING id`, key, e.Year, MergeKey(n, e.Cat, 0)); err != nil {
			return err
		}
		// 跨年上映（如 2023 vs 2024）的同名同大类片合并到同一条，避免重复
		if id == 0 {
			if id, err = findID(ctx, tx, `SELECT id FROM titles WHERE norm=$1 AND cat=$2 AND year BETWEEN $3 - 1 AND $3 + 1
ORDER BY (year = $3) DESC, source_count DESC, updated_at DESC LIMIT 1`, n, e.Cat, e.Year); err != nil {
				return err
			}
		}
	}
	if id == 0 && e.Year == 0 {
		// 不知道年份（直链清单）：挂到同名同类里来源最多的那部
		if id, err = findID(ctx, tx, `SELECT id FROM titles WHERE norm=$1 AND cat=$2 ORDER BY source_count DESC, updated_at DESC LIMIT 1`, n, e.Cat); err != nil {
			return err
		}
	}
	full, ini := norm.Pinyin(e.Name)
	if id == 0 {
		err = tx.QueryRow(ctx, `
INSERT INTO titles (merge_key, norm, douban_id, cat, title, year, genre, area, lang, director, actors, description, poster, score, remarks, episodes, pinyin, initials, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
ON CONFLICT (merge_key) DO UPDATE SET norm = EXCLUDED.norm
RETURNING id`,
			key, n, e.DoubanID, e.Cat, e.Name, e.Year, e.Genre, e.Area, e.Lang, e.Director, e.Actors, e.Desc, e.Poster,
			e.Score, e.Remarks, e.Episodes(), full, ini, e.VodTime).Scan(&id)
		if err != nil {
			return err
		}
	} else {
		_, err = tx.Exec(ctx, `
UPDATE titles SET
  douban_id   = CASE WHEN douban_id = 0 THEN $2::bigint ELSE douban_id END,
  genre       = CASE WHEN genre = '' THEN $3::text ELSE genre END,
  area        = CASE WHEN area = '' THEN $4::text ELSE area END,
  lang        = CASE WHEN lang = '' THEN $5::text ELSE lang END,
  director    = CASE WHEN director = '' THEN $6::text ELSE director END,
  actors      = CASE WHEN actors = '' THEN $7::text ELSE actors END,
  description = CASE WHEN length($8::text) > length(description) THEN $8::text ELSE description END,
  poster      = CASE WHEN poster = '' THEN $9::text ELSE poster END,
  score       = GREATEST(score, $10::real),
  remarks     = CASE WHEN remarks = '' OR ($11::text <> '' AND $12::timestamptz >= updated_at) THEN $11::text ELSE remarks END,
  episodes    = GREATEST(episodes, $13::int),
  year        = CASE WHEN year = 0 THEN $14::int ELSE year END,
  updated_at  = GREATEST(updated_at, $12::timestamptz)
WHERE id = $1`,
			id, e.DoubanID, e.Genre, e.Area, e.Lang, e.Director, e.Actors, e.Desc, e.Poster, e.Score, e.Remarks, e.VodTime, e.Episodes(), e.Year)
		if err != nil {
			return err
		}
	}
	play, _ := json.Marshal(e.Groups)
	var inserted bool
	err = tx.QueryRow(ctx, `
INSERT INTO title_sources (source_id, vod_id, title_id, name, remarks, episodes, play, vod_time, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8, now())
ON CONFLICT (source_id, vod_id) DO UPDATE SET
  title_id = EXCLUDED.title_id, name = EXCLUDED.name, remarks = EXCLUDED.remarks, episodes = EXCLUDED.episodes,
  play = EXCLUDED.play, vod_time = EXCLUDED.vod_time, updated_at = now()
RETURNING (xmax = 0)`,
		e.SourceID, e.VodID, id, e.Name, e.Remarks, e.Episodes(), string(play), e.VodTime).Scan(&inserted)
	if err != nil {
		return err
	}
	if inserted {
		_, err = tx.Exec(ctx, `UPDATE titles SET source_count = source_count + 1 WHERE id = $1`, id)
	}
	return err
}
