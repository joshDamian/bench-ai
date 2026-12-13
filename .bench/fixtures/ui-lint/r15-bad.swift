import SwiftUI
struct T: View {
    var body: some View {
        Text("a").font(.body.bold())
        Text("b").fontWeight(.semibold)
        Text("c").font(.system(size: 14, weight: .heavy))
        Text("d").font(.system(size: 13))
        Text("e").fontWeight(.black)
        Text("f").font(.custom("Inter", size: 16.5))
    }
}
