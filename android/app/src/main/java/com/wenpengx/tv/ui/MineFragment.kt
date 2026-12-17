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
import com.wenpengx.tv.BuildConfig
import com.wenpengx.tv.databinding.FragmentMineBinding
import com.wenpengx.tv.update.Updater
import kotlinx.coroutines.async
import com.wenpengx.tv.databinding.ItemRowBinding
import com.wenpengx.tv.net.Card
import com.wenpengx.tv.net.Row
import kotlinx.coroutines.launch

/** 「我的」：上方是焦点影片的大字信息，下方两行：继续观看 / 收藏；右上角检查更新。 */
class MineFragment : Fragment() {
    private var _b: FragmentMineBinding? = null
    private val b get() = _b!!
    private val rowsAdapter = RowsAdapter()

    override fun onCreateView(inflater: LayoutInflater, container: ViewGroup?, savedInstanceState: Bundle?): View {
        _b = FragmentMineBinding.inflate(inflater, container, false)
        return b.root
    }

    override fun onViewCreated(view: View, savedInstanceState: Bundle?) {
        b.rows.apply {
            adapter = rowsAdapter
            windowAlignment = BaseGridView.WINDOW_ALIGN_NO_EDGE
            windowAlignmentOffsetPercent = 0f
            windowAlignmentOffset = 0
            itemAlignmentOffsetPercent = 0f
            setHasFixedSize(true)
        }
        updateAdultToggle()
        b.adultToggle.setOnClickListener {
            App.instance.adultMode = !App.instance.adultMode
            updateAdultToggle()
            (activity as? MainActivity)?.refreshAdultTab()
            load()
        }
        b.update.text = "检查更新 · v${BuildConfig.VERSION_NAME}"
        b.update.setOnClickListener { activity?.let { Updater.check(it, viewLifecycleOwner.lifecycleScope, quiet = false) } }
    }

    private fun updateAdultToggle() {
        val on = App.instance.adultMode
        b.adultToggle.text = if (on) "18禁：开" else "18禁：关"
        b.adultToggle.isActivated = on
    }

    override fun onResume() {
        super.onResume()
        load()
    }

    private fun load() {
        viewLifecycleOwner.lifecycleScope.launch {
            val api = App.instance.api
            val h = async { runCatching { api.history() } }
            val f = async { runCatching { api.favorites() } }
            val hist = h.await()
            val fav = f.await()
            val view = _b ?: return@launch
            if (hist.isFailure && fav.isFailure) {
                view.status.visibility = View.VISIBLE
                view.status.text = friendlyError(hist.exceptionOrNull())
                return@launch
            }
            val rows = listOf(
                Row("history", "继续观看", hist.getOrNull()?.items.orEmpty()),
                Row("fav", "收藏", fav.getOrNull()?.items.orEmpty()),
            ).filter { it.items.isNotEmpty() }
            view.status.visibility = if (rows.isEmpty()) View.VISIBLE else View.GONE
            view.status.text = "还没有看过的片子。看过的会出现在这里，下次接着看"
            rowsAdapter.submit(rows)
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
