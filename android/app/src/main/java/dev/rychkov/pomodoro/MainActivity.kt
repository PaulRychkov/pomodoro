package dev.rychkov.pomodoro

import android.Manifest
import android.app.Activity
import android.app.AlertDialog
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.media.RingtoneManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Process
import android.webkit.JavascriptInterface
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.Toast
import android.window.OnBackInvokedDispatcher
import mobile.Mobile
import kotlin.concurrent.thread

class MainActivity : Activity() {

    private lateinit var web: WebView

    @Volatile
    private var loading = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        requestNotificationsIfNeeded()
        web = WebView(this).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.textZoom = 100
            webViewClient = Page()
            webChromeClient = WebChromeClient()
            addJavascriptInterface(JsHost(), "AndroidHost")
        }
        val root = FrameLayout(this).apply { fitsSystemWindows = true }
        root.addView(
            web,
            FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT,
                FrameLayout.LayoutParams.MATCH_PARENT,
            ),
        )
        setContentView(root)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            onBackInvokedDispatcher.registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT) { back() }
        }
        loadWhenReady()
    }

    override fun onStart() {
        super.onStart()
        if (Lifecycle.mode(this) == RunMode.ON && Core.serviceRunning) return
        Lifecycle.turnOn(applicationContext)
        loadWhenReady()
    }

    override fun onResume() {
        super.onResume()
        thread { Mobile.syncSoon() }
        FocusCollector.ensure(applicationContext)
        send("app-resumed")
    }

    override fun onDestroy() {
        web.destroy()
        super.onDestroy()
    }

    @Deprecated("Android до 13 сообщает о кнопке «Назад» только так")
    override fun onBackPressed() = back()

    private fun back() {
        web.evaluateJavascript("window.dispatchEvent(new Event('app-back', { cancelable: true }))") { unhandled ->
            if (unhandled != "false") close()
        }
    }

    private fun close() {
        if (Lifecycle.selfRestore(this)) moveTaskToBack(true) else send("app-ask-close")
    }

    private fun send(event: String) = web.evaluateJavascript("window.dispatchEvent(new Event('$event'))", null)

    private fun loadWhenReady() {
        if (loading) return
        loading = true
        thread {
            var told = ""
            while (!isDestroyed && !Core.healthy()) {
                val error = Core.start(applicationContext)
                if (error.isNotEmpty() && error != told) {
                    told = error
                    runOnUiThread { Toast.makeText(this, error, Toast.LENGTH_LONG).show() }
                }
                Thread.sleep(300)
            }
            loading = false
            runOnUiThread { if (!isDestroyed) web.loadUrl(Mobile.baseURL()) }
        }
    }

    private inner class Page : WebViewClient() {
        override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
            if (request.isForMainFrame) loadWhenReady()
        }

        override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
            recreate()
            return true
        }
    }

    inner class JsHost {
        @JavascriptInterface
        fun openSync() = runOnUiThread { showSettingsDialog() }

        @JavascriptInterface
        fun selfRestore(): Boolean = Lifecycle.selfRestore(this@MainActivity)

        @JavascriptInterface
        fun setSelfRestore(on: Boolean) = Lifecycle.setSelfRestore(this@MainActivity, on)

        @JavascriptInterface
        fun closeApp() = runOnUiThread { moveTaskToBack(true) }

        @JavascriptInterface
        fun turnOff() {
            Lifecycle.turnOff(applicationContext)
            runOnUiThread { finishAndRemoveTask() }
        }

        @JavascriptInterface
        fun exitApp() {
            Lifecycle.exit(applicationContext) { Process.killProcess(Process.myPid()) }
            runOnUiThread { finishAndRemoveTask() }
        }

        @JavascriptInterface
        fun checks(): String = Checks.json(this@MainActivity)

        @JavascriptInterface
        fun openCheck(id: String) = runOnUiThread { fix(id) }

        @JavascriptInterface
        fun pickSound() = runOnUiThread {
            val current = prefs().getString("sound_uri", "") ?: ""
            val intent = Intent(RingtoneManager.ACTION_RINGTONE_PICKER).apply {
                putExtra(RingtoneManager.EXTRA_RINGTONE_TYPE, RingtoneManager.TYPE_NOTIFICATION)
                putExtra(RingtoneManager.EXTRA_RINGTONE_TITLE, "Сигнал окончания помидора")
                putExtra(RingtoneManager.EXTRA_RINGTONE_SHOW_DEFAULT, true)
                putExtra(RingtoneManager.EXTRA_RINGTONE_SHOW_SILENT, false)
                if (current.isNotEmpty()) {
                    putExtra(RingtoneManager.EXTRA_RINGTONE_EXISTING_URI, Uri.parse(current))
                }
            }
            @Suppress("DEPRECATION")
            startActivityForResult(intent, REQ_PICK_SOUND)
        }
    }

    private fun fix(id: String) {
        if (id == "sync") {
            showSettingsDialog()
            return
        }
        val first = Checks.intents(this, id).firstOrNull { runCatching { startActivity(it) }.isSuccess }
        if (first == null) Toast.makeText(this, R.string.settings_unavailable, Toast.LENGTH_LONG).show()
    }

    @Deprecated("Activity без AndroidX — иного колбэка выбора мелодии здесь нет")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        @Suppress("DEPRECATION")
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != REQ_PICK_SOUND || resultCode != RESULT_OK) return
        @Suppress("DEPRECATION")
        val uri: Uri? = data?.getParcelableExtra(RingtoneManager.EXTRA_RINGTONE_PICKED_URI)
        prefs().edit().putString("sound_uri", uri?.toString() ?: "").apply()
        val title = if (uri == null) {
            "звук отключён"
        } else {
            RingtoneManager.getRingtone(this, uri)?.getTitle(this) ?: "выбранная мелодия"
        }
        Toast.makeText(this, "Сигнал таймера: $title", Toast.LENGTH_SHORT).show()
        web.evaluateJavascript(
            "window.dispatchEvent(new CustomEvent('android-sound-picked',{detail:${jsString(title)}}))",
            null,
        )
    }

    private fun jsString(s: String): String = "\"" + s.replace("\\", "\\\\").replace("\"", "\\\"") + "\""

    private fun requestNotificationsIfNeeded() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return
        if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) return
        requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIFICATIONS)
    }

    private fun prefs() = getSharedPreferences("sync", Context.MODE_PRIVATE)

    private fun showSettingsDialog() {
        val server = Core.server(this)
        val tasksInput = field(R.string.tasks_url_hint, server.tasksUrl)
        val urlInput = field(R.string.sync_url_hint, server.url)
        val tokenInput = field(R.string.sync_token_hint, server.token)
        val box = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(48, 24, 48, 0)
            addView(tasksInput)
            addView(urlInput)
            addView(tokenInput)
        }
        AlertDialog.Builder(this)
            .setTitle(R.string.menu_sync)
            .setView(box)
            .setPositiveButton(R.string.sync_save) { _, _ ->
                Core.setServer(
                    this,
                    Core.Server(urlInput.text.toString(), tokenInput.text.toString(), tasksInput.text.toString()),
                )
                thread {
                    Core.restart(applicationContext)
                    loadWhenReady()
                }
            }
            .setNegativeButton(R.string.sync_cancel, null)
            .show()
    }

    private fun field(hint: Int, value: String) = EditText(this).apply {
        setHint(hint)
        setText(value)
    }

    private companion object {
        const val REQ_NOTIFICATIONS = 100
        const val REQ_PICK_SOUND = 101
    }
}
