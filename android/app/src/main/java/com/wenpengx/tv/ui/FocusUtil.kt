package com.wenpengx.tv.ui

import android.view.View
import android.view.ViewGroup

/**
 * 列表刚换数据时还没排好，这时要焦点会落空，焦点会跑到别处（各安卓版本表现不一样，8.0 常常碰巧没事，11 就不行）。
 * 等排好了再给，最多等 1 秒。
 */
fun View.focusWhenReady(tries: Int = 20) {
    if (hasFocus()) return
    val ready = this !is ViewGroup || childCount > 0
    if (ready && requestFocus()) return
    if (tries > 0) postDelayed({ focusWhenReady(tries - 1) }, 50)
}
