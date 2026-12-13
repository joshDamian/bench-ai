package fixture
@Composable
fun Bad() {
    ModalBottomSheet(onDismissRequest = {}, contentWindowInsets = { WindowInsets(0) }) { Text("x") }
    ModalBottomSheet(
        onDismissRequest = {},
        sheetState = state,
    ) { Content() }
}
