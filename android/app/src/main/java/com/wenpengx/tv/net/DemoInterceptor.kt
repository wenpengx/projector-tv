package com.wenpengx.tv.net

import android.content.Context
import okhttp3.Interceptor
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody

/**
 * 演示版用：接口请求不出网，直接返回打包进去的真实接口数据（assets/demo/）。
 * 文件名：路径去掉 /api/，"/" 换成 "_"，查询参数里的 cat、genre、page、q 依次拼上。
 * 例如 /api/titles?cat=movie&page=1 -> titles_movie_1.json
 */
class DemoInterceptor(private val context: Context) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val req = chain.request()
        val url = req.url
        if (!url.encodedPath.startsWith("/api/")) return chain.proceed(req)
        if (req.header("X-Adult") != "1" && url.queryParameter("cat") == "adult") {
            return Response.Builder()
                .request(req).protocol(Protocol.HTTP_1_1).code(200).message("OK")
                .body("""{"items":[],"genres":[]}""".toResponseBody("application/json".toMediaType()))
                .build()
        }
        val parts = mutableListOf(url.encodedPath.removePrefix("/api/").trim('/').replace('/', '_'))
        for (k in listOf("cat", "genre", "page", "q")) url.queryParameter(k)?.takeIf { it.isNotEmpty() }?.let { parts += it }
        val candidates = listOf(parts.joinToString("_"), parts.first())
        val body = candidates.firstNotNullOfOrNull { name ->
            runCatching { context.assets.open("demo/$name.json").use { it.readBytes() } }.getOrNull()
        } ?: if (req.method == "GET") """{"items":[],"rows":[],"genres":[],"cats":[]}""".toByteArray() else """{"ok":true}""".toByteArray()
        return Response.Builder()
            .request(req).protocol(Protocol.HTTP_1_1).code(200).message("OK")
            .body(body.toResponseBody("application/json".toMediaType()))
            .build()
    }
}
