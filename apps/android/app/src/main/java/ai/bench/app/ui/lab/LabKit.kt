package ai.bench.app.ui.lab

import ai.bench.app.ui.theme.Leading
import ai.bench.app.ui.theme.Weight
import androidx.compose.ui.unit.dp
import ai.bench.app.ui.theme.Tint
import ai.bench.app.ui.theme.Size
import ai.bench.app.ui.theme.Type
import ai.bench.app.ui.theme.Space
import ai.bench.app.ui.theme.Bench
import ai.bench.app.data.lab.Tone
import ai.bench.app.ui.theme.BenchColors
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp

// The Lab screens' parts, drawn as the mocks draw them: a state is a glyph and words, a group
// is a white inset card on the warm page, the primary is the near-black button, and the
// composer is a floating pill.

fun toneColor(t: Tone, c: BenchColors): Color = when (t) {
    Tone.Good, Tone.Done -> c.good
    Tone.Bad -> c.bad
    Tone.WaitingOn -> c.warn
    Tone.Paused, Tone.Accent, Tone.Waiting -> c.accent
    Tone.Muted, Tone.NotLive, Tone.Closed -> c.dotIdle
    Tone.Plain -> c.text
}

/** The health glyph: a filled circle with a check or a cross, a pause, a dashed ring for not live. */
@Composable
fun Glyph(tone: Tone, size: Dp = Size.glyph, modifier: Modifier = Modifier) {
    val c = Bench.colors
    val label = when (tone) {
        Tone.Good, Tone.Done -> "Passing"; Tone.Bad -> "Failing"; Tone.Paused -> "Paused"; Tone.NotLive -> "Not live yet"
        Tone.Waiting -> "Waiting for you"; Tone.Closed -> "Closed"; Tone.WaitingOn -> "Waiting on something it uses"; else -> "Not checked yet"
    }
    Canvas(modifier.size(size).semantics { contentDescription = label }) {
        val r = this.size.minDimension / 2
        val center = Offset(r, r)
        val ink = c.surface1
        val w = r * 0.22f
        when (tone) {
            Tone.Good, Tone.Bad -> {
                drawCircle(if (tone == Tone.Good) c.good else c.bad, r, center)
                val p = Path()
                if (tone == Tone.Good) {
                    p.moveTo(r * 0.55f, r * 1.02f); p.lineTo(r * 0.88f, r * 1.34f); p.lineTo(r * 1.45f, r * 0.7f)
                } else {
                    p.moveTo(r * 0.68f, r * 0.68f); p.lineTo(r * 1.32f, r * 1.32f); p.moveTo(r * 1.32f, r * 0.68f); p.lineTo(r * 0.68f, r * 1.32f)
                }
                drawPath(p, ink, style = Stroke(w, cap = StrokeCap.Round, join = StrokeJoin.Round))
            }
            Tone.Done -> {
                drawCircle(c.good.copy(alpha = Tint.soft), r, center)
                val p = Path().apply { moveTo(r * 0.58f, r * 1.02f); lineTo(r * 0.9f, r * 1.32f); lineTo(r * 1.42f, r * 0.72f) }
                drawPath(p, c.good, style = Stroke(w, cap = StrokeCap.Round, join = StrokeJoin.Round))
            }
            Tone.Paused -> {
                drawCircle(c.accent, r, center)
                val bw = r * 0.2f
                drawLine(ink, Offset(r - bw * 1.3f, r * 0.62f), Offset(r - bw * 1.3f, r * 1.38f), bw, StrokeCap.Round)
                drawLine(ink, Offset(r + bw * 1.3f, r * 0.62f), Offset(r + bw * 1.3f, r * 1.38f), bw, StrokeCap.Round)
            }
            Tone.Waiting, Tone.Accent -> {
                drawCircle(c.accent.copy(alpha = Tint.soft), r, center)
                drawCircle(c.accent, r * 0.62f, center, style = Stroke(r * 0.14f))
                drawLine(c.accent, Offset(r, r * 0.72f), Offset(r, r * 1.04f), r * 0.14f, StrokeCap.Round)
                drawCircle(c.accent, r * 0.08f, Offset(r, r * 1.26f))
            }
            Tone.WaitingOn -> {
                // Two chain links on a soft warn disc: it hangs on something else.
                drawCircle(c.warn.copy(alpha = Tint.soft), r, center)
                val lw = r * 0.74f
                val lh = r * 0.42f
                val sw = r * 0.16f
                rotate(-45f, center) {
                    drawRoundRect(c.warn, Offset(center.x - lw * 0.86f, center.y - lh / 2), androidx.compose.ui.geometry.Size(lw, lh),
                        androidx.compose.ui.geometry.CornerRadius(lh / 2), style = Stroke(sw))
                    drawRoundRect(c.warn, Offset(center.x - lw * 0.14f, center.y - lh / 2), androidx.compose.ui.geometry.Size(lw, lh),
                        androidx.compose.ui.geometry.CornerRadius(lh / 2), style = Stroke(sw))
                }
            }
            Tone.NotLive -> drawCircle(c.dotIdle, r - Size.ring.toPx() / 2, center,
                style = Stroke(Size.ring.toPx(), pathEffect = PathEffect.dashPathEffect(floatArrayOf(r * 0.42f, r * 0.3f))))
            else -> drawCircle(c.lineStrong, r - Size.ring.toPx() / 2, center, style = Stroke(Size.ring.toPx()))
        }
    }
}

/** A white card on the page, with a hairline and an optional soft shadow. */
@Composable
fun Modifier.labSurface(shape: Shape = RoundedCornerShape(Bench.spec.radius.dp), border: Color? = null, shadow: Color? = null, elevation: Dp = Size.shadowSoft): Modifier {
    val c = Bench.colors
    var m = this
    if (shadow != null) m = m.shadow(elevation, shape, ambientColor = shadow, spotColor = shadow)
    return m.clip(shape).background(c.surface1).border(Size.hairline, border ?: c.line, shape)
}

/** The near-black primary: one line, never wraps. */
@Composable
fun PrimaryButton(text: String, modifier: Modifier = Modifier, enabled: Boolean = true, full: Boolean = false, onClick: () -> Unit) {
    val c = Bench.colors
    Box(
        modifier.then(if (full) Modifier.fillMaxWidth() else Modifier).height(Size.button).clip(RoundedCornerShape(50))
            .background(if (enabled) c.accent else c.lineStrong)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick).padding(horizontal = Space.s14),
        contentAlignment = Alignment.Center,
    ) { Text(text, fontSize = Type.md, fontWeight = Weight.medium, color = if (enabled) c.onAccent else c.muted, maxLines = 1, overflow = TextOverflow.Ellipsis) }
}

/** The quiet secondary: a tinted button, optionally with a leading icon of its own. */
@Composable
fun TonalButton(text: String, modifier: Modifier = Modifier, leading: (@Composable () -> Unit)? = null, onClick: () -> Unit) {
    val c = Bench.colors
    Row(
        modifier.height(Size.button).clip(RoundedCornerShape(50)).background(c.surface3)
            .clickable(role = Role.Button, onClick = onClick).padding(start = if (leading != null) Space.s10 else Space.s14, end = Space.s14),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Space.sm),
    ) {
        leading?.invoke()
        Text(text, fontSize = Type.md, fontWeight = Weight.medium, color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** A round icon button with its name for the screen reader. */
@Composable
fun RoundIconButton(icon: ImageVector, label: String, modifier: Modifier = Modifier, size: Dp = Size.iconButton, tint: Color? = null, bg: Color? = null, onClick: () -> Unit) {
    val c = Bench.colors
    Box(
        modifier.size(size).clip(CircleShape).background(bg ?: c.text.copy(alpha = Tint.fill)).clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) { Icon(icon, label, tint = tint ?: c.text, modifier = Modifier.size(Size.icon)) }
}

/** A section's name, small and muted, over its group. */
@Composable
fun SectionLabel(text: String, modifier: Modifier = Modifier) {
    Text(text, fontSize = Type.sm, fontWeight = Weight.medium, color = Bench.colors.muted,
        modifier = modifier.padding(start = Space.s20, end = Space.s20, bottom = Space.sm))
}

/** An inset group: one white card, rows divided by a hairline that starts after the glyph. */
@Composable
fun InsetGroup(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    Column(modifier.padding(horizontal = Space.lg).fillMaxWidth().labSurface(), content = content)
}

@Composable
fun RowDivider(inset: Dp = Space.rowInset) {
    Box(Modifier.padding(start = inset).fillMaxWidth().height(Size.hairline).background(Bench.colors.line))
}

/** A row in a group: the glyph, the name, its line, a chevron. */
@Composable
fun LabRow(
    title: String,
    line: String,
    lineTone: Tone = Tone.Plain,
    modifier: Modifier = Modifier,
    dim: Boolean = false,
    minHeight: Dp = Size.row,
    chevron: Boolean = true,
    leading: @Composable () -> Unit,
    onClick: () -> Unit,
) {
    val c = Bench.colors
    Row(
        modifier.fillMaxWidth().heightIn(min = minHeight).clickable(onClick = onClick)
            .padding(start = Space.lg, end = Space.s14, top = Space.md, bottom = Space.md),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.width(Size.glyph), contentAlignment = Alignment.Center) { leading() }
        Spacer(Modifier.width(Space.md))
        Column(Modifier.weight(1f)) {
            Text(title, fontSize = Type.lg, lineHeight = Leading.lg, fontWeight = Weight.medium,
                color = if (dim) c.text else c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (line.isNotBlank()) Text(line, fontSize = Type.sm, lineHeight = Leading.sm,
                fontWeight = Weight.regular,
                color = if (lineTone == Tone.Bad) c.bad else c.muted, maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(top = Space.hair))
        }
        if (chevron) {
            Spacer(Modifier.width(Space.sm))
            Icon(Icons.AutoMirrored.Outlined.KeyboardArrowRight, null, tint = c.dotIdle, modifier = Modifier.size(Size.icon))
        }
    }
}

/** The floating composer: 56 high, rounded, over the content. */
@Composable
fun ComposerPill(text: String, modifier: Modifier = Modifier, lead: ImageVector, trailing: @Composable RowScope.() -> Unit, onClick: () -> Unit) {
    val c = Bench.colors
    val shape = RoundedCornerShape(50)
    Row(
        modifier.fillMaxWidth().height(Size.pill)
            .shadow(Size.shadow, shape, ambientColor = c.text.copy(alpha = Tint.shadow), spotColor = c.text.copy(alpha = Tint.shadow))
            .clip(shape).background(c.surface1).border(Size.hairline, c.lineStrong, shape)
            .clickable(onClick = onClick).padding(start = Space.s18, end = Space.sm),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(lead, null, tint = c.accent, modifier = Modifier.size(Size.icon))
        Spacer(Modifier.width(Space.md))
        Text(text, fontSize = Type.lg, color = c.muted, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
        trailing()
    }
}

/** Back with the place it goes to, in the accent colour. */
@Composable
fun BackLink(text: String, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val c = Bench.colors
    Row(
        modifier.clip(RoundedCornerShape(50)).clickable(role = Role.Button, onClick = onClick)
            .padding(start = Space.xs, end = Space.sm, top = Space.s6, bottom = Space.s6),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.AutoMirrored.Outlined.ArrowBack, null, tint = c.accent, modifier = Modifier.size(Size.icon))
        Spacer(Modifier.width(Space.s6))
        Text(text, fontSize = Type.lg, fontWeight = Weight.medium, color = c.accent, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** A sheet's grab handle. */
@Composable
fun GrabHandle() {
    Box(Modifier.fillMaxWidth().padding(top = Space.sm, bottom = Space.s14), contentAlignment = Alignment.Center) {
        Box(Modifier.size(Size.grab, Size.grabHeight).clip(CircleShape).background(Bench.colors.lineStrong))
    }
}

/** A screen's big title. */
@Composable
fun DisplayName(text: String, modifier: Modifier = Modifier, weight: androidx.compose.ui.text.font.FontWeight = Weight.bold) {
    Text(text, fontSize = Type.xxl, fontWeight = weight,
        color = Bench.colors.text, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = modifier)
}

val tagged: (String) -> Modifier = { Modifier.testTag(it) }

/** A sheet or dialog is its own window: its test tags need this to read as resource ids too. */
@OptIn(androidx.compose.ui.ExperimentalComposeUiApi::class)
fun Modifier.tagsAsIds(): Modifier = this.then(Modifier.semantics { testTagsAsResourceId = true })

/** Padding that leaves room for the floating pill under the last row. */
val pillRoom = PaddingValues(bottom = Size.pillGap)

/** The token weight of a type role (UI-RULES R15): bold for the page title, medium for names, labels and section labels, regular for the rest. */
fun weightOf(t: ai.bench.app.data.lab.TypeRole): androidx.compose.ui.text.font.FontWeight = when (t) {
    ai.bench.app.data.lab.TypeRole.Title -> Weight.bold
    ai.bench.app.data.lab.TypeRole.Name, ai.bench.app.data.lab.TypeRole.Label, ai.bench.app.data.lab.TypeRole.Section -> Weight.medium
    ai.bench.app.data.lab.TypeRole.Body -> Weight.regular
}

/** A capsule filter chip: the chosen one is filled with the accent, the others are tonal. */
@Composable
fun FilterCapsule(text: String, selected: Boolean, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val c = Bench.colors
    Box(
        modifier.height(Size.button).clip(CircleShape).background(if (selected) c.accent else c.surface3)
            .clickable(role = Role.Button, onClick = onClick).padding(horizontal = Space.s14),
        contentAlignment = Alignment.Center,
    ) { Text(text, fontSize = Type.sm, fontWeight = Weight.medium, color = if (selected) c.onAccent else c.text, maxLines = 1) }
}
