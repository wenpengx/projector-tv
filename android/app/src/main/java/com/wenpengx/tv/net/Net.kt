package com.wenpengx.tv.net

import android.content.Context
import com.wenpengx.tv.BuildConfig
import okhttp3.Call
import okhttp3.Dispatcher
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.concurrent.TimeUnit
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.SSLContext
import javax.net.ssl.X509TrustManager
import android.util.Base64

/** 证书公钥指纹，格式和 OkHttp CertificatePinner 一样："sha256/" + Base64(SHA-256(SubjectPublicKeyInfo))。 */
fun spkiPin(cert: X509Certificate): String =
    "sha256/" + Base64.encodeToString(MessageDigest.getInstance("SHA-256").digest(cert.publicKey.encoded), Base64.NO_WRAP)

/** 只信任我们服务器那一张自签证书（与健身 App 的做法相同）。 */
class PinnedTrustManager(private val pin: String) : X509TrustManager {
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) =
        throw CertificateException("不支持客户端证书")

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        val leaf = chain?.firstOrNull() ?: throw CertificateException("服务器没给证书")
        leaf.checkValidity()
        if (spkiPin(leaf) != pin) throw CertificateException("服务器证书指纹不对，可能连错了服务器")
    }

    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

/** 片源和海报站点：很多证书过期或不规范，放宽校验（只读公开内容）。 */
@android.annotation.SuppressLint("CustomX509TrustManager", "TrustAllX509TrustManager")
private object TrustAll : X509TrustManager {
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {}
    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {}
    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

class Net(context: Context) {
    val serverHost: String = BuildConfig.SERVER_URL.toHttpUrl().host

    /** 连自己服务器：证书指纹固定。 */
    val api: OkHttpClient = run {
        val tm = PinnedTrustManager(BuildConfig.SERVER_PIN)
        val ssl = SSLContext.getInstance("TLS").apply { init(null, arrayOf(tm), SecureRandom()) }
        val b = OkHttpClient.Builder()
            .sslSocketFactory(ssl.socketFactory, tm)
            .connectTimeout(10, TimeUnit.SECONDS)
            .readTimeout(30, TimeUnit.SECONDS)
        if (BuildConfig.DEMO) b.addInterceptor(DemoInterceptor(context))
        b.build()
    }

    /** 连片源、海报。 */
    val public: OkHttpClient = run {
        val ssl = SSLContext.getInstance("TLS").apply { init(null, arrayOf(TrustAll), SecureRandom()) }
        OkHttpClient.Builder()
            .sslSocketFactory(ssl.socketFactory, TrustAll)
            .hostnameVerifier(HostnameVerifier { _, _ -> true })
            .connectTimeout(8, TimeUnit.SECONDS)
            .readTimeout(20, TimeUnit.SECONDS)
            .followRedirects(true)
            .followSslRedirects(true)
            .dispatcher(Dispatcher().apply { maxRequestsPerHost = 8 })
            .build()
    }

    /** 按域名分流：自己服务器走固定指纹的客户端，其余走公共客户端。给 Glide 和播放器用。 */
    val callFactory: Call.Factory = Call.Factory { request: Request ->
        if (request.url.host == serverHost) api.newCall(request) else public.newCall(request)
    }
}
