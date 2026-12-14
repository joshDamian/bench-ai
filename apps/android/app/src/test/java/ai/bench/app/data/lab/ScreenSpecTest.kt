package ai.bench.app.data.lab

import ai.bench.app.data.LabApproval
import ai.bench.app.data.LabUnit
import ai.bench.app.data.LabPulse
import ai.bench.app.data.Pin
import ai.bench.app.data.ofKind
import ai.bench.app.data.Session
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

// The formal half of the design check: every screen spec, in every state of its domain, held
// to R1 (no Bench term), R2 (no raw field), R3 (each fact once), R5 (the essentials), R6 (one
// primary, the right words) and R7 (conversations kept and closed). The domain is the product
// of the axes in Fixtures.kt; each test counts the states it walked, so a shrunk domain fails.

class ScreenSpecTest {

    // -- a System ---------------------------------------------------------------------------

    private data class SysCase(val health: HealthAxis, val live: Boolean, val paused: Boolean, val conv: ConvAxis, val full: Boolean, val provider: ProviderAxis) {
        override fun toString() = "system[health=$health live=$live paused=$paused conv=$conv full=$full provider=$provider]"
    }

    private fun sysCases() = HealthAxis.values().flatMap { h -> listOf(true, false).flatMap { live -> listOf(false, true).flatMap { p ->
        ConvAxis.values().flatMap { c -> listOf(true, false).flatMap { full -> ProviderAxis.values().map { pr -> SysCase(h, live, p, c, full, pr) } } } } } }

    private fun sysState(k: SysCase): SystemState {
        val unit = Fx.system(health = k.health, live = k.live, paused = k.paused, full = k.full, apps = listOf("meme-dashboard"))
        val convs = if (!k.full) listOfNotNull(Fx.session(k.conv)) else listOfNotNull(
            Fx.session(k.conv), Fx.session(ConvAxis.Done, "s-old-done", 60 * 30), Fx.session(ConvAxis.Closed, "s-old-closed", 60 * 24 * 12),
        )
        return SystemState(unit = unit, conversations = convs, app = Fx.app("Meme dashboard", "meme-dashboard", "meme-hunter"),
            lastEvent = if (k.full) Fx.event() else null, notesTitle = if (k.full) "Scanner report" else "", costToday = 0.0, now = Fx.now, zone = Fx.zone)
    }

    @Test fun everySystemStateKeepsTheRules() {
        var walked = 0
        for (k in sysCases()) {
            val st = sysState(k)
            val u = st.unit
            val spec = systemSpec(st)
            val w = k.toString()
            SpecRules.r1(spec, w)
            SpecRules.r2(spec, Fx.raw(u), w)
            SpecRules.r3(spec, w)
            SpecRules.r15(spec, w)

            // R5: the essentials of the page in this state.
            for (role in listOf(Role.Back, Role.Menu, Role.Name, Role.StateLine, Role.Composer)) SpecRules.require(spec, w, role.name, spec.first(role) != null)
            SpecRules.require(spec, w, "Show its file", spec.elements.any { it.role == Role.MenuItem && it.act == Act.ShowFile })
            SpecRules.require(spec, w, "Archive…", spec.elements.any { it.role == Role.MenuItem && it.act == Act.Archive })
            SpecRules.require(spec, w, if (k.paused) "Resume" else "Pause…", spec.elements.any { it.role == Role.MenuItem && it.act == (if (k.paused) Act.Resume else Act.Pause) } || (!k.live && !k.paused))
            SpecRules.require(spec, w, "the owned App", spec.first(Role.AppButton)?.text == "Meme dashboard")
            if (k.live) {
                SpecRules.require(spec, w, "four tiles", spec.of(Role.Tile).map { it.text } == listOf("Conversations", "History", "Notes", "Cost and details"))
                SpecRules.require(spec, w, "every check", spec.of(Role.Check).size == u.promises.size)
                SpecRules.require(spec, w, "every job", spec.of(Role.Job).size == u.parts.size)
                if (!k.full) SpecRules.require(spec, w, "the empty checks line", spec.elements.any { it.fact == "checks:none" })
                assertTrue(w, spec.first(Role.Setup) == null)
            } else {
                SpecRules.require(spec, w, "the setup card", spec.first(Role.Setup) != null && spec.of(Role.SetupStep).size == 3)
                assertEquals(w, "Not live yet", spec.first(Role.StateLine)!!.text)
                assertEquals(w, "Tell Bench how it should work…", spec.first(Role.Composer)!!.text)
            }
            // Everything but the menu is on the one first screen (R9 in the spec).
            assertTrue(w, spec.elements.filter { it.role != Role.MenuItem }.all { it.place == Place.FirstScreen })
            assertTrue(w, spec.of(Role.MenuItem).all { it.place == Place.Menu })

            // R6: exactly one primary, with the right words.
            val primaries = spec.elements.filter { it.primary }
            assertEquals("$w: one primary\n${SpecRules.dump(spec)}", 1, primaries.size)
            val p = primaries[0]
            // A System with no checks and no jobs has nothing that can fail.
            val failing = k.health == HealthAxis.Failing && k.live && !k.paused && k.full
            val open = k.conv == ConvAxis.Running || k.conv == ConvAxis.Waiting
            when {
                k.paused && k.live -> assertEquals(w, "Resume", p.text)
                k.paused && !k.live -> assertEquals(w, "Resume", p.text)
                !k.live -> assertEquals(w, "Set it up", p.text)
                open -> { assertEquals(w, Role.Conversation, p.role); assertEquals(w, Act.OpenSession, p.act) }
                failing -> assertEquals(w, "Ask about this", p.text)
                else -> assertEquals(w, "Ask Meme hunter", p.text)
            }
            assertFalse(w, spec.words.any { it.contains("Fix with Bench") || it.contains("Ask the operator") })

            // R7: an open conversation leads, with its state and last words; the pill replies to it.
            val conv = spec.first(Role.Conversation)
            if (open) {
                assertNotNull("$w: open conversation shown", conv)
                assertTrue(w, conv!!.caption.startsWith(if (k.conv == ConvAxis.Waiting) "Waiting for you" else "Working"))
                assertTrue(w, conv.detail.startsWith("“"))
                val i = spec.elements.indexOf(conv)
                val firstBody = spec.elements.indexOfFirst { it.role in setOf(Role.Check, Role.Job, Role.Tile, Role.Setup, Role.Empty) }
                assertTrue("$w: conversation before the health card", i < firstBody)
                if (k.live && !k.paused) {
                    assertNull("$w: Ask about this goes away", spec.elements.firstOrNull { it.role == Role.Primary && it.act == Act.AskAbout })
                    assertEquals(w, "Reply to Meme hunter…", spec.first(Role.Composer)!!.text)
                    assertEquals(w, Act.Reply, spec.first(Role.Composer)!!.act)
                }
            } else {
                assertNull("$w: no conversation card when none is open", conv)
                if (k.live) assertEquals(w, "Ask Meme hunter…", spec.first(Role.Composer)!!.text)
            }
            if (k.live) {
                val tile = spec.of(Role.Tile).first { it.text == "Conversations" }
                assertEquals(w, if (open) 1 else 0, tile.badge)
            }

            // The problem is said once: state line (what, since), check (evidence), cause.
            if (failing && k.full) {
                assertEquals(w, Tone.Bad, spec.first(Role.StateLine)!!.tone)
                assertTrue(w, spec.first(Role.StateLine)!!.text.startsWith("Launch stream silent since"))
                assertEquals(w, "Its stream job has stopped. The job runs outside Bench, so Bench cannot restart it.", spec.first(Role.Cause)!!.text)
                assertEquals(w, Tone.Bad, spec.of(Role.Check).first().tone)
                assertEquals(w, Tone.Bad, spec.of(Role.Job).first().tone)
                assertEquals(w, "Stream", spec.of(Role.Job).first().text)
            }
            // Waiting on a failing automation it uses: calm, said once, with the way to the fix.
            if (k.health == HealthAxis.Waiting && k.live && !k.paused) {
                val st = spec.first(Role.StateLine)!!
                assertEquals(w, "Waiting on Vault", st.text)
                assertEquals(w, Tone.WaitingOn, st.tone)
                val cause = spec.first(Role.Cause)!!
                assertEquals(w, "Vault, which it uses, is failing.", cause.text)
                assertEquals(w, Act.OpenUnit, cause.act)
                assertEquals(w, Fx.VAULT_ID, cause.target)
                assertTrue(w, spec.elements.none { it.tone == Tone.Bad && it.role != Role.MenuItem })
                assertNull("$w: not the failing primary", spec.elements.firstOrNull { it.act == Act.AskAbout })
                assertTrue(w, systemSuggestions(u).first() == "What does it do while Vault is failing?")
            } else assertTrue(w, spec.elements.none { it.tone == Tone.WaitingOn })
            if (k.paused && k.live) {
                assertTrue(w, spec.of(Role.Check).all { it.detail == "Not checked while paused" && it.tone == Tone.Muted })
                assertEquals(w, "“Moving it to the new box”", spec.first(Role.Quote)!!.text)
            }
            // Jobs use their title, else the key with a capital.
            if (k.full && k.live) assertEquals(w, setOf("Scanner", "Trader", "Multichain", "Caller watch", "Stream"), spec.of(Role.Job).map { it.text }.toSet())

            // The composer set to this System, for each provider state.
            val cs = ComposerState(target = u, replying = open && k.live && !k.paused, providers = Fx.providers(k.provider), defaults = Fx.defaults)
            checkComposer(cs, k.provider, w + " composer", u)
            walked++
        }
        assertEquals(4 * 2 * 2 * 5 * 2 * 3, walked)
    }

    /** The composer at rest (the chip alone says a model problem) and with text (the line says it in full). */
    private fun checkComposer(cs: ComposerState, p: ProviderAxis, w: String, target: LabUnit?) {
        val rest = composerSpec(cs)
        assertNull("$w at rest: the chip alone says it", rest.first(Role.ModelLine))
        assertEquals(w, composerSpec(cs.copy(attempted = true)).first(Role.ModelLine)?.text, composerSpec(cs.copy(text = "hello")).first(Role.ModelLine)?.text)
        checkComposerSpec(rest, p, "$w at rest", target, atRest = true)
        checkComposerSpec(composerSpec(cs.copy(text = "hello")), p, "$w with text", target, atRest = false)
    }

    private fun checkComposerSpec(spec: Spec, p: ProviderAxis, w: String, target: LabUnit?, atRest: Boolean) {
        SpecRules.r1(spec, w)
        SpecRules.r2(spec, target?.let { Fx.raw(it) } ?: emptySet(), w)
        SpecRules.r3(spec, w)
        SpecRules.r15(spec, w)
        assertEquals(w, 1, spec.elements.count { it.primary })
        assertEquals(w, listOf("Add files", "Commands", "Talk"), spec.of(Role.Tool).map { it.text })
        val line = spec.first(Role.ModelLine)
        val chip = spec.first(Role.ModelChip)!!
        when (p) {
            ProviderAxis.Ready -> { assertNull(w, line); assertEquals(w, "Opus 5.5", chip.text); assertEquals(w, Tone.Plain, chip.tone) }
            ProviderAxis.Fallback -> {
                if (atRest) assertNull(w, line)
                else assertEquals(w, "Claude is not ready (not signed in), so this runs on DeepSeek.", line!!.text)
                assertEquals(w, Tone.Accent, chip.tone)
                assertEquals(w, "DeepSeek default", chip.text)
            }
            ProviderAxis.None -> {
                if (atRest) assertNull(w, line)
                else { assertEquals(w, Tone.Bad, line!!.tone); assertTrue(w, line.text.startsWith("No model is ready")) }
                assertEquals(w, Tone.Bad, chip.tone)
                assertEquals(w, "No model", chip.text)
                assertFalse(w, spec.first(Role.Send)!!.enabled)
            }
        }
        if (target != null) {
            assertEquals(w, target.name, spec.first(Role.TargetChip)!!.text)
            val sug = spec.of(Role.Suggestion)
            if (spec.first(Role.Composer)!!.text.startsWith("Reply") || !atRest) assertTrue(w, sug.isEmpty())
            else { assertEquals(w, 3, sug.size); assertTrue(w, sug.all { it.act == Act.Suggest }) }
        }
    }

    @Test fun aSuggestionFillsAndAComposerWithTextCanSend() {
        val u = Fx.system(health = HealthAxis.Failing)
        val empty = composerSpec(ComposerState(target = u, providers = Fx.providers(ProviderAxis.Ready), defaults = Fx.defaults))
        assertEquals("Why is the launch stream silent?", empty.of(Role.Suggestion)[0].text)
        assertFalse(empty.first(Role.Send)!!.enabled)
        val typed = composerSpec(ComposerState(target = u, text = "Why?", providers = Fx.providers(ProviderAxis.Ready), defaults = Fx.defaults))
        assertTrue(typed.first(Role.Send)!!.enabled)
        assertTrue("suggestions go once the person types", typed.of(Role.Suggestion).isEmpty())
    }

    // -- Home -------------------------------------------------------------------------------

    /** `stop`: at the pause, the person chose to stop its App too (else it was kept open). */
    private data class HomeCase(val health: HealthAxis, val live: Boolean, val paused: Boolean, val full: Boolean, val gate: Boolean, val conv: ConvAxis, val error: Boolean, val provider: ProviderAxis, val stop: Boolean) {
        override fun toString() = "home[health=$health live=$live paused=$paused full=$full gate=$gate conv=$conv error=$error provider=$provider stop=$stop]"
    }

    private fun homeCases() = HealthAxis.values().flatMap { h -> listOf(true, false).flatMap { live -> listOf(false, true).flatMap { p -> listOf(true, false).flatMap { full ->
        listOf(false, true).flatMap { g -> ConvAxis.values().flatMap { c -> listOf(false, true).flatMap { e -> ProviderAxis.values().flatMap { pr -> listOf(false, true).map { st -> HomeCase(h, live, p, full, g, c, e, pr, st) } } } } } } } } }

    private fun homeState(k: HomeCase): HomeState {
        val featured = Fx.system(health = k.health, live = k.live, paused = k.paused, apps = listOf("meme-dashboard"), uses = listOf("trading-kb"))
        val others = if (!k.full) emptyList() else listOf(
            Fx.system("Hyperliquid trader", "hyperliquid-trader", "Money", HealthAxis.Ok, uses = listOf("trading-kb")),
            Fx.system("Research manager", "research-manager", "Work", HealthAxis.Ok),
            Fx.system("Delphi agent", "delphi-agent", "Work", HealthAxis.Unknown, live = false, full = false),
            Fx.app("Vault", "vault"), Fx.app("Meme dashboard", "meme-dashboard", "meme-hunter").let { a ->
                // Its automation paused: the App kept open says so; stopped with it, it is paused itself.
                when {
                    !k.paused -> a
                    k.stop -> Fx.pausedWith(a, featured)
                    else -> Fx.keptOpen(a, featured)
                }
            },
            Fx.knowledge("Trading knowledge base", "trading-kb"),
        )
        val conv = Fx.session(k.conv)
        val asks = if (k.conv == ConvAxis.Waiting && conv != null) listOf(HomeAsk("a1", conv.id, "Run the tests in the trading folder", conv.title, Fx.iso(5))) else emptyList()
        return HomeState(
            units = listOf(featured) + others,
            gate = if (k.gate) listOf(LabApproval(id = 7, at = Fx.iso(12), unit_id = featured.id, unit_name = featured.name, part = "stream", action = "restart", actor_kind = "operator", reason = "The stream job stopped and the restart is safe.")) else emptyList(),
            asks = asks,
            projects = if (k.full) listOf(HomeProject("p1", "research")) else emptyList(),
            now = Fx.now, zone = Fx.zone, error = if (k.error) "Can't reach the server" else null,
        )
    }

    @Test fun everyHomeStateKeepsTheRules() {
        var walked = 0
        for (k in homeCases()) {
            val st = homeState(k)
            val spec = homeSpec(st)
            val w = k.toString()
            val units = st.units!!
            SpecRules.r1(spec, w)
            SpecRules.r2(spec, units.flatMap { Fx.raw(it) }.toSet(), w)
            SpecRules.r3(spec, w)
            SpecRules.r15(spec, w)

            // R5: the essentials, in every state.
            for (role in listOf(Role.Header, Role.Greeting, Role.Search, Role.Settings, Role.Composer)) SpecRules.require(spec, w, role.name, spec.first(role) != null)
            assertEquals(w, "Good morning", spec.first(Role.Greeting)!!.text)
            assertEquals(w, "Sunday, 13 December", spec.first(Role.Header)!!.text)
            for (s in listOf("Apps", "Automations", "Code and knowledge")) SpecRules.require(spec, w, "section $s", spec.of(Role.Section).any { it.text == s })
            // Every live automation (here few enough to fit), each with its pulse.
            for (u in automations(units)) SpecRules.require(spec, w, "row ${u.name}", spec.elements.any { it.role == Role.Row && it.fact == "pulse:${u.ref}" && it.group == "automations" && it.detail.isNotBlank() })
            // Not live yet is one quiet line, not rows; the one waiting for approval is a Needs-you card instead.
            val notLive = notLiveUnits(units)
            assertEquals(w, if (notLive.isEmpty()) 0 else 1, spec.of(Role.Entry).count { it.fact == "not-live:line" })
            if (notLive.isNotEmpty()) assertEquals(w, "${notLive.size} not live yet", spec.of(Role.Entry).first { it.fact == "not-live:line" }.text)
            assertTrue(w, spec.of(Role.Row).none { it.group == "not-live" })
            // Every App that no pause reaches (here few enough to fit); a paused one is said in the All Apps entry.
            for (u in units.filter { it.isApp }) assertEquals("$w: app ${u.name}", !isPausedApp(u), spec.elements.any { it.role == Role.App && it.text == u.name })
            for (u in units.filter { it.isResource }) SpecRules.require(spec, w, "knowledge ${u.name}", spec.elements.any { it.role == Role.Row && it.group == "code" && it.text == u.name })
            // A quiet project is not listed; "All code" is.
            st.projects.forEach { p -> assertTrue(w, spec.elements.none { it.role == Role.Row && it.text == p.name }) }
            if (st.projects.isNotEmpty()) SpecRules.require(spec, w, "all code", spec.elements.any { it.role == Role.Entry && it.text == "All code · ${st.projects.size}" })
            if (!k.full) {
                SpecRules.require(spec, w, "empty apps line", spec.elements.any { it.fact == "apps:none" } || units.any { it.isApp })
                SpecRules.require(spec, w, "empty code line", spec.elements.any { it.fact == "code:none" })
            }
            if (k.error) SpecRules.require(spec, w, "the notice", spec.first(Role.Notice) != null)
            // No summary sentence, no counts on visible lists, no machine chip.
            assertFalse(w, spec.words.any { Regex("\\b\\d+ (automations|apps|things) need").containsMatchIn(it) })
            assertTrue(w, spec.elements.all { it.badge == 0 })

            // Needs you: what needs the person, each with its own action.
            val failing = k.health == HealthAxis.Failing && k.live && !k.paused
            val needs = spec.of(Role.Needs)
            // The featured automation, not live and fully set up, waits for the person's approval: a card too.
            val ready = !k.live
            assertEquals(w, (if (failing) 1 else 0) + (if (k.gate) 1 else 0) + (if (k.conv == ConvAxis.Waiting) 1 else 0) + (if (ready) 1 else 0), needs.size)
            if (ready) {
                val card = needs.first { it.fact.startsWith("ready:") }
                assertEquals(w, "Meme hunter is ready to go live", card.text)
                assertEquals(w, "Waiting for your approval", card.detail)
                assertEquals(w, listOf("Set it up"), spec.group(card.group).filter { it.role == Role.Primary }.map { it.text })
            }
            for (n in needs) {
                val g = spec.group(n.group)
                assertEquals("$w: one primary in ${n.group}", 1, g.count { it.primary })
                assertTrue(w, g.all { it.place == Place.FirstScreen })
            }
            if (failing) {
                val card = needs.first { it.fact.startsWith("problem:") }
                assertEquals(w, "Launch stream is silent", card.text)
                assertTrue(w, card.detail.startsWith("Meme hunter · since "))
                val g = spec.group(card.group)
                assertEquals(w, listOf("Ask Meme hunter"), g.filter { it.role == Role.Primary }.map { it.text })
                assertEquals(w, listOf("Details"), g.filter { it.role == Role.Secondary }.map { it.text })
                assertTrue("$w: two problems with one cause are one card", g.any { it.text == "Its stream job has stopped." })
                // The evidence, not the check's own sentence.
                assertTrue(w, g.any { it.text == "Nothing new for 13 days." })
                assertFalse(w, g.any { it.text.contains("wrote to its log") })
                assertEquals(w, Tone.Bad, spec.elements.first { it.fact == "pulse:${units[0].ref}" }.tone)
                assertEquals(w, "Nothing new for 13 days", spec.elements.first { it.fact == "pulse:${units[0].ref}" }.detail)
            }
            if (k.gate) assertEquals(w, "Its manager wants to restart its stream job", needs.first { it.fact.startsWith("need:gate") }.text)
            // Waiting: no card of its own (the failing one has it); its row says what it waits on, in its place in the order.
            if (k.health == HealthAxis.Waiting && k.live && !k.paused) {
                assertTrue(w, needs.none { it.target == units[0].ref })
                val row = spec.elements.first { it.fact == "pulse:${units[0].ref}" }
                assertEquals(w, "Waiting on Vault", row.detail)
                assertEquals(w, Tone.WaitingOn, row.tone)
                assertEquals(w, Tone.WaitingOn.name, row.caption)
                if (k.full) assertTrue("$w: before the passing ones", spec.elements.indexOf(row) < spec.elements.indexOfFirst { it.text == "Hyperliquid trader" })
            }
            // An App whose automation is paused: on Home, said once in the All Apps entry; in the
            // Apps view, its own pause mark and line, and stopped, quieter.
            units.firstOrNull { it.slug == "meme-dashboard" }?.let { a ->
                val entry = spec.elements.first { it.fact == "apps:all" }
                val tile = appsSpec(units).elements.first { it.role == Role.App && it.text == "Meme dashboard" }
                if (!k.paused) {
                    val row = spec.elements.first { it.role == Role.App && it.text == "Meme dashboard" }
                    assertEquals("$w: what it belongs to", "Meme hunter", row.detail); assertEquals(w, Tone.Plain, row.tone); assertFalse(w, row.quiet)
                    assertEquals(w, Act.OpenApp, row.act); assertEquals(w, a.ref, row.target)
                    assertEquals("$w: nothing paused, no line", "", entry.detail)
                } else {
                    assertEquals(w, "Meme dashboard is paused", entry.detail)
                    assertTrue("$w: no pause line on Home", spec.words.none { it == "Meme hunter is paused" || it.startsWith("Paused with") })
                }
                when {
                    !k.paused -> { assertEquals("$w: what it belongs to, as on Home", "Meme hunter", tile.detail); assertEquals(w, Tone.Plain, tile.tone); assertFalse(w, tile.quiet) }
                    k.stop -> { assertEquals(w, "Paused with Meme hunter", tile.detail); assertEquals(w, Tone.Paused, tile.tone); assertTrue(w, tile.quiet) }
                    else -> { assertEquals(w, "Meme hunter is paused", tile.detail); assertEquals(w, Tone.Paused, tile.tone); assertFalse(w, tile.quiet) }
                }
                assertEquals(w, Act.OpenApp, tile.act)
                assertEquals(w, a.ref, tile.target)
            }

            // R6: the composer is the screen's one primary; the cards carry their own.
            assertEquals(w, listOf(Role.Composer), spec.elements.filter { it.primary && it.group.isEmpty() }.map { it.role })

            // The Home composer, for each provider state.
            checkComposer(ComposerState(providers = Fx.providers(k.provider), defaults = Fx.defaults), k.provider, "$w composer", null)
            walked++
        }
        assertEquals(4 * 2 * 2 * 2 * 2 * 5 * 2 * 3 * 2, walked)
    }

    @Test fun homeSortsFailingThenWaitingThenTheRest() {
        val ok = Fx.system("Alpha", "alpha", "Money", HealthAxis.Ok)
        val waiting = Fx.system("Beta", "beta", "Money", HealthAxis.Waiting)
        val failing = Fx.system("Gamma", "gamma", "Money", HealthAxis.Failing)
        val unknown = Fx.system("Delta", "delta", "Money", HealthAxis.Unknown)
        val spec = homeSpec(HomeState(units = listOf(ok, waiting, failing, unknown), now = Fx.now, zone = Fx.zone))
        // Failing, waiting on a failing one, then the most recently active (Alpha ran 3m ago; Delta has no pulse).
        assertEquals(listOf("Gamma", "Beta", "Alpha", "Delta"), spec.of(Role.Row).filter { it.group == "automations" }.map { it.text })
        assertEquals(listOf("problem:${failing.ref}"), spec.of(Role.Needs).map { it.fact })
    }

    /** Every kind of job in each of its states: the words, the tone, and the rules. */
    @Test fun everyJobKindAndStateIsSaidPlainly() {
        data class Case(val part: ai.bench.app.data.LabPart, val rhythm: String, val status: String, val tone: Tone, val problem: Boolean = false)
        val cases = listOf(
            Case(Fx.agent("idle", "ok"), "Runs every 15 minutes", "Last ran 3m ago, ended well", Tone.Good),
            Case(Fx.agent("idle", "failed"), "Runs every 15 minutes", "Last ran 3m ago, failed", Tone.Bad),
            Case(Fx.agent("idle", null, ran = null), "Runs every 15 minutes", "Not run yet", Tone.Muted),
            Case(Fx.agent("up", "ok"), "Runs every 15 minutes", "Running now", Tone.Good),
            Case(Fx.agent("down", "ok"), "Runs every 15 minutes", "Held", Tone.Muted),
            Case(Fx.agent("idle", "ok", every = null, wake = "promise_broken"), "Runs when a check fails", "Last ran 3m ago, ended well", Tone.Good),
            Case(Fx.agent("idle", "ok", every = null, wake = "dependency_broken"), "Runs when something it uses fails", "Last ran 3m ago, ended well", Tone.Good),
            Case(Fx.agent("idle", "ok", every = null, cron = "0 6 * * *"), "Runs daily at 06:00", "Last ran 3m ago, ended well", Tone.Good),
            Case(Fx.agent("idle", "ok", every = "1h"), "Runs every hour", "Last ran 3m ago, ended well", Tone.Good),
            Case(Fx.oneOff("up"), "Runs once", "Running", Tone.Good),
            Case(Fx.oneOff("done", 0), "Runs once", "Done", Tone.Good),
            Case(Fx.oneOff("failed", 3), "Runs once", "Failed (exit 3)", Tone.Bad),
            Case(Fx.oneOff("failed"), "Runs once", "Failed", Tone.Bad),
            Case(ai.bench.app.data.LabPart(name = "stream", kind = "service", state = ai.bench.app.data.LabPartState(status = "up")), "Always on", "Running", Tone.Good),
            Case(ai.bench.app.data.LabPart(name = "stream", kind = "service", state = ai.bench.app.data.LabPartState(status = "down")), "Always on", "Stopped", Tone.Bad, problem = true),
        )
        var walked = 0
        for (c in cases) for (paused in listOf(false, true)) for (health in listOf(HealthAxis.Ok, HealthAxis.Waiting)) {
            val u = Fx.system(health = health, paused = paused).let { it.copy(parts = it.parts.filter { p -> p.name != "stream" } + c.part) }
            val w = "job[${c.part.kind} ${c.part.state?.status} ${c.status} paused=$paused health=$health]"
            assertEquals(w, c.rhythm, partRhythm(c.part))
            assertEquals(w, c.status, partStatus(c.part, Fx.now))
            assertEquals(w, c.tone, partTone(c.part))
            val spec = systemSpec(SystemState(u, emptyList(), null, null, "", 0.0, Fx.now, zone = Fx.zone))
            SpecRules.r1(spec, w); SpecRules.r2(spec, Fx.raw(u), w); SpecRules.r3(spec, w); SpecRules.r15(spec, w)
            val chip = spec.elements.first { it.fact == "job:${c.part.name}" }
            assertEquals(w, c.part.label, chip.text)
            assertEquals(w, if (paused) "" else c.status, chip.detail)
            assertEquals(w, if (paused) Tone.Muted else c.tone, chip.tone)
            // A held agent, a failed run or a failed one-off is not the automation failing; a stopped service is.
            val failingNow = !paused && c.problem
            assertEquals(w, failingNow, spec.first(Role.StateLine)!!.tone == Tone.Bad)
            if (!paused && health == HealthAxis.Waiting && !c.problem) assertEquals(w, "Waiting on Vault", spec.first(Role.StateLine)!!.text)
            assertEquals(w, failingNow, homeSpec(HomeState(units = listOf(u), now = Fx.now, zone = Fx.zone)).of(Role.Needs).isNotEmpty())
            // Its sheet: facts in plain words; the output only for a failed one-off, and only there.
            val facts = jobFacts(c.part, u, Fx.now, Fx.zone)
            val sheet = Spec("sheet", facts.map { (k, v) -> SpecElement(Role.Row, text = k, fact = k, detail = v) } + SpecElement(Role.Footnote, text = jobNote(c.part), fact = "note"))
            SpecRules.r1(sheet, w); SpecRules.r2(sheet, Fx.raw(u), w)
            assertEquals(w, c.part.kind == "job" && c.part.state?.status == "failed", jobTail(c.part) != null)
            walked++
        }
        assertEquals(15 * 2 * 2, walked)
        assertEquals("Next run" to "Today 09:53", jobFacts(Fx.agent("idle", "ok"), Fx.system(), Fx.now, Fx.zone).first { it.first == "Next run" })
        assertTrue(jobFacts(Fx.agent("idle", "ok", every = null, wake = "promise_broken"), Fx.system(), Fx.now, Fx.zone).none { it.first == "Next run" })
    }

    @Test fun homeBeforeTheFirstReadStillHasItsFrame() {
        val spec = homeSpec(HomeState(units = null, now = Fx.now, zone = Fx.zone))
        for (role in listOf(Role.Header, Role.Greeting, Role.Search, Role.Settings, Role.Composer)) assertNotNull(spec.first(role))
        SpecRules.r1(spec, "loading")
    }

    @Test fun anEmptyLabFillsTheComposerWithAStart() {
        val spec = homeSpec(HomeState(units = emptyList(), now = Fx.now, zone = Fx.zone))
        assertEquals("Find what already runs on this machine and add it", spec.first(Role.Composer)!!.detail)
        assertNotNull(spec.elements.firstOrNull { it.fact == "automations:none" })
        assertTrue(spec.of(Role.Entry).none { it.act == Act.OpenList && it.fact == "automations:all" })
    }

    @Test fun pausedAutomationsStayInTheirAreaAndNeedNothing() {
        val spec = homeSpec(HomeState(units = listOf(Fx.system(health = HealthAxis.Failing, paused = true)), now = Fx.now, zone = Fx.zone))
        assertTrue(spec.of(Role.Needs).isEmpty())
        val row = spec.of(Role.Row).first { it.text == "Meme hunter" }
        assertEquals("Paused: Moving it to the new box", row.detail)
        assertEquals(Tone.Paused, row.tone)
    }

    // -- Home, one rule for every section ----------------------------------------------------

    private enum class CodeAxis { None, QuietOnly, FewBusy, MoreBusyThanFit }
    /** Nothing pinned; one of each kind pinned; more of each kind pinned than Home has room for. */
    private enum class PinAxis { None, One, MoreThanFit }
    /** `paused`: how many Apps a pause reaches (3 stands for three or more). */
    private data class RuleCase(val code: CodeAxis, val pins: PinAxis, val many: Boolean, val paused: Int = 1) {
        val pinned get() = pins != PinAxis.None
        override fun toString() = "rule[code=$code pins=$pins many=$many paused=$paused]"
    }

    /** A plain automation of one kind, named and slugged so each is its own. */
    private fun auto(n: Int, area: String, kind: String, minutes: Long = 5): LabUnit {
        val name = "Auto ${"%02d".format(n)}"
        val slug = "auto${"%02d".format(n)}"
        val u = when (kind) {
            "failing" -> Fx.system(name, slug, area, HealthAxis.Ok, full = false).copy(pulse = LabPulse("failing", "Nothing new from $name", at = Fx.iso(60 * 24 * 13)), state = "broken")
            "waiting" -> Fx.system(name, slug, area, HealthAxis.Waiting, full = false)
            "paused" -> Fx.system(name, slug, area, HealthAxis.Ok, paused = true, full = false)
            "ready" -> Fx.system(name, slug, area, HealthAxis.Unknown, live = false, full = true)
            "draft" -> Fx.system(name, slug, area, HealthAxis.Unknown, live = false, full = false)
            else -> Fx.system(name, slug, area, HealthAxis.Ok, full = false).copy(pulse = LabPulse("ok", "Ran", at = Fx.iso(minutes)), state = "kept")
        }
        return u
    }

    private fun ruleUnits(k: RuleCase): List<LabUnit> {
        val areas = listOf("Money", "Work", "Ops")
        val autos = if (k.many) {
            listOf(auto(1, "Money", "failing"), auto(2, "Work", "failing"), auto(3, "Ops", "waiting"), auto(4, "Money", "paused")) +
                (5..11).map { auto(it, areas[it % 3], "ok", minutes = (60 * (12 - it)).toLong()) }
        } else listOf(auto(1, "Money", "ok", 10), auto(2, "Work", "ok", 20), auto(3, "Ops", "paused"))
        val notLive = if (k.many) listOf(auto(20, "Work", "draft"), auto(21, "Money", "draft"), auto(22, "Ops", "ready")) else emptyList()
        val apps = (1..(if (k.many) 12 else 3)).map { Fx.app("App ${"%02d".format(it)}", "app${"%02d".format(it)}", owner = if (it % 2 == 0) autos[1].slug else "") }.toMutableList()
        // The first Apps are reached by a pause, each a different way: stopped with its
        // automation, kept open while it is paused, paused on its own; three or more is four
        // when there are enough.
        val reach = minOf(apps.size, if (k.paused >= 3) 4 else k.paused)
        for (i in 0 until reach) apps[i] = when (i % 3) {
            0 -> Fx.pausedWith(apps[i], autos[0])
            1 -> Fx.keptOpen(apps[i], autos[0])
            else -> apps[i].copy(state = "paused", paused = ai.bench.app.data.LabPause(at = Fx.iso(30), by = "person", reason = ""))
        }
        return autos + notLive + apps + listOf(Fx.knowledge("Trading knowledge base", "trading-kb"))
    }

    private fun ruleProjects(code: CodeAxis): List<HomeProject> {
        val quiet = (1..8).map { HomeProject("q$it", "quiet-$it") }
        return when (code) {
            CodeAxis.None -> emptyList()
            CodeAxis.QuietOnly -> quiet
            CodeAxis.FewBusy -> quiet + listOf(HomeProject("b1", "meme-hunter", active = 1, failed = 1), HomeProject("b2", "bench-ai", active = 1, review = 1), HomeProject("b3", "kron", active = 1))
            CodeAxis.MoreBusyThanFit -> quiet + listOf(
                HomeProject("b1", "meme-hunter", active = 2, failed = 2), HomeProject("b2", "bench-ai", active = 1, review = 1), HomeProject("b3", "kron", active = 1, running = 1),
                HomeProject("b4", "moments", active = 3), HomeProject("b5", "research", lastAt = Fx.iso(60 * 3)), HomeProject("b6", "js-runner", lastAt = Fx.iso(60 * 24 * 3)),
                HomeProject("b7", "azza-bot", active = 1, failed = 1, lastAt = Fx.iso(5)),
            )
        }
    }

    private fun ruleState(k: RuleCase): HomeState {
        val units = ruleUnits(k)
        val projects = ruleProjects(k.code)
        // One: an App, the automation that would sort last, a quiet project. More than fit: six
        // Apps from the last (a paused one among them when the first is paused), seven
        // automations from the last, seven quiet projects; the oldest pin first.
        val pins = when (k.pins) {
            PinAxis.None -> emptyList()
            PinAxis.One -> listOfNotNull(
                Pin("unit", units.last { it.isApp }.ref, Fx.iso(100)),
                Pin("unit", units.last { it.isSystem && !it.isDraft }.ref, Fx.iso(90)),
                projects.firstOrNull { it.id == "q3" }?.let { Pin("project", it.id, Fx.iso(80)) },
            )
            PinAxis.MoreThanFit -> {
                val apps = (units.filter { it.isApp }.reversed().take(5) + units.first { it.isApp }).distinct()
                val autos = units.filter { it.isSystem && !it.isDraft }.reversed().take(7)
                val ps = projects.filter { it.id.startsWith("q") }.take(7)
                apps.mapIndexed { i, a -> Pin("unit", a.ref, Fx.iso(1000L - i)) } + autos.mapIndexed { i, a -> Pin("unit", a.ref, Fx.iso(900L - i)) } +
                    ps.mapIndexed { i, p -> Pin("project", p.id, Fx.iso(800L - i)) }
            }
        }
        val gate = if (k.many) listOf(LabApproval(id = 7, at = Fx.iso(12), unit_id = units[0].id, unit_name = units[0].name, part = "stream", action = "restart", actor_kind = "operator")) else emptyList()
        val asks = if (k.many) listOf(HomeAsk("a1", "s1", "Run the tests in the trading folder", "Why is the launch stream silent?", Fx.iso(5))) else emptyList()
        return HomeState(units = units, gate = gate, asks = asks, projects = projects, pins = pins, now = Fx.now, zone = Fx.zone)
    }

    /** The elements of one section: from its heading to the next heading (or the composer). */
    private fun sectionOf(spec: Spec, heading: String): List<SpecElement> {
        val at = spec.elements.indexOfFirst { it.role == Role.Section && it.text == heading }
        assertTrue("section $heading", at >= 0)
        return spec.elements.drop(at + 1).takeWhile { it.role != Role.Section && it.role != Role.Composer }.filter { it.group != "not-live" }
    }

    @Test fun everyHomeStateFollowsTheOneRule() {
        var walked = 0
        for (code in CodeAxis.values()) for (pinAxis in PinAxis.values()) for (many in listOf(false, true)) for (paused in 0..3) {
            val k = RuleCase(code, pinAxis, many, paused)
            val pinned = k.pinned
            val w = k.toString()
            val st = ruleState(k)
            val spec = homeSpec(st)
            val units = st.units!!
            SpecRules.r1(spec, w); SpecRules.r2(spec, units.flatMap { Fx.raw(it) }.toSet(), w); SpecRules.r3(spec, w); SpecRules.r15(spec, w)
            val pinnedUnits = st.pins.filter { it.kind == "unit" }.map { it.id }

            // Needs you: at most three cards, then "N more need you"; the order is problems, questions, conversations, ready.
            val cards = needCards(st)
            assertEquals(w, minOf(3, cards.size), spec.of(Role.Needs).size)
            val more = spec.elements.filter { it.fact == "needs:more" }
            if (cards.size > 3) {
                val n = cards.size - 3
                assertEquals(w, listOf(if (n == 1) "1 more needs you" else "$n more need you"), more.map { it.text })
                assertEquals(w, Act.OpenList, more[0].act); assertEquals(w, "needs", more[0].target)
                assertEquals("$w: the entry follows the cards", Role.Entry, spec.elements[spec.elements.indexOf(spec.of(Role.Needs).last()) + spec.group(spec.of(Role.Needs).last().group).size].role)
            } else assertTrue(w, more.isEmpty())
            val order = cards.map { it[0].fact.substringBefore(':') }
            val rank = mapOf("problem" to 0, "need" to 1, "ready" to 3)
            assertEquals(w, order.map { rank[it] ?: 2 }.sorted(), order.map { rank[it] ?: 2 })
            // The conversation that waits is after the gate's question; the ready one is last.
            if (k.many) {
                assertEquals(w, listOf("problem", "problem", "need", "need", "ready"), order)
                assertEquals(w, listOf("need:gate:7", "need:ask:a1"), cards.map { it[0].fact }.filter { it.startsWith("need:") })
                val ready = cards.last()[0]
                assertEquals(w, "${units.first { it.isReady() }.name} is ready to go live", ready.text)
                assertEquals(w, "Waiting for your approval", ready.detail)
                assertEquals(w, listOf("Set it up"), cards.last().filter { it.role == Role.Primary }.map { it.text })
                assertEquals(w, 1, cards.last().count { it.primary })
            } else assertTrue(w, cards.isEmpty())

            // Apps: the pinned ones first (oldest pin first), then the rest by name, a paused one only
            // when pinned; at most 4 in all, then "All Apps · N" with the paused ones said once.
            val apps = sectionOf(spec, "Apps")
            val allApps = units.filter { it.isApp }
            val appCount = allApps.size
            val pinOrder = st.pins.filter { it.kind == "unit" }.sortedBy { it.at }.map { it.id }
            val pinnedApps = pinOrder.mapNotNull { id -> allApps.firstOrNull { it.ref == id } }
            val expected = (pinnedApps + allApps.filter { a -> a !in pinnedApps && !isPausedApp(a) }.sortedBy { it.name }).take(4)
            val tiles = apps.filter { it.role == Role.App }
            assertEquals(w, expected.map { it.name }, tiles.map { it.text })
            assertTrue("$w: at most 4", tiles.size <= 4)
            for ((t, a) in tiles.zip(expected)) {
                assertEquals("$w: ${a.name} says what it belongs to", if (a.owner.isBlank()) "On its own" else units.first { it.slug == a.owner }.name, t.detail)
                assertEquals("$w: ${a.name} pin mark", a in pinnedApps, t.pinned)
                assertFalse("$w: ${a.name} is never faded on Home", t.quiet)
                assertEquals("$w: ${a.name} pause mark", if (isPausedApp(a)) Tone.Paused else Tone.Plain, t.tone)
            }
            if (k.pins == PinAxis.MoreThanFit) assertEquals("$w: more pins than fit: the first four pins", pinnedApps.take(4).map { it.name }, tiles.map { it.text })
            val pausedNames = allApps.filter { isPausedApp(it) }.map { it.name }.sorted()
            val pausedWords = when (pausedNames.size) { 0 -> ""; 1 -> "${pausedNames[0]} is paused"; 2 -> "${pausedNames[0]} and ${pausedNames[1]} are paused"; else -> "${pausedNames.size} Apps are paused" }
            assertEquals(w, if (paused >= 3) "${minOf(appCount, if (many) 4 else 3)} Apps are paused" else pausedWords, apps.last().detail)
            assertEquals(w, "All Apps · $appCount", apps.last().text)
            assertEquals(w, Role.Entry, apps.last().role); assertEquals(w, "apps", apps.last().target); assertEquals(w, Act.OpenList, apps.last().act)

            // Automations: pinned first, then failing, waiting, newest, paused; at most 5 in all; "All automations · N" last.
            val section = sectionOf(spec, "Automations")
            val rows = section.filter { it.role == Role.Row }
            val live = automations(units)
            val pinnedAutoList = pinOrder.mapNotNull { id -> live.firstOrNull { it.ref == id } }
            val pinnedAutos = pinnedAutoList.size
            assertEquals(w, minOf(live.size, 5), rows.size)
            assertEquals("$w: the pinned first, in pin order, up to the limit", pinnedAutoList.take(5).map { it.ref }, rows.take(minOf(5, pinnedAutos)).map { it.target })
            val rest = rows.drop(pinnedAutos)
            val rankOf = { e: SpecElement -> when (e.caption) { Tone.Bad.name -> 0; Tone.WaitingOn.name -> 1; Tone.Paused.name -> 3; else -> 2 } }
            assertEquals(w, rest.map(rankOf).sorted(), rest.map(rankOf))
            if (k.many && k.pins != PinAxis.MoreThanFit) assertEquals(w, listOf("Auto 01", "Auto 02", "Auto 03"), rest.take(3).map { it.text }) // two failing, then the one waiting
            assertEquals(w, "All automations · ${live.size}", section.last().text)
            assertEquals(w, Role.Entry, section.last().role); assertEquals(w, "automations", section.last().target)

            // Not live yet: one quiet line, without the one waiting for approval.
            val line = spec.elements.filter { it.fact == "not-live:line" }
            if (k.many) { assertEquals(w, listOf("3 not live yet"), line.map { it.text }); assertEquals(w, "automations:notlive", line[0].target) } else assertTrue(w, line.isEmpty())

            // Code and knowledge: pinned code first, then only the busy, busiest first, then the
            // knowledge; at most 5 rows in all; "All code · N" last.
            val codeEls = sectionOf(spec, "Code and knowledge")
            val projectRows = codeEls.filter { it.role == Role.Row && it.caption == "Code" }
            val projectPins = st.pins.filter { it.kind == "project" }.sortedBy { it.at }.mapNotNull { p -> st.projects.firstOrNull { it.id == p.id } }
            val pinnedProjects = minOf(5, projectPins.size)
            val busy = HomeCode.busy(st.projects, st.now)
            val busyRest = busy.filter { b -> projectPins.none { it.id == b.id } }
            assertEquals(w, (projectPins + busyRest).take(5).map { it.name }, projectRows.map { it.text })
            if (k.pins == PinAxis.One && projectPins.isNotEmpty()) assertEquals(w, "quiet-3", projectRows[0].text)
            val restRows = projectRows.drop(pinnedProjects)
            assertEquals(w, restRows.map { it.text }, busyRest.take(5 - pinnedProjects).map { it.name })
            val ranks = restRows.map { r -> HomeCode.rank(st.projects.first { it.id == r.target }) }
            assertEquals(w, ranks.sorted(), ranks)
            if (k.code == CodeAxis.None) assertTrue(w, projectRows.isEmpty())
            val lines = projectRows.map { it.detail }.filter { it.isNotBlank() }
            assertEquals("$w: no line repeated across code rows", lines.size, lines.toSet().size)
            if (st.projects.isEmpty()) assertTrue(w, codeEls.none { it.fact == "code:all" })
            else { assertEquals(w, "All code · ${st.projects.size}", codeEls.last().text); assertEquals(w, "projects", codeEls.last().target); assertEquals(w, Role.Entry, codeEls.last().role) }
            // The knowledge fills what the code leaves of the 5, and says what uses it.
            val knowledgeRows = codeEls.filter { it.role == Role.Row && it.caption == "Knowledge" }
            assertEquals(w, minOf(1, 5 - projectRows.size), knowledgeRows.size)
            assertTrue(w, knowledgeRows.all { it.detail == "Not used yet" })
            assertTrue("$w: at most 5 rows", codeEls.count { it.role == Role.Row } <= 5)
            // Nothing is shown twice: an App or automation is in one place.
            val facts = spec.elements.map { it.fact }
            assertEquals(w, facts.size, facts.toSet().size)
            walked++
        }
        assertEquals(4 * 3 * 2 * 4, walked)
    }

    @Test fun thePausedAppsAreSaidOnceInTheSameWords() {
        val sys = Fx.system(paused = true)
        val names = listOf("Stitch board", "Meme dashboard", "Vault", "Atlas")
        fun lab(n: Int) = names.mapIndexed { i, name -> Fx.app(name, name.lowercase().replace(' ', '-')).let { if (i < n) Fx.keptOpen(it, sys) else it } }
        assertEquals("", pausedAppsLine(lab(0)))
        assertEquals("Stitch board is paused", pausedAppsLine(lab(1)))
        assertEquals("Meme dashboard and Stitch board are paused", pausedAppsLine(lab(2)))
        assertEquals("3 Apps are paused", pausedAppsLine(lab(3)))
        assertEquals("4 Apps are paused", pausedAppsLine(lab(4)))
        assertEquals("On its own", appBelongs(Fx.app("Vault", "vault"), lab(0)))
        assertEquals("Meme hunter", appBelongs(Fx.app("Meme dashboard", "meme-dashboard", "meme-hunter"), listOf(Fx.system())))
    }

    private fun LabUnit.isReady() = isSystem && isDraft && draftLine(this) == "Waiting for your approval"

    @Test fun codeSaysWhatItIsDoingInTheSameWordsOnEveryDevice() {
        fun a(p: HomeProject) = HomeCode.activity(p, Fx.now)
        assertEquals("1 change fails its checks", a(HomeProject("a", "a", failed = 1, review = 2, active = 3)))
        assertEquals("2 changes fail their checks", a(HomeProject("a", "a", failed = 2)))
        assertEquals("1 change waits for your review", a(HomeProject("a", "a", review = 1, active = 1)))
        assertEquals("3 changes wait for your review", a(HomeProject("a", "a", review = 3)))
        assertEquals("Bench is changing it now", a(HomeProject("a", "a", running = 1, active = 2)))
        assertEquals("1 change in progress", a(HomeProject("a", "a", active = 1)))
        assertEquals("4 changes in progress", a(HomeProject("a", "a", active = 4)))
        assertNull(a(HomeProject("a", "a")))
        assertNull("older than a week: quiet", a(HomeProject("a", "a", lastAt = Fx.iso(60 * 24 * 8))))
        assertEquals("Worked on a minute ago", a(HomeProject("a", "a", lastAt = Fx.iso(0))))
        assertEquals("Worked on 45m ago", a(HomeProject("a", "a", lastAt = Fx.iso(45))))
        assertEquals("Worked on 3h ago", a(HomeProject("a", "a", lastAt = Fx.iso(60 * 3))))
        assertEquals("Worked on 3 days ago", a(HomeProject("a", "a", lastAt = Fx.iso(60 * 24 * 3))))
        // Ranking: failed, review, running, active, recent; ties newest first, then by name.
        val ps = listOf(HomeProject("1", "r", lastAt = Fx.iso(10)), HomeProject("2", "z", active = 1, lastAt = Fx.iso(30)), HomeProject("3", "y", active = 1, lastAt = Fx.iso(5)),
            HomeProject("4", "x", running = 1), HomeProject("5", "w", review = 1), HomeProject("6", "v", failed = 1), HomeProject("7", "u", active = 1, lastAt = Fx.iso(5)), HomeProject("8", "quiet"))
        assertEquals(listOf("v", "w", "x", "u", "y", "z", "r"), HomeCode.busy(ps, Fx.now).map { it.name })
        assertEquals("No changes in progress", projectLine(HomeProject("a", "a")))
    }

    @Test fun appsGoPinnedThenLatelyOpenedThenByNameAndPausedLast() {
        val apps = listOf(Fx.app("Delta", "delta"), Fx.app("Alpha", "alpha"), Fx.app("Charlie", "charlie"), Fx.app("Bravo", "bravo"), Fx.app("Echo", "echo"))
        val sys = Fx.system()
        val paused = listOf(apps[0], apps[1], Fx.keptOpen(apps[2], sys), apps[3], apps[4])
        val pins = listOf(Pin("unit", "echo", Fx.iso(10)), Pin("unit", "delta", Fx.iso(50)))
        // Oldest pin first (Delta), then the opened ones (Bravo newest), the kept-open Charlie last.
        val order = orderedApps(paused, pins, mapOf("bravo" to 2000L, "alpha" to 1000L)).map { it.name }
        assertEquals(listOf("Delta", "Echo", "Bravo", "Alpha", "Charlie"), order)
        assertEquals(listOf("Alpha", "Bravo", "Charlie", "Delta", "Echo"), appsSpec(paused).of(Role.App).map { it.text })
    }

    @Test fun theFullViewsHoldEverything() {
        val st = ruleState(RuleCase(CodeAxis.FewBusy, PinAxis.One, true))
        val units = st.units!!
        assertEquals(needCards(st).size, needsSpec(st).of(Role.Needs).size)
        assertEquals(units.count { it.isApp }, appsSpec(units).of(Role.App).size)
        val all = automationsSpec(units, AutoFilter(), Fx.now)
        SpecRules.r1(all, "automations"); SpecRules.r3(all, "automations"); SpecRules.r15(all, "automations")
        assertEquals(listOf("All areas", "Money", "Ops", "Work"), all.of(Role.Choice).filter { it.group == "chips-area" }.map { it.text })
        assertEquals(listOf("Any state", "Failing", "Waiting", "Passing", "Paused", "Not live yet"), all.of(Role.Choice).filter { it.group == "chips-state" }.map { it.text })
        assertEquals(listOf("All areas", "Any state"), all.of(Role.Choice).filter { it.selected }.map { it.text })
        assertEquals(units.count { it.isSystem }, all.of(Role.Row).size)
        assertEquals(listOf("Money", "Ops", "Work"), all.of(Role.Section).map { it.text })
        val notLive = automationsSpec(units, AutoFilter(state = AutoState.NotLive), Fx.now)
        assertEquals(units.count { it.isSystem && it.isDraft }, notLive.of(Role.Row).size)
        assertTrue(notLive.of(Role.Choice).first { it.text == "Not live yet" }.selected)
        assertEquals(listOf("Auto 01", "Auto 02"), automationsSpec(units, AutoFilter(state = AutoState.Failing), Fx.now).of(Role.Row).map { it.text })
        assertEquals(listOf("Ops"), automationsSpec(units, AutoFilter(area = "Ops", state = AutoState.Waiting), Fx.now).of(Role.Section).map { it.text })
        assertEquals("No automation matches", automationsSpec(units, AutoFilter(area = "Ops", state = AutoState.Failing), Fx.now).first(Role.Empty)!!.text)
        assertEquals(1, all.of(Role.Name).size)
    }

    @Test fun pinsAreListedOldestFirstAndDecode() {
        val pins = listOf(Pin("unit", "b", "2026-12-13T09:00:00Z"), Pin("project", "p", "2026-12-13T08:00:00Z"), Pin("unit", "a", "2026-12-12T09:00:00Z"))
        assertEquals(listOf("a", "b"), pins.ofKind("unit"))
        val json = kotlinx.serialization.json.Json { ignoreUnknownKeys = true }
        val list = json.decodeFromString<ai.bench.app.data.PinList>("""{"pins":[{"kind":"unit","id":"u1","at":"2026-12-13T09:00:00Z"},{"kind":"project","id":"p1","at":"2026-12-13T09:01:00Z"}]}""")
        assertEquals(listOf("u1"), list.pins.ofKind("unit")); assertEquals(listOf("p1"), list.pins.ofKind("project"))
    }

    @Test fun theMenuSaysPinOrUnpinWithoutBenchWords() {
        val on = systemSpec(SystemState(Fx.system(), emptyList(), now = Fx.now, zone = Fx.zone, pinned = true))
        val off = systemSpec(SystemState(Fx.system(), emptyList(), now = Fx.now, zone = Fx.zone, pinned = false))
        assertEquals("Unpin from Home", on.of(Role.MenuItem).first { it.act == Act.Pin }.text)
        assertEquals("Pin to Home", off.of(Role.MenuItem).first { it.act == Act.Pin }.text)
    }

    // -- Conversations ----------------------------------------------------------------------

    @Test fun everyConversationsStateKeepsTheRules() {
        var walked = 0
        val all = ConvAxis.values().filter { it != ConvAxis.None }
        // Every subset of conversation states, and the empty list, and the unread one.
        val subsets = (0 until (1 shl all.size)).map { m -> all.filterIndexed { i, _ -> m and (1 shl i) != 0 } }
        for (set in subsets) for (twice in listOf(false, true)) {
            val sessions: List<Session> = set.flatMapIndexed { i, c ->
                listOfNotNull(Fx.session(c, "s$i", 10L + i * 60), if (twice) Fx.session(c, "t$i", 600L + i * 60) else null)
            }
            val spec = conversationsSpec(ConversationsState("Meme hunter", sessions, Fx.now, Fx.zone))
            val w = "conversations$set twice=$twice"
            SpecRules.r1(spec, w)
            SpecRules.r3(spec, w)
            SpecRules.r15(spec, w)
            assertEquals(w, 1, spec.elements.count { it.primary })
            assertEquals(w, "Meme hunter", spec.first(Role.Back)!!.text)
            val groups = spec.of(Role.Section).map { it.text }
            val want = listOfNotNull(
                "Open".takeIf { set.any { it == ConvAxis.Running || it == ConvAxis.Waiting } },
                "Done".takeIf { ConvAxis.Done in set }, "Closed".takeIf { ConvAxis.Closed in set },
            )
            assertEquals(w, want, groups)
            // R7: every conversation is listed, closed ones too; closing is offered on open and
            // done ones, Reopen on closed ones; nothing is lost.
            assertEquals(w, sessions.map { it.id }.toSet(), spec.of(Role.Row).map { it.target }.toSet())
            for (r in spec.of(Role.Row)) {
                val s = sessions.first { it.id == r.target }
                assertEquals(w, if (s.archived_at != null) "Reopen" else "Close", r.caption)
                if (s.archived_at != null) { assertEquals(w, "Closed", r.group); assertEquals(w, Tone.Closed, r.tone) }
                if (s.status == "waiting") assertTrue(w, r.detail.startsWith("Waiting for you: "))
            }
            // Newest first inside each group.
            for (g in want) {
                val rows = spec.group(g).filter { it.role == Role.Row }.map { r -> sessions.first { it.id == r.target }.updated_at }
                assertEquals(w, rows.sortedDescending(), rows)
            }
            if (sessions.isEmpty()) assertNotNull(w, spec.elements.firstOrNull { it.fact == "empty" }) else assertNotNull(w, spec.first(Role.Footnote))
            walked++
        }
        assertEquals((1 shl 4) * 2, walked)
    }

    // -- words ------------------------------------------------------------------------------

    @Test fun aCheckSentenceGivesItsSubject() {
        assertEquals("Launch stream", checkSubject("The launch stream wrote to its log in the last 15 minutes"))
        assertEquals("Scanner", checkSubject("The scanner ran in the last 10 minutes."))
        assertEquals("FX rates", checkSubject("FX rates are less than 10 minutes old"))
        assertNull(checkSubject(""))
        assertNull(checkSubject("Healthy"))
    }

    @Test fun aProblemIsSaidInPlainWords() {
        val p = ai.bench.app.data.LabPulse("failing", "Nothing new", at = Fx.iso(60 * 24 * 13), promise = "The launch stream wrote to its log in the last 15 minutes")
        assertEquals("Launch stream is silent", problemHeadline(p, "Meme hunter"))
        assertEquals("Meme hunter's launch stream is silent", problemPhrase(p, "Meme hunter"))
        assertEquals("Why is the launch stream silent?", problemQuestion(p, "Meme hunter"))
        assertEquals("Launch stream silent since 30 November", problemStateLine(p, Fx.now, Fx.zone))
        val rates = ai.bench.app.data.LabPulse("failing", "Not answering", promise = "FX rates are less than 10 minutes old")
        assertEquals("FX rates are not answering", problemHeadline(rates, "HyperFX"))
        val odd = ai.bench.app.data.LabPulse("failing", "Failing", promise = "Healthy")
        assertEquals("A check on Farm is failing", problemHeadline(odd, "Farm"))
    }

    @Test fun timesUnderAMinuteOrAheadSayNoNumber() {
        assertEquals("", durationWords(Fx.iso(0), Fx.now))
        assertEquals("", durationWords(Fx.iso(-60 * 24 * 35), Fx.now))
        assertEquals("just now", agoWords(Fx.iso(-60 * 24 * 35), Fx.now))
        assertEquals("3m ago", agoWords(Fx.iso(3), Fx.now))
        assertEquals("13 days", durationWords(Fx.iso(60 * 24 * 13), Fx.now))
        assertEquals("1 hour", durationWords(Fx.iso(61), Fx.now))
        assertEquals("today 09:26", whenWords(Fx.iso(15), Fx.now, Fx.zone))
        assertEquals("yesterday 09:41", whenWords(Fx.iso(60 * 24), Fx.now, Fx.zone))
        assertEquals("Sunday, 13 December", dateLine(Fx.now, Fx.zone))
    }

    @Test fun aRowSaysItsPulse() {
        assertEquals("Scanner ran 3m ago" to Tone.Good, pulseLine(Fx.system(health = HealthAxis.Ok), Fx.now))
        assertEquals("Nothing new for 13 days" to Tone.Bad, pulseLine(Fx.system(health = HealthAxis.Failing), Fx.now))
        assertEquals("Not checked yet" to Tone.Muted, pulseLine(Fx.system(health = HealthAxis.Unknown), Fx.now))
        assertEquals("No checks yet" to Tone.Muted, pulseLine(Fx.system(health = HealthAxis.Unknown, full = false), Fx.now))
        assertEquals("Nothing to run yet", draftLine(Fx.system(live = false, full = false)))
    }

    @Test fun aJobSaysHowOftenItRuns() {
        val parts = Fx.system().parts
        assertEquals("Every 2 minutes", jobRhythm(parts[0]))
        assertEquals("Always on", jobRhythm(parts[3]))
        assertTrue(parts[1].spendsMoney)
    }

    @Test fun aConversationSaysWhatItStartedFrom() {
        assertEquals("Started from its notes, 3 checks and 20 events", startedFrom(ai.bench.app.data.UnitContextSummary(true, 3, 20)))
        assertEquals("Started from 1 check", startedFrom(ai.bench.app.data.UnitContextSummary(false, 1, 0)))
        assertEquals("", startedFrom(ai.bench.app.data.UnitContextSummary()))
        assertEquals("", startedFrom(null))
    }

    @Test fun commandsSayWhatTheyDoAndFixNamesTheFailure() {
        val units = listOf(Fx.system(health = HealthAxis.Failing), Fx.app("Vault", "vault"))
        val list = commands(units)
        assertEquals(listOf("/ask", "/fix", "/new", "/code", "/pause", "/open", "/search"), list.map { it.name })
        assertEquals("Meme hunter's launch stream is silent", list.first { it.name == "/fix" }.detail)
        assertEquals("Vault", list.first { it.name == "/open" }.detail)
        val calm = commands(listOf(Fx.system(health = HealthAxis.Ok)))
        assertFalse(calm.first { it.name == "/fix" }.enabled)
        assertEquals(listOf("/fix"), matchCommands(list, "/fi").map { it.name })
        assertEquals(list, matchCommands(list, "/"))
        for (c in list + calm) SpecRules.r1(Spec("commands", listOf(SpecElement(Role.Row, text = c.title, fact = c.name, detail = c.detail))), c.name)
    }

    @Test fun theModelSheetGroupsProvidersAndKeepsTheOnesThatAreNotReady() {
        val ready = modelGroups(Fx.providers(ProviderAxis.Ready), Fx.defaults, null)
        assertEquals(listOf("Claude · Default", "DeepSeek", "OpenAI"), ready.map { it.title })
        assertTrue(ready[0].models.first { it.label == "Opus 5.5" }.selected)
        assertEquals(1, ready.flatMap { it.models }.count { it.selected })
        val openai = ready.first { it.providerId == "openai" }
        assertFalse(openai.ready)
        assertTrue(openai.models.isEmpty())
        assertEquals("No key yet", openai.why)
        val fallback = modelGroups(Fx.providers(ProviderAxis.Fallback), Fx.defaults, null)
        assertTrue(fallback.first { it.providerId == "deepseek" }.models[0].selected)
        assertEquals("Not signed in", fallback[0].why)
        val none = modelGroups(Fx.providers(ProviderAxis.None), Fx.defaults, null)
        assertTrue(none.none { it.ready })
    }

    @Test fun aPickThatIsNotReadyBlocksAndSaysSo() {
        val s = ComposerState(text = "hi", providers = Fx.providers(ProviderAxis.Ready), defaults = Fx.defaults, picked = "openai" to "gpt")
        assertEquals("OpenAI is not ready, so this cannot start. Pick another model.", modelLine(s)!!.first)
        assertFalse(composerSpec(s).first(Role.Send)!!.enabled)
    }

    @Test fun aConversationOpenedAsASessionSaysItsOwnWords() {
        // Same words as its row (and the Mac's pane); the composer replies to the System;
        // Close conversation or Reopen; a closed one is read-only (R7, R14).
        for (axis in ConvAxis.values().filter { it != ConvAxis.None }) for (asking in listOf(false, true)) {
            val s = Fx.session(axis, "c")!!
            val c = conversationChrome(s, "Meme hunter", waiting = asking)
            val w = "$axis asking=$asking"
            val closed = axis == ConvAxis.Closed
            val st = if (asking && !closed) ConvState.Waiting else convState(s)
            assertEquals(w, convLabel(st), c.state)
            assertEquals(w, "Meme hunter", c.where)
            assertEquals(w, if (closed) "Reopen" else "Close conversation", c.action)
            assertEquals(w, closed, c.closedNote != null)
            assertEquals(w, if (st == ConvState.Running) "Queue a message" else "Reply to Meme hunter", c.placeholder)
            for (t in listOfNotNull(c.state, c.placeholder, c.action, c.closedNote)) assertTrue("$w: $t", plainOrEmpty(t).isNotEmpty())
        }
        // A reply sent turns an answered conversation to Working at once.
        val done = Fx.session(ConvAxis.Done, "c")!!
        assertEquals("Working", conversationChrome(done.copy(status = "running"), "Meme hunter", false).state)
    }

    @Test fun theOpenConversationIsTheOneThatWaits() {
        val list = listOfNotNull(Fx.session(ConvAxis.Running, "r", 1), Fx.session(ConvAxis.Waiting, "w", 50), Fx.session(ConvAxis.Done, "d", 0))
        assertEquals("w", openConversation(list)!!.id)
        assertNull(openConversation(listOfNotNull(Fx.session(ConvAxis.Done), Fx.session(ConvAxis.Closed))))
        if (openConversation(emptyList()) != null) fail()
    }

    // -- the checker itself -----------------------------------------------------------------

    @Test fun theRulesComeFromTheSharedTermsFile() {
        assertTrue("ui-terms.json was read", SpecRules.fromFile)
        assertTrue(SpecRules.banned.any { it.term == "Inbox" })
        assertTrue(SpecRules.textPatterns.any { it.first == "raw-count" })
    }

    @Test fun theCheckerCatchesWhatItShould() {
        fun fails(block: () -> Unit) = try { block(); false } catch (e: AssertionError) { true }
        val bad = Spec("x", listOf(SpecElement(Role.Needs, text = "Promise broken", fact = "a"), SpecElement(Role.NeedLine, text = "780 of 780 passed", fact = "a")))
        assertTrue(fails { SpecRules.r1(bad, "x") })
        assertTrue(fails { SpecRules.r2(bad, emptySet(), "x") })
        assertTrue(fails { SpecRules.r3(bad, "x") })
        val echo = Spec("x", listOf(SpecElement(Role.Check, text = "The caller watcher is running", fact = "c", detail = "Running")))
        assertTrue(fails { SpecRules.r3(echo, "x") })
        assertTrue(fails { SpecRules.r1(Spec("x", listOf(SpecElement(Role.Section, text = "Systems", fact = "s"))), "x") })
        assertFalse(fails { SpecRules.r1(Spec("x", listOf(SpecElement(Role.Primary, text = "Ask Meme hunter", fact = "s"))), "x") })
    }

    @Test fun historySaysEachEventInPlainWords() {
        val u = Fx.system(health = HealthAxis.Failing)
        val says = "The launch stream wrote to its log in the last 15 minutes"
        val cases = mapOf(
            ai.bench.app.data.LabEvent(kind = "promise.broken", summary = "Broken: $says") to "Check failing: $says",
            ai.bench.app.data.LabEvent(kind = "promise.kept", summary = "Kept again: $says") to "Check passing again: $says",
            ai.bench.app.data.LabEvent(kind = "promise.kept", summary = "Kept: $says") to "Check passing: $says",
            ai.bench.app.data.LabEvent(kind = "part.crashed", part = "stream", summary = "stream stopped") to "Stream stopped",
            ai.bench.app.data.LabEvent(kind = "part.started", part = "tick", summary = "tick started") to "Scanner started",
            ai.bench.app.data.LabEvent(kind = "unit.indexed", summary = "Meme hunter was indexed") to "Bench read its file",
            ai.bench.app.data.LabEvent(kind = "unit.archived", summary = "Archived Meme hunter. Its history and runbook are kept.") to "Archived",
            ai.bench.app.data.LabEvent(kind = "unit.removed", summary = "Meme hunter left the lab") to "Its file was removed",
        )
        for ((ev, want) in cases) assertEquals(want, eventWords(ev, u))
        val kinds = listOf("promise.at_risk", "promise.recovering", "part.failed", "part.restarted", "unit.changed", "unit.applied", "unit.paused", "unit.resumed",
            "unit.restored", "unit.takeover", "unit.takeover_failed", "approval.asked", "approval.allowed", "approval.denied", "something.new",
            "part.done", "part.skipped", "part.placed", "part.moved", "part.takeover_undone", "promise.recovered", "unit.degraded", "unit.recovered",
            "unit.spent", "unit.spend_denied", "unit.created", "operator.woke", "operator.skipped", "operator.noted", "operator.acted", "operator.unrecorded", "events.summary")
        val spec = Spec("history", kinds.map { k -> SpecElement(Role.Row, text = eventWords(ai.bench.app.data.LabEvent(kind = k, part = "stream", summary = "Broken: $says"), u), fact = k) })
        SpecRules.r1(spec, "history")
    }

    @Test fun theNewEventsAreSaidInPlainWords() {
        fun data(vararg kv: Pair<String, kotlinx.serialization.json.JsonElement>) = kotlinx.serialization.json.JsonObject(kv.toMap())
        fun p(v: Any) = when (v) { is Number -> kotlinx.serialization.json.JsonPrimitive(v); else -> kotlinx.serialization.json.JsonPrimitive(v.toString()) }
        fun names(vararg n: String) = kotlinx.serialization.json.JsonArray(n.map { data("name" to p(it), "slug" to p(it.lowercase())) })
        val u = Fx.system().let { it.copy(parts = it.parts + Fx.agent("idle", "ok") + Fx.oneOff("failed", 3)) }
        fun ev(kind: String, part: String = "", actor: String = "supervisor", d: kotlinx.serialization.json.JsonObject? = null, summary: String = "") =
            ai.bench.app.data.LabEvent(kind = kind, part = part, actor_kind = actor, data = d, summary = summary)
        val cases = listOf(
            ev("part.done", "review", "schedule", summary = "The run of review ended well.") to "Morning review ran and ended well",
            ev("part.done", "backfill", d = data("exit_code" to p(0))) to "Backfill prices finished",
            ev("part.failed", "backfill", d = data("exit_code" to p(3), "log" to p("Error: ${Fx.PATH}"))) to "Backfill prices failed (exit 3)",
            ev("part.failed", "review", "schedule", d = data("detail" to p("Its session ended in an error."))) to "Morning review failed",
            ev("part.failed", "stream") to "Stream could not start",
            ev("part.skipped", "review", "schedule", d = data("reason" to p("Meme hunter has spent \$5 of its \$5 daily cap today."))) to "Morning review did not run: Meme hunter has spent \$5 of its \$5 daily cap today",
            ev("part.skipped", "review", "schedule", d = data("reason" to p("Not logged in: run CLAUDE_CONFIG_DIR=~/.claude claude /login"))) to "Morning review did not run",
            ev("part.skipped", "review", "schedule", d = data("reason" to p("The unit's budget is spent."))) to "Morning review did not run",
            ev("part.skipped", "review", "schedule", d = data("reason" to p("Its sessions have spent \$1.20 today, and its budget is \$1.00 a day."))) to "Morning review did not run: its sessions have spent \$1.20 today, and its budget is \$1.00 a day",
            ev("unit.degraded", d = data("waiting_on" to names("Vault"))) to "Waiting on Vault, which is failing",
            ev("unit.degraded", d = data("waiting_on" to names("Vault", "Feed"))) to "Waiting on Vault and Feed, which are failing",
            ev("unit.recovered", d = data("waited_on" to kotlinx.serialization.json.JsonArray(listOf(p("Vault"))))) to "No longer waiting on Vault",
            ev("unit.spent", d = data("amount" to p(0.42))) to "Spent \$0.42",
            ev("unit.spend_denied", d = data("amount" to p(12))) to "Bench refused to spend \$12.00: over its limit",
            ev("operator.woke", "", "operator") to "Its manager started looking into it",
            ev("operator.noted", "", "operator") to "Its manager wrote in its notes",
            ev("events.summary", d = data("total" to p(12), "counts" to data("part.started" to p(8), "promise.kept" to p(4)))) to "Quiet day: 12 events",
            ev("events.summary", d = data("total" to p(40), "counts" to data("part.started" to p(30), "promise.broken" to p(2), "part.crashed" to p(1)))) to "Day with 3 problems: 40 events",
            ev("events.summary", d = data("total" to p(1), "counts" to data("unit.indexed" to p(1)))) to "Quiet day: 1 event",
        )
        for ((e, want) in cases) assertEquals(e.kind, want, eventWords(e, u))
        val spec = Spec("history", cases.mapIndexed { i, (e, _) -> SpecElement(Role.Row, text = eventWords(e, u), fact = "e$i", detail = eventSentence(e, u, Fx.now, Fx.zone)) })
        SpecRules.r1(spec, "history"); SpecRules.r2(spec, Fx.raw(u), "history")
    }

    @Test fun aProvidersReasonIsSaidWithoutCommandsOrPaths() {
        assertEquals("Not signed in", reasonWords("Not logged in: run CLAUDE_CONFIG_DIR=~/.claude-2 claude, then /login."))
        assertEquals("Not signed in", reasonWords("Not logged in: run claude, then /login."))
        assertEquals("No key yet", reasonWords("no key"))
        assertEquals("Not ready", reasonWords(null))
        assertEquals("Not ready", reasonWords("CLAUDE_HOME=/x missing"))
        assertEquals("Turned off", reasonWords("switched off"))
        val p = listOf(ai.bench.app.data.ProviderInfo("claude", "Claude", ready = false, reason = "Not logged in: run CLAUDE_CONFIG_DIR=~/.claude-2 claude, then /login."),
            ai.bench.app.data.ProviderInfo("deepseek", "DeepSeek", ready = true, models = listOf(ai.bench.app.data.ModelInfo("v4", "DeepSeek V4"))))
        val g = modelGroups(p, Fx.defaults, null)
        assertEquals("Not signed in", g[0].why)
        val line = modelLine(ComposerState(providers = p, defaults = Fx.defaults))!!.first
        assertEquals("Claude is not ready (not signed in), so this runs on DeepSeek.", line)
        SpecRules.r2(Spec("models", g.map { SpecElement(Role.Row, text = it.title, fact = it.providerId, detail = it.why) }), emptySet(), "models")
    }

    @Test fun noProviderReasonReachesTheScreen() {
        val raw = listOf("Not logged in: run CLAUDE_CONFIG_DIR=~/.claude-2 claude, then /login.", "Not logged in: run claude, then /login.", "no key", null)
        for (r in raw) for (enabled in listOf(true, false)) {
            val p = listOf(ai.bench.app.data.ProviderInfo("claude", "Claude", enabled = enabled, ready = false, reason = r),
                ai.bench.app.data.ProviderInfo("deepseek", "DeepSeek", ready = true, models = listOf(ai.bench.app.data.ModelInfo("v4", "DeepSeek V4"))))
            for (p2 in listOf(p, p.take(1))) {
                val texts = modelGroups(p2, Fx.defaults, null).flatMap { listOf(it.title, it.why) } +
                    composerSpec(ComposerState(text = "hi", providers = p2, defaults = Fx.defaults)).words
                for (t in texts) for (bad in listOf("CLAUDE_CONFIG_DIR", "/login", "run ", "~/")) assertFalse("$r: \"$t\" has \"$bad\"", t.contains(bad))
            }
        }
    }

    @Test fun oneAskPerSystemState() {
        for (k in sysCases()) {
            val spec = systemSpec(sysState(k))
            val asks = spec.elements.count { it.act in setOf(Act.AskAbout, Act.AskUnit) } + spec.elements.count { it.role == Role.Composer }
            assertTrue("$k: at most the pill and one ask button", asks <= 2)
            assertTrue(k.toString(), spec.of(Role.Composer).size == 1)
        }
    }

    @Test fun notesShowTheirFirstProseCutAtASentence() {
        val doc = "# Meme scanner report\nGenerated 2026-12-13T12:14:13Z · full journal\n\n## Volume\n- pools first seen: 780772\n- passed: 889\n\n| a | b |\n|---|---|\n\n" +
            "Signals passed every rule and were tracked for a week. Rejects failed at least one rule, so they show what the rules cost. A third sentence that is long enough to go past the limit."
        val e = notesExcerpt(doc, 90)
        assertEquals("Signals passed every rule and were tracked for a week.", e)
        assertTrue(e.endsWith("."))
        assertEquals("", notesExcerpt("# Title\n\n- a list\n- only"))
        val two = notesExcerpt("It runs every minute. It trades small.", 90)
        assertEquals("It runs every minute. It trades small.", two)
    }

    @Test fun aSystemWithNoConversationsSaysNoneYet() {
        val spec = systemSpec(SystemState(Fx.system(), conversations = emptyList(), now = Fx.now, zone = Fx.zone))
        assertEquals("None yet.", spec.of(Role.Tile).first { it.text == "Conversations" }.detail)
    }

    @Test fun anUnreadyProviderSaysItsStateOnce() {
        for (pa in ProviderAxis.values()) for (g in modelGroups(Fx.providers(pa), Fx.defaults, null)) {
            if (g.ready) { assertEquals("", g.why); continue }
            assertTrue("${g.title}: one state line, not \"${g.why}\"", g.why in setOf("Not signed in", "No key yet", "Turned off", "Not ready"))
        }
        val off = modelGroups(listOf(ai.bench.app.data.ProviderInfo("x", "X", enabled = false)), Fx.defaults, null)
        assertEquals("Turned off", off[0].why)
    }

    @Test fun theTypeCheckerCatchesHeavyText() {
        fun fails(block: () -> Unit) = try { block(); false } catch (e: AssertionError) { true }
        val twoTitles = Spec("x", listOf(SpecElement(Role.Greeting, text = "Good morning", fact = "g"), SpecElement(Role.Name, text = "Meme hunter", fact = "n")))
        assertTrue(fails { SpecRules.r15(twoTitles, "x") })
        assertFalse(fails { SpecRules.r15(Spec("x", listOf(SpecElement(Role.Name, text = "Meme hunter", fact = "n"))), "x") })
        // Every role that says a sentence, a state or a value is regular.
        for (r in SpecRules.regularRoles) assertEquals("$r", 400, typeOf(r).weight)
        assertEquals(650, typeOf(Role.Name).weight)
        assertEquals(600, typeOf(Role.Tile).weight)
        assertEquals(600, typeOf(Role.Primary).weight)
    }

    @Test fun eachScreenHasOneTitle() {
        val sys = systemSpec(SystemState(Fx.system(), conversations = emptyList(), now = Fx.now, zone = Fx.zone))
        assertEquals(listOf("Meme hunter"), sys.elements.filter { it.type == TypeRole.Title }.map { it.text })
        val conv = conversationsSpec(ConversationsState("Meme hunter", emptyList(), Fx.now, Fx.zone))
        assertEquals(listOf("Conversations"), conv.elements.filter { it.type == TypeRole.Title }.map { it.text })
    }

    @Test fun theNotesTileSaysTheNotesTitle() {
        assertEquals("Meme hunter runbook", notesTitle("```\n# not this\n```\n\n# Meme hunter **runbook**\n\nIt scans launches."))
        assertNull(notesTitle("It scans launches. It trades small."))
        val spec = systemSpec(SystemState(Fx.system(), conversations = emptyList(), notesTitle = "Meme hunter runbook", now = Fx.now, zone = Fx.zone))
        assertEquals("Meme hunter runbook", spec.of(Role.Tile).first { it.text == "Notes" }.detail)
    }

    @Test fun theHistoryTileSaysWhoDidWhatAndWhen() {
        // Fx.now is 09:41 UTC; 16 minutes before is 09:25 today, and a day and a half before is yesterday.
        val ev = ai.bench.app.data.LabEvent(id = 1, kind = "unit.resumed", actor_kind = "person", at = Fx.iso(16))
        assertEquals("You resumed it at 09:25", eventSentence(ev, Fx.system(), Fx.now, Fx.zone))
        val old = ev.copy(at = Fx.iso(60 * 20))
        assertEquals("You resumed it yesterday at 13:41", eventSentence(old, Fx.system(), Fx.now, Fx.zone))
        val spec = systemSpec(SystemState(Fx.system(), conversations = emptyList(), lastEvent = ev, now = Fx.now, zone = Fx.zone))
        assertEquals("You resumed it at 09:25", spec.of(Role.Tile).first { it.text == "History" }.detail)
    }

    @Test fun aDoneConversationSaysAnsweredWithItsDay() {
        assertEquals("Answered", convLabel(ConvState.Done))
        val done = Session(id = "d", title = "How did it do this week?", status = "idle", created_at = Fx.iso(60 * 14), updated_at = Fx.iso(60 * 13))
        assertTrue(convRowLine(done, Fx.now, Fx.zone).startsWith("Answered "))
        val w = dayTimeWords(Fx.iso(15), Fx.now, Fx.zone)
        assertTrue(w, w.startsWith("today "))
    }

    @Test fun theJobSheetSaysWhoRunsItAndTheDraftAsksForApproval() {
        val u = Fx.system()
        val job = u.parts.first()
        val facts = jobFacts(job, u, Fx.now).toMap()
        assertTrue(facts.keys.toString(), "Run by" in facts)
        assertFalse(facts.keys.any { it.contains("Runs on") || it.contains("yes", ignoreCase = true) })
    }

    // -- a pause that reaches Apps (Design-brief.md, "The pause sheet", "Its automation paused") --

    /** Every System state that offers Pause…, with its App and without, each choice: the sheet keeps the rules. */
    @Test fun everyPauseSheetKeepsTheRules() {
        var walked = 0
        for (k in sysCases().filter { !it.paused && it.live }) for (apps in listOf(emptyList(), listOf("Meme dashboard"), listOf("Meme dashboard", "Vault"))) for (stop in listOf(false, true)) {
            val u = sysState(k).unit
            val spec = pauseSheetSpec(u, apps, stop)
            val w = "$k apps=$apps stop=$stop"
            SpecRules.r1(spec, w); SpecRules.r2(spec, Fx.raw(u), w); SpecRules.r3(spec, w); SpecRules.r15(spec, w)
            assertEquals(w, "Pause Meme hunter", spec.first(Role.Name)!!.text)
            assertEquals(w, listOf("Pause"), spec.elements.filter { it.primary }.map { it.text })
            assertEquals(w, "Why, for its history (you can leave it empty)", spec.first(Role.Field)!!.text)
            val choices = spec.of(Role.Choice)
            if (apps.isEmpty()) {
                assertTrue("$w: no Apps, no choice", choices.isEmpty() && spec.group("apps").isEmpty())
            } else {
                val one = apps.size == 1
                assertEquals(w, listOf("Keep open", if (one) "Stop it too" else "Stop them too"), choices.map { it.text })
                assertEquals(w, listOf(!stop, stop), choices.map { it.selected })
                assertEquals(w, if (one) "Its App" else "Its Apps", spec.first(Role.Setup)!!.text)
                assertEquals(w, if (one) "Meme dashboard" else "Meme dashboard and Vault", spec.elements.first { it.fact == "apps-names" }.text)
                val effect = spec.elements.first { it.fact == "apps-effect" }.text
                assertEquals(w, when {
                    one && stop -> "Meme dashboard stops too, and starts again when you resume Meme hunter."
                    one -> "Meme dashboard stays open and says Meme hunter is paused."
                    stop -> "Meme dashboard and Vault stop too, and start again when you resume Meme hunter."
                    else -> "Meme dashboard and Vault stay open and say Meme hunter is paused."
                }, effect)
            }
            walked++
        }
        assertEquals(4 * 1 * 1 * 5 * 2 * 3 * 3 * 2, walked)
    }

    @Test fun theSheetNamesOnlyTheAppsAPauseCanStop() {
        val sys = Fx.system(apps = listOf("meme-dashboard", "vault", "old-board"))
        val units = listOf(sys, Fx.app("Meme dashboard", "meme-dashboard"), Fx.app("Vault", "vault").copy(paused = ai.bench.app.data.LabPause(at = Fx.iso(5))),
            Fx.app("Old board", "old-board").copy(stage = "archived"))
        assertEquals(listOf("Meme dashboard"), pausableApps(sys, units))
        assertEquals(emptyList<String>(), pausableApps(Fx.system(), units))
    }

    /** The App frame in each way a pause reaches it, with a reason and without. */
    @Test fun everyAppFrameStateKeepsTheRules() {
        val sys = Fx.system(paused = true)
        var walked = 0
        for (pause in AppPause.values()) for (reason in listOf("", "Moving it.")) {
            val base = Fx.app("Meme dashboard", "meme-dashboard", "meme-hunter")
            val a = when (pause) {
                AppPause.None -> base
                AppPause.SystemPaused -> Fx.keptOpen(base, sys)
                AppPause.StoppedWith -> Fx.pausedWith(base, sys)
                AppPause.Paused -> base.copy(paused = ai.bench.app.data.LabPause(at = Fx.iso(5), by = "person", reason = reason))
            }
            val spec = appFrameSpec(a)
            val w = "app[$pause reason=$reason]"
            SpecRules.r1(spec, w); SpecRules.r2(spec, Fx.raw(a) + Fx.raw(sys), w); SpecRules.r3(spec, w); SpecRules.r15(spec, w)
            assertEquals(w, appPause(a), pause)
            val primary = spec.elements.filter { it.primary }
            when (pause) {
                AppPause.None -> { assertTrue(w, spec.elements.isEmpty()); assertTrue(w, appFrameOpens(a)) }
                AppPause.SystemPaused -> {
                    assertTrue("$w: it opens as usual", appFrameOpens(a))
                    assertEquals(w, "Meme hunter is paused", spec.first(Role.Notice)!!.text)
                    assertTrue("$w: no action over the App", primary.isEmpty())
                }
                AppPause.StoppedWith -> {
                    assertFalse(w, appFrameOpens(a))
                    assertEquals(w, "Paused with Meme hunter", spec.first(Role.StateLine)!!.text)
                    assertEquals(w, "It stopped when you paused Meme hunter. It opens again when you resume it.", spec.first(Role.Cause)!!.text)
                    assertEquals(w, listOf("Resume Meme hunter"), primary.map { it.text })
                    assertEquals("$w: resumes the automation, not the App", sys.ref, primary[0].target)
                }
                AppPause.Paused -> {
                    assertFalse(w, appFrameOpens(a))
                    assertEquals(w, "Meme dashboard is paused", spec.first(Role.StateLine)!!.text)
                    assertEquals(w, listOf("Resume Meme dashboard"), primary.map { it.text })
                    assertEquals(w, a.ref, primary[0].target)
                    if (reason.isEmpty()) assertEquals(w, "It opens again when you resume it.", spec.first(Role.Cause)!!.text)
                    else assertEquals(w, "“Moving it”", spec.first(Role.Quote)!!.text)
                }
            }
            assertFalse("$w: never the down page", spec.words.any { it.contains("not answering") })
            walked++
        }
        assertEquals(4 * 2, walked)
        assertTrue("no App yet: the frame opens", appFrameOpens(null))
    }

    @Test fun theNewPauseFieldsDecode() {
        val json = ai.bench.app.data.BenchJson
        val kept = """{"id":"a1","slug":"meme-dashboard","kind":"app","name":"Meme dashboard","paused":null,
            "system_paused":{"id":"s1","slug":"meme-hunter","name":"Meme hunter","at":"2026-12-13T09:00:00Z","reason":"Moving it"}}"""
        val stopped = """{"id":"a1","slug":"meme-dashboard","kind":"app","name":"Meme dashboard","state":"paused",
            "paused":{"at":"2026-12-13T09:00:00Z","by":"person","reason":"Paused with Meme hunter.","with":{"id":"s1","slug":"meme-hunter","name":"Meme hunter"}},"system_paused":null}"""
        val k = json.decodeFromString(ai.bench.app.data.LabUnit.serializer(), kept)
        val s = json.decodeFromString(ai.bench.app.data.LabUnit.serializer(), stopped)
        assertEquals("Meme hunter is paused", appPauseLine(k))
        assertEquals("Paused with Meme hunter", appPauseLine(s))
        assertEquals("s1", appPauseResumeRef(s))
        assertFalse(k.isPaused)
    }
}
