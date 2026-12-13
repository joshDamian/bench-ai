package fixture
object LabColors {
    val ink = Color(0xFF111111)
}
object CardRadius { val md = 12.dp }
val Lab = LabPalette()
val LocalLab = staticCompositionLocalOf { LabPalette() }
private val gap = 8.dp
@Composable
fun SendButton() {
    Box(Modifier.background(c.text).semantics { role = Role.Button })
}
@Composable
fun Header() {
    val x = Lab.colors.ink
    Button(onClick = {}, colors = ButtonDefaults.buttonColors(containerColor = colors.text)) { Text("Go") }
    Box(Modifier.background(c.text).clickable(role = Role.Button) {})
}
@Composable
fun FilterChip() {
    Box(Modifier.clip(RoundedCornerShape(12.dp)))
}
@Composable
fun ModelPicker() {
    Surface(shape = RoundedCornerShape(percent = 40))
}
