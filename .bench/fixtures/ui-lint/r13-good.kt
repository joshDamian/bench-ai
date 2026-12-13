package fixture
@Composable
fun SendButton() {
    Box(Modifier.background(Bench.colors.accent).clip(RoundedCornerShape(50)))
    Box(Modifier.clip(RoundedCornerShape(percent = 50)))
    Surface(shape = CircleShape)
}
@Composable
fun FilterChip() {
    Surface(shape = RoundedCornerShape(percent = 50), color = Bench.colors.card)
}
@Composable
fun Card() {
    Box(Modifier.background(c.text).clip(RoundedCornerShape(16.dp)))
    Text("x", color = c.text)
}
@Composable
fun Panel() {
    Surface(shape = RoundedCornerShape(Radius.card))
    val x = MaterialTheme.colorScheme
}
