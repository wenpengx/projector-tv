package catalog

import (
	"context"

	"github.com/jackc/pgx/v5"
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
