package dev.rychkov.pomodoro

import android.content.Context
import android.content.Intent
import mobile.Mobile
import java.net.HttpURLConnection
import java.net.URL
import java.util.TimeZone

object Core {
    const val STATE_URL = "http://127.0.0.1:18082/api/v1/state"
    const val RPC = "http://127.0.0.1:18082/api/v1/rpc/"
    private const val HEALTH_URL = "http://127.0.0.1:18082/healthz"
    private const val PREFS = "sync"
    private const val DEFAULTS = "defaults"

    @Volatile
    var serviceRunning = false

    class Server(val url: String, val token: String, val tasksUrl: String)

    fun server(context: Context): Server {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        if (BuildConfig.SYNC_URL.isNotEmpty() && prefs.getString(DEFAULTS, "") != BuildConfig.SYNC_URL) {
            prefs.edit()
                .putString(DEFAULTS, BuildConfig.SYNC_URL)
                .putString("url", BuildConfig.SYNC_URL)
                .putString("token", BuildConfig.SYNC_TOKEN)
                .putString("tasks_url", "")
                .commit()
        }
        return Server(
            prefs.getString("url", "") ?: "",
            prefs.getString("token", "") ?: "",
            prefs.getString("tasks_url", "") ?: "",
        )
    }

    fun setServer(context: Context, server: Server) {
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
            .putString("url", server.url.trim().trimEnd('/'))
            .putString("token", server.token.trim())
            .putString("tasks_url", server.tasksUrl.trim().trimEnd('/'))
            .commit()
    }

    fun start(context: Context): String {
        val server = server(context)
        passTimeZone()
        return Mobile.start(context.filesDir.absolutePath, server.tasksUrl, server.url, server.token)
    }

    fun restart(context: Context): String {
        Mobile.stop()
        return start(context)
    }

    fun collect(context: Context): String {
        val server = server(context)
        passTimeZone()
        return Mobile.syncOnce(context.filesDir.absolutePath, server.url, server.token)
    }

    private fun passTimeZone() {
        val zone = TimeZone.getDefault()
        Mobile.setTimeZone(zone.id, zone.getOffset(System.currentTimeMillis()) / 1000L)
    }

    fun shutDown(context: Context) {
        context.getSharedPreferences(TimerService.PREFS, Context.MODE_PRIVATE).edit().clear().commit()
        Mobile.stopPomodoro()
        context.stopService(Intent(context, TimerService::class.java))
        Mobile.stop()
    }

    fun startService(context: Context): Boolean =
        runCatching { context.startForegroundService(Intent(context, TimerService::class.java)) }.isSuccess

    fun healthy(): Boolean = fetch(HEALTH_URL) != null

    fun post(address: String, body: String): Boolean {
        val connection = URL(address).openConnection() as HttpURLConnection
        return try {
            connection.requestMethod = "POST"
            connection.connectTimeout = 2000
            connection.readTimeout = 5000
            connection.doOutput = true
            connection.setRequestProperty("Content-Type", "application/json")
            connection.outputStream.use { it.write(body.toByteArray()) }
            connection.responseCode == 200
        } catch (_: Exception) {
            false
        } finally {
            connection.disconnect()
        }
    }

    fun fetch(address: String): String? {
        val connection = URL(address).openConnection() as HttpURLConnection
        return try {
            connection.connectTimeout = 2000
            connection.readTimeout = 2000
            if (connection.responseCode == 200) connection.inputStream.bufferedReader().readText() else null
        } catch (_: Exception) {
            null
        } finally {
            connection.disconnect()
        }
    }
}
