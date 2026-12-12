package com.wenpengx.tv.ui

import android.os.Bundle
import android.view.LayoutInflater
import android.view.View
import android.view.ViewGroup
import androidx.fragment.app.Fragment
import androidx.leanback.widget.BaseGridView
import androidx.lifecycle.lifecycleScope
import androidx.recyclerview.widget.RecyclerView
import com.wenpengx.tv.App
import com.wenpengx.tv.R
import com.wenpengx.tv.databinding.FragmentHomeBinding
import com.wenpengx.tv.databinding.ItemRowBinding
import com.wenpengx.tv.net.Card
import com.wenpengx.tv.net.Row
import kotlinx.coroutines.launch

/** 首页：上方是焦点影片的大字信息，下方 4 行：继续观看 / 热门 / 最新电影 / 最新剧集。 */
class HomeFragment : Fragment() {
    private var _b: FragmentHomeBinding? = null
    private val b get() = _b!!
    private val rowsAdapter = RowsAdapter()

    override fun onCreateView(inflater: LayoutInflater, container: ViewGroup?, savedInstanceState: Bundle?): View {
        _b = FragmentHomeBinding.inflate(inflater, container, false)
        return b.root
    }

    override fun onViewCreated(view: View, savedInstanceState: Bundle?) {
        b.rows.apply {
            adapter = rowsAdapter
            windowAlignment = BaseGridView.WINDOW_ALIGN_NO_EDGE
            windowAlignmentOffsetPercent = 0f
            windowAlignmentOffset = 0
            itemAlignmentOffsetPercent = 0f
            setFocusOutAllowed(true, false)
            setHasFixedSize(true)
        }
    }

    override fun onResume() {
        super.onResume()
        load()
    }

    private fun load() {
        viewLifecycleOwner.lifecycleScope.launch {
            val res = runCatching { App.instance.api.home() }
            val view = _b ?: return@launch
            res.onSuccess { home ->
                val rows = home.rows.filter { it.items.isNotEmpty() }
                if (rows.isEmpty()) {
                    view.status.visibility = View.VISIBLE
                    view.status.text = "片库正在采集，稍后再来看看"
                } else {
                    view.status.visibility = View.GONE
                }
                val first = rowsAdapter.rows.isEmpty()
                rowsAdapter.submit(rows)
                if (first) rows.firstOrNull()?.items?.firstOrNull()?.let { show(it) }
            }.onFailure {
                view.status.visibility = View.VISIBLE
                view.status.text = "连不上片库服务器：${it.message}"
            }
        }
    }

    private fun show(c: Card) {
        val v = _b ?: return
        v.heroTitle.text = c.title
        v.heroScore.text = if (c.score > 0) "★ " + String.format("%.1f", c.score) else ""
        v.heroScore.visibility = if (c.score > 0) View.VISIBLE else View.GONE
        v.heroMeta.text = listOf(c.meta(), c.remarks).filter { it.isNotBlank() }.joinToString("  ·  ")
        v.heroDesc.text = c.desc
        (activity as? MainActivity)?.focusCard(c)
    }

    override fun onDestroyView() {
        _b = null
        super.onDestroyView()
    }

    private inner class RowsAdapter : RecyclerView.Adapter<RowsAdapter.VH>() {
        val rows = mutableListOf<Row>()

        fun submit(list: List<Row>) {
            if (rows.map { it.key to it.items.map { c -> c.id } } == list.map { it.key to it.items.map { c -> c.id } }) return
            rows.clear()
            rows.addAll(list)
            notifyDataSetChanged()
        }

        inner class VH(val rb: ItemRowBinding) : RecyclerView.ViewHolder(rb.root) {
            val posters = PosterAdapter(onFocus = { c, _ -> show(c) }, onClick = { c -> (activity as? MainActivity)?.openDetail(c) })

            init {
                val edge = resources.getDimensionPixelSize(R.dimen.edge)
                rb.rowList.apply {
                    adapter = posters
                    setItemSpacing(resources.getDimensionPixelSize(R.dimen.gap))
                    windowAlignment = BaseGridView.WINDOW_ALIGN_BOTH_EDGE
                    windowAlignmentOffsetPercent = 0f
                    windowAlignmentOffset = edge
                    itemAlignmentOffsetPercent = 0f
                    setHasFixedSize(true)
                }
            }
        }

        override fun getItemCount() = rows.size

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int) =
            VH(ItemRowBinding.inflate(LayoutInflater.from(parent.context), parent, false))

        override fun onBindViewHolder(h: VH, position: Int) {
            val r = rows[position]
            h.rb.rowTitle.text = r.title
            h.posters.submit(r.items)
            h.rb.rowList.selectedPosition = 0
        }
    }
}
