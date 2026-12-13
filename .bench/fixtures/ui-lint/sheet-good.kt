package fixture
@Composable
fun Good() {
    ModalBottomSheet(onDismissRequest = {}, modifier = Modifier.statusBarsPadding()) { Text("x") }
    ModalBottomSheet(onDismissRequest = {}, contentWindowInsets = { WindowInsets.statusBars }) { Text("x") }
    ModalBottomSheet(
        onDismissRequest = {},
        windowInsets = WindowInsets.systemBars,
    ) { Content() }
    val ModalBottomSheetState = 1
}
