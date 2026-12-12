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

/**
 * 分类海报墙：第一排小类型，第二排「有评分 / 无评分」（都是按确认键才切换，选中的一直高亮），
 * 下面 6 列海报，滚到底自动加载。有评分的按分数从高到低；这一类还没有评分的片就自动换到「无评分」。
 * 从海报往上回去时，焦点落在当前选中的那个上。
 */
class GridFragment : Fragment() {
    private var _b: FragmentGridBinding? = null
    private val b get() = _b!!
    private val cat get() = requireArguments().getString("cat").orEmpty()
    private val handler = Handler(Looper.getMainLooper())

    private val chips = ChipAdapter(onClick = { i -> pickGenre(i) })
    private val ratedChips = ChipAdapter(onClick = { i -> pickRated(i == 0) })
    private val posters = PosterAdapter(
        widthRes = R.dimen.grid_poster_w,
        heightRes = R.dimen.grid_poster_h,
        onFocus = { c, pos -> onPosterFocus(c, pos) },
        onClick = { c -> (activity as? MainActivity)?.openDetail(c) },
    )

    private var genre = ""
    private var rated = true // true=有评分（高到低），false=无评分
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
        }
        b.grid.apply {
            adapter = posters
            setNumColumns(6)
            setHorizontalSpacing(resources.getDimensionPixelSize(R.dimen.gap) + 4)
            setVerticalSpacing(resources.getDimensionPixelSize(R.dimen.gap) + 4)
            windowAlignment = BaseGridView.WINDOW_ALIGN_LOW_EDGE
            windowAlignmentOffsetPercent = 30f
            setHasFixedSize(true)
        }
        b.rated.apply {
            adapter = ratedChips
            setItemSpacing(6)
        }
        ratedChips.submit(listOf("有评分", "无评分"), 0)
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
        // 小类型那一排记住的是"选中的"，不是刚才路过的，往上回去时落在选中的上面
        _b?.genres?.let { g -> if (chips.selected >= 0 && g.selectedPosition != chips.selected) g.selectedPosition = chips.selected }
        _b?.rated?.let { g -> if (g.selectedPosition != ratedChips.selected) g.selectedPosition = ratedChips.selected }
        if (pos >= posters.items.size - 12) loadMore()
    }

    private fun pickGenre(i: Int) {
        val g = if (i <= 0) "" else chips.items.getOrNull(i) ?: return
        if (g == genre && page > 0) return
        _b?.status?.visibility = View.GONE
        genre = g
        chips.selected = i
        rated = true // 换了小类型，先看有评分的
        ratedChips.selected = 0
        reload()
    }

    private fun pickRated(r: Boolean) {
        if (r == rated && page > 0) return
        _b?.status?.visibility = View.GONE
        rated = r
        ratedChips.selected = if (r) 0 else 1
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
        val rd = rated
        job = viewLifecycleOwner.lifecycleScope.launch {
            val res = runCatching { App.instance.api.titles(cat, g, next, rated = rd) }
            val view = _b ?: return@launch
            if (g != genre || rd != rated) return@launch
            res.onSuccess { r ->
                if (next == 1 && rd && r.items.isEmpty()) {
                    // 这一类还没有评分的片：直接看无评分的
                    pickRated(false)
                    return@onSuccess
                }
                page = next
                more = r.more
                posters.append(r.items)
                view.status.visibility = if (posters.items.isEmpty()) View.VISIBLE else View.GONE
                view.status.text = "这里还没有内容，片库采集中"
            }.onFailure {
                view.status.visibility = View.VISIBLE
                view.status.text = friendlyError(it)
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
