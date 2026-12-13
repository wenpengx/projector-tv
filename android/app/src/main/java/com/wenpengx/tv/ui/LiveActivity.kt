package com.wenpengx.tv.ui

import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup
import android.view.WindowManager
import androidx.activity.OnBackPressedCallback
import androidx.annotation.OptIn
import androidx.lifecycle.lifecycleScope
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.ui.PlayerView
import androidx.recyclerview.widget.RecyclerView
import com.wenpengx.tv.App
import com.wenpengx.tv.databinding.ActivityLiveBinding
import com.wenpengx.tv.databinding.ItemLiveChannelBinding
import com.wenpengx.tv.net.LiveChannel
import com.wenpengx.tv.net.LiveGroup
import com.wenpengx.tv.play.LineTester
import kotlinx.coroutines.launch

/**
 * 电视直播。列表模式：左边分组（央视/卫视/地方…），中间是台，右边是焦点所在台的小画面；
 * 确认进全屏。全屏：↑↓ 换台，←→ 换线路，确认显示台名，返回回到列表。
 * 一条线路打不开或卡住 12 秒，自动换下一条；都不行就提示换台。记住上次看的台。
 */
@OptIn(UnstableApi::class)
class LiveActivity : BaseActivity() {
    private lateinit var b: ActivityLiveBinding
    private lateinit var player: ExoPlayer
    private val handler = Handler(Looper.getMainLooper())

    private var groups: List<LiveGroup> = emptyList()
    private var shownGroup = -1
    private var playing: LiveChannel? = null
    private var line = 0
    private val tried = mutableSetOf<Int>()   // 自动换线时已经试过的线路
    private var asProgressive = false          // 猜成 m3u8 失败后，同一地址再按普通流试一次
    private var full = false

    private val groupAdapter = ChipAdapter(
        onFocus = { i -> handler.removeCallbacks(groupRunnable); pendingGroup = i; handler.postDelayed(groupRunnable, 150) },
        onClick = { i -> showGroup(i); b.channels.focusWhenReady() },
    )
    private var pendingGroup = 0
    private val groupRunnable = Runnable { showGroup(pendingGroup) }

    private val chAdapter = ChannelAdapter()
    private var pendingPreview: LiveChannel? = null
    private val previewRunnable = Runnable { pendingPreview?.let { if (it != playing) playChannel(it) } }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        b = ActivityLiveBinding.inflate(layoutInflater)
        setContentView(b.root)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)

        val http = OkHttpDataSource.Factory(App.instance.net.callFactory).setUserAgent(LineTester.UA)
        // 投影芯片的硬解码器有时打不开某些流：允许自动换用其他解码器
        val renderers = DefaultRenderersFactory(this).setEnableDecoderFallback(true)
        player = ExoPlayer.Builder(this, renderers).setMediaSourceFactory(DefaultMediaSourceFactory(http)).build()
        player.addListener(listener)
        b.preview.player = player

        b.groups.adapter = groupAdapter
        b.groups.setItemSpacing(6)
        b.channels.adapter = chAdapter
        b.previewBox.setOnClickListener { if (playing != null) enterFull() }

        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (full) exitFull() else finish()
            }
        })
        load()
    }

    private fun load() {
        b.status.visibility = View.VISIBLE
        b.status.text = "正在加载电视台…"
        lifecycleScope.launch {
            val res = runCatching { App.instance.api.live() }
            res.onSuccess { r ->
                groups = r.groups.filter { it.channels.isNotEmpty() }
                if (groups.isEmpty()) {
                    b.status.text = "电视台还在准备，稍后再来"
                    return@onSuccess
                }
                b.status.visibility = View.GONE
                groupAdapter.submit(groups.map { it.name }, 0)
                // 接着看上次的台
                val last = App.instance.prefs.getString("live_last", null)
                val gi = groups.indexOfFirst { g -> g.channels.any { it.name == last } }.takeIf { it >= 0 } ?: 0
                showGroup(gi)
                val ci = groups[gi].channels.indexOfFirst { it.name == last }.coerceAtLeast(0)
                b.channels.selectedPosition = ci
                b.channels.focusWhenReady()
                playChannel(groups[gi].channels[ci])
            }.onFailure {
                b.status.text = friendlyError(it)
            }
        }
    }

    private fun showGroup(i: Int) {
        if (i == shownGroup || i !in groups.indices) return
        shownGroup = i
        groupAdapter.selected = i
        b.groups.selectedPosition = i
        chAdapter.items = groups[i].channels
        chAdapter.notifyDataSetChanged()
        val pi = groups[i].channels.indexOf(playing)
        b.channels.selectedPosition = if (pi >= 0) pi else 0
    }

    // ---------- 播放 ----------

    private fun playChannel(c: LiveChannel) {
        if (c == playing) return
        playing = c
        line = 0
        tried.clear()
        App.instance.prefs.edit().putString("live_last", c.name).apply()
        startLine(fresh = true)
        markPlaying()
    }

    private fun startLine(fresh: Boolean = false) {
        val c = playing ?: return
        val u = c.urls.getOrNull(line) ?: return
        if (fresh) asProgressive = false
        handler.removeCallbacks(stall)
        val item = MediaItem.Builder().setUri(u)
            .apply { if (!asProgressive && looksHls(u)) setMimeType(MimeTypes.APPLICATION_M3U8) }
            .build()
        player.setMediaItem(item)
        player.prepare()
        player.playWhenReady = true
        updateInfo()
    }

    /** 地址看不出格式时多半是 m3u8（各种 php/跳转），明确是 flv/mp4/ts 或组播转发的按普通流。 */
    private fun looksHls(u: String): Boolean {
        val l = u.lowercase().substringBefore('?')
        if (l.contains(".m3u8") || l.contains(".m3u")) return true
        return !(l.endsWith(".flv") || l.endsWith(".mp4") || l.endsWith(".ts") || l.contains("/rtp/") || l.contains("/udp/"))
    }

    private val stall = Runnable { autoNextLine("卡住了") }

    private val listener = object : Player.Listener {
        override fun onPlaybackStateChanged(state: Int) {
            val loading = state == Player.STATE_BUFFERING
            (if (full) b.fullLoading else b.previewLoading).visibility = if (loading) View.VISIBLE else View.GONE
            (if (full) b.previewLoading else b.fullLoading).visibility = View.GONE
            handler.removeCallbacks(stall)
            if (loading && player.playWhenReady) handler.postDelayed(stall, 12_000)
            if (state == Player.STATE_READY) updateInfo()
        }

        override fun onPlayerError(error: PlaybackException) {
            if (error.errorCode == PlaybackException.ERROR_CODE_BEHIND_LIVE_WINDOW) {
                player.seekToDefaultPosition()
                player.prepare()
                return
            }
            val u = playing?.urls?.getOrNull(line).orEmpty()
            if (!asProgressive && looksHls(u) && !u.lowercase().contains(".m3u")) {
                asProgressive = true // 再按普通流试一次同一个地址
                startLine()
                return
            }
            autoNextLine("打不开")
        }
    }

    /** 自动换线：按顺序找没试过的；都试过了就停下提示。 */
    private fun autoNextLine(why: String) {
        val c = playing ?: return
        tried += line
        val n = (1 until c.urls.size).map { (line + it) % c.urls.size }.firstOrNull { it !in tried }
        if (n == null) {
            player.stop()
            b.previewLoading.visibility = View.GONE
            b.fullLoading.visibility = View.GONE
            toast("「${c.name}」现在看不了，换个台试试")
            updateInfo(dead = true)
            return
        }
        toast("线路 ${line + 1} $why，换到线路 ${n + 1}")
        line = n
        startLine(fresh = true)
    }

    /** 手动换线：←→ 在全部线路里转。 */
    private fun switchLine(d: Int) {
        val c = playing ?: return
        if (c.urls.size <= 1) {
            toast("这个台只有一条线路")
            return
        }
        tried.clear()
        line = (line + d + c.urls.size) % c.urls.size
        startLine(fresh = true)
        showOsd()
    }

    /** 全屏时 ↑↓ 换台：按列表顺序，跨分组。 */
    private fun switchChannel(d: Int) {
        val all = groups.flatMap { it.channels }
        if (all.isEmpty()) return
        val i = all.indexOf(playing)
        val next = all[(i + d + all.size) % all.size]
        playChannel(next)
        val gi = groups.indexOfFirst { next in it.channels }
        showGroup(gi)
        showOsd()
    }

    // ---------- 全屏 ----------

    private fun enterFull() {
        if (full) return
        full = true
        b.full.visibility = View.VISIBLE
        PlayerView.switchTargetView(player, b.preview, b.full)
        b.listPane.visibility = View.INVISIBLE
        b.previewLoading.visibility = View.GONE
        b.fullLoading.visibility = if (player.playbackState == Player.STATE_BUFFERING) View.VISIBLE else View.GONE
        showOsd()
    }

    private fun exitFull() {
        full = false
        PlayerView.switchTargetView(player, b.full, b.preview)
        b.full.visibility = View.GONE
        b.fullLoading.visibility = View.GONE
        b.osd.visibility = View.GONE
        b.listPane.visibility = View.VISIBLE
        playing?.let { p ->
            val gi = groups.indexOfFirst { p in it.channels }
            showGroup(gi)
            b.channels.selectedPosition = groups.getOrNull(gi)?.channels?.indexOf(p)?.coerceAtLeast(0) ?: 0
        }
        b.channels.focusWhenReady()
        updateInfo()
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (full && event.action == KeyEvent.ACTION_DOWN) {
            when (event.keyCode) {
                KeyEvent.KEYCODE_DPAD_UP, KeyEvent.KEYCODE_CHANNEL_UP -> switchChannel(-1)
                KeyEvent.KEYCODE_DPAD_DOWN, KeyEvent.KEYCODE_CHANNEL_DOWN -> switchChannel(1)
                KeyEvent.KEYCODE_DPAD_LEFT -> switchLine(-1)
                KeyEvent.KEYCODE_DPAD_RIGHT -> switchLine(1)
                KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_ENTER -> showOsd()
                KeyEvent.KEYCODE_MENU -> exitFull()
                else -> return super.dispatchKeyEvent(event)
            }
            return true
        }
        return super.dispatchKeyEvent(event)
    }

    // ---------- 文字 ----------

    private fun numberOf(c: LiveChannel): Int {
        val g = groups.firstOrNull { c in it.channels } ?: return 0
        return g.channels.indexOf(c) + 1
    }

    private fun updateInfo(dead: Boolean = false) {
        val c = playing ?: return
        b.chName.text = c.name
        b.chInfo.text = when {
            dead -> "暂时看不了，换个台试试"
            c.urls.size > 1 -> "线路 ${line + 1} / ${c.urls.size}"
            else -> "1 条线路"
        }
        if (full && b.osd.visibility == View.VISIBLE) fillOsd()
    }

    private fun fillOsd() {
        val c = playing ?: return
        b.osdName.text = "${numberOf(c)}  ${c.name}"
        b.osdInfo.text = if (c.urls.size > 1) "线路 ${line + 1} / ${c.urls.size}　←→ 换线路　↑↓ 换台" else "↑↓ 换台"
    }

    private val hideOsd = Runnable { b.osd.visibility = View.GONE }

    private fun showOsd() {
        fillOsd()
        b.osd.visibility = View.VISIBLE
        handler.removeCallbacks(hideOsd)
        handler.postDelayed(hideOsd, 4000)
    }

    private val hideToast = Runnable { b.toast.visibility = View.GONE }

    private fun toast(msg: String) {
        b.toast.text = msg
        b.toast.visibility = View.VISIBLE
        handler.removeCallbacks(hideToast)
        handler.postDelayed(hideToast, 3000)
    }

    /** 正在播的台前面打个 ▶（直接改看得见的几行，不整表刷新）。 */
    private fun markPlaying() {
        val rv = b.channels
        for (i in 0 until rv.childCount) {
            val h = rv.getChildViewHolder(rv.getChildAt(i)) as? ChannelAdapter.VH ?: continue
            h.bindMark()
        }
    }

    inner class ChannelAdapter : RecyclerView.Adapter<ChannelAdapter.VH>() {
        var items: List<LiveChannel> = emptyList()

        inner class VH(val v: ItemLiveChannelBinding) : RecyclerView.ViewHolder(v.root) {
            fun bindMark() {
                val c = items.getOrNull(bindingAdapterPosition) ?: return
                v.num.text = if (c == playing) "▶" else (bindingAdapterPosition + 1).toString()
            }
        }

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int) =
            VH(ItemLiveChannelBinding.inflate(layoutInflater, parent, false))

        override fun getItemCount() = items.size

        override fun onBindViewHolder(h: VH, position: Int) {
            val c = items[position]
            h.v.name.text = c.name
            h.v.num.text = if (c == playing) "▶" else (position + 1).toString()
            h.v.root.setOnClickListener {
                playChannel(c)
                enterFull()
            }
            h.v.root.setOnFocusChangeListener { _, has ->
                if (has) {
                    pendingPreview = c
                    handler.removeCallbacks(previewRunnable)
                    handler.postDelayed(previewRunnable, 600)
                }
            }
        }
    }

    override fun onResume() {
        super.onResume()
        if (playing != null && player.playbackState != Player.STATE_IDLE) {
            player.seekToDefaultPosition() // 直播回到最新
            player.playWhenReady = true
        }
    }

    override fun onPause() {
        player.playWhenReady = false
        super.onPause()
    }

    override fun onDestroy() {
        handler.removeCallbacksAndMessages(null)
        player.release()
        super.onDestroy()
    }
}
