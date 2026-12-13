package dev.rychkov.pomodoro

import android.content.Context
import kotlin.concurrent.thread

enum class RunMode { ON, COLLECT, OFF }

object Lifecycle {
    private const val PREFS = "lifecycle"
    private const val MODE = "mode"
    private const val SELF_RESTORE = "self_restore"

    private fun prefs(context: Context) = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    fun mode(context: Context): RunMode {
        val saved = prefs(context).getString(MODE, null) ?: return RunMode.ON
        return RunMode.entries.firstOrNull { it.name == saved } ?: RunMode.ON
    }

    fun selfRestore(context: Context): Boolean = prefs(context).getBoolean(SELF_RESTORE, true)

    fun setSelfRestore(context: Context, on: Boolean) {
        prefs(context).edit().putBoolean(SELF_RESTORE, on).commit()
        if (on) CloseQuestion.hide(context)
    }

    fun turnOn(context: Context) {
        setMode(context, RunMode.ON)
        Core.startService(context)
    }

    fun turnOff(context: Context) {
        setMode(context, RunMode.COLLECT)
        thread {
            Core.shutDown(context)
            Core.collect(context)
        }
    }

    fun exit(context: Context, then: () -> Unit) {
        setMode(context, RunMode.OFF)
        thread {
            Core.shutDown(context)
            Core.collect(context)
            then()
        }
    }

    private fun setMode(context: Context, mode: RunMode) {
        prefs(context).edit().putString(MODE, mode.name).commit()
        CloseQuestion.hide(context)
        Keeper.ensure(context)
    }
}
