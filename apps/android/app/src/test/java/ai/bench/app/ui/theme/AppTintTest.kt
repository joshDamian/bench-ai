package ai.bench.app.ui.theme

import ai.bench.app.data.lab.appTintIndex
import org.junit.Assert.assertEquals
import org.junit.Test

// An App's colour is appTints[rank % 6], where rank is its place in the alphabetical list of
// every App's slug in the lab (UI-RULES R14). The Mac does the same, so both pick one colour.
class AppTintTest {
    private val lab = listOf("vault", "trader-dashboard", "hyperfx-portal", "meme-dashboard")

    @Test fun theLabAppsTakeTheirColours() {
        val got = lab.sorted().associateWith { appTintIndex(it, lab) }
        println("App tint indexes: $got")
        assertEquals(mapOf("hyperfx-portal" to 0, "meme-dashboard" to 1, "trader-dashboard" to 2, "vault" to 3), got)
    }

    @Test fun anySixAppsWearSixColours() {
        val pool = listOf("alpha", "zeta", "beta", "omega", "kappa", "delta", "gamma", "sigma", "tau", "rho", "mu", "nu")
        for (start in 0 until pool.size - 5) {
            val six = pool.subList(start, start + 6)
            assertEquals(six.toString(), 6, six.map { appTintIndex(it, six) }.toSet().size)
            assertEquals(6, six.map { appTint(appTintIndex(it, six)) }.toSet().size)
        }
        // Seven or more: the seventh wraps to the first colour.
        val seven = pool.take(7)
        assertEquals(0, appTintIndex(seven.sorted()[6], seven))
    }

    @Test fun aSlugNotYetListedIsRankedAsIfItWere() {
        assertEquals(3, appTintIndex("vault", listOf("hyperfx-portal", "meme-dashboard", "trader-dashboard")))
    }
}
