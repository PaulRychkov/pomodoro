package dev.rychkov.pomodoro

import org.json.JSONArray
import org.json.JSONObject

enum class TimerCommand(val title: Int) {
    FOCUS(R.string.command_focus),
    BREAK(R.string.command_break),
    PAUSE(R.string.command_pause),
    RESUME(R.string.command_resume),
    FINISH(R.string.command_finish),
    STOP(R.string.command_stop),
    NEW_FOCUS(R.string.command_new_focus),
    BACK_TO_FOCUS(R.string.command_back_to_focus);

    fun run() {
        when (this) {
            FOCUS -> startPlanned()
            BREAK -> send("start-break")
            PAUSE -> send("pause")
            RESUME -> send("resume")
            FINISH -> send("stop", JSONObject().put("outcome", "completed"))
            STOP -> send("stop", JSONObject().put("outcome", ""))
            NEW_FOCUS, BACK_TO_FOCUS -> send("skip-break")
        }
    }

    private fun startPlanned() {
        val state = Core.fetch(Core.STATE_URL)?.let { JSONObject(it) } ?: return
        val done = state.optInt("completed_today", 0)
        val slots = Core.fetch(Core.RPC + "day-plan")?.let { runCatching { JSONArray(it) }.getOrNull() }
        val planned = slots?.let { list -> (0 until list.length()).map { list.getJSONObject(it) }.firstOrNull { it.optInt("idx", -1) == done } }
        if (planned != null) {
            send("start-slot", JSONObject().put("idx", done))
        } else {
            send("start-focus", JSONObject().put("label", JSONObject.NULL).put("task", JSONObject.NULL))
        }
    }

    private fun send(path: String, body: JSONObject = JSONObject()) {
        Core.post(Core.RPC + path, body.toString())
    }

    companion object {
        fun of(state: JSONObject): List<TimerCommand> {
            val phase = state.optString("phase", "idle")
            val paused = state.optBoolean("paused", false)
            return when {
                phase == "focus" -> listOf(if (paused) RESUME else PAUSE, FINISH, STOP)
                phase != "idle" -> listOf(
                    if (paused) RESUME else PAUSE,
                    if (state.optBoolean("resumes_focus", false)) BACK_TO_FOCUS else NEW_FOCUS,
                    STOP,
                )
                state.has("elsewhere") -> emptyList()
                state.optString("next_phase", "focus") == "focus" -> listOf(FOCUS)
                else -> listOf(BREAK, FOCUS)
            }
        }
    }
}
