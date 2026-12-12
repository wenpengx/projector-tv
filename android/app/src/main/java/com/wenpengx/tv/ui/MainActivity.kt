package com.wenpengx.tv.ui

import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.KeyEvent
import android.view.LayoutInflater
import android.widget.TextView
import android.widget.Toast
import androidx.activity.OnBackPressedCallback
import androidx.appcompat.app.AppCompatActivity
import androidx.fragment.app.Fragment
import com.wenpengx.tv.App
import com.wenpengx.tv.BuildConfig
import com.wenpengx.tv.R
import com.wenpengx.tv.databinding.ActivityMainBinding
import com.wenpengx.tv.net.Card

/**
 * 主界面：顶部一行导航（焦点停留即切换），下面是内容；整屏背景跟随焦点所在的影片。
 */
class MainActivity : AppCompatActivity() {
    private lateinit var b: ActivityMainBinding
    private val handler = Handler(Looper.getMainLooper())
    private val tabViews = mutableListOf<TextView>()
    private var current = -1
    private var lastBack = 0L

    data class Tab(val key: String, val name: String)

    private val tabs = listOf(
        Tab("home", "首页"), Tab("movie", "电影"), Tab("tv", "电视剧"), Tab("variety", "综艺"),
        Tab("anime", "动漫"), Tab("live", "直播"), Tab("more", "更多"),
    )

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (!BuildConfig.DEMO && App.instance.token == null) {
            startActivity(Intent(this, PairActivity::class.java))
            finish()
            return
        }
        b = ActivityMainBinding.inflate(layoutInflater)
        setContentView(b.root)

        val inflater = LayoutInflater.from(this)
        tabs.forEachIndexed { i, t ->
            val v = inflater.inflate(R.layout.item_chip, b.tabs, false) as TextView
            v.text = t.name
            v.textSize = 17f
            v.setOnFocusChangeListener { _, has ->
                if (has) {
                    handler.removeCallbacksAndMessages(TAB_TOKEN)
                    if (t.key != "live") handler.postAtTime({ select(i) }, TAB_TOKEN, android.os.SystemClock.uptimeMillis() + 220)
                }
            }
            v.setOnClickListener { if (t.key == "live") openLive() else select(i) }
            b.tabs.addView(v)
            tabViews += v
        }
        b.navSearch.setOnClickListener { Toast.makeText(this, "搜索马上就来", Toast.LENGTH_SHORT).show() }
        b.navMine.setOnClickListener { Toast.makeText(this, "「我的」马上就来", Toast.LENGTH_SHORT).show() }

        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() = onBack()
        })
        select(0)
        tabViews[0].requestFocus()
    }

    private fun openLive() {
        Toast.makeText(this, "直播马上就来", Toast.LENGTH_SHORT).show()
    }

    fun select(i: Int) {
        if (i == current) return
        current = i
        tabViews.forEachIndexed { j, v -> v.isActivated = j == i }
        val t = tabs[i]
        val f: Fragment = when (t.key) {
            "home" -> HomeFragment()
            "more" -> MoreFragment()
            else -> GridFragment.of(t.key)
        }
        supportFragmentManager.popBackStack(null, androidx.fragment.app.FragmentManager.POP_BACK_STACK_INCLUSIVE)
        supportFragmentManager.beginTransaction().setReorderingAllowed(true).replace(R.id.content, f).commit()
    }

    /** 从「更多」进入某个大类。 */
    fun openCat(code: String) {
        supportFragmentManager.beginTransaction().setReorderingAllowed(true)
            .replace(R.id.content, GridFragment.of(code)).addToBackStack(code).commit()
    }

    private val backdropRunnable = Runnable { pendingBackdrop?.let { Images.backdrop(b.backdrop, it) } }
    private var pendingBackdrop: String? = null

    /** 焦点停在某部片上：稍等一下再换背景，避免快速移动时频繁加载。 */
    fun focusCard(c: Card) {
        if (c.poster.isBlank() || c.poster == pendingBackdrop) return
        pendingBackdrop = c.poster
        handler.removeCallbacks(backdropRunnable)
        handler.postDelayed(backdropRunnable, 280)
    }

    fun openDetail(c: Card) {
        startActivity(Intent(this, DetailActivity::class.java).putExtra("id", c.id).putExtra("poster", c.poster).putExtra("title", c.title))
    }

    private fun topBarHasFocus() = b.topBar.hasFocus()

    private fun onBack() {
        when {
            !topBarHasFocus() && supportFragmentManager.backStackEntryCount > 0 -> supportFragmentManager.popBackStack()
            !topBarHasFocus() -> tabViews[current.coerceAtLeast(0)].requestFocus()
            current != 0 -> {
                tabViews[0].requestFocus()
                select(0)
            }
            System.currentTimeMillis() - lastBack < 2000 -> finish()
            else -> {
                lastBack = System.currentTimeMillis()
                Toast.makeText(this, "再按一次返回退出", Toast.LENGTH_SHORT).show()
            }
        }
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent?): Boolean {
        if (keyCode == KeyEvent.KEYCODE_MENU) {
            tabViews[current.coerceAtLeast(0)].requestFocus()
            return true
        }
        return super.onKeyDown(keyCode, event)
    }

    override fun onDestroy() {
        handler.removeCallbacksAndMessages(null)
        super.onDestroy()
    }

    companion object {
        private val TAB_TOKEN = Any()
    }
}
