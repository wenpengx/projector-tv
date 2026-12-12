#!/bin/bash
# 模拟遥控器走查：首页 -> 分类海报墙 -> 详情 -> 剧集详情 -> 更多 -> 播放，每步截图
APK=$1
OUT=${2:-shots}
mkdir -p "$OUT"
PKG=com.wenpengx.tv.demo
n=0
shot() { n=$((n + 1)); sleep "${2:-3}"; adb exec-out screencap -p > "$OUT/$(printf %02d $n)-$1.png"; echo "截图 $n $1"; }
key() { for k in "$@"; do adb shell input keyevent "$k"; sleep 0.6; done; }

adb install -r "$APK"
adb shell am start -n $PKG/com.wenpengx.tv.ui.MainActivity
shot movie-launch 15
key DPAD_DOWN DPAD_DOWN
shot movie-grid 5
key DPAD_DOWN DPAD_DOWN DPAD_RIGHT DPAD_RIGHT
shot movie-grid-scrolled 5
key DPAD_UP DPAD_UP DPAD_UP
shot back-to-chips 3
key DPAD_UP
shot back-to-tab 3
key DPAD_RIGHT
shot tv-tab 6
key DPAD_DOWN DPAD_RIGHT DPAD_RIGHT
shot tv-chip-focused-not-picked 4
key DPAD_CENTER
shot tv-chip-picked 6
key DPAD_DOWN DPAD_RIGHT
shot tv-genre-grid 4
key DPAD_UP DPAD_UP
shot tv-back-to-tab 3
key DPAD_DOWN DPAD_DOWN DPAD_CENTER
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
key BACK BACK
adb shell am start -S -n $PKG/com.wenpengx.tv.ui.MainActivity
sleep 14
key DPAD_LEFT
shot top-tab 6
key DPAD_DOWN DPAD_DOWN
shot top-grid 4
key MENU DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT
shot nav-search-focused 2
key DPAD_CENTER
shot search-open 6
key DPAD_DOWN DPAD_DOWN DPAD_DOWN DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_CENTER
key DPAD_DOWN DPAD_LEFT DPAD_LEFT DPAD_LEFT DPAD_LEFT DPAD_LEFT DPAD_CENTER
key DPAD_UP DPAD_UP DPAD_UP DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_CENTER
shot search-typed 5
key DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT
shot search-results-focus 4
key DPAD_CENTER
shot search-detail 6
key BACK BACK
adb logcat -d -t 400 '*:W' > "$OUT/logcat.txt" || true
echo done
