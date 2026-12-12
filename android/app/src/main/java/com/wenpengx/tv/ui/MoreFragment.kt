package com.wenpengx.tv.ui

import android.os.Bundle
import android.view.LayoutInflater
import android.view.View
import android.view.ViewGroup
import androidx.fragment.app.Fragment
import androidx.leanback.widget.VerticalGridView
import androidx.lifecycle.lifecycleScope
import androidx.recyclerview.widget.RecyclerView
import com.wenpengx.tv.App
import com.wenpengx.tv.R
import com.wenpengx.tv.databinding.ItemCatBinding
import com.wenpengx.tv.net.Cat
import kotlinx.coroutines.launch

/** 「更多」：顶部栏放不下的大类（纪录片、短剧、体育、伦理、其他）做成大卡片入口。 */
class MoreFragment : Fragment() {
    private val topCats = setOf("movie", "tv", "variety", "anime")
    private val cats = mutableListOf<Cat>()

    override fun onCreateView(inflater: LayoutInflater, container: ViewGroup?, savedInstanceState: Bundle?): View {
        val grid = VerticalGridView(requireContext())
        val edge = resources.getDimensionPixelSize(R.dimen.edge)
        grid.setPadding(edge, edge / 2, edge, edge)
        grid.clipToPadding = false
        grid.clipChildren = false
        grid.setNumColumns(4)
        grid.setHorizontalSpacing(resources.getDimensionPixelSize(R.dimen.gap) + 8)
        grid.setVerticalSpacing(resources.getDimensionPixelSize(R.dimen.gap) + 8)
        grid.setFocusOutAllowed(true, false)
        grid.adapter = adapter
        return grid
    }

    override fun onViewCreated(view: View, savedInstanceState: Bundle?) {
        viewLifecycleOwner.lifecycleScope.launch {
            runCatching { App.instance.api.cats() }.onSuccess { r ->
                cats.clear()
                cats.addAll(r.cats.filter { it.code !in topCats && it.count > 0 })
                adapter.notifyDataSetChanged()
            }
        }
    }

    private val adapter = object : RecyclerView.Adapter<RecyclerView.ViewHolder>() {
        override fun getItemCount() = cats.size
        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): RecyclerView.ViewHolder {
            val cb = ItemCatBinding.inflate(LayoutInflater.from(parent.context), parent, false)
            Images.round(cb.root, resources.getDimension(R.dimen.radius))
            cb.root.setOnFocusChangeListener { v, has ->
                val s = if (has) 1.06f else 1f
                v.animate().scaleX(s).scaleY(s).setDuration(150).start()
            }
            return object : RecyclerView.ViewHolder(cb.root) {}.also { vh ->
                cb.root.setOnClickListener {
                    val p = vh.bindingAdapterPosition
                    if (p != RecyclerView.NO_POSITION) (activity as? MainActivity)?.openCat(cats[p].code)
                }
            }
        }

        override fun onBindViewHolder(holder: RecyclerView.ViewHolder, position: Int) {
            val cb = ItemCatBinding.bind(holder.itemView)
            cb.catName.text = cats[position].name
            cb.catCount.text = "${cats[position].count} 部"
        }
    }
}
