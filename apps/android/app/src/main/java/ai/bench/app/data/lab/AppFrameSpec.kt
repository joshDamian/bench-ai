package ai.bench.app.data.lab

import ai.bench.app.data.LabUnit

// The App frame (Design-brief.md, "View: an App", "Its automation paused"): what the frame says
// when a pause reaches the App. Kept open, the App opens with a slim note; stopped with its
// automation (or paused on its own), the frame shows a calm paused state whose one action
// resumes it, never the down page. The Mac's frame says the same words (AppFrameSpec).

/** True when the frame opens the App: it is not paused itself. */
fun appFrameOpens(a: LabUnit?): Boolean = a == null || appPause(a).let { it == AppPause.None || it == AppPause.SystemPaused }

fun appFrameSpec(a: LabUnit?): Spec {
    val out = mutableListOf<SpecElement>()
    if (a == null) return Spec("app", out)
    val system = appPauseSystem(a)
    when (appPause(a)) {
        AppPause.None -> {}
        AppPause.SystemPaused ->
            out += SpecElement(Role.Notice, text = "$system is paused", fact = "system-paused", tone = Tone.Paused)
        AppPause.StoppedWith -> {
            out += SpecElement(Role.StateLine, text = "Paused with $system", fact = "state", tone = Tone.Paused)
            out += SpecElement(Role.Cause, text = "It stopped when you paused $system. It opens again when you resume it.", fact = "why")
            out += SpecElement(Role.Primary, text = "Resume $system", fact = "primary", act = Act.Resume, target = appPauseResumeRef(a), primary = true)
        }
        AppPause.Paused -> {
            out += SpecElement(Role.StateLine, text = "${a.name} is paused", fact = "state", tone = Tone.Paused)
            val reason = a.paused?.reason?.trim()?.trimEnd('.').orEmpty()
            out += if (reason.isNotEmpty()) SpecElement(Role.Quote, text = "“$reason”", fact = "why", tone = Tone.Muted)
            else SpecElement(Role.Cause, text = "It opens again when you resume it.", fact = "why")
            out += SpecElement(Role.Primary, text = "Resume ${a.name}", fact = "primary", act = Act.Resume, target = a.ref, primary = true)
        }
    }
    return Spec("app", out)
}
