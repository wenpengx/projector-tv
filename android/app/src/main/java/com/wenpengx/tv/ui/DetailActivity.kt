package com.wenpengx.tv.ui

import android.content.Intent
import android.os.Bundle
import android.view.View
import androidx.lifecycle.lifecycleScope
import com.wenpengx.tv.App
import com.wenpengx.tv.R
import com.wenpengx.tv.databinding.ActivityDetailBinding
import com.wenpengx.tv.net.Detail
import kotlinx.coroutines.launch

/** 进入播放器时把详情交过去（分集列表可能很长，不走 Intent）。 */
object Session {
    var detail: Detail? = null
}

/** 详情：左海报，右边片名 + 一行信息 + 三行简介，两个按钮；下方一横排选集（每 50 集一段）。 */
class DetailActivity : BaseActivity() {
    private lateinit var b: ActivityDetailBinding
    private var detail: Detail? = null
    private val id get() = intent.getLongExtra("id", 0)

    private val ranges = ChipAdapter(onFocus = { i -> showRange(i) }, onClick = { i -> showRange(i); b.episodes.focusWhenReady() })
    private val eps = ChipAdapter(layout = R.layout.item_episode, onClick = { i -> play(rangeStart + i) })
    private var rangeStart = 0
    private val seasons = ChipAdapter(onClick = { i -> openSeason(i) })

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        b = ActivityDetailBinding.inflate(layoutInflater)
        setContentView(b.root)
        Images.round(b.poster, resources.getDimension(R.dimen.radius))
        Images.round(b.placeholder, resources.getDimension(R.dimen.radius))
        b.title.text = intent.getStringExtra("title").orEmpty()
        b.placeholder.text = b.title.text
        intent.getStringExtra("poster")?.let {
            Images.poster(b.poster, it)
            Images.backdrop(b.backdrop, it)
        }
        b.epRanges.adapter = ranges
        b.episodes.adapter = eps
        b.seasons.adapter = seasons
        b.episodes.setItemSpacing(0)
        listOf(b.play, b.fav).forEach { v ->
            v.setOnFocusChangeListener { _, has -> v.animate().scaleX(if (has) 1.05f else 1f).scaleY(if (has) 1.05f else 1f).setDuration(150).start() }
        }
        b.play.setOnClickListener { resume() }
        b.fav.setOnClickListener { toggleFav() }
        if (!intent.getBooleanExtra("fromSeason", false)) b.play.requestFocus()
    }

    override fun onResume() {
        super.onResume()
        load()
    }

    private fun load() {
        lifecycleScope.launch {
            runCatching { App.instance.api.detail(id) }
                .onSuccess { bind(it) }
                .onFailure {
                    if (detail == null) {
                        b.status.visibility = View.VISIBLE
                        b.status.text = friendlyError(it)
                    }
                }
        }
    }

    private fun bind(d: Detail) {
        val first = detail == null
        detail = d
        b.status.visibility = View.GONE
        b.title.text = d.title
        b.placeholder.text = d.title
        b.score.text = if (d.score > 0) "★ " + String.format("%.1f", d.score) else ""
        b.score.visibility = if (d.score > 0) View.VISIBLE else View.GONE
        val lang = d.lang.split(',', '，', '/').firstOrNull().orEmpty().trim().takeIf { !d.remarks.contains(it) }.orEmpty()
        b.meta.text = listOf(d.card().meta(), d.remarks, lang).filter { it.isNotBlank() }.joinToString("  ·  ")
        b.people.text = listOfNotNull(
            d.director.takeIf { it.isNotBlank() }?.let { "导演  $it" },
            d.actors.takeIf { it.isNotBlank() }?.let { "主演  " + it.split(',', '，', '/', ' ').filter { s -> s.isNotBlank() }.take(6).joinToString(" / ") },
        ).joinToString("\n")
        b.desc.text = d.desc.ifBlank { "暂无简介" }
        if (first && d.poster.isNotBlank() && intent.getStringExtra("poster").isNullOrBlank()) {
            Images.poster(b.poster, d.poster)
            Images.backdrop(b.backdrop, d.poster)
        }
        val p = d.progress
        val names = d.episodeNames()
        b.play.text = when {
            d.sources.isEmpty() -> "暂时没有可播放的源"
            p != null && d.isSeries -> "▶  继续 ${names.getOrNull(p.ep) ?: "第${p.ep + 1}集"} ${fmtTime(p.pos)}"
            p != null && p.pos > 0 -> "▶  继续播放 ${fmtTime(p.pos)}"
            else -> "▶  播放"
        }
        b.fav.text = if (d.favorite) "♥  已收藏" else "♡  收藏"
        bindSeasons(d, first)
        val showEps = d.isSeries || (names.isNotEmpty() && d.cat in setOf("tv", "variety", "anime", "short"))
        if (showEps) {
            b.epArea.visibility = View.VISIBLE
            val unit = if (d.cat == "variety") "期" else "集"
            b.epLabel.text = "选集 · 共 ${names.size} $unit"
            val rs = names.indices.step(50).map { s -> "${s + 1}-${minOf(s + 50, names.size)}" }
            val cur = (p?.ep ?: 0) / 50
            b.epRanges.visibility = if (rs.size > 1) View.VISIBLE else View.GONE
            if (rs.size > 1 && ranges.items != rs) ranges.submit(rs, cur)
            showRange(cur)
        } else {
            b.epArea.visibility = View.GONE
        }
    }

    /** 多季剧集/综艺/动漫以及电影系列：显示「共 N 季」或「系列 · 共 N 部」，点一下切换。 */
    private fun bindSeasons(d: Detail, first: Boolean) {
        if (d.seasons.size < 2) {
            b.seasonArea.visibility = View.GONE
            return
        }
        val isMovie = d.cat == "movie" || d.seasons.first().label.endsWith("部")
        b.seasonArea.visibility = View.VISIBLE
        b.seasonLabel.text = if (isMovie) "系列 · 共 ${d.seasons.size} 部" else "共 ${d.seasons.size} 季"
        val cur = d.seasons.indexOfFirst { it.current }
        val labels = d.seasons.map { it.label }
        if (seasons.items != labels) seasons.submit(labels, cur)
        if (first && intent.getBooleanExtra("fromSeason", false)) {
            b.seasons.selectedPosition = maxOf(cur, 0)
            b.seasons.focusWhenReady()
        }
    }

    private fun openSeason(i: Int) {
        val s = detail?.seasons?.getOrNull(i) ?: return
        if (s.current) {
            b.play.requestFocus()
            return
        }
        startActivity(
            Intent(this, DetailActivity::class.java).putExtra("id", s.id).putExtra("title", s.title)
                .putExtra("poster", s.poster).putExtra("fromSeason", true)
        )
        overridePendingTransition(0, 0)
        finish()
    }

    private fun showRange(i: Int) {
        val names = detail?.episodeNames() ?: return
        rangeStart = (i * 50).coerceIn(0, maxOf(0, names.size - 1))
        ranges.selected = i
        val p = detail?.progress
        eps.submit(names.subList(rangeStart, minOf(rangeStart + 50, names.size)).map { shortEp(it) }, if (p != null) p.ep - rangeStart else -1)
    }

    /** "第01集" -> "1"、"20240512期" -> "05-12"、"第01期上" -> "1上"，保证一排能看到更多集。 */
    private fun shortEp(n: String): String {
        val t = n.trim()
        Regex("""^(?:第?\s*)?(?:19|20)\d{2}[-./]?(\d{2})[-./]?(\d{2})\s*期?([上下])?$""").find(t)?.let {
            return "${it.groupValues[1]}-${it.groupValues[2]}${it.groupValues[3]}"
        }
        Regex("""^第?\s*0*(\d+)\s*[集话期]?([上下中全])?$""").find(t)?.let {
            return it.groupValues[1] + it.groupValues[2]
        }
        return t
    }

    private fun resume() {
        val d = detail ?: return
        play(d.progress?.ep ?: 0)
    }

    /** 点某一集：如果正是上次看的那集就接着看，否则从头。 */
    private fun play(ep: Int) {
        val d = detail ?: return
        if (d.sources.isEmpty()) return
        Session.detail = d
        val p = d.progress
        val pos = if (p != null && p.ep == ep) p.pos else 0L
        startActivity(Intent(this, PlayerActivity::class.java).putExtra("ep", ep).putExtra("pos", pos))
    }

    private fun toggleFav() {
        val d = detail ?: return
        val on = !d.favorite
        lifecycleScope.launch {
            runCatching { App.instance.api.setFavorite(d.id, on) }.onSuccess {
                detail = d.copy(favorite = on)
                b.fav.text = if (on) "♥  已收藏" else "♡  收藏"
            }
        }
    }
}
