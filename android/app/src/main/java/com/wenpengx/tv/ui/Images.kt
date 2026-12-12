package com.wenpengx.tv.ui

import android.content.Context
import android.graphics.Outline
import android.view.View
import android.view.ViewOutlineProvider
import android.widget.ImageView
import com.bumptech.glide.Glide
import com.bumptech.glide.GlideBuilder
import com.bumptech.glide.load.DecodeFormat
import com.bumptech.glide.load.engine.DiskCacheStrategy
import com.bumptech.glide.load.model.GlideUrl
import com.bumptech.glide.load.resource.drawable.DrawableTransitionOptions
import com.bumptech.glide.request.RequestOptions
import com.bumptech.glide.integration.okhttp3.OkHttpUrlLoader
import com.wenpengx.tv.App
import java.io.InputStream

object Images {
    /** 在 App.onCreate 里调用：省内存的解码格式，网络走按域名分流的 OkHttp。 */
    fun init(app: App) {
        Glide.init(
            app,
            GlideBuilder().setDefaultRequestOptions(
                RequestOptions().format(DecodeFormat.PREFER_RGB_565).diskCacheStrategy(DiskCacheStrategy.AUTOMATIC)
            )
        )
        Glide.get(app).registry.replace(GlideUrl::class.java, InputStream::class.java, OkHttpUrlLoader.Factory(app.net.callFactory))
    }

    /** 海报：先直连，失败再走服务器代理；都失败时显示文字海报（调用方预先设好）。 */
    fun poster(view: ImageView, url: String) {
        val ctx = view.context
        if (url.isBlank()) {
            Glide.with(ctx).clear(view)
            view.setImageDrawable(null)
            return
        }
        val proxy = App.instance.api.proxyImage(url)
        Glide.with(ctx).load(url)
            .error(Glide.with(ctx).load(proxy))
            .transition(DrawableTransitionOptions.withCrossFade(150))
            .into(view)
    }

    /** 背景：缩成很小再铺满，得到便宜的模糊效果。 */
    fun backdrop(view: ImageView, url: String) {
        val ctx = view.context
        if (url.isBlank()) return
        val prev = view.drawable
        Glide.with(ctx).load(url)
            .override(36, 54)
            .placeholder(prev)
            .error(Glide.with(ctx).load(App.instance.api.proxyImage(url)).override(36, 54).placeholder(prev))
            .transition(DrawableTransitionOptions.withCrossFade(450))
            .into(view)
    }

    fun preload(ctx: Context, url: String) {
        if (url.isNotBlank()) Glide.with(ctx).load(url).override(36, 54).preload()
    }

    /** 圆角裁剪（硬件加速，低端机也不卡）。 */
    fun round(view: View, radiusPx: Float) {
        view.outlineProvider = object : ViewOutlineProvider() {
            override fun getOutline(v: View, outline: Outline) {
                outline.setRoundRect(0, 0, v.width, v.height, radiusPx)
            }
        }
        view.clipToOutline = true
    }
}
