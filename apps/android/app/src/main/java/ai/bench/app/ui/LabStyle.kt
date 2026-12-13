package ai.bench.app.ui

import ai.bench.app.ui.theme.Size
import ai.bench.app.data.Health
import ai.bench.app.data.healthOf
import ai.bench.app.ui.theme.Bench
import ai.bench.app.ui.theme.BenchColors
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp

// The health dot the App frame and the project screens show beside a name. The Home, System and
// Conversations screens draw their own glyphs (ui/lab/LabKit.kt).

fun healthColor(h: Health, c: BenchColors): Color = when (h) {
    Health.Broken -> c.bad
    Health.AtRisk -> c.warn
    Health.Recovering -> c.info
    Health.Kept -> c.good
    Health.Paused -> c.info
    Health.Unknown -> c.dotIdle
}

/** The dot beside a name. The colour is a short read; the words are on the row. */
@Composable
fun HealthDot(state: String?, size: Dp = Size.dot) {
    Box(Modifier.size(size).background(healthColor(healthOf(state), Bench.colors), CircleShape))
}
