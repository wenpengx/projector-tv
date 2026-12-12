package com.wenpengx.tv.ui

import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.LayoutInflater
import android.view.View
import android.view.ViewGroup
import androidx.fragment.app.Fragment
import androidx.leanback.widget.BaseGridView
import androidx.lifecycle.lifecycleScope
import com.wenpengx.tv.App
import com.wenpengx.tv.R
import com.wenpengx.tv.databinding.FragmentGridBinding
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/** 分类海报墙：顶部一排小类型（单选），下面 6 列海报，按最近更新排序，滚到底自动加载。 */
class GridFragment : Fragment() {
    private var _b: FragmentGridBinding? = null
    private val b get() = _b!!
    private val cat get() = requireArguments().getString("cat").orEmpty()
    private val handler = Handler(Looper.getMainLooper())

    private val chips = ChipAdapter(onFocus = { i -> handler.removeCallbacksAndMessages(null); handler.postDelayed({ pickGenre(i) }, 400) }, onClick = { i -> pickGenre(i) })
    private val posters = PosterAdapter(
        widthRes = R.dimen.grid_poster_w,
        heightRes = R.dimen.grid_poster_h,
        onFocus = { c, pos -> onPosterFocus(c, pos) },
        onClick = { c -> (activity as? MainActivity)?.openDetail(c) },
    )

    private var genre = ""
    private var page = 0
    private var more = true
    private var job: Job? = null

    override fun onCreateView(inflater: LayoutInflater, container: ViewGroup?, savedInstanceState: Bundle?): View {
        _b = FragmentGridBinding.inflate(inflater, container, false)
        return b.root
    }

    override fun onViewCreated(view: View, savedInstanceState: Bundle?) {
        b.genres.apply {
            adapter = chips
            setItemSpacing(6)
            setFocusOutAllowed(true, true)
        }
        b.grid.apply {
            adapter = posters
            setNumColumns(6)
            setHorizontalSpacing(resources.getDimensionPixelSize(R.dimen.gap) + 4)
            setVerticalSpacing(resources.getDimensionPixelSize(R.dimen.gap) + 4)
            windowAlignment = BaseGridView.WINDOW_ALIGN_LOW_EDGE
            windowAlignmentOffsetPercent = 30f
            setFocusOutAllowed(true, false)
            setHasFixedSize(true)
        }
        chips.submit(listOf("全部"), 0)
        viewLifecycleOwner.lifecycleScope.launch {
            runCatching { App.instance.api.genres(cat) }.onSuccess { g ->
                chips.submit(listOf("全部") + g.genres, 0)
            }
        }
        reload()
    }

    private fun onPosterFocus(c: com.wenpengx.tv.net.Card, pos: Int) {
        (activity as? MainActivity)?.focusCard(c)
        if (pos >= posters.items.size - 12) loadMore()
    }

    private fun pickGenre(i: Int) {
        val g = if (i <= 0) "" else chips.items.getOrNull(i) ?: return
        if (g == genre && page > 0) return
        genre = g
        chips.selected = i
        reload()
    }

    private fun reload() {
        job?.cancel()
        page = 0
        more = true
        posters.submit(emptyList())
        loadMore(force = true)
    }

    private fun loadMore(force: Boolean = false) {
        if (!more || (!force && job?.isActive == true)) return
        val next = page + 1
        val g = genre
        job = viewLifecycleOwner.lifecycleScope.launch {
            val res = runCatching { App.instance.api.titles(cat, g, next) }
            val view = _b ?: return@launch
            if (g != genre) return@launch
            res.onSuccess { r ->
                page = next
                more = r.more
                posters.append(r.items)
                view.status.visibility = if (posters.items.isEmpty()) View.VISIBLE else View.GONE
                view.status.text = "这里还没有内容，片库采集中"
            }.onFailure {
                view.status.visibility = View.VISIBLE
                view.status.text = "加载失败：${it.message}"
            }
        }
    }

    override fun onDestroyView() {
        handler.removeCallbacksAndMessages(null)
        _b = null
        super.onDestroyView()
    }

    companion object {
        fun of(cat: String) = GridFragment().apply { arguments = Bundle().apply { putString("cat", cat) } }
    }
}
