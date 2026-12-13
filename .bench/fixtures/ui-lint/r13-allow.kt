package fixture
@Composable
fun FilterChip() {
    Box(Modifier.clip(RoundedCornerShape(12.dp))) // ui-lint: allow button-shape the legend swatch, not a control
}
