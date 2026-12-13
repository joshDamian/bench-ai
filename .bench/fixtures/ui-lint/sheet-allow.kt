package fixture
fun A() {
    ModalBottomSheet(onDismissRequest = {}) { } // ui-lint: allow sheet-status-bar a half-height sheet that never reaches the bar
}
