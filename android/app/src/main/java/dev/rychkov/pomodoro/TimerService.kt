package dev.rychkov.pomodoro

import android.app.AlarmManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.Uri
import android.media.Ringtone
import android.media.RingtoneManager
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import android.os.SystemClock
import mobile.Mobile
import org.json.JSONObject

class TimerService : Service() {

    @Volatile
    private var running = false
    private var worker: Thread? = null
    private var prevPhase: String? = null
    private var prevRemaining: Int = 0
    private var prevPaused = false
    private var prevTickAt = 0L
    private var wakeAt = 0L
    private var ringtone: Ringtone? = null
    private var silentTicks = 0
    private var shown = ""
    private var shownAt = 0L

    private val screen = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) = Mobile.setScreen(intent.action == Intent.ACTION_SCREEN_ON)
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        createChannels()
        startForeground(NOTIF_ID, buildNotification("Помидор", "Запускаю", 0, 0))
        Core.serviceRunning = true
        running = true
        registerReceiver(screen, IntentFilter(Intent.ACTION_SCREEN_ON).apply { addAction(Intent.ACTION_SCREEN_OFF) })
        Mobile.setScreen((getSystemService(Context.POWER_SERVICE) as PowerManager).isInteractive)
        worker = Thread {
            Core.start(applicationContext)
            while (running) {
                try {
                    tick()
                } catch (_: Exception) {
                }
                try {
                    Thread.sleep(if (prevPhase == null || prevPhase == "idle") IDLE_TICK_MS else TICK_MS)
                } catch (_: InterruptedException) {
                    return@Thread
                }
            }
        }.also { it.isDaemon = true; it.start() }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (Lifecycle.mode(this) != RunMode.ON) {
            stopSelf()
            return START_NOT_STICKY
        }
        Keeper.ensure(this)
        return START_STICKY
    }

    override fun onTaskRemoved(rootIntent: Intent?) {
        if (Lifecycle.mode(this) == RunMode.ON) {
            Keeper.wakeSoon(this)
            if (!Lifecycle.selfRestore(this)) CloseQuestion.show(this)
        }
        super.onTaskRemoved(rootIntent)
    }

    override fun onDestroy() {
        running = false
        unregisterReceiver(screen)
        worker?.interrupt()
        Core.serviceRunning = false
        cancelWake()
        if (Lifecycle.mode(this) == RunMode.ON) Keeper.wakeSoon(this)
        super.onDestroy()
    }

    private fun tick() {
        val body = Core.fetch(Core.STATE_URL)
        if (body == null) {
            silentTicks++
            if (silentTicks >= RESTART_AFTER_SILENT_TICKS) {
                silentTicks = 0
                Core.restart(applicationContext)
            }
            return
        }
        silentTicks = 0
        val json = JSONObject(body)
        val phase = json.optString("phase", "idle")
        val remaining = json.optInt("remaining_seconds", 0)
        val planned = json.optInt("planned_seconds", 0)
        val paused = json.optBoolean("paused", false)
        val done = json.optInt("completed_today", 0)
        val total = json.optInt("day_total", 0)

        val now = SystemClock.elapsedRealtime()
        val wasRunning = prevPhase != null && prevPhase != "idle" && !prevPaused
        val secondsSincePrevTick = (now - prevTickAt) / 1000
        if (wasRunning && phase != prevPhase && secondsSincePrevTick + 2 >= prevRemaining) {
            notifyFinished(prevPhase!!, json.optBoolean("awaits_return", false))
        }
        prevPhase = phase
        prevRemaining = remaining
        prevPaused = paused
        prevTickAt = now
        if (phase != "idle" && !paused && remaining > 0) {
            scheduleWake(now + remaining * 1000L)
        } else {
            cancelWake()
        }

        val title = when {
            phase == "focus" && paused -> "Фокус на паузе"
            phase == "focus" -> "Фокус"
            phase == "short_break" -> "Короткий перерыв"
            phase == "long_break" -> "Длинный перерыв"
            else -> "Помидор"
        }
        val today = if (total > 0) "Сегодня: $done из $total" else "Таймер не запущен"
        val elsewhere = json.optJSONObject("elsewhere")
        when {
            phase != "idle" -> show(title, "${formatTime(remaining)} · сегодня $done из $total", planned, planned - remaining)
            elsewhere != null -> show(elsewhereTitle(elsewhere), "${formatMinutes(elsewhere.optInt("remaining_seconds"))} · $today", 0, 0)
            else -> show(title, today, 0, 0)
        }
    }

    private fun elsewhereTitle(run: JSONObject): String {
        val name = when {
            run.optString("kind") == "break" -> "перерыв"
            run.optJSONObject("task") != null -> run.getJSONObject("task").optString("title_snapshot")
            run.isNull("label") -> "помидор"
            else -> run.optString("label")
        }
        return "На ноутбуке: $name"
    }

    private fun show(title: String, text: String, max: Int, progress: Int) {
        val content = "$title|$text|$max|$progress"
        val now = SystemClock.elapsedRealtime()
        if (content == shown && now - shownAt < SHOW_AGAIN_MS) return
        shown = content
        shownAt = now
        notificationManager().notify(NOTIF_ID, buildNotification(title, text, max, progress))
    }

    private fun buildNotification(title: String, text: String, max: Int, progress: Int): Notification {
        val b = Notification.Builder(this, CHANNEL_TIMER)
        b.setContentTitle(title)
            .setContentText(text)
            .setSmallIcon(R.drawable.ic_stat)
            .setContentIntent(openApp())
            .setOngoing(true)
            .setOnlyAlertOnce(true)
        if (max > 0) {
            b.setProgress(max, progress.coerceIn(0, max), false)
        }
        return b.build()
    }

    private fun openApp(): PendingIntent = PendingIntent.getActivity(
        this,
        0,
        Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
        PendingIntent.FLAG_IMMUTABLE,
    )

    private fun notifyFinished(finishedPhase: String, waits: Boolean) {
        val focus = finishedPhase == "focus"
        val b = Notification.Builder(this, CHANNEL_ALERT)
        b.setContentTitle(if (focus) "Помидор завершён" else "Перерыв закончился")
            .setContentText(if (focus) "Пора отдохнуть" else if (waits) "Экран погашен, поэтому помидор не начат: нажми, когда вернёшься" else "Можно продолжать")
            .setSmallIcon(R.drawable.ic_stat)
            .setContentIntent(openApp())
            .setAutoCancel(true)
        notificationManager().notify(NOTIF_ALERT_ID, b.build())
        playAlertSound()
    }

    private fun playAlertSound() {
        try {
            val saved = getSharedPreferences("sync", Context.MODE_PRIVATE).getString("sound_uri", "")
            val uri = if (!saved.isNullOrEmpty()) {
                Uri.parse(saved)
            } else {
                RingtoneManager.getDefaultUri(RingtoneManager.TYPE_NOTIFICATION)
            }
            ringtone?.stop()
            ringtone = RingtoneManager.getRingtone(applicationContext, uri)
            ringtone?.play()
        } catch (_: Exception) {
        }
    }

    private fun scheduleWake(at: Long) {
        if (kotlin.math.abs(at - wakeAt) < WAKE_TOLERANCE_MS) return
        val alarms = getSystemService(Context.ALARM_SERVICE) as AlarmManager
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S && !alarms.canScheduleExactAlarms()) {
            alarms.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, at, wakeIntent())
        } else {
            alarms.setExactAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, at, wakeIntent())
        }
        wakeAt = at
    }

    private fun cancelWake() {
        if (wakeAt == 0L) return
        (getSystemService(Context.ALARM_SERVICE) as AlarmManager).cancel(wakeIntent())
        wakeAt = 0L
    }

    private fun wakeIntent(): PendingIntent = PendingIntent.getBroadcast(
        this,
        0,
        Intent(this, TimerAlarmReceiver::class.java),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
    )

    private fun createChannels() {
        val mgr = notificationManager()
        mgr.createNotificationChannel(
            NotificationChannel(CHANNEL_TIMER, "Таймер", NotificationManager.IMPORTANCE_LOW).apply {
                setShowBadge(false)
                enableVibration(false)
            },
        )
        val alert = NotificationChannel(CHANNEL_ALERT, "Сигнал таймера", NotificationManager.IMPORTANCE_HIGH)
        alert.setSound(null, null)
        alert.enableVibration(true)
        mgr.createNotificationChannel(alert)
    }

    private fun notificationManager() =
        getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager

    private fun formatMinutes(sec: Int): String = "осталось ${(sec + 59) / 60} мин"

    private fun formatTime(sec: Int): String {
        val s = if (sec < 0) 0 else sec
        return "%02d:%02d".format(s / 60, s % 60)
    }

    companion object {
        private const val CHANNEL_TIMER = "pomodoro_timer"
        private const val CHANNEL_ALERT = "pomodoro_alert"
        private const val NOTIF_ID = 1
        private const val NOTIF_ALERT_ID = 2
        private const val WAKE_TOLERANCE_MS = 2000L
        private const val TICK_MS = 1000L
        private const val IDLE_TICK_MS = 3000L
        private const val SHOW_AGAIN_MS = 30_000L
        private const val RESTART_AFTER_SILENT_TICKS = 10
    }
}
