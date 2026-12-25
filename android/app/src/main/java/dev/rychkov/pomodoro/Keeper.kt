package dev.rychkov.pomodoro

import android.app.AlarmManager
import android.app.Notification
import android.app.PendingIntent
import android.app.Service
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.SystemClock
import kotlin.concurrent.thread

object Keeper {
    private const val JOB_ID = 4100
    private const val JOB_PERIOD_MS = 15L * 60 * 1000
    private const val WAKE_EVERY_MS = 10L * 60 * 1000
    private const val WAKE_SOON_MS = 1500L
    private const val REFUSED_AGAIN_MS = 60_000L

    private var refusedAt = 0L

    fun ensure(context: Context) {
        when (Lifecycle.mode(context)) {
            RunMode.ON -> {
                scheduleJob(context)
                wakeIn(context, WAKE_EVERY_MS)
            }
            RunMode.COLLECT -> {
                scheduleJob(context)
                cancelWake(context)
            }
            RunMode.OFF -> {
                context.getSystemService(JobScheduler::class.java).cancel(JOB_ID)
                cancelWake(context)
            }
        }
    }

    fun wakeSoon(context: Context) = wakeIn(context, WAKE_SOON_MS)

    fun foreground(service: Service, id: Int, notification: Notification): Boolean {
        if (runCatching { service.startForeground(id, notification) }.isSuccess) return true
        Core.serviceRunning = false
        if (Lifecycle.mode(service) == RunMode.ON) {
            val now = SystemClock.elapsedRealtime()
            wakeIn(service, if (refusedAt != 0L && now - refusedAt < REFUSED_AGAIN_MS) REFUSED_AGAIN_MS else WAKE_SOON_MS)
            refusedAt = now
        }
        val app = service.applicationContext
        thread { Core.collect(app) }
        return false
    }

    fun wake(context: Context) {
        FocusCollector.ensure(context)
        ensure(context)
        when (Lifecycle.mode(context)) {
            RunMode.ON -> if (Core.serviceRunning || !Core.startService(context)) Core.collect(context)
            RunMode.COLLECT -> Core.collect(context)
            RunMode.OFF -> Unit
        }
    }

    private fun scheduleJob(context: Context) {
        val scheduler = context.getSystemService(JobScheduler::class.java)
        if (scheduler.getPendingJob(JOB_ID) != null) return
        scheduler.schedule(
            JobInfo.Builder(JOB_ID, ComponentName(context, KeeperJob::class.java))
                .setPeriodic(JOB_PERIOD_MS)
                .setPersisted(true)
                .build(),
        )
    }

    private fun wakeIn(context: Context, delayMs: Long) {
        val alarms = context.getSystemService(AlarmManager::class.java)
        val at = SystemClock.elapsedRealtime() + delayMs
        val exact = Build.VERSION.SDK_INT < Build.VERSION_CODES.S || alarms.canScheduleExactAlarms()
        runCatching {
            if (exact) {
                alarms.setExactAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, at, wakeIntent(context))
            } else {
                alarms.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, at, wakeIntent(context))
            }
        }
    }

    private fun cancelWake(context: Context) {
        context.getSystemService(AlarmManager::class.java).cancel(wakeIntent(context))
    }

    private fun wakeIntent(context: Context): PendingIntent = PendingIntent.getBroadcast(
        context,
        JOB_ID,
        Intent(context, KeeperReceiver::class.java).setAction(KeeperReceiver.ACTION_WAKE),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
    )
}

class KeeperJob : JobService() {
    override fun onStartJob(params: JobParameters?): Boolean {
        thread {
            try {
                Keeper.wake(applicationContext)
            } finally {
                jobFinished(params, false)
            }
        }
        return true
    }

    override fun onStopJob(params: JobParameters?): Boolean = true
}

class KeeperReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val app = context.applicationContext
        when (intent?.action) {
            ACTION_TURN_OFF -> Lifecycle.turnOff(app)
            ACTION_EXIT -> Lifecycle.exit(app) {}
            ACTION_KEEP -> CloseQuestion.hide(app)
            else -> {
                val pending = goAsync()
                val work = thread { Keeper.wake(app) }
                thread {
                    work.join(RECEIVER_LIMIT_MS)
                    pending.finish()
                }
            }
        }
    }

    companion object {
        private const val RECEIVER_LIMIT_MS = 50L * 1000
        const val ACTION_WAKE = "dev.rychkov.pomodoro.WAKE"
        const val ACTION_TURN_OFF = "dev.rychkov.pomodoro.TURN_OFF"
        const val ACTION_EXIT = "dev.rychkov.pomodoro.EXIT"
        const val ACTION_KEEP = "dev.rychkov.pomodoro.KEEP"
    }
}
