package com.wenpengx.tv.ui

import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.KeyEvent
import android.view.LayoutInflater
import android.view.View
import android.widget.TextView
import android.widget.Toast
import androidx.activity.OnBackPressedCallback
import androidx.fragment.app.Fragment
import androidx.lifecycle.lifecycleScope
import com.wenpengx.tv.App
import com.wenpengx.tv.BuildConfig
import com.wenpengx.tv.R
import com.wenpengx.tv.databinding.ActivityMainBinding
import com.wenpengx.tv.net.Card
import com.wenpengx.tv.update.Updater

/**
 * 主界面：顶部一行分类（焦点停留即切换），下面是该分类的海报墙；整屏背景跟随焦点所在的影片。
 * 从内容区往上回到顶栏时，焦点总是回到当前分类上，不会误切到别的分类。
 */
class MainActivity : BaseActivity() {
    private lateinit var b: ActivityMainBinding
    private val handler = Handler(Looper.getMainLooper())
    private val tabViews = mutableListOf<TextView>()
    private var current = -1
    private var lastBack = 0L

    data class Tab(val key: String, val name: String)

    private val allTabs = listOf(
        Tab("movie", "电影"), Tab("tv", "电视剧"), Tab("variety", "综艺"), Tab("anime", "动漫"),
        Tab("short", "短剧"), Tab("doc", "纪录片"), Tab("sports", "体育"), Tab("adult", "18+"),
        Tab("other", "其他"), Tab("live", "直播"),
    )
    private var tabs: List<Tab> = emptyList()
    private val mineIndex get() = tabs.size // 「我的」排在分类后面
    private val homeIndex = 0 // 打开时停在「电影」，返回键也回到这里

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (!BuildConfig.DEMO && App.instance.token == null) {
            startActivity(Intent(this, PairActivity::class.java))
            finish()
            return
        }
        b = ActivityMainBinding.inflate(layoutInflater)
        setContentView(b.root)

        buildTabs()
        b.navSearch.setOnFocusChangeListener { _, has -> if (has) cancelSelect() }
        b.navSearch.setOnClickListener { startActivity(Intent(this, SearchActivity::class.java)) }
        b.navMine.setOnFocusChangeListener { _, has -> if (has) selectSoon(mineIndex) }
        b.navMine.setOnClickListener { select(mineIndex) }
        b.topBar.current = { currentTabView() }

        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() = onBack()
        })
        select(homeIndex)
        tabViews[homeIndex].requestFocus()
        Updater.checkOnStart(this, lifecycleScope)
    }

    private fun buildTabs() {
        val showAdult = App.instance.adultMode
        tabs = allTabs.filter { showAdult || it.key != "adult" }
        b.tabs.removeAllViews()
        tabViews.clear()
        val inflater = LayoutInflater.from(this)
        val pad = (12 * resources.displayMetrics.density).toInt()
        tabs.forEachIndexed { i, t ->
            val v = inflater.inflate(R.layout.item_chip, b.tabs, false) as TextView
            v.text = t.name
            v.textSize = 17f
            v.setPadding(pad, v.paddingTop, pad, v.paddingBottom)
            v.setOnFocusChangeListener { _, has -> if (has && t.key != "live") selectSoon(i) else if (has) cancelSelect() }
            v.setOnClickListener { if (t.key == "live") openLive() else select(i) }
            b.tabs.addView(v)
            tabViews += v
        }
    }

    /** 18禁开关切换后刷新顶栏分类（当前在「我的」页，保持选中态）。 */
    fun refreshAdultTab() {
        val wasMine = current == mineIndex
        val prevKey = tabs.getOrNull(current)?.key
        buildTabs()
        current = when {
            wasMine -> mineIndex
            prevKey != null -> tabs.indexOfFirst { it.key == prevKey }.takeIf { it >= 0 } ?: homeIndex
            else -> homeIndex
        }
        tabViews.forEachIndexed { j, v -> v.isActivated = j == current }
        b.navMine.isActivated = current == mineIndex
    }

    private fun selectSoon(i: Int) {
        cancelSelect()
        handler.postAtTime({ select(i) }, TAB_TOKEN, SystemClock.uptimeMillis() + 250)
    }

    private fun cancelSelect() = handler.removeCallbacksAndMessages(TAB_TOKEN)

    private fun currentTabView(): View =
        if (current == mineIndex) b.navMine else tabViews[current.coerceIn(0, tabViews.size - 1)]

    private fun openLive() {
        startActivity(Intent(this, LiveActivity::class.java))
    }

    fun select(i: Int) {
        if (i == current || supportFragmentManager.isStateSaved || isFinishing) return
        current = i
        tabViews.forEachIndexed { j, v -> v.isActivated = j == i }
        b.navMine.isActivated = i == mineIndex
        val f: Fragment = if (i == mineIndex) MineFragment() else GridFragment.of(tabs[i].key)
        supportFragmentManager.beginTransaction().setReorderingAllowed(true).replace(R.id.content, f).commitAllowingStateLoss()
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

    private fun onBack() {
        when {
            !b.topBar.hasFocus() -> currentTabView().requestFocus()
            current != homeIndex -> {
                tabViews[homeIndex].requestFocus()
                select(homeIndex)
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
            currentTabView().requestFocus()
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
