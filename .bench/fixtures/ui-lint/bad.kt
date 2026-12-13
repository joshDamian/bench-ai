package fixture
@Composable
fun Bad() {
    Text("System", fontSize = 14.sp)
    Text("Ask the operator")
    Text(text = "Draft: ${unit.name}", color = Color(0xFF112233))
    Text("The runbook is at risk", modifier = Modifier.padding(12.dp))
    Text(check.summary)
    Text("Result $path and ${part.key}")
    Text("780 of 780")
    Text("Lab")
    Text("Observed, kept, broken")
    Button(onClick = {}) { Text("Open Inbox") }
    SectionHeader("Resources")
    Pill(label = "Unit", detail = facts)
    val subtitle = "Parts"
    Icon(contentDescription = "The manifest", imageVector = x)
    val c = Color.parseColor("#FF0000")
    val h = "#1A2B3C"
    val ch = '"'
    Text("Promise")
}
fun Bad2() {
    Text("Ask the System")
    Text("3 Systems need you")
    Text("Back to the Lab")
    Text("Two Units")
}
