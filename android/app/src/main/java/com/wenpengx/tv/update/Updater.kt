package com.wenpengx.tv.update

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.appcompat.app.AlertDialog
import androidx.core.content.FileProvider
import androidx.lifecycle.LifecycleCoroutineScope
import com.wenpengx.tv.App
import com.wenpengx.tv.BuildConfig
import com.wenpengx.tv.R
import com.wenpengx.tv.net.AppRelease
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.Request
import java.io.File
import java.security.MessageDigest

/**
 * App 内更新：打开时问服务器有没有新版本；有就弹窗，确认后下载、校验 SHA-256、调起系统安装。
 * 同一把签名，覆盖安装，配对和观看记录都保留。
 */
object Updater {
    private var checkedThisRun = false

    /** 启动时自动检查（每次打开 App 只问一次）。 */
    fun checkOnStart(activity: Activity, scope: LifecycleCoroutineScope) {
        if (checkedThisRun || BuildConfig.DEMO) return
        checkedThisRun = true
        check(activity, scope, quiet = true)
    }

    /** quiet=true 时没有新版本就什么都不说。 */
    fun check(activity: Activity, scope: LifecycleCoroutineScope, quiet: Boolean) {
        scope.launch {
            val rel = runCatching { App.instance.api.latest() }.getOrNull()
            if (activity.isFinishing) return@launch
            when {
                rel == null -> if (!quiet) toast(activity, "检查更新失败，稍后再试")
                rel.versionCode <= BuildConfig.VERSION_CODE -> if (!quiet) toast(activity, "已经是最新版 ${BuildConfig.VERSION_NAME}")
                else -> ask(activity, scope, rel)
            }
        }
    }

    private fun ask(activity: Activity, scope: LifecycleCoroutineScope, rel: AppRelease) {
        val size = if (rel.size > 0) String.format(" (%.1f MB)", rel.size / 1048576.0) else ""
        AlertDialog.Builder(activity, R.style.Dialog)
            .setTitle("发现新版本 ${rel.versionName}$size")
            .setMessage(rel.notes.ifBlank { "修复和改进" })
            .setPositiveButton("立即更新") { _, _ -> download(activity, scope, rel) }
            .setNegativeButton("以后再说", null)
            .show()
            .getButton(AlertDialog.BUTTON_POSITIVE)?.requestFocus()
    }

    private fun download(activity: Activity, scope: LifecycleCoroutineScope, rel: AppRelease) {
        val dialog = AlertDialog.Builder(activity, R.style.Dialog)
            .setTitle("正在下载 ${rel.versionName}")
            .setMessage("请稍候…")
            .setCancelable(false)
            .show()
        scope.launch {
            val result = runCatching { fetch(activity, rel) }
            if (activity.isFinishing || activity.isDestroyed) return@launch
            runCatching { dialog.dismiss() }
            result.onSuccess { install(activity, it) }
                .onFailure { toast(activity, "下载失败：${it.message}") }
        }
    }

    private suspend fun fetch(activity: Activity, rel: AppRelease): File = withContext(Dispatchers.IO) {
        val dir = updateDir(activity)
        dir.listFiles()?.forEach { it.delete() }
        val file = File(dir, "guangying-${rel.versionCode}.apk")
        val req = Request.Builder().url(App.instance.api.apkUrl()).build()
        App.instance.net.api.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) throw IllegalStateException("HTTP ${resp.code}")
            val md = MessageDigest.getInstance("SHA-256")
            resp.body!!.byteStream().use { input ->
                file.outputStream().use { out ->
                    val buf = ByteArray(64 * 1024)
                    while (true) {
                        val n = input.read(buf)
                        if (n < 0) break
                        md.update(buf, 0, n)
                        out.write(buf, 0, n)
                    }
                }
            }
            val got = md.digest().joinToString("") { "%02x".format(it) }
            if (rel.sha256.isNotBlank() && !got.equals(rel.sha256, ignoreCase = true)) {
                file.delete()
                throw IllegalStateException("文件校验不一致")
            }
        }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.N) file.setReadable(true, false) // 安卓 5/6 的安装器直接读文件
        file
    }

    /**
     * 安卓 7 及以上：放在缓存目录，用 FileProvider 交给安装器。
     * 安卓 5/6 的安装器只认 file:// 地址，要放在它读得到的地方（外部存储，没有就用内部目录并设为可读）。
     */
    private fun updateDir(activity: Activity): File {
        val root = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) activity.cacheDir
        else activity.externalCacheDir ?: activity.filesDir.also { it.setExecutable(true, false) }
        return File(root, "updates").apply {
            mkdirs()
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.N) setExecutable(true, false)
        }
    }

    private fun install(activity: Activity, file: File) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && !activity.packageManager.canRequestPackageInstalls()) {
            // 第一次更新：系统要求允许本 App 安装应用
            toast(activity, "请在下一页允许「光影」安装应用，然后返回再点一次更新")
            try {
                activity.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${activity.packageName}")))
            } catch (_: Exception) {
                try {
                    activity.startActivity(Intent(Settings.ACTION_SECURITY_SETTINGS))
                } catch (_: Exception) {
                }
            }
            checkedThisRun = false
            return
        }
        try {
            val uri = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
                FileProvider.getUriForFile(activity, "${activity.packageName}.files", file)
            } else {
                Uri.fromFile(file)
            }
            val intent = Intent(Intent.ACTION_VIEW)
                .setDataAndType(uri, "application/vnd.android.package-archive")
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
            activity.startActivity(intent)
        } catch (e: Exception) {
            toast(activity, "这台设备不支持直接安装，请用 U 盘装")
        }
    }

    private fun toast(activity: Activity, msg: String) {
        android.widget.Toast.makeText(activity, msg, android.widget.Toast.LENGTH_LONG).show()
    }
}
