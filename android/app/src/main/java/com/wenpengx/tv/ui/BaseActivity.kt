package com.wenpengx.tv.ui

import android.content.Context
import android.content.res.Configuration
import androidx.appcompat.app.AppCompatActivity
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

/**
 * 所有页面的基类：不管投影是 720p 还是 1080p、4K，系统把屏幕密度报成多少，
 * 界面都按「横向 960dp」来排，看起来大小一样（不会有的投影字特别大、有的特别小）。
 */
open class BaseActivity : AppCompatActivity() {
    override fun attachBaseContext(newBase: Context) {
        super.attachBaseContext(TvScale.wrap(newBase))
    }
}

object TvScale {
    /** 设计宽度：界面按 1920x1080 @ 320dpi（= 960dp 宽）画的。 */
    private const val DESIGN_WIDTH_DP = 960

    fun wrap(base: Context): Context {
        val dm = base.resources.displayMetrics
        val longPx = max(dm.widthPixels, dm.heightPixels)
        val shortPx = min(dm.widthPixels, dm.heightPixels)
        if (longPx <= 0) return base
        val dpi = (longPx * 160f / DESIGN_WIDTH_DP).roundToInt()
        val cur = base.resources.configuration
        if (dpi <= 0 || dpi == cur.densityDpi) return base
        val cfg = Configuration(cur)
        cfg.densityDpi = dpi
        cfg.screenWidthDp = DESIGN_WIDTH_DP
        cfg.screenHeightDp = (shortPx * 160f / dpi).roundToInt()
        cfg.smallestScreenWidthDp = cfg.screenHeightDp
        return base.createConfigurationContext(cfg)
    }
}
