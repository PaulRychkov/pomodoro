package dev.rychkov.pomodoro

import android.Manifest
import android.app.ActivityManager
import android.app.AlarmManager
import android.app.NotificationManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import mobile.Mobile
import org.json.JSONArray
import org.json.JSONObject
import java.time.Duration
import java.time.Instant

object Checks {
    private const val OK = "ok"
    private const val MISSING = "missing"
    private const val WARN = "warn"
    private const val UNKNOWN = "unknown"
    private const val SYNC_FRESH_MINUTES = 10L
    private const val KEPT = ". Всё сохраняется на телефоне и отправится само"

    private val vendors = setOf("oneplus", "oppo", "realme")

    private class Check(val id: String, val title: String, val state: String, val detail: String, val action: String, val required: Boolean)

    fun json(context: Context): String {
        val all = listOfNotNull(
            sync(context),
            notifications(context),
            battery(context),
            background(context),
            data(context),
            alarms(context),
            unused(context),
            Check("autostart", "Автозапуск", UNKNOWN, "Android не сообщает это состояние, проверь вручную", "Открыть", true),
            night(),
        )
        return JSONArray().apply {
            all.forEach {
                put(
                    JSONObject().put("id", it.id).put("title", it.title).put("state", it.state)
                        .put("detail", it.detail).put("action", it.action).put("required", it.required),
                )
            }
        }.toString()
    }

    private fun sync(context: Context): Check {
        val title = "Связь с сервером"
        if (Core.server(context).url.isEmpty()) {
            return Check("sync", title, MISSING, "адрес не задан, данные остаются только на телефоне", "Настроить", true)
        }
        val status = runCatching { JSONObject(Mobile.syncStatus()) }.getOrDefault(JSONObject())
        val last = runCatching { Instant.parse(status.optString("last_ok")) }.getOrNull()?.takeIf { it.epochSecond > 0 }
        val trouble = status.optString("trouble")
        val ago = last?.let { Duration.between(it, Instant.now()).toMinutes() }
        val past = ago?.let { ", последний обмен ${passed(it)} назад" } ?: ""
        return when {
            ago != null && ago < SYNC_FRESH_MINUTES -> Check("sync", title, OK, if (ago < 1) "обновлено только что" else "обновлено $ago мин назад", "", true)
            trouble == "rejected" -> Check("sync", title, MISSING, "сервер не принял ключ доступа", "Настроить", true)
            trouble.isNotEmpty() && ago == null && online(context) -> Check("sync", title, MISSING, "сервер не отвечает, проверь адрес", "Настроить", true)
            trouble == "unreachable" -> Check("sync", title, WARN, (if (online(context)) "сервер не отвечает" else "нет интернета") + past + KEPT, "", true)
            trouble.isNotEmpty() -> Check("sync", title, WARN, "сервер ответил ошибкой$past$KEPT", "", true)
            ago != null -> Check("sync", title, WARN, "последний обмен ${passed(ago)} назад", "", true)
            else -> Check("sync", title, WARN, "первый обмен ещё идёт", "", true)
        }
    }

    private fun online(context: Context): Boolean {
        val connections = context.getSystemService(ConnectivityManager::class.java)
        return connections.getNetworkCapabilities(connections.activeNetwork)?.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) == true
    }

    private fun passed(minutes: Long): String = when {
        minutes < 60 -> "$minutes мин"
        minutes < 48 * 60 -> "${minutes / 60} ч"
        else -> "${minutes / (24 * 60)} дн"
    }

    private fun notifications(context: Context): Check {
        val granted = Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
            context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED
        val ok = granted && context.getSystemService(NotificationManager::class.java).areNotificationsEnabled()
        return Check(
            "notifications", "Уведомления", if (ok) OK else MISSING,
            if (ok) "включены" else "без них не видно приложения в шторке, и система выгружает его", "Включить", true,
        )
    }

    private fun battery(context: Context): Check {
        val ok = context.getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(context.packageName)
        return Check(
            "battery", "Без оптимизации батареи", if (ok) OK else MISSING,
            if (ok) "приложение не оптимизируется" else "система будет усыплять и выгружать приложение", "Отключить", true,
        )
    }

    private fun background(context: Context): Check? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.P) return null
        val restricted = context.getSystemService(ActivityManager::class.java).isBackgroundRestricted
        return Check(
            "background", "Работа в фоне", if (restricted) MISSING else OK,
            if (restricted) "батарея приложения в режиме «Ограничено»" else "не ограничена", "Открыть", true,
        )
    }

    private fun data(context: Context): Check {
        val restricted = context.getSystemService(ConnectivityManager::class.java).restrictBackgroundStatus ==
            ConnectivityManager.RESTRICT_BACKGROUND_STATUS_ENABLED
        return Check(
            "data", "Передача данных в фоне", if (restricted) MISSING else OK,
            if (restricted) "включена экономия трафика, в фоне ничего не синхронизируется" else "разрешена", "Разрешить", true,
        )
    }

    private fun alarms(context: Context): Check? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.S) return null
        val ok = context.getSystemService(AlarmManager::class.java).canScheduleExactAlarms()
        return Check(
            "alarms", "Точные будильники", if (ok) OK else WARN,
            if (ok) "разрешены" else "приложение будет включаться само с задержкой", "Разрешить", false,
        )
    }

    private fun unused(context: Context): Check? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) return null
        val ok = runCatching { context.packageManager.isAutoRevokeWhitelisted }.getOrDefault(false)
        return Check(
            "unused", "Не отзывать разрешения", if (ok) OK else WARN,
            if (ok) "система не заберёт разрешения" else "если долго не открывать приложение, Android остановит его", "Отключить", false,
        )
    }

    private fun night(): Check? {
        if (Build.MANUFACTURER.orEmpty().lowercase() !in vendors) return null
        return Check(
            "night", "Ночная оптимизация батареи", UNKNOWN,
            "Настройки → Батарея → Дополнительно → выключи «Оптимизация в режиме сна»", "Открыть", true,
        )
    }

    fun intents(context: Context, id: String): List<Intent> {
        val own = Uri.parse("package:${context.packageName}")
        val details = Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS).setData(own)
        val first = when (id) {
            "notifications" -> listOf(
                Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName),
            )
            "battery" -> listOf(
                Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS).setData(own),
                Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS),
            )
            "data" -> listOf(Intent(Settings.ACTION_IGNORE_BACKGROUND_DATA_RESTRICTIONS_SETTINGS).setData(own))
            "alarms" -> if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                listOf(Intent(Settings.ACTION_REQUEST_SCHEDULE_EXACT_ALARM).setData(own))
            } else {
                emptyList()
            }
            "unused" -> if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                listOf(Intent(Intent.ACTION_AUTO_REVOKE_PERMISSIONS).setData(own))
            } else {
                emptyList()
            }
            "autostart" -> autostart
            "night" -> listOf(Intent(Intent.ACTION_POWER_USAGE_SUMMARY), Intent(Settings.ACTION_BATTERY_SAVER_SETTINGS))
            else -> emptyList()
        }
        return first + details
    }

    private val autostart = listOf(
        "com.coloros.safecenter" to "com.coloros.safecenter.permission.startup.StartupAppListActivity",
        "com.coloros.safecenter" to "com.coloros.safecenter.startupapp.StartupAppListActivity",
        "com.oplus.safecenter" to "com.oplus.safecenter.permission.startup.StartupAppListActivity",
        "com.oppo.safe" to "com.oppo.safe.permission.startup.StartupAppListActivity",
        "com.oneplus.security" to "com.oneplus.security.chainlaunch.view.ChainLaunchAppListActivity",
        "com.miui.securitycenter" to "com.miui.permcenter.autostart.AutoStartManagementActivity",
        "com.huawei.systemmanager" to "com.huawei.systemmanager.startupmgr.ui.StartupNormalAppListActivity",
        "com.vivo.permissionmanager" to "com.vivo.permissionmanager.activity.BgStartUpManagerActivity",
    ).map { (pkg, name) -> Intent().setComponent(ComponentName(pkg, name)) }
}
