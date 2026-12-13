package com.wenpengx.tv.ui

import android.view.LayoutInflater
import android.view.View
import android.view.ViewGroup
import androidx.core.content.ContextCompat
import androidx.recyclerview.widget.RecyclerView
import com.wenpengx.tv.R
import com.wenpengx.tv.databinding.ItemPosterBinding
import com.wenpengx.tv.net.Card

/** 海报卡片。获焦：放大 1.1 倍 + 白色细描边，150ms。 */
class PosterAdapter(
    private val widthRes: Int = R.dimen.poster_w,
    private val heightRes: Int = R.dimen.poster_h,
    private val onFocus: (Card, Int) -> Unit = { _, _ -> },
    private val onClick: (Card) -> Unit,
) : RecyclerView.Adapter<PosterAdapter.VH>() {

    val items = mutableListOf<Card>()

    fun submit(list: List<Card>) {
        items.clear()
        items.addAll(list)
        notifyDataSetChanged()
    }

    fun append(list: List<Card>) {
        val start = items.size
        items.addAll(list)
        notifyItemRangeInserted(start, list.size)
    }

    class VH(val b: ItemPosterBinding) : RecyclerView.ViewHolder(b.root)

    override fun getItemCount() = items.size

    override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): VH {
        val b = ItemPosterBinding.inflate(LayoutInflater.from(parent.context), parent, false)
        val res = parent.resources
        b.root.layoutParams = b.root.layoutParams.apply { width = res.getDimensionPixelSize(widthRes) }
        b.frame.layoutParams = b.frame.layoutParams.apply { height = res.getDimensionPixelSize(heightRes) }
        Images.round(b.frame, res.getDimension(R.dimen.radius))
        b.root.pivotY = res.getDimension(heightRes) / 2f
        val vh = VH(b)
        b.root.setOnFocusChangeListener { v, has ->
            val s = if (has) 1.1f else 1f
            v.animate().scaleX(s).scaleY(s).translationZ(if (has) 12f else 0f).setDuration(150).start()
            b.title.setTextColor(ContextCompat.getColor(v.context, if (has) R.color.text else R.color.text2))
            val pos = vh.bindingAdapterPosition
            if (has && pos != RecyclerView.NO_POSITION) onFocus(items[pos], pos)
        }
        b.root.setOnClickListener {
            val pos = vh.bindingAdapterPosition
            if (pos != RecyclerView.NO_POSITION) onClick(items[pos])
        }
        return vh
    }

    override fun onBindViewHolder(h: VH, position: Int) {
        val c = items[position]
        val b = h.b
        b.title.text = c.title
        b.placeholder.text = c.title
        b.sub.text = when {
            c.progress != null && c.progress.epName.isNotBlank() -> "看到 ${c.progress.epName}"
            c.remarks.isNotBlank() -> c.remarks
            c.year > 0 -> c.year.toString()
            else -> ""
        }
        b.score.text = if (c.score > 0) String.format("%.1f", c.score) else ""
        b.badge.visibility = if (c.updated) View.VISIBLE else View.GONE
        val p = c.progress
        if (p != null && p.dur > 0) {
            b.watched.visibility = View.VISIBLE
            b.watched.progress = (p.pos * 1000 / p.dur).toInt().coerceIn(0, 1000)
        } else {
            b.watched.visibility = View.GONE
        }
        b.root.scaleX = 1f
        b.root.scaleY = 1f
        Images.poster(b.poster, c.poster)
    }
}
