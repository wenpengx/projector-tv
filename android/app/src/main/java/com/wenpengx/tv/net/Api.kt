package com.wenpengx.tv.net

import com.wenpengx.tv.App
import com.wenpengx.tv.BuildConfig
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.IOException
import java.net.URLEncoder

class ApiException(val code: Int, message: String) : IOException(message)

class Api(private val net: Net, private val app: App) {
    val base = BuildConfig.SERVER_URL.trimEnd('/')
    private val json = Json { ignoreUnknownKeys = true; coerceInputValues = true; explicitNulls = false }
    private val jsonType = "application/json; charset=utf-8".toMediaType()

    private fun request(path: String): Request.Builder {
        val b = Request.Builder().url(base + path)
        app.token?.let { b.header("X-Device-Token", it) }
        if (app.adultMode) b.header("X-Adult", "1")
        return b
    }

    private suspend fun call(req: Request): String = withContext(Dispatchers.IO) {
        net.api.newCall(req).execute().use { resp ->
            val body = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) throw ApiException(resp.code, body.ifBlank { "HTTP ${resp.code}" }.take(200))
            body
        }
    }

    private suspend inline fun <reified T> get(path: String): T =
        json.decodeFromString(call(request(path).get().build()))

    private suspend fun send(method: String, path: String, body: String = "{}"): String =
        call(request(path).method(method, body.toRequestBody(jsonType)).build())

    private fun enc(s: String) = URLEncoder.encode(s, "UTF-8")

    suspend fun home(): HomeResp = get("/api/home")
    suspend fun cats(): CatsResp = get("/api/cats")
    suspend fun genres(cat: String): GenresResp = get("/api/genres?cat=${enc(cat)}")
    suspend fun titles(cat: String, genre: String, page: Int, size: Int = 36, rated: Boolean = true): PageResp =
        get("/api/titles?cat=${enc(cat)}&genre=${enc(genre)}&rated=${if (rated) 1 else 0}&page=$page&size=$size")
    suspend fun detail(id: Long): Detail = get("/api/titles/$id")
    suspend fun refreshTitle(id: Long) = send("POST", "/api/titles/$id/refresh")
    suspend fun search(q: String): PageResp = get("/api/search?q=${enc(q)}")
    suspend fun hot(): PageResp = get("/api/hot")
    suspend fun history(): PageResp = get("/api/history")
    suspend fun favorites(): PageResp = get("/api/favorites")
    suspend fun live(): LiveResp = get("/api/live")
    suspend fun sources(): SourcesResp = get("/api/sources")
    suspend fun latest(): AppRelease = get("/api/app/latest")

    suspend fun saveHistory(id: Long, ep: Int, epName: String, pos: Long, dur: Long, sid: Int) {
        send("POST", "/api/history", json.encodeToString(HistoryIn.serializer(), HistoryIn(id, ep, epName, pos, dur, sid)))
    }

    suspend fun crash(version: String, text: String) =
        send("POST", "/api/crash", json.encodeToString(CrashIn.serializer(), CrashIn(version, text)))

    suspend fun deleteHistory(id: Long) = send("DELETE", "/api/history/$id")
    suspend fun setFavorite(id: Long, on: Boolean) = send(if (on) "PUT" else "DELETE", "/api/favorites/$id")
    suspend fun saveSkip(id: Long, intro: Int, outro: Int) =
        send("PUT", "/api/skip/$id", """{"intro":$intro,"outro":$outro}""")

    suspend fun pair(code: String, name: String): String {
        val body = json.encodeToString(PairIn.serializer(), PairIn(code, name))
        return json.decodeFromString(PairResp.serializer(), call(Request.Builder().url("$base/api/pair").post(body.toRequestBody(jsonType)).build())).token
    }

    /** 海报直连失败时走服务器代理。 */
    fun proxyImage(url: String): String = "$base/img?u=${enc(url)}&t=${enc(app.token.orEmpty())}"

    fun apkUrl(): String = "$base/api/app/apk?t=${enc(app.token.orEmpty())}"

    val serverHost: String get() = base.toHttpUrl().host

    @kotlinx.serialization.Serializable
    private data class HistoryIn(val id: Long, val ep: Int, val epName: String, val pos: Long, val dur: Long, val sid: Int)

    @kotlinx.serialization.Serializable
    private data class PairIn(val code: String, val name: String)
    @kotlinx.serialization.Serializable
    private data class CrashIn(val version: String, val text: String)
}
