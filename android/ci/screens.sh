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
shot home-launch 15
key DPAD_DOWN
shot home-focus-row1 5
key DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT
shot home-row1-moved 5
key DPAD_DOWN
shot home-row2 5
key MENU DPAD_RIGHT
shot movie-tab 6
key DPAD_DOWN DPAD_DOWN
shot movie-grid 5
key DPAD_DOWN DPAD_RIGHT DPAD_RIGHT
shot movie-grid-row2 5
key DPAD_CENTER
shot movie-detail 8
key BACK MENU DPAD_RIGHT
shot tv-tab 6
key DPAD_DOWN DPAD_DOWN DPAD_CENTER
shot tv-detail 8
key DPAD_DOWN
shot tv-detail-episodes 3
key BACK MENU DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT DPAD_RIGHT
shot more-tab 6
key DPAD_LEFT DPAD_LEFT DPAD_LEFT DPAD_LEFT DPAD_LEFT DPAD_DOWN DPAD_DOWN DPAD_CENTER
shot movie-detail-again 6
key DPAD_CENTER
shot player-start 20
key DPAD_DOWN
shot player-panel 3
key BACK BACK
adb logcat -d -t 400 '*:W' > "$OUT/logcat.txt" || true
echo done
