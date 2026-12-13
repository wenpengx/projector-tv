#!/usr/bin/env bash
# 用 Docker 在自己电脑上构建「光影」：不用装 JDK、安卓 SDK、Go，只要装好 Docker。
# Linux、macOS 直接用；Windows 在 WSL2 里用。
#
#   ./构建.sh 服务器 [amd64|arm64]          打服务器安装包 → dist/server/
#                                          拷到服务器上，在那个目录里运行 sudo bash install.sh
#   ./构建.sh app [服务器地址 证书指纹]      打投影 App → dist/光影-版本.apk（另有 .apk1，极米 U 盘安装用）
#                                          不写地址就连仓库里 android/gradle.properties 配的服务器
#   ./构建.sh 安装 投影IP                   通过网络 adb 把刚打好的 App 装到投影上
#   ./构建.sh U盘 U盘路径                   把刚打好的 App 拷到 U 盘（.apk 和 .apk1 各一份）
#   ./构建.sh 清理                          删掉构建镜像和缓存
#
# 国内网络：加 CN_MIRROR=1（Maven、Go、Gradle 走国内镜像），
# Docker Hub 拉不下来再加 DOCKER_MIRROR=镜像地址（例如 docker.m.daocloud.io）。
#   CN_MIRROR=1 DOCKER_MIRROR=docker.m.daocloud.io ./构建.sh app
set -euo pipefail
cd "$(dirname "$0")"
ROOT=$PWD
DIST=$ROOT/dist
IMG=guangying-android-build:1
GO_IMG=golang:1.23

if docker info >/dev/null 2>&1; then
  DOCKER=(docker)
elif command -v docker >/dev/null 2>&1; then
  echo "当前用户不能直接用 Docker，改用 sudo（会要密码）。"
  echo "想以后不输密码：sudo usermod -aG docker \$USER，然后重新登录。"
  DOCKER=(sudo docker)
else
  echo "没找到 Docker，请先安装：https://docs.docker.com/get-docker/"
  exit 1
fi

# 官方镜像加上镜像站前缀
image() { if [ -n "${DOCKER_MIRROR:-}" ]; then echo "$DOCKER_MIRROR/library/$1"; else echo "$1"; fi; }
# 容器里用当前用户身份运行，生成的文件都归你；下载缓存放在 .cache/（不进仓库）
mkdir -p "$ROOT/.cache/gradle" "$ROOT/.cache/go-mod" "$ROOT/.cache/go-build" "$ROOT/.cache/android" "$DIST"
RUN=(run --rm --user "$(id -u):$(id -g)" -e HOME=/tmp -v "$ROOT":/work)

android_image() {
  "${DOCKER[@]}" image inspect "$IMG" >/dev/null 2>&1 && return
  local gurl=https://services.gradle.org/distributions/gradle-8.10.2-bin.zip
  [ "${CN_MIRROR:-}" = 1 ] && gurl=https://mirrors.cloud.tencent.com/gradle/gradle-8.10.2-bin.zip
  echo "第一次用：准备安卓构建环境（下载约 1GB，只需一次）…"
  "${DOCKER[@]}" build --platform linux/amd64 -t "$IMG" \
    --build-arg BASE="$(image eclipse-temurin:17-jdk-jammy)" --build-arg GRADLE_URL="$gurl" \
    -f docker/android.Dockerfile docker
}

latest_apk() {
  local f
  f=$(ls -t "$DIST"/光影-*.apk 2>/dev/null | head -1 || true)
  [ -n "$f" ] || { echo "还没有打好的 App，先运行：./构建.sh app"; exit 1; }
  echo "$f"
}

cmd_server() {
  local arch=${1:-amd64}
  case "$arch" in amd64 | arm64) ;; *) echo "架构只能是 amd64 或 arm64"; exit 1 ;; esac
  local proxy=https://proxy.golang.org,direct
  [ "${CN_MIRROR:-}" = 1 ] && proxy=https://goproxy.cn,direct
  rm -rf "$DIST/server"
  mkdir -p "$DIST/server"
  echo "构建服务器（$arch）…"
  "${DOCKER[@]}" "${RUN[@]}" -e GOPROXY="$proxy" -e GOFLAGS=-mod=mod \
    -e GOMODCACHE=/work/.cache/go-mod -e GOCACHE=/work/.cache/go-build \
    -w /work/server "$(image "$GO_IMG")" bash -c '
      set -e
      go vet ./...
      go test ./...
      CGO_ENABLED=0 GOOS=linux GOARCH='"$arch"' go build -trimpath -ldflags "-s -w" -o /work/dist/server/tv-server ./cmd/tv-server
      cp deploy/*.sh deploy/projector-tv.service /work/dist/server/
      chmod +x /work/dist/server/*.sh /work/dist/server/tv-server'
  tar -C "$DIST" -czf "$DIST/光影服务器-$arch.tar.gz" server
  echo
  echo "好了：$DIST/server/（同样内容的压缩包 $DIST/光影服务器-$arch.tar.gz）"
  echo "装到服务器：把压缩包拷过去解压，进 server 目录运行 sudo bash install.sh"
}

cmd_app() {
  local url=${1:-} pin=${2:-}
  local props=()
  if [ -n "$url" ]; then
    [ -n "$pin" ] || { echo "给了服务器地址，也要给证书指纹（服务器上 install.sh 最后会打印 sha256/…）"; exit 1; }
    case "$url" in https://*) ;; *) url="https://$url" ;; esac
    case "$pin" in sha256/*) ;; *) pin="sha256/$pin" ;; esac
    props=("-PtvServerUrl=$url" "-PtvServerPin=$pin")
  fi
  android_image
  mkdir -p "$DIST"
  echo "构建投影 App…"
  "${DOCKER[@]}" "${RUN[@]}" --platform linux/amd64 -e GRADLE_USER_HOME=/work/.cache/gradle \
    -e ANDROID_USER_HOME=/work/.cache/android -e CN_MIRROR="${CN_MIRROR:-}" -w /work/android "$IMG" bash -c '
      set -e
      if [ ! -f app/release.keystore ]; then
        echo "没有签名文件，生成一个（以后的版本要用同一个才能覆盖安装，请保管好 android/app/release.keystore）"
        keytool -genkeypair -keystore app/release.keystore -storepass projector-tv -keypass projector-tv \
          -alias tv -keyalg RSA -keysize 2048 -validity 36500 -dname "CN=projector-tv" 2>/dev/null
      fi
      gradle --no-daemon -q --console=plain lintRelease assembleRelease "$@"
      code=$(sed -n "s/.*versionCode = \([0-9]*\).*/\1/p" app/build.gradle.kts)
      name=$(sed -n "s/.*versionName = \"\(.*\)\".*/\1/p" app/build.gradle.kts)
      apk=app/build/outputs/apk/release/app-release.apk
      mkdir -p /work/dist/app
      cp "$apk" /work/dist/app/app.apk
      cp "$apk" "/work/dist/光影-$name.apk"
      cp "$apk" "/work/dist/光影-$name.apk1"
      sha=$(sha256sum "$apk" | cut -d" " -f1)
      size=$(stat -c %s "$apk")
      python3 -c "import json,sys; print(json.dumps({\"versionCode\":int(sys.argv[1]),\"versionName\":sys.argv[2],\"notes\":\"\",\"sha256\":sys.argv[3],\"size\":int(sys.argv[4])},ensure_ascii=False))" \
        "$code" "$name" "$sha" "$size" > /work/dist/app/latest.json
    ' _ ${props[@]+"${props[@]}"}
  local f
  f=$(latest_apk)
  echo
  echo "好了：$f"
  echo "  装到投影：./构建.sh 安装 投影IP     或     ./构建.sh U盘 U盘路径"
  echo "  发布成 App 内更新：把 dist/app/ 拷到服务器，运行 sudo /opt/projector-tv/publish-apk.sh 那个目录"
}

cmd_install() {
  local ip=${1:-}
  [ -n "$ip" ] || { echo "用法：./构建.sh 安装 投影IP（投影的 设置 → 网络 里能看到）"; exit 1; }
  local f
  f=$(latest_apk)
  android_image
  case "$ip" in *:*) ;; *) ip="$ip:5555" ;; esac
  echo "连接投影 $ip …（第一次连，投影上会弹「允许调试吗」，用遥控器选允许，最好勾上「始终允许」）"
  mkdir -p "$ROOT/.cache/adb-home"
  # adb 的授权密钥放在 .cache/adb-home，下次连同一台投影不用再点允许
  "${DOCKER[@]}" "${RUN[@]}" --platform linux/amd64 -e HOME=/work/.cache/adb-home "$IMG" bash -c '
      set -e
      adb connect '"$ip"' >/dev/null || true
      for i in $(seq 1 40); do
        st=$(adb -s '"$ip"' get-state 2>/dev/null || true)
        [ "$st" = device ] && break
        adb connect '"$ip"' >/dev/null 2>&1 || true
        sleep 3
      done
      if [ "$(adb -s '"$ip"' get-state 2>/dev/null)" != device ]; then
        echo "连不上投影。请确认：1) 投影和电脑在同一个网络；2) 投影打开了 ADB 调试 / 网络调试；3) 投影上点了允许。"
        exit 1
      fi
      sdk=$(adb -s '"$ip"' shell getprop ro.build.version.sdk | tr -d "\r")
      rel=$(adb -s '"$ip"' shell getprop ro.build.version.release | tr -d "\r")
      echo "投影：安卓 $rel（API $sdk）"
      if [ "${sdk:-0}" -lt 21 ]; then echo "这台投影的安卓版本太老（低于 5.0），装不了。"; exit 1; fi
      adb -s '"$ip"' install -r "/work/dist/'"$(basename "$f")"'"
      adb -s '"$ip"' shell monkey -p com.wenpengx.tv -c android.intent.category.LAUNCHER 1 >/dev/null 2>&1 || true
      echo "装好了，已经在投影上打开。第一次打开要输配对码（服务器上运行 sudo /opt/projector-tv/tv.sh pair）。"'
}

cmd_usb() {
  local dir=${1:-}
  [ -n "$dir" ] && [ -d "$dir" ] || { echo "用法：./构建.sh U盘 U盘挂载路径（例如 /media/$USER/U盘名）"; exit 1; }
  local f base
  f=$(latest_apk)
  base=$(basename "$f" .apk)
  cp "$f" "$dir/$base.apk"
  cp "$f" "$dir/$base.apk1"
  sync
  echo "已拷到 $dir：$base.apk 和 $base.apk1"
  echo "极米投影的文件管理里看不到 .apk，就点 .apk1 那个安装。"
}

case "${1:-}" in
  服务器 | server) shift; cmd_server "$@" ;;
  app | App | 应用) shift; cmd_app "$@" ;;
  安装 | install) shift; cmd_install "$@" ;;
  U盘 | u盘 | usb) shift; cmd_usb "$@" ;;
  清理 | clean)
    "${DOCKER[@]}" rmi "$IMG" 2>/dev/null || true
    rm -rf "$ROOT/.cache"
    echo "已清理" ;;
  *) sed -n '2,16p' "$0" | sed 's/^# \{0,1\}//' ;;
esac
