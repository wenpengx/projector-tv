package com.wenpengx.tv.ui

/** 毫秒 -> "12:34" 或 "1:02:03"。 */
fun fmtTime(ms: Long): String {
    val s = (ms / 1000).coerceAtLeast(0)
    return if (s >= 3600) String.format("%d:%02d:%02d", s / 3600, s / 60 % 60, s % 60)
    else String.format("%02d:%02d", s / 60, s % 60)
}
