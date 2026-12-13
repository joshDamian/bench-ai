import SwiftUI
struct T: View {
    var body: some View {
        Text("a").font(theme.font.title)
        Text("b").font(TypeScale.body)
        let boldness = 1
        Text("c").fontWeight(theme.weight.medium)
    }
}
