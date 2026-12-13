import SwiftUI
struct Good: View {
    var body: some View {
        VStack(spacing: Space.md) {
            Label("Home", systemImage: "gearshape")
            Image(systemName: "SystemImage")
            Text("Ask Caller watcher")
            Text("Not live yet")
            Text("Needs you").font(Theme.font.title)
            Text(unit.title)
            Text("\(unit.title) is running")
            Button("Allow") { navigate("unit:\(ref)") }
            Text("partsList").accessibilityIdentifier("parts")
            Row(id: "system", route: "unit:", tag: "parts")
            // Text("System") in a comment
            let systemName = "gear"
            let partsCount = parts.count
            Text("systems are good").padding(.horizontal, Space.md)
        }
    }
}
struct Good2: View {
    var body: some View {
        Text("Uses the system speech recogniser")
        Text("Open the lab notebook")
        Text("One unit of work")
        Image(systemName: "gear")
        Label("Home", systemImage: "house")
        let labUnit = LabUnit(systemImage: "x")
    }
}
