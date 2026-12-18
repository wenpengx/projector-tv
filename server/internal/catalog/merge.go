package catalog

import (
	"context"

	"github.com/jackc/pgx/v5"

	"projectortv/internal/norm"
)

// SetDouban 记下豆瓣匹配结果（豆瓣 ID、评分，查过的时间）。
// 片库里如果已经有另一条是同一个豆瓣 ID、同一大类的片，就把这条并过去（线路、记录、收藏一起搬），
// 返回最终保留的那条的 ID。
func (s *Store) SetDouban(ctx context.Context, id, doubanID int64, score float64) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return id, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if doubanID > 0 {
		keep, err := findID(ctx, tx, `
SELECT k.id FROM titles k JOIN titles d ON d.id=$2
WHERE k.douban_id=$1 AND k.id<>$2 AND k.cat=d.cat AND (k.norm=d.norm OR k.year=d.year)
ORDER BY k.source_count DESC, k.id LIMIT 1`, doubanID, id)
		if err != nil {
			return id, err
		}
		if keep > 0 {
			if err := mergeInto(ctx, tx, id, keep); err != nil {
				return id, err
			}
			id = keep
		}
	}
	_, err = tx.Exec(ctx, `UPDATE titles SET
  douban_id = CASE WHEN $2::bigint > 0 AND douban_id = 0 THEN $2::bigint ELSE douban_id END,
  score = CASE WHEN $3::real > 0 THEN $3::real ELSE score END,
  douban_checked_at = now()
WHERE id=$1`, id, doubanID, score)
	if err != nil {
		return id, err
	}
	return id, tx.Commit(ctx)
}

// mergeInto 把 dup 并进 keep，然后删掉 dup。观看记录/收藏/片头片尾两边都有时保留 keep 的。
func mergeInto(ctx context.Context, tx pgx.Tx, dup, keep int64) error {
	stmts := []string{
		`UPDATE title_sources SET title_id=$2 WHERE title_id=$1`,
		`UPDATE history SET title_id=$2 WHERE title_id=$1 AND NOT EXISTS (SELECT 1 FROM history WHERE title_id=$2)`,
		`UPDATE favorites SET title_id=$2 WHERE title_id=$1 AND NOT EXISTS (SELECT 1 FROM favorites WHERE title_id=$2)`,
		`UPDATE skips SET title_id=$2 WHERE title_id=$1 AND NOT EXISTS (SELECT 1 FROM skips WHERE title_id=$2)`,
		`UPDATE douban_hot SET title_id=$2 WHERE title_id=$1`,
		`UPDATE title_alias SET title_id=$2 WHERE title_id=$1`,
		`INSERT INTO title_alias (merge_key, title_id) SELECT merge_key, $2 FROM titles WHERE id=$1
ON CONFLICT (merge_key) DO UPDATE SET title_id=EXCLUDED.title_id`,
		`UPDATE titles k SET
  poster = CASE WHEN k.poster='' THEN d.poster ELSE k.poster END,
  description = CASE WHEN length(d.description) > length(k.description) THEN d.description ELSE k.description END,
  episodes = GREATEST(k.episodes, d.episodes),
  year = CASE WHEN k.year=0 THEN d.year ELSE k.year END,
  updated_at = GREATEST(k.updated_at, d.updated_at),
  source_count = (SELECT count(*) FROM title_sources WHERE title_id=k.id)
FROM titles d WHERE k.id=$2 AND d.id=$1`,
		`DELETE FROM titles WHERE id=$1 AND $2::bigint <> $1`,
	}
	for _, q := range stmts {
		if _, err := tx.Exec(ctx, q, dup, keep); err != nil {
			return err
		}
	}
	return nil
}

// Recat 把一部片改到另一个大类（合并键跟着改）。新大类里已经有同一部片，就并过去。
// 返回是否发生了合并。
func (s *Store) Recat(ctx context.Context, id int64, cat string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var n string
	var year int
	if err := tx.QueryRow(ctx, `SELECT norm, year FROM titles WHERE id=$1`, id).Scan(&n, &year); err != nil {
		return false, err
	}
	key := MergeKey(n, cat, year)
	keep, err := findID(ctx, tx, `SELECT id FROM titles WHERE merge_key=$1 AND id<>$2
UNION ALL SELECT title_id FROM title_alias WHERE merge_key=$1 AND title_id<>$2 LIMIT 1`, key, id)
	if err != nil {
		return false, err
	}
	if keep > 0 {
		if err := mergeInto(ctx, tx, id, keep); err != nil {
			return false, err
		}
		_, err = tx.Exec(ctx, `UPDATE titles SET cat=$2 WHERE id=$1`, keep, cat)
	} else {
		if _, err = tx.Exec(ctx, `DELETE FROM title_alias WHERE merge_key=$1`, key); err == nil {
			_, err = tx.Exec(ctx, `UPDATE titles SET cat=$2, merge_key=$3 WHERE id=$1`, id, cat, key)
		}
	}
	if err != nil {
		return false, err
	}
	return keep > 0, tx.Commit(ctx)
}

// Dedup 按最新的归一化规则重算 norm 并合并片库里的重复影片：
// 1. 繁简不同/版本后缀不同导致的新 norm 冲突合并；
// 2. 同大类、同豆瓣 ID 的合并；
// 3. 同大类、同 norm、年份相同/缺少年份/相差 1 年的合并。
func (s *Store) Dedup(ctx context.Context) (renormed, merged int, err error) {
	// 第一步：重算所有 norm 发生变化的条目
	type row struct {
		id         int64
		title      string
		oldNorm    string
		cat        string
		year       int
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, title, norm, cat, year FROM titles`)
	if err != nil {
		return 0, 0, err
	}
	var toFix []row
	for rows.Next() {
		var r row
		if rows.Scan(&r.id, &r.title, &r.oldNorm, &r.cat, &r.year) == nil {
			if nn := norm.Title(r.title); nn != "" && nn != r.oldNorm {
				toFix = append(toFix, r)
			}
		}
	}
	rows.Close()
	for _, r := range toFix {
		nn := norm.Title(r.title)
		s.mu.Lock()
		tx, terr := s.Pool.Begin(ctx)
		if terr != nil {
			s.mu.Unlock()
			return renormed, merged, terr
		}
		key := MergeKey(nn, r.cat, r.year)
		keep, qerr := findID(ctx, tx, `SELECT id FROM titles WHERE merge_key=$1 AND id<>$2
UNION ALL SELECT title_id FROM title_alias WHERE merge_key=$1 AND title_id<>$2 LIMIT 1`, key, r.id)
		if qerr != nil {
			_ = tx.Rollback(ctx)
			s.mu.Unlock()
			return renormed, merged, qerr
		}
		if keep > 0 {
			if merr := mergeInto(ctx, tx, r.id, keep); merr != nil {
				_ = tx.Rollback(ctx)
				s.mu.Unlock()
				return renormed, merged, merr
			}
			merged++
		} else {
			_, _ = tx.Exec(ctx, `DELETE FROM title_alias WHERE merge_key=$1`, key)
			if _, uerr := tx.Exec(ctx, `UPDATE titles SET norm=$2, merge_key=$3 WHERE id=$1`, r.id, nn, key); uerr != nil {
				_ = tx.Rollback(ctx)
				s.mu.Unlock()
				return renormed, merged, uerr
			}
			renormed++
		}
		if cerr := tx.Commit(ctx); cerr != nil {
			s.mu.Unlock()
			return renormed, merged, cerr
		}
		s.mu.Unlock()
	}

	// 第二步：同大类 + 同豆瓣 ID 合并
	type dupPair struct {
		dup, keep int64
	}
	drows, err := s.Pool.Query(ctx, `
WITH ranked AS (
  SELECT id, cat, douban_id,
    first_value(id) OVER (PARTITION BY cat, douban_id ORDER BY score DESC, source_count DESC, (poster <> '') DESC, id ASC) AS keep_id
  FROM titles WHERE douban_id > 0
)
SELECT id, keep_id FROM ranked WHERE id <> keep_id`)
	if err != nil {
		return renormed, merged, err
	}
	var pairs []dupPair
	for drows.Next() {
		var p dupPair
		if drows.Scan(&p.dup, &p.keep) == nil {
			pairs = append(pairs, p)
		}
	}
	drows.Close()
	for _, p := range pairs {
		if m, merr := s.mergePair(ctx, p.dup, p.keep); merr == nil && m {
			merged++
		}
	}

	// 第三步：同大类 + 同 norm，年份相同 / 其一为 0 / 相差不超过 1 年的合并
	type cand struct {
		id   int64
		year int
	}
	grows, err := s.Pool.Query(ctx, `
SELECT cat, norm, id, year FROM titles
WHERE (cat, norm) IN (SELECT cat, norm FROM titles GROUP BY cat, norm HAVING count(*) > 1)
ORDER BY cat, norm, (douban_id > 0) DESC, score DESC, source_count DESC, (poster <> '') DESC, id ASC`)
	if err != nil {
		return renormed, merged, err
	}
	type gk struct{ cat, norm string }
	groups := map[gk][]cand{}
	for grows.Next() {
		var k gk
		var c cand
		if grows.Scan(&k.cat, &k.norm, &c.id, &c.year) == nil {
			groups[k] = append(groups[k], c)
		}
	}
	grows.Close()
	for _, list := range groups {
		var kept []cand
		for _, c := range list {
			target := int64(0)
			for _, k := range kept {
				if k.year == 0 || c.year == 0 || k.year == c.year || k.year-c.year == 1 || c.year-k.year == 1 {
					target = k.id
					break
				}
			}
			if target > 0 {
				if m, merr := s.mergePair(ctx, c.id, target); merr == nil && m {
					merged++
				}
			} else {
				kept = append(kept, c)
			}
		}
	}
	return renormed, merged, nil
}

func (s *Store) mergePair(ctx context.Context, dup, keep int64) (bool, error) {
	if dup == keep {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var ok int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM titles WHERE id IN ($1, $2)`, dup, keep).Scan(&ok); err != nil || ok != 2 {
		return false, err
	}
	if err := mergeInto(ctx, tx, dup, keep); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
