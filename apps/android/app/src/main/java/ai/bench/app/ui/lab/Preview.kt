package ai.bench.app.ui.lab

import ai.bench.app.data.ServerClock
import ai.bench.app.data.Session
import ai.bench.app.data.UnitContextSummary
import android.content.Context
import android.content.pm.ApplicationInfo
import java.time.Instant

// Debug builds only: conversations shown on a System and its Conversations screen without
// starting any, so the open-conversation states can be seen and photographed on a device
// whose server has no provider signed in. Started with
//   adb shell am start -n ai.bench.app/.MainActivity --ez lab_preview true
// and ended with --ez lab_preview false. A release build ignores it.

object LabPreview {
    @Volatile var on: Boolean = false
    fun active(context: Context) = on && (context.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE) != 0
    fun isPreview(id: String) = id.startsWith(PREFIX)
    const val PREFIX = "preview-"
}

private fun ago(min: Long) = Instant.ofEpochMilli(ServerClock.now() - min * 60_000).toString()

/** The real list with four made-up conversations added: one waiting, one answered, two closed. */
fun withPreview(context: Context, list: List<Session>): List<Session> {
    if (!LabPreview.active(context)) return list
    // The same made-up conversations as the Mac's (FakeConversations in ConversationsView.swift).
    val made = listOf(
        Session(id = LabPreview.PREFIX + "waiting", title = "Why is the launch stream silent?", status = "waiting", created_at = ago(38), updated_at = ago(30),
            last_said = "I can make the stream retry on that error and start it again. May I?",
            unit_context = UnitContextSummary(true, 3, 20)),
        Session(id = LabPreview.PREFIX + "done", title = "How did it do this week?", status = "idle", created_at = ago(60 * 14), updated_at = ago(60 * 13),
            last_said = "A quiet week: 41 signals, 6 paper trades, up a little.",
            unit_context = UnitContextSummary(true, 3, 20)),
        Session(id = LabPreview.PREFIX + "closed", title = "Change the max position to \$20", status = "idle", created_at = ago(60 * 24 * 10), updated_at = ago(60 * 24 * 10),
            archived_at = ago(60 * 24 * 10)),
        Session(id = LabPreview.PREFIX + "closed-2", title = "Set up the multichain recorder", status = "idle", created_at = ago(60 * 24 * 15), updated_at = ago(60 * 24 * 15),
            archived_at = ago(60 * 24 * 15)),
    )
    return made + list
}
