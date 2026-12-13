import SwiftUI

// The rendered layout check (docs/UI-RULES.md R9, R10): every essential element is tagged
// with `.uiCheck("home.needs")`, its frame collected through an anchor preference, and the
// debug-only `bench://layout?file=/tmp/x.json` link writes them in window points, top-left
// origin, in the format the checker reads.

struct UICheckEntry: Equatable {
    var id: String
    var text: String
    var anchor: Anchor<CGRect>
    /// The essential it is drawn inside on purpose (Start inside the composer).
    var partOf: String? = nil
}

struct UICheckKey: PreferenceKey {
    static let defaultValue: [UICheckEntry] = []
    static func reduce(value: inout [UICheckEntry], nextValue: () -> [UICheckEntry]) { value.append(contentsOf: nextValue()) }
}

extension View {
    /// Tags an essential element so the layout check can read where it is drawn.
    func uiCheck(_ id: String, text: String = "", partOf: String? = nil) -> some View {
        // Appended, not set: a tagged element inside another (Open inside the strip) keeps its tag.
        transformAnchorPreference(key: UICheckKey.self, value: .bounds) { $0.append(UICheckEntry(id: id, text: text, anchor: $1, partOf: partOf)) }
    }

    /// Collects the tagged frames under this view, in its coordinates.
    func collectsUIChecks() -> some View {
        overlayPreferenceValue(UICheckKey.self) { entries in
            GeometryReader { proxy in
                Color.clear
                    .onAppear { UICheckRegistry.shared.update(entries, proxy) }
                    .onChange(of: entries.map { $0.id + $0.text }) { _, _ in UICheckRegistry.shared.update(entries, proxy) }
                    .onChange(of: entries.flatMap { e -> [CGFloat] in let r = proxy[e.anchor]; return [r.minX, r.minY, r.width, r.height] }) { _, _ in UICheckRegistry.shared.update(entries, proxy) }
            }
            .allowsHitTesting(false)
        }
    }
}

/// The last frames the window drew, for the layout link.
@MainActor
final class UICheckRegistry {
    static let shared = UICheckRegistry()
    struct Frame { var id: String; var text: String; var rect: CGRect; var partOf: String? }
    private(set) var frames: [Frame] = []
    private(set) var size: CGSize = .zero

    func update(_ entries: [UICheckEntry], _ proxy: GeometryProxy) {
        frames = entries.map { Frame(id: $0.id, text: $0.text, rect: proxy[$0.anchor], partOf: $0.partOf) }
        size = proxy.size
    }

    /// `{"screen":"home","width":W,"height":H,"elements":[{"id":…,"x":…,"y":…,"w":…,"h":…,"text":…}]}`
    func json(screen: String) -> Data? {
        let els: [[String: Any]] = frames.map {
            var e: [String: Any] = ["id": $0.id, "x": round($0.rect.minX), "y": round($0.rect.minY), "w": round($0.rect.width), "h": round($0.rect.height), "text": $0.text]
            if let p = $0.partOf { e["part_of"] = p }
            return e
        }
        let doc: [String: Any] = ["screen": screen, "width": round(size.width), "height": round(size.height), "elements": els]
        return try? JSONSerialization.data(withJSONObject: doc, options: [.prettyPrinted, .sortedKeys])
    }
}
