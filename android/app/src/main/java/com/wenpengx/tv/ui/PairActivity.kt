package com.wenpengx.tv.ui

import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.view.KeyEvent
import android.view.LayoutInflater
import android.widget.GridLayout
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import androidx.lifecycle.lifecycleScope
import com.wenpengx.tv.App
import com.wenpengx.tv.R
import com.wenpengx.tv.databinding.ActivityPairBinding
import com.wenpengx.tv.net.ApiException
import kotlinx.coroutines.launch

/** 第一次打开：输入服务器上 `tv.sh pair` 打出的 6 位配对码。遥控器数字键或屏幕键盘都行。 */
class PairActivity : AppCompatActivity() {
    private lateinit var b: ActivityPairBinding
    private val code = StringBuilder()
    private var busy = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        b = ActivityPairBinding.inflate(layoutInflater)
        setContentView(b.root)
        val keys = listOf("1", "2", "3", "4", "5", "6", "7", "8", "9", "0", "删除", "清空")
        val inflater = LayoutInflater.from(this)
        val size = (52 * resources.displayMetrics.density).toInt()
        val gap = (6 * resources.displayMetrics.density).toInt()
        keys.forEach { k ->
            val v = inflater.inflate(R.layout.item_episode, b.keys, false) as TextView
            v.text = k
            v.textSize = if (k.length > 1) 15f else 20f
            v.layoutParams = GridLayout.LayoutParams().apply {
                width = if (k.length > 1) size + size / 2 else size
                height = size
                setMargins(gap, gap, gap, gap)
            }
            v.setOnClickListener {
                when (k) {
                    "删除" -> if (code.isNotEmpty()) code.deleteCharAt(code.length - 1)
                    "清空" -> code.clear()
                    else -> input(k[0])
                }
                render()
            }
            b.keys.addView(v)
        }
        b.keys.getChildAt(0).requestFocus()
        render()
    }

    private fun input(c: Char) {
        if (busy || code.length >= 6) return
        code.append(c)
        render()
        if (code.length == 6) submit()
    }

    private fun render() {
        b.code.text = code.toString().padEnd(6, '_')
    }

    private fun submit() {
        busy = true
        b.msg.text = "正在连接…"
        val name = listOf(Build.MANUFACTURER, Build.MODEL).filter { it.isNotBlank() }.joinToString(" ").ifBlank { "投影" }
        lifecycleScope.launch {
            runCatching { App.instance.api.pair(code.toString(), name) }
                .onSuccess { token ->
                    App.instance.token = token
                    startActivity(Intent(this@PairActivity, MainActivity::class.java))
                    finish()
                }
                .onFailure {
                    busy = false
                    code.clear()
                    render()
                    b.msg.text = when ((it as? ApiException)?.code) {
                        403, 401 -> "配对码不对或已过期，请在服务器上重新生成"
                        429 -> "试错太多次，请过一分钟再试"
                        else -> "连不上服务器：${it.message}"
                    }
                }
        }
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent?): Boolean {
        if (keyCode in KeyEvent.KEYCODE_0..KeyEvent.KEYCODE_9) {
            input('0' + (keyCode - KeyEvent.KEYCODE_0))
            return true
        }
        if (keyCode == KeyEvent.KEYCODE_DEL && code.isNotEmpty()) {
            code.deleteCharAt(code.length - 1)
            render()
            return true
        }
        return super.onKeyDown(keyCode, event)
    }
}
