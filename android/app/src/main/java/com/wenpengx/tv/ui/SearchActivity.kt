package com.wenpengx.tv.ui

import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.Gravity
import android.view.KeyEvent
import android.view.LayoutInflater
import android.view.View
import android.widget.GridLayout
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import androidx.leanback.widget.BaseGridView
import androidx.lifecycle.lifecycleScope
import com.wenpengx.tv.App
import com.wenpengx.tv.R
import com.wenpengx.tv.databinding.ActivitySearchBinding
import com.wenpengx.tv.net.Card
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * 搜索：左边一块遥控器键盘（字母、数字、删除、清空），输片名首字母或全拼；
 * 右边边输边出结果，没输入时显示热门。结果按确认进详情。
 */
class SearchActivity : AppCompatActivity() {
    private lateinit var b: ActivitySearchBinding
    private val handler = Handler(Looper.getMainLooper())
    private var q = ""
    private var job: Job? = null

    private val results = PosterAdapter(
        widthRes = R.dimen.grid_poster_w,
        heightRes = R.dimen.grid_poster_h,
        onFocus = { c, _ -> focusCard(c) },
        onClick = { c -> openDetail(c) },
    )

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        b = ActivitySearchBinding.inflate(layoutInflater)
        setContentView(b.root)
        b.results.apply {
            adapter = results
            setNumColumns(4)
            setHorizontalSpacing(resources.getDimensionPixelSize(R.dimen.gap) + 4)
            setVerticalSpacing(resources.getDimensionPixelSize(R.dimen.gap) + 4)
            windowAlignment = BaseGridView.WINDOW_ALIGN_LOW_EDGE
            windowAlignmentOffsetPercent = 30f
        }
        buildKeys()
        load()
    }

    private fun buildKeys() {
        val inflater = LayoutInflater.from(this)
        val d = resources.displayMetrics.density
        val size = (40 * d).toInt()
        val m = (3 * d).toInt()
        val chars = ('A'..'Z').map { it.toString() } + ('0'..'9').map { it.toString() }
        fun key(text: String, row: Int, col: Int, span: Int, onClick: () -> Unit): TextView {
            val v = inflater.inflate(R.layout.item_chip, b.keys, false) as TextView
            v.text = text
            v.gravity = Gravity.CENTER
            v.setPadding(0, 0, 0, 0)
            v.textSize = if (text.length == 1) 18f else 15f
            v.setOnClickListener { onClick() }
            val lp = GridLayout.LayoutParams(GridLayout.spec(row), GridLayout.spec(col, span))
            lp.width = size * span + 2 * m * (span - 1)
            lp.height = size
            lp.setMargins(m, m, m, m)
            b.keys.addView(v, lp)
            return v
        }
        val first = chars.mapIndexed { i, c -> key(c, i / 6, i % 6, 1) { type(c) } }.first()
        val row = chars.size / 6
        key("删除", row, 0, 3) { setQuery(q.dropLast(1)) }
        key("清空", row, 3, 3) { setQuery("") }
        first.requestFocus()
    }

    private fun type(s: String) {
        if (q.length < 20) setQuery(q + s)
    }

    private fun setQuery(s: String) {
        if (s == q) return
        q = s
        b.query.text = q
        load()
    }

    /** 边输边搜：停顿一下再发请求，前一个没回来的直接作废。 */
    private fun load() {
        job?.cancel()
        val text = q
        job = lifecycleScope.launch {
            if (text.isNotEmpty()) delay(350)
            val res = try {
                Result.success(if (text.isEmpty()) App.instance.api.hot() else App.instance.api.search(text.lowercase()))
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                Result.failure(e)
            }
            res.onSuccess { r ->
                results.submit(r.items)
                b.results.selectedPosition = 0
                b.label.text = when {
                    text.isEmpty() -> "大家都在看"
                    r.items.isEmpty() -> "没找到"
                    else -> "找到 ${r.items.size} 部"
                }
                b.status.visibility = if (r.items.isEmpty()) View.VISIBLE else View.GONE
                b.status.text = if (text.isEmpty()) "输入首字母开始搜索" else "没找到「$text」，换个首字母或全拼试试"
            }.onFailure {
                results.submit(emptyList())
                b.label.text = "搜索"
                b.status.visibility = View.VISIBLE
                b.status.text = friendlyError(it)
            }
        }
    }

    private val backdropRunnable = Runnable { pendingBackdrop?.let { Images.backdrop(b.backdrop, it) } }
    private var pendingBackdrop: String? = null

    private fun focusCard(c: Card) {
        if (c.poster.isBlank() || c.poster == pendingBackdrop) return
        pendingBackdrop = c.poster
        handler.removeCallbacks(backdropRunnable)
        handler.postDelayed(backdropRunnable, 280)
    }

    private fun openDetail(c: Card) {
        startActivity(Intent(this, DetailActivity::class.java).putExtra("id", c.id).putExtra("poster", c.poster).putExtra("title", c.title))
    }

    /** 接了键盘或遥控器带数字键时，也能直接按键输入。 */
    override fun onKeyDown(keyCode: Int, event: KeyEvent?): Boolean {
        when (keyCode) {
            in KeyEvent.KEYCODE_A..KeyEvent.KEYCODE_Z -> type(('A' + (keyCode - KeyEvent.KEYCODE_A)).toString())
            in KeyEvent.KEYCODE_0..KeyEvent.KEYCODE_9 -> type(('0' + (keyCode - KeyEvent.KEYCODE_0)).toString())
            KeyEvent.KEYCODE_DEL -> setQuery(q.dropLast(1))
            else -> return super.onKeyDown(keyCode, event)
        }
        return true
    }

    override fun onDestroy() {
        handler.removeCallbacksAndMessages(null)
        super.onDestroy()
    }
}
