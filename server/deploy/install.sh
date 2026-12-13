#!/usr/bin/env bash
# 光影片库服务器：一键安装 / 升级（Ubuntu 22.04 / 24.04、Debian 12，需要 systemd）。
# 用法：把服务器安装包（CI 的 tv-server-bundle，或本机 ./构建.sh 服务器 打出的 dist/server）拷到服务器上，
# 在那个目录里执行：
#   sudo bash install.sh                         自动查公网 IP（腾讯云），查不到会问你
#   sudo PUBLIC_IP=192.168.1.10 bash install.sh  指定地址：公网 IP、局域网 IP 或域名都行
# 再次运行就是升级：只替换程序并重启，数据库、配置和证书都不动。
set -euo pipefail
cd "$(dirname "$0")"
export LC_ALL=C.UTF-8

APP=/opt/projector-tv
ETC=/etc/projector-tv
DATA=/var/lib/projector-tv
ENV_FILE=$ETC/server.env
TLS=$ETC/tls
say() { printf '\n== %s\n' "$*"; }

[[ $EUID -eq 0 ]] || { echo "请用 sudo 运行：sudo bash install.sh" >&2; exit 1; }
[[ -f tv-server ]] || { echo "当前目录没有 tv-server，请在解压后的目录里运行" >&2; exit 1; }

say "1/6 PostgreSQL"
if ! dpkg -s postgresql >/dev/null 2>&1; then
  apt-get update -q
  DEBIAN_FRONTEND=noninteractive apt-get install -y -q postgresql postgresql-contrib openssl curl
fi
systemctl enable --now postgresql >/dev/null

say "2/6 用户和目录"
id projectortv >/dev/null 2>&1 || useradd --system --home "$APP" --shell /usr/sbin/nologin projectortv
mkdir -p "$APP" "$TLS" "$DATA/releases" "$DATA/img" "$DATA/imports" /var/backups/projector-tv
chown -R projectortv:projectortv "$DATA"
chown postgres:postgres /var/backups/projector-tv
chmod 700 /var/backups/projector-tv

say "3/6 服务器地址"
IP="${PUBLIC_IP:-}"
if [[ -z "$IP" && -f "$ENV_FILE" ]]; then IP=$(sed -n 's|^PUBLIC_URL=https://||p' "$ENV_FILE"); fi
if [[ -z "$IP" ]]; then IP=$(curl -s -m 3 http://metadata.tencentyun.com/latest/meta-data/public-ipv4 || true); fi
if [[ -z "$IP" ]]; then read -rp "没自动查到，请输入投影能连到的服务器地址（公网 IP、局域网 IP 或域名）: " IP; fi
IP=${IP#https://}
IP=${IP%%/*}
echo "服务器地址：$IP"
if [[ $IP =~ ^[0-9.]+$ || $IP == *:* ]]; then SAN="IP:$IP"; else SAN="DNS:$IP"; fi

if [[ ! -f "$ENV_FILE" ]]; then
  say "4/6 建数据库和配置（随机密码与 App 密钥，只写在 $ENV_FILE）"
  DBPASS=$(openssl rand -hex 16)
  APPKEY=$(openssl rand -hex 24)
  sudo -u postgres psql -v ON_ERROR_STOP=1 -q <<SQL
DO \$\$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'tv') THEN CREATE ROLE tv LOGIN; END IF;
END \$\$;
ALTER ROLE tv PASSWORD '$DBPASS';
SQL
  if ! sudo -u postgres psql -tAc "SELECT 1 FROM pg_database WHERE datname = 'tv'" | grep -q 1; then
    sudo -u postgres createdb -O tv tv
  fi
  umask 077
  cat > "$ENV_FILE" <<CONF
# 投影影视服务器配置。权限 600，不要提交到仓库、不要发到聊天里。
LISTEN_ADDR=:443
DATABASE_URL=postgres://tv:$DBPASS@127.0.0.1:5432/tv?sslmode=disable
PUBLIC_URL=https://$IP
TLS_CERT_FILE=$TLS/server.crt
TLS_KEY_FILE=$TLS/server.key
DATA_DIR=$DATA
RELEASE_DIR=$DATA/releases
APP_KEY=$APPKEY
CRAWL_INTERVAL=1s
CRAWL_MAX_SITES=10
CONF
  umask 022
  chown projectortv:projectortv "$ENV_FILE"
  chmod 600 "$ENV_FILE"
else
  say "4/6 已有配置 $ENV_FILE，数据库不动"
fi
# 搜索用的模糊匹配扩展（需要超级用户创建）
sudo -u postgres psql -q -d tv -c "CREATE EXTENSION IF NOT EXISTS pg_trgm;" || echo "pg_trgm 扩展装不上，搜索会慢一些"

say "5/6 HTTPS 自签证书"
if [[ ! -f "$TLS/server.crt" ]]; then
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
    -days 3650 -subj "/CN=$IP" -addext "subjectAltName=$SAN" \
    -keyout "$TLS/server.key" -out "$TLS/server.crt" 2>/dev/null
  echo "已生成 10 年有效的证书"
fi
chown -R projectortv:projectortv "$TLS"
chmod 600 "$TLS/server.key"
PIN=$(openssl x509 -in "$TLS/server.crt" -pubkey -noout | openssl pkey -pubin -outform der | openssl dgst -sha256 -binary | base64)
echo "证书公钥指纹：sha256/$PIN"

say "6/6 安装程序并启动"
install -m 755 tv-server "$APP/tv-server"
for f in tv.sh backup.sh publish-apk.sh; do [[ -f $f ]] && install -m 755 "$f" "$APP/$f"; done
install -m 644 projector-tv.service /etc/systemd/system/projector-tv.service
cat > /etc/cron.d/projector-tv-backup <<'CRON'
30 3 * * * postgres /opt/projector-tv/backup.sh
CRON
systemctl daemon-reload
systemctl enable projector-tv >/dev/null
systemctl restart projector-tv
sleep 2
if systemctl is-active --quiet projector-tv; then
  echo "服务已启动：https://$IP/api/health"
  curl -sk "https://127.0.0.1/api/health" || true
  echo
  echo
  echo "下一步："
  echo "  1. 在自己电脑的项目目录里打连这台服务器的 App："
  echo "       ./构建.sh app https://$IP sha256/$PIN"
  echo "  2. 导入资源：TV_SERVER=你的用户名@$IP ./加资源.sh"
  echo "  3. 投影第一次打开要配对码：sudo /opt/projector-tv/tv.sh pair"
else
  echo "服务没起来，看日志：journalctl -u projector-tv -n 50" >&2
  exit 1
fi
