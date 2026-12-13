package ai.bench.app.data

import kotlinx.serialization.Serializable

/** One thing pinned to Home, kept on the server so the phone and the Mac agree. `kind` is "unit" (an App or an automation) or "project". */
@Serializable
data class Pin(val kind: String = "", val id: String = "", val at: String = "")

/** GET and POST /api/v1/pins. */
@Serializable
data class PinList(val pins: List<Pin> = emptyList())

/** The ids pinned of one kind, oldest pin first. */
fun List<Pin>.ofKind(kind: String): List<String> =
    filter { it.kind == kind }.sortedBy { runCatching { java.time.Instant.parse(it.at).toEpochMilli() }.getOrDefault(0L) }.map { it.id }

/** Each App's last-opened time on this device, kept in the phone's preferences. */
class AppOpened(private val store: KeyValue) {
    companion object {
        val shared: AppOpened by lazy { AppOpened(PrefsKeyValue(ai.bench.app.BenchApp.instance.getSharedPreferences("app_opened", 0))) }
    }

    fun all(): Map<String, Long> = store.get("opened")?.let { s ->
        s.lines().mapNotNull { l -> l.split('\t').takeIf { it.size == 2 }?.let { (k, v) -> v.toLongOrNull()?.let { k to it } } }.toMap()
    }.orEmpty()

    fun opened(ref: String, at: Long = System.currentTimeMillis()) {
        val m = all() + (ref to at)
        store.put("opened", m.entries.sortedByDescending { it.value }.take(200).joinToString("\n") { "${it.key}\t${it.value}" })
    }
}
