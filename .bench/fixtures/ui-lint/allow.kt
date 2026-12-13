package fixture
fun Allowed() {
    Text("Inbox") // ui-lint: allow Inbox debug
    Text("Promise") // ui-lint: allow R1 fixture
    // ui-lint: allow System the debug title
    Text("System")
    Text(check.summary) // ui-lint: allow summary behind a tap
    Text("a", fontSize = 14.sp) // ui-lint: allow font-size glyph
    Text("Draft") // ui-lint: allow Draft
    Text("Manifest") // ui-lint: allow Inbox wrong term
}
