package com.wenpengx.tv

import android.app.Application
import android.content.Context
import com.wenpengx.tv.net.Api
import com.wenpengx.tv.net.Net
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob

class App : Application() {
    lateinit var net: Net
        private set
    lateinit var api: Api
        private set

    /** 离开页面后仍要完成的小请求（如回存进度）。 */
    val appScope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    override fun onCreate() {
        super.onCreate()
        instance = this
        CrashLog.install(this)
        net = Net(this)
        api = Api(net, this)
        com.wenpengx.tv.ui.Images.init(this)
        CrashLog.upload(this)
    }

    /** 配对后拿到的设备令牌。 */
    var token: String?
        get() = getSharedPreferences("tv", Context.MODE_PRIVATE).getString("token", null)
        set(v) {
            getSharedPreferences("tv", Context.MODE_PRIVATE).edit().putString("token", v).apply()
        }

    val prefs get() = getSharedPreferences("tv", Context.MODE_PRIVATE)

    /** 去广告开关，默认开。 */
    var adFilter: Boolean
        get() = prefs.getBoolean("adFilter", true)
        set(v) = prefs.edit().putBoolean("adFilter", v).apply()

    /** 18禁内容开关，默认关。 */
    var adultMode: Boolean
        get() = prefs.getBoolean("adultMode", false)
        set(v) = prefs.edit().putBoolean("adultMode", v).apply()

    companion object {
        lateinit var instance: App
            private set
    }
}
