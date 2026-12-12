package com.wenpengx.tv

import android.os.Build
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import java.io.File
import java.io.PrintWriter
import java.io.StringWriter
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * 闪退记录：崩溃时把出错位置写进文件，下次打开 App 自动发给服务器（只有出错信息，没有别的）。
 */
object CrashLog {
    private fun file(app: App) = File(app.filesDir, "crash.txt")

    fun install(app: App) {
        val prev = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { t, e ->
            try {
                val sw = StringWriter()
                e.printStackTrace(PrintWriter(sw))
                val head = "版本 ${BuildConfig.VERSION_NAME}  设备 ${Build.MANUFACTURER} ${Build.MODEL}  安卓 ${Build.VERSION.RELEASE}\n" +
                    "时间 ${SimpleDateFormat("yyyy-MM-dd HH:mm:ss", Locale.CHINA).format(Date())}  线程 ${t.name}\n"
                file(app).writeText(head + sw.toString().take(50_000))
            } catch (_: Throwable) {
            }
            prev?.uncaughtException(t, e)
        }
    }

    /** 有上次的闪退记录就发给服务器，发成功再删。 */
    fun upload(app: App) {
        val f = file(app)
        if (!f.exists() || app.token.isNullOrBlank() || BuildConfig.DEMO) return
        app.appScope.launch(Dispatchers.IO) {
            runCatching { app.api.crash(BuildConfig.VERSION_NAME, f.readText()) }
                .onSuccess { f.delete() }
        }
    }
}
