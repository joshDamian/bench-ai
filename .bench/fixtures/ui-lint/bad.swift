import SwiftUI
struct Bad: View {
    var body: some View {
        VStack(spacing: 12) {
            Text("System")
            Text("Ask the operator")
            Button("Fix the Draft") { }
            Label("Promises", systemImage: "gear")
            Text("3 parts are broken")
            Text(check.summary)
            Text("\(unit.manifest.path)")
            Text("780 of 780 passed")
            Text("Lab")
            Text(Color(red: 0.1, green: 0.2, blue: 0.3).description)
            Text("x").font(.system(size: 14))
            Text("y").foregroundStyle(Color(0xFF8800))
            Text("z").padding(12).help("The runbook is at risk")
            let title = "Inbox"
            Row(title: "Observed jobs", subtitle: part.key)
            Section("Resources") { }
            Text("hex").foregroundColor(Color(hex: "#1A2B3C"))
        }
    }
}
struct Bad2: View {
    var body: some View {
        Text("Ask the System")
        Text("3 Systems need you")
        Text("Back to the Lab")
        Text("Unit tests: 3 Units")
    }
}
