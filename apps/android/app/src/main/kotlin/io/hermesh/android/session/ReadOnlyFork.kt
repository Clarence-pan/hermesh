package io.hermesh.android.session

import android.content.Context
import io.hermesh.android.HermeshApp

/** 与 packages/core readonlyFork.ts 同一段给代理的英文指令。 */
internal object ReadOnlyFork {
    const val prompt =
        "This is a read-only fork of the current conversation. Do not execute or continue the original task. Do not modify files, and do not run commands that change the workspace, git state, or any external system. You may only do read-only review, analysis, and answer questions."
    const val summary =
        "Please summarize the current progress of this conversation: what has been done, what is in progress, and what remains. Do not continue the original task."

    private const val prefs = "readonly-fork-pending"

    data class Pending(val plan: Boolean)

    private fun store() = HermeshApp.instance.getSharedPreferences(prefs, Context.MODE_PRIVATE)

    fun remember(sessionId: String, plan: Boolean) {
        store().edit().putBoolean(sessionId, plan).apply()
    }

    fun pending(sessionId: String): Pending? {
        val prefs = store()
        if (!prefs.contains(sessionId)) return null
        return Pending(prefs.getBoolean(sessionId, true))
    }

    fun clear(sessionId: String) {
        store().edit().remove(sessionId).apply()
    }

    fun firstMessage(userText: String): String {
        val text = userText.trim()
        return if (text.isEmpty()) prompt else "$prompt\n\n$text"
    }

    fun summaryMessage(): String = "$prompt\n\n$summary"
}
