package ai.bench.app.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

// The composer's drafts (data/ComposerDrafts.kt): typed words outlive the page and a relaunch,
// files live in memory only, and sending clears them. The Mac has the same tests (DraftTests.swift).

class ComposerDraftsTest {
    private var tick = 0L
    private fun drafts(kv: KeyValue = MemoryKeyValue()) = ComposerDrafts(kv) { ++tick }

    @Test fun keepsWordsPerPlace() {
        val d = drafts()
        d.setText("Why is the stream silent", ComposerDrafts.session("s1"))
        d.setText("Set up a digest", ComposerDrafts.HOME)
        assertEquals("Why is the stream silent", d.text(ComposerDrafts.session("s1")))
        assertEquals("Set up a digest", d.text(ComposerDrafts.HOME))
        assertEquals("another session has its own draft", "", d.text(ComposerDrafts.session("s2")))
        assertEquals("", d.text(ComposerDrafts.unit("meme-hunter")))
    }

    @Test fun blankWordsClearThePlace() {
        val kv = MemoryKeyValue()
        val d = drafts(kv)
        d.setText("half a thought", ComposerDrafts.HOME)
        d.setText("  \n", ComposerDrafts.HOME)
        assertEquals("", d.text(ComposerDrafts.HOME))
        assertFalse(kv.get(ComposerDrafts.KEY)!!.contains("home"))
    }

    @Test fun wordsSurviveARelaunch() {
        val kv = MemoryKeyValue()
        drafts(kv).setText("Change the max position to \$20", ComposerDrafts.unit("trader"))
        // A new store on the same preferences: the app was started again.
        assertEquals("Change the max position to \$20", drafts(kv).text(ComposerDrafts.unit("trader")))
    }

    @Test fun filesAreKeptInMemoryOnly() {
        val kv = MemoryKeyValue()
        val d = drafts(kv)
        d.setFiles(listOf("chart.png"), ComposerDrafts.HOME)
        assertEquals(listOf("chart.png"), d.files<String>(ComposerDrafts.HOME))
        assertEquals("not saved past the app's life", emptyList<String>(), drafts(kv).files<String>(ComposerDrafts.HOME))
        assertNull("files without words save nothing", kv.get(ComposerDrafts.KEY))
    }

    @Test fun sendingClearsWordsAndFiles() {
        val kv = MemoryKeyValue()
        val d = drafts(kv)
        d.setText("Retry the stream", ComposerDrafts.session("s1"))
        d.setFiles(listOf("log.txt"), ComposerDrafts.session("s1"))
        d.clear(ComposerDrafts.session("s1"))
        assertEquals("", d.text(ComposerDrafts.session("s1")))
        assertEquals(emptyList<String>(), d.files<String>(ComposerDrafts.session("s1")))
        assertEquals("", drafts(kv).text(ComposerDrafts.session("s1")))
    }

    @Test fun theOldestGoPastTheLimit() {
        val d = drafts()
        for (i in 0..ComposerDrafts.LIMIT) d.setText("draft $i", ComposerDrafts.session("s$i"))
        val kept = (0..ComposerDrafts.LIMIT).count { d.text(ComposerDrafts.session("s$it")).isNotEmpty() }
        assertEquals(ComposerDrafts.LIMIT, kept)
        assertEquals("the oldest went", "", d.text(ComposerDrafts.session("s0")))
        assertEquals("the newest stays", "draft ${ComposerDrafts.LIMIT}", d.text(ComposerDrafts.session("s${ComposerDrafts.LIMIT}")))
    }

    @Test fun theCapHoldsAfterARelaunchToo() {
        val kv = MemoryKeyValue()
        val d = drafts(kv)
        for (i in 0 until ComposerDrafts.LIMIT) d.setText("draft $i", ComposerDrafts.session("s$i"))
        val again = drafts(kv)
        again.setText("one more", ComposerDrafts.HOME)
        assertEquals("the oldest saved one goes", "", again.text(ComposerDrafts.session("s0")))
        assertEquals("draft 1", again.text(ComposerDrafts.session("s1")))
        assertEquals("one more", again.text(ComposerDrafts.HOME))
    }

    /**
     * The bug: words typed in a session, the page left and opened again, came back empty. The
     * screen's own state (a DraftField) is made again; the words are still there, and sending
     * clears them.
     */
    @Test fun aSessionsDraftComesBackWhenItsScreenStateIsMadeAgain() {
        val store = drafts()
        val first = DraftField(ComposerDrafts.session("s1"), store)
        first.text = "Look at the fills from last night"
        val again = DraftField(ComposerDrafts.session("s1"), store)
        assertNotNull(again)
        assertTrue("a new screen state", first !== again)
        assertEquals("Look at the fills from last night", again.text)
        assertEquals("another conversation starts empty", "", DraftField(ComposerDrafts.session("s2"), store).text)
        again.sent()
        assertEquals("", DraftField(ComposerDrafts.session("s1"), store).text)
    }
}
