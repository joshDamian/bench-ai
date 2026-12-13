import SwiftUI
struct SendButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.background(theme.colors.accent).clipShape(Capsule())
    }
}
struct FilterChip: View {
    var body: some View {
        Text("x").background(Capsule())
    }
}
struct Card: View {
    var body: some View {
        Text("x").background(RoundedRectangle(cornerRadius: theme.radius.card))
        Text("y").background(theme.colors.text)
    }
}
