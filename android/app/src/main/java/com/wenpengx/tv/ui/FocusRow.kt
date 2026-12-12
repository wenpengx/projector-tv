package com.wenpengx.tv.ui

import android.content.Context
import android.util.AttributeSet
import android.view.View
import android.widget.LinearLayout

/**
 * 顶部导航栏：焦点从下面（内容区）回来时，只落在「当前选中的那一项」上，
 * 不会因为位置关系落到别的分类、把页面切走。栏内左右移动不受影响。
 */
class FocusRow @JvmOverloads constructor(context: Context, attrs: AttributeSet? = null) : LinearLayout(context, attrs) {
    /** 返回当前选中项（焦点从外面进来时落在它上面）。 */
    var current: (() -> View?)? = null

    override fun addFocusables(views: ArrayList<View>, direction: Int, focusableMode: Int) {
        val target = current?.invoke()
        if (!hasFocus() && target != null && target.isShown && (direction == View.FOCUS_UP || direction == View.FOCUS_DOWN)) {
            views.add(target)
            return
        }
        super.addFocusables(views, direction, focusableMode)
    }
}
