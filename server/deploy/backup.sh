#!/usr/bin/env bash
# 每天备份用户数据（观看记录、收藏、片头片尾、站点和订阅）。片库本身可以重新采集，不备份。
set -euo pipefail
DIR=/var/backups/projector-tv
f="$DIR/tv-$(date +%Y%m%d).sql.gz"
pg_dump -d tv -t history -t favorites -t skips -t sources -t subscriptions | gzip -9 > "$f"
find "$DIR" -name 'tv-*.sql.gz' -mtime +14 -delete
