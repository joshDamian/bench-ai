package fixture
@Composable
fun Good() {
    Text("Home", fontSize = Type.md)
    Text("Needs you", modifier = Modifier.testTag("home.needs"))
    Text(unit.title)
    Text("Ask ${unit.title}")
    Text("Not live yet")
    Button(onClick = { nav.navigate("unit:$ref") }) { Text("Allow") }
    val partsList = parts.map { it.key }
    val route = "unit:$id"
    Icon(imageVector = Icons.Default.Settings, contentDescription = "Settings")
    Icon(Icons.Default.Settings, contentDescription = null)
    Item(id = "systems", tag = "parts", testTag = "System")
    Surface(color = Bench.colors.bg, modifier = Modifier.padding(Space.md)) {}
    // Text("System") only a comment
    /* Text("Inbox") */
    val q = "System".lowercase()
    if (kind == "system") nav("parts")
    val ch = '"'
    Text("systems are good")
}
fun Good2() {
    Text("Uses the system speech recogniser")
    Text("Open the lab notebook")
    Text("One unit of work")
    val labUnit = LabUnit(systemImage = "x")
    val s = SystemImage("gear")
}
