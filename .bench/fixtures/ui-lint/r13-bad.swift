import SwiftUI
enum LabColors {
    static let ink = Color(red: 0, green: 0, blue: 0)
}
enum CardRadius {
    static let md: CGFloat = 12
}
struct Cool {
    static let tint = Color(0x0000FF)
}
let a = LabRadius.md
let b = Lab.colors.ink
struct SendButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.background(theme.colors.text).clipShape(Capsule())
    }
}
struct FilterChip: View {
    var body: some View {
        Text("x").background(RoundedRectangle(cornerRadius: 8))
    }
}
struct Panel: View {
    var body: some View {
        Button("Go") { }.background(theme.colors.text)
    }
}
