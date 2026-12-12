package com.wenpengx.tv.play

import com.wenpengx.tv.App
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.Request
import java.util.concurrent.TimeUnit

/**
 * 线路测速：同时去各条线路取播放列表和第一个视频分片的开头一段，按下载速度排序。
 * 总共最多等 [limitMs] 毫秒，没测完的排在测完的后面，失败的排最后。
 */
object LineTester {
    data class Result(val index: Int, val bytesPerSec: Long, val ok: Boolean)

    private const val SAMPLE = 768 * 1024L

    suspend fun rank(urls: Map<Int, String>, limitMs: Long = 6000): List<Result> = coroutineScope {
        val deadline = System.currentTimeMillis() + limitMs
        val jobs = urls.map { (i, u) -> async(Dispatchers.IO) { withTimeoutOrNull(limitMs + 500) { test(i, u, deadline) } ?: Result(i, 0, false) } }
        jobs.awaitAll().sortedWith(compareByDescending<Result> { it.ok }.thenByDescending { it.bytesPerSec })
    }

    /** 每个请求都带上剩余时间做硬超时（阻塞的网络调用不会被协程超时打断）。 */
    private fun client(deadline: Long): okhttp3.OkHttpClient {
        val left = deadline - System.currentTimeMillis()
        if (left <= 50) throw IllegalStateException("超时")
        return App.instance.net.public.newBuilder().callTimeout(left, TimeUnit.MILLISECONDS).build()
    }

    private fun test(index: Int, url: String, deadline: Long): Result {
        return try {
            val seg = if (url.contains(".m3u8", ignoreCase = true)) firstSegment(url, deadline) else url
            if (seg == null) Result(index, 0, false) else Result(index, speed(seg, deadline), true)
        } catch (e: Exception) {
            Result(index, 0, false)
        }
    }

    private fun fetchText(url: String, deadline: Long): String {
        val req = Request.Builder().url(url).header("User-Agent", UA).build()
        client(deadline).newCall(req).execute().use { r ->
            if (!r.isSuccessful) throw IllegalStateException("HTTP ${r.code}")
            return r.body?.string().orEmpty()
        }
    }

    /** 主列表 -> (多码率时取第一个子列表) -> 第一个分片地址。 */
    private fun firstSegment(url: String, deadline: Long, depth: Int = 0): String? {
        val text = fetchText(url, deadline)
        if (!text.trimStart().startsWith("#EXTM3U")) return null
        val lines = text.lines().map { it.trim() }.filter { it.isNotEmpty() }
        val first = lines.firstOrNull { !it.startsWith("#") } ?: return null
        val abs = resolve(url, first) ?: return null
        return if (text.contains("#EXT-X-STREAM-INF") && depth < 2) firstSegment(abs, deadline, depth + 1) else abs
    }

    private fun resolve(base: String, ref: String): String? = base.toHttpUrlOrNull()?.resolve(ref)?.toString()

    /** 下载分片开头一段，返回字节/秒。 */
    private fun speed(url: String, deadline: Long): Long {
        val req = Request.Builder().url(url).header("User-Agent", UA).header("Range", "bytes=0-${SAMPLE - 1}").build()
        val t0 = System.nanoTime()
        var got = 0L
        client(deadline).newCall(req).execute().use { r ->
            if (!r.isSuccessful) throw IllegalStateException("HTTP ${r.code}")
            val input = r.body!!.byteStream()
            val buf = ByteArray(32 * 1024)
            try {
                while (got < SAMPLE) {
                    val n = input.read(buf)
                    if (n < 0) break
                    got += n
                }
            } catch (e: java.io.IOException) {
                // 时间到了还没下完：已经下到的够多就按已下的算速度
                if (got < 64 * 1024) throw e
            }
        }
        if (got < 16 * 1024) throw IllegalStateException("分片太小")
        val sec = (System.nanoTime() - t0) / 1e9
        return (got / sec.coerceAtLeast(0.001)).toLong()
    }

    fun label(bytesPerSec: Long): String = when {
        bytesPerSec <= 0 -> ""
        bytesPerSec >= 1024 * 1024 -> String.format("%.1fMB/s", bytesPerSec / 1048576.0)
        else -> "${bytesPerSec / 1024}KB/s"
    }

    const val UA = "Mozilla/5.0 (Linux; Android 8.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Mobile Safari/537.36"
}
