package ai.bench.app.data

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

class LabTest {
    private val list = """
        {"units":[
          {"id":"u1","slug":"azza-bot","key":"azza-bot","kind":"system","stage":"live",
           "name":"Azza Bot","purpose":"Answers on Telegram","type":"service","area":"money",
           "root":"/srv/azza","path":"bench.yaml","commit":"abc1234567","state":"broken",
           "attention":2,"valid":true,
           "counts":{"parts":2,"parts_up":1,"promises":2,"kept":1,"at_risk":0,"broken":1,"recovering":0,"unknown":0},
           "problems":[{"level":"warning","path":"parts","message":"No health check"}],
           "parts":[
             {"name":"bot","kind":"service","says":"Answers","state":{"status":"up","pid":412,"since":"2026-12-01T00:00:00Z"}},
             {"name":"runner","kind":"job","says":"Settles","every":"5m","state":{"status":"down"}}
           ],
           "promises":[
             {"name":"up","says":"Answers every message","severity":"high",
              "state":{"state":"broken","since":"2026-12-10T00:00:00Z","passes":90,"failures":3,
                       "result":{"status":"fail","summary":"No answer in 40 seconds.","action":"Restart the bot"}}},
             {"name":"settles","says":"Pays out daily","severity":"low","state":{"state":"kept"}}
           ],
           "links":{"uses":[{"ref":"azza-postgres","found":true,"id":"u2","slug":"azza-postgres","name":"Azza Postgres","kind":"resource","stage":"live"}],
                    "apps":[],"owner":{"ref":"money","found":false}},
           "declared":{"kind":"system","name":"Azza Bot"},"manifest":"kind: system\nname: Azza Bot\n"},
          {"id":"u3","slug":"vault","key":"vault","kind":"app","stage":"draft","name":"Vault",
           "state":"unknown","counts":{},"problems":[],"parts":[],"promises":[]}
        ],"count":2,"counts":{"systems":1,"apps":1,"resources":0,"drafts":1,"attention":1},
        "index":{"at":"2026-12-12T09:00:00Z","machine":"mac","error":""}}
    """.trimIndent()

    private val units: LabUnits = BenchJson.decodeFromString(LabUnits.serializer(), list)

    @Test fun decodesTheUnitList() {
        assertEquals(2, units.units.size)
        val u = units.units[0]
        assertEquals("u1", u.ref)
        assertFalse(u.isApp)
        assertEquals("Broken", healthOf(u.state).label)
        assertEquals(1, u.problems.size)
        assertEquals(2, u.counts.parts)
        assertEquals(2, u.parts.size)
        assertEquals(412L, u.parts[0].state?.pid)
        assertEquals(3L, u.promises[0].state?.failures)
        assertEquals("Restart the bot", u.promises[0].state?.result?.action)
        assertEquals("Azza Postgres", u.links?.uses?.first()?.name)
        assertNotNull(u.declared)
        assertEquals("2026-12-12T09:00:00Z", units.index?.at)
        assertTrue(units.units[1].isDraft)
        assertEquals("u3", units.units[1].ref)
    }

    @Test fun decodesAnOpenAndItsTicket() {
        val open = BenchJson.decodeFromString(
            LabOpen.serializer(),
            """{"unit":{"id":"u1","slug":"vault","name":"Vault","key":"vault"},"mode":"native",
                "origin":"https://bench.test","url":"https://bench.test/api/v1/units/u1/app/?bench_app_ticket=t",
                "ticket":"t0k","expires_at":"2026-12-12T10:00:00Z","isolate":"vault"}""",
        )
        assertEquals("Vault", open.unit?.name)
        assertEquals("t0k", open.ticket)
        assertEquals("vault", open.isolate)
    }

    @Test fun decodesEventsAndTheirOlderCursor() {
        val ev = BenchJson.decodeFromString(
            LabEvents.serializer(),
            """{"events":[{"id":9,"at":"2026-12-12T08:00:00Z","unit_id":"u1","part":"bot","kind":"promise_broken",
                "actor_kind":"agent","actor_id":"s1","summary":"Answers every message broke"}],"next_before":3}""",
        )
        assertEquals(1, ev.events.size)
        assertEquals("promise_broken", ev.events[0].kind)
        assertEquals(3L, ev.next_before)
    }

    @Test fun worstPromiseLeadsWithBroken() {
        val u = units.units[0]
        val w = worstPromise(u)
        assertEquals("up", w?.name)
        assertEquals("No answer in 40 seconds", promiseFact(w))
        assertNull(worstPromise(units.units[1]))
    }

    @Test fun healthRanksWorstFirst() {
        val ranked = listOf("kept", "recovering", "unknown", "at_risk", "broken").sortedBy { healthOf(it).rank }
        assertEquals(listOf("broken", "at_risk", "unknown", "recovering", "kept"), ranked)
        assertEquals(Health.Unknown, healthOf("nonsense"))
        assertEquals(Health.Unknown, healthOf(null))
    }

    @Test fun aUnitFactNamesTheWorstThing() {
        val u = units.units[0]
        assertEquals("Broken: No answer in 40 seconds", unitFact(u))
        assertEquals("No parts or promises yet", unitFact(units.units[1]))
        val error = u.copy(problems = listOf(LabProblem("error", "parts[0]", "No name")))
        assertEquals("Manifest has 1 problem", unitFact(error))
        val kept = u.copy(
            state = "kept",
            problems = emptyList(),
            counts = LabCounts(parts = 3, parts_up = 3, promises = 1, kept = 1),
            promises = listOf(LabPromise("up", "Answers", "high", LabPromiseState(state = "kept"))),
        )
        assertEquals("3 parts, all running", unitFact(kept))
        val half = kept.copy(counts = LabCounts(parts = 3, parts_up = 1))
        assertEquals("1 of 3 parts running", unitFact(half))
        val promiseOnly = kept.copy(counts = LabCounts())
        assertEquals("All promises kept", unitFact(promiseOnly))
    }

    @Test fun attentionCountsErrorsAndWarningsApart() {
        val u = units.units[0]
        assertTrue(u.needsAttention())
        assertTrue(u.copy(state = "kept", problems = listOf(LabProblem("error", "", ""))).needsAttention())
        assertFalse(u.copy(state = "kept", problems = listOf(LabProblem("warning", "", ""))).needsAttention())
        assertFalse(u.copy(state = "kept", problems = emptyList()).needsAttention())
    }

    @Test fun sinceOnlyShowsForSomethingNotKept() {
        val now = Instant.parse("2026-12-12T00:00:00Z").toEpochMilli()
        assertEquals("since 12 days", sinceSuffix("broken", "2026-11-30T00:00:00Z", now))
        assertEquals("", sinceSuffix("kept", "2026-11-30T00:00:00Z", now))
        assertEquals("", sinceSuffix("up", "2026-11-30T00:00:00Z", now))
        assertEquals("", sinceSuffix("broken", null, now))
        assertEquals("12 days", sinceWords("2026-11-30T00:00:00Z", now))
        assertEquals("3h", sinceWords("2026-12-11T21:00:00Z", now))
        assertEquals("5m", sinceWords("2026-12-11T23:55:00Z", now))
        assertEquals("", sinceWords("not a time", now))
        assertEquals("", sinceWords("2026-12-11T23:59:30Z", now)) // under a minute: no "0s"
        assertEquals("", sinceWords("2026-12-20T00:00:00Z", now)) // a clock ahead of the phone
        assertEquals("", sinceSuffix("broken", "2026-12-20T00:00:00Z", now))
    }

    @Test fun partFactsJoinTheRunDetail() {
        val up = LabPart("bot", "service", "Answers", state = LabPartState(status = "up", pid = 412, since = Instant.now().minusSeconds(3600).toString()))
        assertEquals("pid 412", partFacts(up)) // the uptime is the row's status
        assertEquals("", partFacts(LabPart("runner", "job", "Settles", every = "5m"))) // the schedule is beside the name
        assertEquals("on 0.0.0.0:8080, port 8080", partFacts(LabPart("api", "service", "Serves", listen = "0.0.0.0:8080", port = 8080)))
        assertEquals("0 * * * *", partFacts(LabPart("cron", "job", "Hourly", cron = "0 * * * *")))
        assertEquals("Running", partStateLabel("up"))
        assertEquals("Stopped", partStateLabel("down"))
        assertEquals("Unknown", partStateLabel(null))
    }

    @Test fun eventsGroupUnderTheirDay() {
        // Noon today in the machine's zone, so the labels do not depend on the zone.
        val now = java.time.LocalDate.now().atTime(12, 0).atZone(java.time.ZoneId.systemDefault()).toInstant().toEpochMilli()
        fun at(hoursAgo: Long) = Instant.ofEpochMilli(now - hoursAgo * 3_600_000).toString()
        val events = listOf(
            LabEvent(id = 3, at = at(3), summary = "c"),
            LabEvent(id = 2, at = at(4), summary = "b"),
            LabEvent(id = 1, at = at(25), summary = "a"),
        )
        val days = groupEvents(events, now)
        assertEquals(2, days.size)
        assertEquals("Today", days[0].day)
        assertEquals(listOf("c", "b"), days[0].events.map { it.summary })
        assertEquals("Yesterday", days[1].day)
        assertEquals(listOf("a"), days[1].events.map { it.summary })
        assertEquals("", dayLabel("bad", now))
    }

    @Test fun eventsSayWhoDidThem() {
        val agent = LabEvent(actor_kind = "agent", actor_id = "s1")
        val session = BenchJson.decodeFromString(
            Session.serializer(),
            """{"id":"s1","title":"Fix the bot","status":"idle"}""",
        )
        assertEquals("agent in Fix the bot", actorLabel(agent, listOf(session)))
        assertEquals("an agent", actorLabel(agent))
        assertEquals("you", actorLabel(LabEvent(actor_kind = "person")))
        assertEquals("a worker", actorLabel(LabEvent(actor_kind = "worker")))
        assertEquals("Bench", actorLabel(LabEvent()))
    }

    @Test fun aDeclaredObjectSurvivesTheWire() {
        val declared: JsonObject = BenchJson.parseToJsonElement("""{"kind":"system"}""").jsonObject
        assertEquals("system", (declared["kind"] as kotlinx.serialization.json.JsonPrimitive).content)
    }
}
