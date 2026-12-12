// Package db 连接 PostgreSQL 并建表。
package db

import (
	"context"
	_ "embed"
	"log"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

// Open 连接数据库并执行建表脚本。trgm 索引依赖 pg_trgm 扩展（install.sh 会装），
// 缺扩展时只记日志，搜索退化为普通 LIKE。
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	if cfg.MaxConns > 8 {
		cfg.MaxConns = 8
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	for _, stmt := range strings.Split(schema, ";\n\n") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" || strings.HasPrefix(stmt, "--") && !strings.Contains(stmt, "\n") {
			continue
		}
		if _, err := pool.Exec(ctx, stmt); err != nil {
			if strings.Contains(stmt, "gin_trgm_ops") {
				log.Printf("跳过搜索索引（缺 pg_trgm 扩展）: %v", err)
				continue
			}
			pool.Close()
			return nil, err
		}
	}
	return pool, nil
}
