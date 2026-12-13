package dev.rychkov.pomodoro

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent

object CloseQuestion {
    private const val CHANNEL = "close_question"
    private const val NOTIFICATION_ID = 77

    fun show(context: Context) {
        val manager = context.getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(
            NotificationChannel(CHANNEL, context.getString(R.string.channel_close), NotificationManager.IMPORTANCE_HIGH),
        )
        val text = context.getString(R.string.close_text)
        manager.notify(
            NOTIFICATION_ID,
            Notification.Builder(context, CHANNEL)
                .setContentTitle(context.getString(R.string.close_title))
                .setContentText(text)
                .setStyle(Notification.BigTextStyle().bigText(text))
                .setSmallIcon(R.drawable.ic_stat)
                .setAutoCancel(true)
                .addAction(action(context, R.string.close_turn_off, KeeperReceiver.ACTION_TURN_OFF))
                .addAction(action(context, R.string.close_exit, KeeperReceiver.ACTION_EXIT))
                .addAction(action(context, R.string.close_keep, KeeperReceiver.ACTION_KEEP))
                .build(),
        )
    }

    fun hide(context: Context) {
        context.getSystemService(NotificationManager::class.java).cancel(NOTIFICATION_ID)
    }

    private fun action(context: Context, title: Int, name: String): Notification.Action = Notification.Action.Builder(
        null,
        context.getString(title),
        PendingIntent.getBroadcast(
            context,
            name.hashCode(),
            Intent(context, KeeperReceiver::class.java).setAction(name),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        ),
    ).build()
}
