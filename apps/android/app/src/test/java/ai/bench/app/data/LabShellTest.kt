package ai.bench.app.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

/** The lab shell's rules on the phone; the Mac has the same tests (LabTests.swift). */
class LabShellTest {
    private fun unit(name: String, state: String, paused: LabPause? = null, promises: List<LabPromise> = emptyList(), parts: List<LabPart> = emptyList()) =
        LabUnit(id = name, slug = name, key = name, name = name, kind = "system", stage = "live", state = state, paused = paused, promises = promises, parts = parts)

    private fun provider(id: String, name: String, enabled: Boolean = true, ready: Boolean = true, reason: String? = null, models: List<String> = emptyList()) =
        ProviderInfo(id, name, enabled, ready, reason, models.map { ModelInfo(it, it) })

    @Test fun theReadyDefaultIsLeftToTheServer() {
        val c = startChoice(listOf(provider("a", "Anthropic", models = listOf("opus")), provider("d", "DeepSeek")), Defaults(providerId = "a", modelId = "opus"), null)
        assertNull("a ready default is not named, so a change in Settings applies at once", c.providerId)
        assertEquals("opus", c.label)
        assertNull(c.note); assertNull(c.blocked)
    }

    @Test fun aNotReadyDefaultMovesToTheNextReadyAndSaysWhy() {
        val c = startChoice(listOf(provider("a", "Anthropic", ready = false, reason = "Not logged in"), provider("x", "Off", enabled = false), provider("d", "DeepSeek")), Defaults(providerId = "a"), null)
        assertEquals("d", c.providerId)
        assertEquals("DeepSeek default", c.label)
        assertEquals("Using DeepSeek: Anthropic is not ready (Not logged in).", c.note)
    }

    @Test fun aPickIsNeverSwapped() {
        val c = startChoice(listOf(provider("a", "Anthropic", ready = false, reason = "Not logged in", models = listOf("opus")), provider("d", "DeepSeek")), Defaults(providerId = "d"), "a" to "opus")
        assertEquals("a", c.providerId)
        assertNotNull(c.blocked)
    }

    @Test fun nothingReadyBlocksStartAndSaysWhere() {
        val c = startChoice(listOf(provider("a", "Anthropic", ready = false), provider("d", "DeepSeek", enabled = false)), Defaults(providerId = "a"), null)
        assertEquals("No provider is ready. Set one up in Settings, Providers.", c.blocked)
    }

    @Test fun theContextHoldsTheLabAndNotThePersonsWords() {
        val ctx = labContext(listOf(unit("Meme hunter", "broken"), unit("Farm", "paused", LabPause(reason = "Moving boxes"))))
        assertTrue(ctx.startsWith("The lab as Bench knows it now (2 Units):"))
        assertTrue(ctx.contains("Meme hunter (system, live, broken"))
        assertTrue(ctx.contains("Farm (system, paused by the person: Moving boxes)"))
        assertFalse(ctx.contains("The person asks"))
        assertEquals("", labContext(emptyList()))
    }

    @Test fun aPausedSystemNeedsNothingAndTheGateComesFirst() {
        val broken = LabPromise("fresh", "Fresh", "high", LabPromiseState(state = "broken"))
        val down = LabPart("worker", "service", "", state = LabPartState(status = "down", detail = "Stopped by the person."))
        val paused = unit("Farm", "paused", LabPause(reason = "x"), listOf(broken), listOf(down))
        assertTrue(needsOf(listOf(paused), emptyList(), emptyList()).isEmpty())
        assertFalse(paused.needsAttention())
        val live = unit("Meme", "broken", promises = listOf(broken), parts = listOf(down))
        val gate = LabApproval(id = 3, unit_name = "Meme", action = "restart", part = "stream", actor_kind = "operator")
        val needs = needsOf(listOf(live), listOf(gate), emptyList())
        assertEquals(3, needs.size)
        assertTrue(needs[0] is Need.Gate)
        assertTrue(needs[1] is Need.Promise)
        assertTrue(needs[2] is Need.Part)
        assertEquals("The operator wants to restart stream in Meme", gate.sentence)
    }

    @Test fun pauseWordsAreTrueForItsParts() {
        val now = Instant.now()
        val u = unit("Farm", "paused", LabPause(at = now.toString(), reason = "Moving it."))
        assertEquals("Paused just now: Moving it", pausedLine(u, now.toEpochMilli()))
        assertTrue(pauseEffect(u).startsWith("Its promises are not checked"))
        assertTrue(pauseEffect(u.copy(parts = listOf(LabPart("w", "observed")))).contains("keep running where they run"))
        assertTrue(pauseEffect(u.copy(parts = listOf(LabPart("w", "service")))).startsWith("Bench holds its parts stopped"))
        assertEquals("Paused", healthOf("paused").label)
    }

    @Test fun readsTheShellsWireShapes() {
        val u = BenchJson.decodeFromString<LabUnit>("""{"id":"u","name":"Farm","state":"paused","paused":{"at":"2026-12-13T01:00:00Z","by":"person","reason":"Moving"}}""")
        assertTrue(u.isPaused); assertEquals("Moving", u.paused?.reason)
        val list = BenchJson.decodeFromString<LabUnits>("""{"units":[],"spend":{"today":3.1,"sessions":4}}""")
        assertEquals(3.1, list.spend?.today ?: 0.0, 0.0001)
        val b = BenchJson.decodeFromString<LabBudget>("""{"declared":{"money_per_day":2},"spent":{"today":{"cost":0.75,"tokens":3500,"sessions":2},"week":{"cost":4.1}}}""")
        assertEquals(2.0, b.declared?.money_per_day ?: 0.0, 0.0)
        assertEquals(3500.0, b.spent.today.tokens, 0.0)
        val open = BenchJson.decodeFromString<LabBudget>("""{"declared":null,"spent":{"today":{"cost":0},"week":{"cost":0}}}""")
        assertNull(open.declared)
        val rb = BenchJson.decodeFromString<LabRunbook>("""{"path":"ops/r.md","found":true,"text":"# Runbook"}""")
        assertTrue(rb.found)
        val s = BenchJson.decodeFromString<LabUnitSessions>("""{"sessions":[{"id":"s1","title":"Why?","unit_id":"u"}]}""")
        assertEquals("u", s.sessions.single().unit_id)
    }

    @Test fun moneyAndAgo() {
        assertEquals("$0", money(0.0))
        assertEquals("$3.10", money(3.104))
        assertEquals("", ago(null))
        assertTrue(ago(Instant.now().minusSeconds(300).toString()).endsWith(" ago"))
    }
}
