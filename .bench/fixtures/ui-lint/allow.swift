import SwiftUI
struct Allowed: View {
    var body: some View {
        Text("Inbox") // ui-lint: allow Inbox debug link text
        Text("Promise") // ui-lint: allow R1 test fixture
        // ui-lint: allow System the debug title
        Text("System")
        Text("Draft") // ui-lint: allow Draft
        Text(check.summary) // ui-lint: allow summary shown behind a tap
        Text("x").font(.system(size: 14)) // ui-lint: allow font-size the menu bar glyph
        Text("Manifest") // ui-lint: allow Inbox wrong term
    }
}
