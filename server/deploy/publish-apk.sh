#!/usr/bin/env bash
# 发布新版 App：sudo /opt/projector-tv/publish-apk.sh 目录（里面有 app.apk 和 latest.json）
set -euo pipefail
SRC=${1:?用法: publish-apk.sh 目录}
DST=/var/lib/projector-tv/releases
[[ -f $SRC/app.apk && -f $SRC/latest.json ]] || { echo "$SRC 里要有 app.apk 和 latest.json" >&2; exit 1; }
want=$(sed -n 's/.*"sha256": *"\([0-9a-f]*\)".*/\1/p' "$SRC/latest.json")
got=$(sha256sum "$SRC/app.apk" | cut -d' ' -f1)
[[ "$want" == "$got" ]] || { echo "校验不一致：latest.json=$want 实际=$got" >&2; exit 1; }
install -o projectortv -g projectortv -m 644 "$SRC/app.apk" "$DST/app.apk.new"
mv "$DST/app.apk.new" "$DST/app.apk"
install -o projectortv -g projectortv -m 644 "$SRC/latest.json" "$DST/latest.json"
cat "$DST/latest.json"; echo
