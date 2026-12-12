package catalog

import (
	"context"
	"os"
	"testing"
	"time"

	"projectortv/internal/cms"
	"projectortv/internal/db"
	"projectortv/internal/norm"
)

// 需要真实 PostgreSQL（CI 里有）：验证合并规则。
func TestMergeRules(t *testing.T) {
	url := os.Getenv("TV_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("没有 TV_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, tbl := range []string{"title_sources", "history", "favorites", "skips", "douban_hot", "titles", "sources"} {
		if _, err := pool.Exec(ctx, "DELETE FROM "+tbl); err != nil {
			t.Fatal(err)
		}
	}
	var a, b, c int
	for _, x := range []struct {
		id  *int
		key string
	}{{&a, "a"}, {&b, "b"}, {&c, "txt:c"}} {
		if err := pool.QueryRow(ctx, `INSERT INTO sources (key, kind, name, url, status) VALUES ($1,'cms',$1,'http://x','ok') RETURNING id`, x.key).Scan(x.id); err != nil {
			t.Fatal(err)
		}
	}
	st := &Store{Pool: pool}
	g := []cms.Group{{Flag: "m3u8", Eps: []cms.Episode{{Name: "第1集", URL: "https://a/1.m3u8"}}}}
	now := time.Now()
	entries := []Entry{
		// 清单先进来，没有年份
		{SourceID: c, VodID: "1", Name: "黑客帝国国语", Cat: norm.CatMovie, Groups: g},
		// 站点 a 带年份 → 应合并到上面那条并补上年份
		{SourceID: a, VodID: "10", Name: "黑客帝国", Cat: norm.CatMovie, Year: 1999, Poster: "https://p/1.jpg", Groups: g, VodTime: now},
		// 站点 b 同名同年 → 合并
		{SourceID: b, VodID: "20", Name: "黑客帝国（HD）", Cat: norm.CatMovie, Year: 1999, Desc: "很长的简介内容", Groups: g, VodTime: now},
		// 不同年份 → 不合并
		{SourceID: b, VodID: "21", Name: "黑客帝国", Cat: norm.CatMovie, Year: 2021, Groups: g, VodTime: now},
		// 豆瓣 ID 相同但名字不同 → 合并
		{SourceID: a, VodID: "30", Name: "流浪地球2", Cat: norm.CatMovie, Year: 2023, DoubanID: 35267208, Groups: g, VodTime: now},
		{SourceID: b, VodID: "31", Name: "流浪地球 2 (国语)", Cat: norm.CatMovie, Year: 2022, DoubanID: 35267208, Groups: g, VodTime: now},
	}
	if _, err := st.Save(ctx, entries); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM titles`).Scan(&n)
	if n != 3 {
		t.Fatalf("应合并成 3 部，实际 %d", n)
	}
	var year, sc int
	var poster, desc string
	if err := pool.QueryRow(ctx, `SELECT year, source_count, poster, description FROM titles WHERE norm='黑客帝国' AND year=1999`).Scan(&year, &sc, &poster, &desc); err != nil {
		t.Fatal(err)
	}
	if sc != 3 || poster == "" || desc != "很长的简介内容" {
		t.Fatalf("合并后 year=%d sources=%d poster=%q desc=%q", year, sc, poster, desc)
	}
	// 重复保存同一条不应增加来源数
	if _, err := st.Save(ctx, entries[1:2]); err != nil {
		t.Fatal(err)
	}
	_ = pool.QueryRow(ctx, `SELECT source_count FROM titles WHERE norm='黑客帝国' AND year=1999`).Scan(&sc)
	if sc != 3 {
		t.Fatalf("重复保存后 sources=%d", sc)
	}
}
