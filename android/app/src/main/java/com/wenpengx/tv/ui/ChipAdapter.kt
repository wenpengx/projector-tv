package com.wenpengx.tv.ui

import android.view.LayoutInflater
import android.view.ViewGroup
import android.widget.TextView
import androidx.recyclerview.widget.RecyclerView
import com.wenpengx.tv.R

/** 文字标签/按钮列表（小类型、选集、分段、面板）。selected 的那个处于 activated 状态。 */
class ChipAdapter(
    private val layout: Int = R.layout.item_chip,
    private val onFocus: (Int) -> Unit = {},
    private val onClick: (Int) -> Unit,
) : RecyclerView.Adapter<ChipAdapter.VH>() {

    var items: List<String> = emptyList()
        private set
    private var rv: RecyclerView? = null

    /** 选中项。焦点回调里也会改它（列表可能正在布局），所以直接改可见项的状态，不走 notify。 */
    var selected = -1
        set(v) {
            field = v
            val list = rv ?: return
            for (i in 0 until list.childCount) {
                val child = list.getChildAt(i)
                val pos = list.getChildAdapterPosition(child)
                if (pos != RecyclerView.NO_POSITION) child.isActivated = pos == v
            }
        }

    override fun onAttachedToRecyclerView(recyclerView: RecyclerView) {
        rv = recyclerView
    }

    override fun onDetachedFromRecyclerView(recyclerView: RecyclerView) {
        if (rv === recyclerView) rv = null
    }

    fun submit(list: List<String>, sel: Int = -1) {
        items = list
        selected = sel
        notifyDataSetChanged()
    }

    class VH(val t: TextView) : RecyclerView.ViewHolder(t)

    override fun getItemCount() = items.size

    override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): VH {
        val t = LayoutInflater.from(parent.context).inflate(layout, parent, false) as TextView
        val vh = VH(t)
        t.setOnFocusChangeListener { _, has ->
            val p = vh.bindingAdapterPosition
            if (has && p != RecyclerView.NO_POSITION) onFocus(p)
        }
        t.setOnClickListener {
            val p = vh.bindingAdapterPosition
            if (p != RecyclerView.NO_POSITION) onClick(p)
        }
        return vh
    }

    override fun onBindViewHolder(h: VH, position: Int) {
        h.t.text = items[position]
        h.t.isActivated = position == selected
    }
}
