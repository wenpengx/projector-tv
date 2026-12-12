#!/usr/bin/env bash
# 以服务的身份和配置运行 tv-server 子命令。用法：
#   sudo /opt/projector-tv/tv.sh import /var/lib/projector-tv/imports/*.txt
#   sudo /opt/projector-tv/tv.sh refresh | live | report | stats | pair
set -euo pipefail
set -a
. /etc/projector-tv/server.env
set +a
cd /var/lib/projector-tv
exec sudo -E -u projectortv /opt/projector-tv/tv-server "$@"
