package com.wenpengx.tv.ui

import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.KeyEvent
import android.view.View
import androidx.annotation.OptIn
import androidx.lifecycle.lifecycleScope
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import com.wenpengx.tv.App
import com.wenpengx.tv.R
import com.wenpengx.tv.databinding.ActivityPlayerBinding
import com.wenpengx.tv.net.Detail
import com.wenpengx.tv.net.Episode
import com.wenpengx.tv.net.Skip
import com.wenpengx.tv.play.LineTester
import kotlinx.coroutines.launch

/**
 * 播放器。遥控器：确认=暂停/继续，左右=快退快进（按住加速），下=选集/换源/片头片尾，返回=退出。
 * 自动：开播前给各线路测速选最快的；下一集、跳片头片尾；
 * 报错、卡住 10 秒、或 3 分钟内卡顿 3 次就换下一条线路（按测速排序）；每 10 秒回存进度。
 */
@OptIn(UnstableApi::class)
class PlayerActivity : BaseActivity() {
    private lateinit var b: ActivityPlayerBinding
    private lateinit var player: ExoPlayer
    private lateinit var d: Detail
    private val handler = Handler(Looper.getMainLooper())

    private var src = 0
    private var ep = 0
    private var skip = Skip()
    private val failed = mutableSetOf<Int>()
    private var order: List<Int> = emptyList()        // 线路按速度排好的顺序
    private val speeds = mutableMapOf<Int, Long>()     // 测速结果，-1 表示测速失败
    private val rebuffers = ArrayDeque<Long>()          // 最近几次卡顿的时间
    private var wasReady = false
    private var seekTarget = -1L
    private var lastSaved = 0L

    private val tabs = ChipAdapter(onFocus = { showPanelTab(it) }, onClick = { showPanelTab(it); b.panelList.requestFocus() })
    private val list = ChipAdapter(layout = R.layout.item_episode, onClick = { onPanelClick(it) })
    private var panelTab = 0

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val detail = Session.detail
        if (detail == null || detail.sources.isEmpty()) {
            finish()
            return
        }
        d = detail
        skip = d.skip
        ep = intent.getIntExtra("ep", 0)
        b = ActivityPlayerBinding.inflate(layoutInflater)
        setContentView(b.root)

        val http = OkHttpDataSource.Factory(App.instance.net.callFactory)
            .setUserAgent(LineTester.UA)
        // 多缓冲一些：网络抖一下也不卡（最多 2 分钟 / 64MB）
        val load = DefaultLoadControl.Builder()
            .setBufferDurationsMs(30_000, 120_000, 1_500, 3_000)
            .setTargetBufferBytes(64 * 1024 * 1024)
            .build()
        player = ExoPlayer.Builder(this, DefaultRenderersFactory(this).setEnableDecoderFallback(true))
            .setMediaSourceFactory(DefaultMediaSourceFactory(http))
            .setLoadControl(load)
            .setSeekBackIncrementMs(10_000)
            .setSeekForwardIncrementMs(10_000)
            .build()
        b.video.player = player
        player.addListener(listener)

        b.panelTabs.adapter = tabs
        b.panelList.adapter = list
        tabs.submit(listOf("选集", "换源", "片头片尾"), 0)

        order = d.sources.indices.toList()
        startWithFastest(intent.getLongExtra("pos", 0))
        handler.post(tick)
    }

    private fun eps(s: Int = src): List<Episode> = d.sources.getOrNull(s)?.best()?.e ?: emptyList()

    /** 给有这一集的各条线路测速，从最快的开始播。 */
    private fun startWithFastest(pos: Long) {
        val urls = d.sources.indices.mapNotNull { i -> eps(i).getOrNull(ep)?.let { i to it.u } }.toMap()
        if (urls.size <= 1) {
            src = urls.keys.firstOrNull() ?: 0
            play(pos)
            return
        }
        b.loading.visibility = View.VISIBLE
        b.pTitle.text = d.title
        b.pSub.text = "正在给 ${urls.size} 条线路测速…"
        b.topInfo.visibility = View.VISIBLE
        lifecycleScope.launch {
            val ranked = LineTester.rank(urls)
            ranked.forEach { speeds[it.index] = if (it.ok) it.bytesPerSec else -1 }
            val tested = ranked.map { it.index }
            order = tested + d.sources.indices.filter { it !in tested }
            src = order.firstOrNull() ?: 0
            play(pos)
        }
    }

    /** 下一条可用线路：按测速顺序，跳过失败过的、没有这一集的；测速失败的放最后。 */
    private fun nextSource(): Int? {
        val cands = order.filter { it != src && it !in failed && eps(it).size > ep }
        return cands.firstOrNull { (speeds[it] ?: 0) >= 0 } ?: cands.firstOrNull()
    }

    /** 播放当前源的第 ep 集，从 pos 开始（0 且设了片头时直接跳过片头）。 */
    private fun play(pos: Long) {
        val e = eps().getOrNull(ep)
        if (e == null) {
            switchSource("这个源没有第 ${ep + 1} 集", keepPos = false)
            return
        }
        val start = if (pos <= 0 && skip.intro > 0) skip.intro * 1000L else pos
        val item = MediaItem.Builder().setUri(e.u)
            .apply { if (e.u.contains(".m3u8", ignoreCase = true)) setMimeType(MimeTypes.APPLICATION_M3U8) }
            .build()
        wasReady = false
        rebuffers.clear()
        player.setMediaItem(item, start)
        player.prepare()
        player.playWhenReady = true
        b.loading.visibility = View.VISIBLE
        b.pTitle.text = d.title
        val names = eps().map { it.n }
        b.pSub.text = listOfNotNull(
            names.getOrNull(ep)?.takeIf { names.size > 1 },
            d.sources[src].name + (speeds[src]?.let { LineTester.label(it) }?.takeIf { it.isNotEmpty() }?.let { " $it" } ?: ""),
        ).joinToString("  ·  ")
        showInfo()
    }

    private val stall = Runnable { switchSource("这条线路卡住了", keepPos = true) }

    private val listener = object : Player.Listener {
        override fun onPlaybackStateChanged(state: Int) {
            handler.removeCallbacks(stall)
            when (state) {
                Player.STATE_BUFFERING -> {
                    b.loading.visibility = View.VISIBLE
                    if (!player.playWhenReady) return
                    if (wasReady) {
                        // 播放中途卡顿：3 分钟内第 3 次就换线路
                        val now = System.currentTimeMillis()
                        rebuffers.addLast(now)
                        while (rebuffers.isNotEmpty() && now - rebuffers.first() > 180_000) rebuffers.removeFirst()
                        if (rebuffers.size >= 3 && nextSource() != null) {
                            rebuffers.clear()
                            handler.post { switchSource("这条线路老是卡", keepPos = true) }
                            return
                        }
                        handler.postDelayed(stall, 10_000)
                    } else {
                        handler.postDelayed(stall, 15_000)
                    }
                }
                Player.STATE_READY -> {
                    b.loading.visibility = View.GONE
                    wasReady = true
                }
                Player.STATE_ENDED -> next()
                else -> {}
            }
        }

        override fun onPlayerError(error: PlaybackException) {
            switchSource("播放失败", keepPos = true)
        }

        override fun onIsPlayingChanged(isPlaying: Boolean) {
            if (!isPlaying) showInfo(stay = true) else scheduleHide()
        }
    }

    /** 换到下一个还没失败过、且有这一集的源。 */
    private fun switchSource(reason: String, keepPos: Boolean) {
        handler.removeCallbacks(stall)
        failed += src
        val next = nextSource()
        val pos = if (keepPos) player.currentPosition.coerceAtLeast(0L) else 0L
        if (next == null) {
            player.stop()
            b.loading.visibility = View.GONE
            b.toast.text = "$reason：${d.sources.size} 个源都试过了，暂时播不了。按 ↓ 换集，或返回看别的"
            b.toast.visibility = View.VISIBLE
            handler.removeCallbacks(hideToast)
            return
        }
        toast("$reason，换到 ${d.sources[next].name}")
        src = next
        play(pos)
    }

    private fun next() {
        save(force = true)
        if (ep + 1 < eps().size) {
            ep++
            failed.clear()
            toast("下一集：${eps()[ep].n}")
            play(0)
        } else {
            finish()
        }
    }

    private val tick = object : Runnable {
        override fun run() {
            val dur = player.duration
            val pos = player.currentPosition
            if (dur > 0 && skip.outro > 0 && player.isPlaying && pos >= dur - skip.outro * 1000L && ep + 1 < eps().size) {
                next()
            }
            if (b.bottomInfo.visibility == View.VISIBLE) renderTime()
            if (System.currentTimeMillis() - lastSaved > 10_000) save()
            handler.postDelayed(this, 500)
        }
    }

    private fun save(force: Boolean = false) {
        val dur = player.duration
        val pos = player.currentPosition
        if (dur <= 0 || (!force && !player.isPlaying)) return
        lastSaved = System.currentTimeMillis()
        val name = eps().getOrNull(ep)?.n.orEmpty()
        val sid = d.sources[src].sid
        val id = d.id
        val e = ep
        App.instance.appScope.launch { runCatching { App.instance.api.saveHistory(id, e, name, pos, dur, sid) } }
    }

    // ---------- 信息条 ----------

    private val hide = Runnable {
        b.topInfo.visibility = View.GONE
        b.bottomInfo.visibility = View.GONE
    }

    private fun showInfo(stay: Boolean = false) {
        if (b.panel.visibility == View.VISIBLE) return
        b.topInfo.visibility = View.VISIBLE
        b.bottomInfo.visibility = View.VISIBLE
        renderTime()
        handler.removeCallbacks(hide)
        if (!stay) scheduleHide()
    }

    private fun scheduleHide() {
        handler.removeCallbacks(hide)
        handler.postDelayed(hide, 4000)
    }

    private fun renderTime() {
        val dur = player.duration.coerceAtLeast(0)
        val pos = if (seekTarget >= 0) seekTarget else player.currentPosition
        b.pBar.progress = if (dur > 0) (pos * 1000 / dur).toInt() else 0
        b.pTime.text = if (dur > 0) "${fmtTime(pos)} / ${fmtTime(dur)}" else fmtTime(pos)
    }

    private val hideToast = Runnable { b.toast.visibility = View.GONE }

    private fun toast(msg: String) {
        b.toast.text = msg
        b.toast.visibility = View.VISIBLE
        handler.removeCallbacks(hideToast)
        handler.postDelayed(hideToast, 3000)
    }

    // ---------- 面板：选集 / 换源 / 片头片尾 ----------

    private fun openPanel() {
        handler.removeCallbacks(hide)
        b.topInfo.visibility = View.GONE
        b.bottomInfo.visibility = View.GONE
        b.panel.visibility = View.VISIBLE
        val first = if (eps().size > 1) 0 else 1
        tabs.selected = first
        showPanelTab(first)
        b.panelTabs.selectedPosition = first
        b.panelList.post { b.panelList.requestFocus() }
    }

    private fun closePanel() {
        b.panel.visibility = View.GONE
        b.toast.visibility = View.GONE
        b.video.requestFocus()
    }

    private fun showPanelTab(i: Int) {
        panelTab = i
        tabs.selected = i
        when (i) {
            0 -> list.submit(eps().map { it.n }, ep)
            1 -> list.submit(d.sources.mapIndexed { i, s ->
                listOfNotNull(
                    s.name,
                    s.best()?.e?.size?.takeIf { it > 1 }?.let { "${it}集" },
                    speeds[i]?.let { if (it < 0) "测速失败" else LineTester.label(it) }?.takeIf { it.isNotEmpty() },
                ).joinToString(" · ")
            }, src)
            else -> list.submit(listOf(
                if (skip.intro > 0) "片头 ${fmtTime(skip.intro * 1000L)}（按此改为当前）" else "把当前设为片头结束",
                if (skip.outro > 0) "片尾 ${fmtTime(skip.outro * 1000L)}（按此改为当前）" else "把当前设为片尾开始",
                "清除片头片尾",
            ))
        }
        b.panelList.selectedPosition = list.selected.coerceAtLeast(0)
    }

    private fun onPanelClick(i: Int) {
        when (panelTab) {
            0 -> {
                ep = i
                failed.clear()
                closePanel()
                play(0)
            }
            1 -> {
                val pos = player.currentPosition
                src = i
                failed.clear()
                closePanel()
                play(pos)
            }
            else -> {
                val pos = player.currentPosition
                val dur = player.duration
                skip = when (i) {
                    0 -> skip.copy(intro = (pos / 1000).toInt())
                    1 -> if (dur > 0) skip.copy(outro = ((dur - pos) / 1000).toInt().coerceAtLeast(0)) else skip
                    else -> Skip()
                }
                val id = d.id
                val s = skip
                lifecycleScope.launch { runCatching { App.instance.api.saveSkip(id, s.intro, s.outro) } }
                toast("已记住，这部剧以后自动跳过")
                showPanelTab(2)
            }
        }
    }

    // ---------- 遥控器 ----------

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        val panelOpen = b.panel.visibility == View.VISIBLE
        if (panelOpen) {
            if (event.keyCode == KeyEvent.KEYCODE_BACK && event.action == KeyEvent.ACTION_UP) {
                closePanel()
                return true
            }
            if (event.keyCode == KeyEvent.KEYCODE_BACK) return true
            return super.dispatchKeyEvent(event)
        }
        when (event.keyCode) {
            KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_DPAD_RIGHT, KeyEvent.KEYCODE_MEDIA_REWIND, KeyEvent.KEYCODE_MEDIA_FAST_FORWARD -> {
                val forward = event.keyCode == KeyEvent.KEYCODE_DPAD_RIGHT || event.keyCode == KeyEvent.KEYCODE_MEDIA_FAST_FORWARD
                if (event.action == KeyEvent.ACTION_DOWN) {
                    if (seekTarget < 0) seekTarget = player.currentPosition
                    val r = event.repeatCount
                    val step = when {
                        r < 4 -> 10_000L
                        r < 15 -> 30_000L
                        else -> 60_000L
                    }
                    val dur = player.duration
                    seekTarget = (seekTarget + if (forward) step else -step).coerceIn(0, if (dur > 0) dur - 1000 else Long.MAX_VALUE)
                    showInfo(stay = true)
                } else if (event.action == KeyEvent.ACTION_UP && seekTarget >= 0) {
                    player.seekTo(seekTarget)
                    seekTarget = -1
                    scheduleHide()
                }
                return true
            }
            KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, KeyEvent.KEYCODE_SPACE -> {
                if (event.action == KeyEvent.ACTION_UP) {
                    if (player.playbackState == Player.STATE_IDLE) play(player.currentPosition)
                    else player.playWhenReady = !player.playWhenReady
                    showInfo(stay = !player.playWhenReady)
                }
                return true
            }
            KeyEvent.KEYCODE_DPAD_DOWN, KeyEvent.KEYCODE_MENU -> {
                if (event.action == KeyEvent.ACTION_UP) openPanel()
                return true
            }
            KeyEvent.KEYCODE_DPAD_UP -> {
                if (event.action == KeyEvent.ACTION_UP) showInfo()
                return true
            }
        }
        return super.dispatchKeyEvent(event)
    }

    override fun onStop() {
        if (::player.isInitialized) {
            save(force = true)
            player.playWhenReady = false
        }
        super.onStop()
    }

    override fun onDestroy() {
        handler.removeCallbacksAndMessages(null)
        if (::player.isInitialized) player.release()
        super.onDestroy()
    }
}
