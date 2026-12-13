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
	if err := migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// migrate 执行建表脚本。服务和后台任务（采集、直播检测）可能同时启动，
// 用数据库锁排队，免得两边同时建同一张表报错。
func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(7130001)`); err != nil {
		return err
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock(7130001)`) //nolint:errcheck
	for _, stmt := range strings.Split(schema, ";\n\n") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" || strings.HasPrefix(stmt, "--") && !strings.Contains(stmt, "\n") {
			continue
		}
		if _, err := conn.Exec(ctx, stmt); err != nil {
			if strings.Contains(stmt, "gin_trgm_ops") {
				log.Printf("跳过搜索索引（缺 pg_trgm 扩展）: %v", err)
				continue
			}
			return err
		}
	}
	return nil
}
