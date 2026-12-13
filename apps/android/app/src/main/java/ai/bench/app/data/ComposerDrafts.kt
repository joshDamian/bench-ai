package ai.bench.app.data

import android.content.SharedPreferences
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

/** A small place to keep strings by key: the phone's preferences, or a map in a test. */
interface KeyValue {
    fun get(key: String): String?
    fun put(key: String, value: String?)
}

class PrefsKeyValue(private val prefs: SharedPreferences) : KeyValue {
    override fun get(key: String): String? = prefs.getString(key, null)
    override fun put(key: String, value: String?) { prefs.edit().apply { if (value == null) remove(key) else putString(key, value) }.apply() }
}

class MemoryKeyValue : KeyValue {
    private val map = HashMap<String, String>()
    override fun get(key: String) = map[key]
    override fun put(key: String, value: String?) { if (value == null) map.remove(key) else map[key] = value }
}

/**
 * What is typed in a composer and not sent yet, per place: a session ("session:<id>"), Home
 * ("home") and a System page ("unit:<ref>"). The words are kept for the app's life and saved
 * in the phone's preferences, so they come back after a relaunch; attached files are kept in
 * memory only. Sending clears the place's draft. The Mac has the same (ComposerDrafts.swift).
 */
class ComposerDrafts(private val store: KeyValue?, private val clock: () -> Long = System::currentTimeMillis) {
    companion object {
        const val HOME = "home"
        fun session(id: String) = "session:$id"
        fun unit(ref: String) = "unit:$ref"
        /** The preferences key the words are saved under. */
        const val KEY = "composerDrafts"
        /** At most this many places keep words; the oldest go first. */
        const val LIMIT = 200

        /** The app's own drafts, saved in its preferences. */
        val shared: ComposerDrafts by lazy {
            ComposerDrafts(PrefsKeyValue(ai.bench.app.BenchApp.instance.getSharedPreferences("composer_drafts", 0)))
        }
    }

    private val lock = Any()
    /** Oldest change first: the order is the order they went in, a place that changes moves to the end. */
    private val texts = LinkedHashMap<String, String>()
    private val touched = HashMap<String, Long>()
    private val files = HashMap<String, List<Any>>()

    init {
        val saved = store?.get(KEY)?.let { runCatching { Json.parseToJsonElement(it).jsonObject }.getOrNull() }
        saved?.entries
            ?.mapNotNull { (k, v) -> (v as? JsonObject)?.let { o -> (o["text"] as? JsonPrimitive)?.content?.let { t -> Triple(k, t, o["at"]?.jsonPrimitive?.doubleOrNull?.toLong() ?: 0L) } } }
            ?.sortedBy { it.third }
            ?.forEach { (k, t, at) -> texts[k] = t; touched[k] = at }
    }

    fun text(place: String): String = synchronized(lock) { texts[place].orEmpty() }

    /** Keeps the words; blank words clear the place. */
    fun setText(text: String, place: String) {
        val snapshot = synchronized(lock) {
            if (text.isBlank()) {
                if (texts.remove(place) == null) return
                touched.remove(place)
            } else {
                if (texts[place] == text) return
                texts.remove(place)
                texts[place] = text
                touched[place] = clock()
                if (texts.size > LIMIT) texts.keys.firstOrNull()?.let { oldest -> texts.remove(oldest); touched.remove(oldest) }
            }
            buildJsonObject { texts.forEach { (k, v) -> put(k, buildJsonObject { put("text", v); put("at", touched[k] ?: 0L) }) } }.toString()
        }
        store?.put(KEY, snapshot)
    }

    /** The files attached to the place's draft, kept in memory only. */
    @Suppress("UNCHECKED_CAST")
    fun <T> files(place: String): List<T> = synchronized(lock) { files[place] as? List<T> ?: emptyList() }

    fun <T : Any> setFiles(list: List<T>, place: String) {
        synchronized(lock) { if (list.isEmpty()) files.remove(place) else files[place] = list }
    }

    /** The message was sent: its words and files go. */
    fun clear(place: String) {
        setText("", place)
        synchronized(lock) { files.remove(place) }
    }
}

/**
 * One composer's words on screen: it starts from what the place kept, saves every change at
 * once (so leaving the page at any moment loses nothing) and clears the place when sent.
 */
class DraftField(val place: String, private val drafts: ComposerDrafts = ComposerDrafts.shared) {
    var text: String = drafts.text(place)
        set(v) { field = v; drafts.setText(v, place) }

    /** The message went: the words and files are gone. */
    fun sent() { text = ""; drafts.clear(place) }
}
