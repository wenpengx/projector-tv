#!/bin/bash
# 模拟遥控器走查：首页 -> 分类海报墙 -> 详情 -> 剧集详情 -> 更多 -> 播放，每步截图
APK=$1
OUT=${2:-shots}
mkdir -p "$OUT"
PKG=com.wenpengx.tv.demo
n=0
shot() { n=$((n + 1)); sleep "${2:-3}"; adb exec-out screencap -p > "$OUT/$(printf %02d $n)-$1.png"; echo "截图 $n $1"; }
key() { for k in "$@"; do adb shell input keyevent "$k"; sleep 0.6; done; }

adb shell getprop ro.build.version.release | tr -d '\r' | sed 's/^/安卓 /'
adb shell wm size
# 模拟不同密度的投影（比如 720p 却报 160dpi）：界面应该和 1080p 看起来一样大
if [ -n "${DENSITY:-}" ]; then adb shell wm density "$DENSITY"; sleep 3; fi
adb shell wm density
adb install -r "$APK"
adb shell am start -n $PKG/com.wenpengx.tv.ui.MainActivity
shot movie-launch 15
key DPAD_DOWN DPAD_DOWN
shot rated-row-focused 4
key DPAD_RIGHT DPAD_CENTER
shot unrated-picked 6
key DPAD_LEFT DPAD_CENTER
shot rated-picked-again 6
key DPAD_DOWN DPAD_DOWN DPAD_RIGHT DPAD_RIGHT
shot movie-grid-scrolled 5
key DPAD_UP DPAD_UP
shot back-to-rated-row 3
key DPAD_UP
shot back-to-genres 3
key DPAD_UP
shot back-to-tab 3
key DPAD_RIGHT
shot tv-tab 6
key DPAD_DOWN DPAD_RIGHT DPAD_RIGHT
shot tv-chip-focused-not-picked 4
key DPAD_CENTER
shot tv-chip-picked 6
key DPAD_UP
shot tv-back-to-tab 3
key DPAD_DOWN DPAD_DOWN DPAD_DOWN DPAD_CENTER
shot tv-detail 8
key DPAD_DOWN
shot tv-detail-episodes 3
key BACK MENU DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT
shot short-tab 6
key DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT
shot mine 6
key DPAD_DOWN DPAD_DOWN
shot mine-rows 4
key DPAD_CENTER
shot mine-detail 8
key DPAD_CENTER
shot player-start 25
key DPAD_DOWN
shot player-panel 3
key DPAD_UP DPAD_RIGHT
shot player-panel-lines 3
key BACK BACK BACK
key MENU DPAD_LEFT
shot nav-search-focused 2
key DPAD_CENTER
shot search-open 6
key DPAD_DOWN DPAD_DOWN DPAD_DOWN DPAD_DOWN DPAD_RIGHT DPAD_CENTER
key DPAD_UP DPAD_UP DPAD_RIGHT DPAD_RIGHT DPAD_CENTER
key DPAD_DOWN DPAD_RIGHT DPAD_CENTER
shot search-typed-zpw 5
key DPAD_RIGHT DPAD_RIGHT
shot search-results-focus 4
key DPAD_CENTER
shot seasons-detail 6
key DPAD_DOWN
shot seasons-row-focused 2
key DPAD_RIGHT DPAD_CENTER
shot seasons-second 8
key DPAD_DOWN
shot seasons-second-episodes 2
key BACK BACK
key DPAD_LEFT
shot nav-live-focused 2
key DPAD_CENTER
shot live-open 15
key DPAD_DOWN DPAD_DOWN
shot live-channel-3-preview 10
key DPAD_LEFT DPAD_DOWN
shot live-group-2 4
key DPAD_RIGHT DPAD_CENTER
shot live-full 12
key DPAD_DOWN
shot live-full-next-channel 8
key DPAD_RIGHT
shot live-full-next-line 8
key BACK
shot live-back-to-list 4
key BACK
adb logcat -d -t 400 '*:W' > "$OUT/logcat.txt" || true
echo done
