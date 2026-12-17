#!/usr/bin/env bash
# 手动添加资源到「光影」服务器。
#
# 能加的东西：
#   - 直链清单 TXT：「分类,#genre#」下面一行一个「片名,m3u8 地址」（像 电影天堂采集DY.txt 那种）
#   - 任何写着网址或域名的文字文件：采集站接口（苹果CMS）、TVBox 配置订阅、直播 m3u / txt 列表地址、
#     或者只有一个域名，服务器会自己去试常见的接口路径
#
# 用法：
#   ./加资源.sh                     导入「新资源」文件夹里的所有文件（导完挪到「新资源/已导入」）
#   ./加资源.sh 文件1 文件2          导入指定的文件
#   ./加资源.sh https://网址 ...     直接导入网址（可以一次写多个）
#   ./加资源.sh 报告                 看最近一次导入/每日更新的报告
#
# 用的是别的服务器：TV_SERVER=用户@服务器地址 ./加资源.sh（要能 ssh 登录、能 sudo），
# 需要指定 ssh 密钥时再加 TV_SSH_KEY=密钥路径。
#
# 服务器会自动去重、逐个验证能不能播，能用的才加进片库/直播；结束后打印报告。
# 导入大清单可能要几十分钟；中途关掉这个窗口不影响服务器继续导入，之后用「./加资源.sh 报告」看结果。
set -euo pipefail
cd "$(dirname "$0")"

SERVER=${TV_SERVER:-}
KEY=${TV_SSH_KEY:-}
if [ -z "$SERVER" ]; then
  echo "请先指定服务器地址，例如：TV_SERVER=ubuntu@你的服务器IP ./加资源.sh"
  echo "如需指定 SSH 私钥，再加：TV_SSH_KEY=私钥路径"
  exit 1
fi
KEYOPT=()
[ -n "$KEY" ] && [ -f "$KEY" ] && KEYOPT=(-i "$KEY" -o IdentitiesOnly=yes)
SSH=(ssh ${KEYOPT[@]+"${KEYOPT[@]}"} -o BatchMode=yes -o ConnectTimeout=10 "$SERVER")
SCP=(scp -q ${KEYOPT[@]+"${KEYOPT[@]}"} -o BatchMode=yes)

if [ "${1:-}" = "报告" ]; then
  "${SSH[@]}" 'sudo -n /opt/projector-tv/tv.sh report 2>/dev/null'
  exit 0
fi

mkdir -p 新资源/已导入
files=()
urls=()
for a in "$@"; do
  case "$a" in
    http://* | https://*) urls+=("$a") ;;
    *)
      [ -f "$a" ] || { echo "找不到文件：$a"; exit 1; }
      files+=("$a")
      ;;
  esac
done
from_folder=0
if [ ${#files[@]} -eq 0 ] && [ ${#urls[@]} -eq 0 ]; then
  while IFS= read -r -d '' f; do files+=("$f"); done < <(find 新资源 -maxdepth 1 -type f ! -name '.*' -print0)
  from_folder=1
fi
if [ ${#urls[@]} -gt 0 ]; then
  f="新资源/网址-$(date +%Y%m%d-%H%M%S).txt"
  printf '%s\n' "${urls[@]}" >"$f"
  files+=("$f")
  from_folder=1
fi
if [ ${#files[@]} -eq 0 ]; then
  echo "「新资源」文件夹是空的。把资源文件放进去再运行，或者：./加资源.sh https://网址"
  exit 0
fi

stamp=$(date +%Y%m%d-%H%M%S)
echo "上传 ${#files[@]} 个文件到服务器…"
"${SSH[@]}" "mkdir -p ~/imports-new/$stamp"
"${SCP[@]}" "${files[@]}" "$SERVER:imports-new/$stamp/"

"${SSH[@]}" bash -s -- "$stamp" <<'REMOTE'
set -euo pipefail
stamp=$1
src=~/imports-new/$stamp
dst=/var/lib/projector-tv/imports/$stamp
sudo -n install -d -o projectortv -g projectortv "$dst"
for f in "$src"/*; do sudo -n install -o projectortv -g projectortv -m 644 "$f" "$dst/"; done
rm -rf "$src"
args=()
for f in "$dst"/*; do args+=("$f"); done
sudo -n systemd-run --unit="tv-import-$stamp" --collect /opt/projector-tv/tv.sh import "${args[@]}" >/dev/null 2>&1
REMOTE

echo "服务器正在验证和导入（可以关掉窗口，之后用「./加资源.sh 报告」看结果）"
while [ "$("${SSH[@]}" "systemctl is-active tv-import-$stamp" 2>/dev/null || true)" = "active" ]; do
  printf '.'
  sleep 15
done
echo
"${SSH[@]}" "sudo -n journalctl -u tv-import-$stamp -o cat --no-pager | grep -v 'sudo\|pam_unix\|COMMAND=\|^Started\|Deactivated\|Consumed'" | tail -80

if [ $from_folder -eq 1 ]; then
  for f in "${files[@]}"; do
    case "$f" in 新资源/*) mv -f "$f" 新资源/已导入/ ;; esac
  done
  echo "已把导入过的文件挪到「新资源/已导入」"
fi
