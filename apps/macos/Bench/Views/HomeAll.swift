import SwiftUI

// Home's full views (Design-brief.md, "One rule for every section"): Needs you, Apps and
// Automations, each reached from the entry that ends its section on Home ("2 more need you",
// "All Apps · 12", "All automations · 9", "3 not live yet"). All code is AllProjectsView.

/// When this Mac last opened each App, for Home's order of Apps. Kept on this device only.
enum AppOpened {
    static let key = "appOpened"
    static func all(_ d: UserDefaults = .standard) -> [String: Double] { d.dictionary(forKey: key) as? [String: Double] ?? [:] }
    static func record(_ id: String, _ d: UserDefaults = .standard, at: Date = Date()) {
        guard !id.isEmpty else { return }
        var m = all(d)
        m[id] = at.timeIntervalSince1970
        d.set(m, forKey: key)
    }
}

/// "Pin to Home" / "Unpin from Home", for an item's menu. `kind` is "unit" or "project".
struct PinButton: View {
    let lab: LabStore
    let kind: String
    let id: String

    var body: some View {
        let on = lab.isPinned("\(kind):\(id)")
        Button(on ? "Unpin from Home" : "Pin to Home") {
            Task { try? await lab.setPinned(kind: kind, id: id, !on) }
        }
    }
}

/// One full view, by its place: "all:needs", "all:apps", "all:automations[?state=…]".
struct HomeAllView: View {
    @Environment(\.theme) private var theme
    @Environment(AppModel.self) private var model
    let store: BenchStore
    let lab: LabStore
    let place: String
    let onOpen: (String) -> Void

    @State private var area: String?
    @State private var state: AutoFilter = .any

    private var kind: String { String(place.dropFirst(4).prefix { $0 != "?" }) }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.xl) {
                switch kind {
                case "needs": needs
                case "apps": apps
                default: automations
                }
            }
            .frame(maxWidth: LabSize.page, alignment: .leading)
            .padding(.horizontal, LabSize.gutter)
            .padding(.vertical, Space.xxl)
            .frame(maxWidth: .infinity)
        }
        .background(theme.colors.bg)
        .environment(\.appSlugs, lab.units.filter(\.isApp).map(\.slug))
        .task { await lab.load(quiet: lab.loaded) }
        .onAppear { if place.hasSuffix("state=notlive") { state = .notLive } }
    }

    private var home: ScreenSpec {
        var input = homeInput(store: store, lab: lab, now: Date())
        input.appOpened = AppOpened.all()
        return HomeSpec.of(input, full: true)
    }

    private func title(_ t: String) -> some View {
        Text(t).font(.benchTitle).foregroundStyle(theme.colors.text)
    }

    // MARK: Needs you

    @ViewBuilder private var needs: some View {
        let s = home
        title("Needs you")
        let cards = s.items("needs").filter { $0.role == .needs }
        if cards.isEmpty {
            Text("Nothing needs you.").font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted)
        }
        ForEach(cards) { e in
            NeedsCard(element: e, actions: s.items("needs:\(e.id)")) { act($0) }
        }
    }

    // MARK: Apps

    @ViewBuilder private var apps: some View {
        let tiles = home.items("apps").filter { $0.role == .tile }.sorted { $0.text.localizedCompare($1.text) == .orderedAscending }
        title("Apps")
        if tiles.isEmpty {
            Text("No apps yet. An automation that has a page shows it here.").font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted)
        }
        Grid(horizontalSpacing: Space.lg, verticalSpacing: Space.lg) {
            ForEach(Array(chunks(tiles, 4).enumerated()), id: \.offset) { _, row in
                GridRow {
                    ForEach(row) { e in AppCard(element: e) { act(e.target) } }
                    ForEach(0..<(4 - row.count), id: \.self) { _ in Color.clear.gridCellUnsizedAxes([.horizontal, .vertical]) }
                }
            }
        }
    }

    // MARK: Automations

    @ViewBuilder private var automations: some View {
        let s = AutomationsSpec.of(units: lab.units, area: area, state: state, now: Date())
        title(s.element("title")?.text ?? "")
        VStack(alignment: .leading, spacing: Space.sm) {
            chips(s.items("chips:area"))
            chips(s.items("chips:state"))
        }
        if let none = s.element("none") {
            Text(none.text).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted)
        }
        ForEach(s.items("list").filter { $0.role == .section }) { sec in
            VStack(alignment: .leading, spacing: Space.md) {
                LabSectionTitle(text: sec.text)
                let cards = s.items("area:\(sec.text)")
                Grid(horizontalSpacing: Space.lg, verticalSpacing: Space.lg) {
                    ForEach(Array(chunks(cards, 3).enumerated()), id: \.offset) { _, row in
                        GridRow {
                            ForEach(row) { e in
                                AutomationCard(element: e, onOpen: { act(e.target) },
                                               onAsk: e.glyph == .notLive ? nil : { act("ask:" + (e.target ?? "").replacingOccurrences(of: "unit:", with: "")) })
                            }
                            ForEach(0..<(3 - row.count), id: \.self) { _ in Color.clear.gridCellUnsizedAxes([.horizontal, .vertical]) }
                        }
                    }
                }
            }
        }
    }

    private func chips(_ items: [SpecElement]) -> some View {
        WrapLayout(spacing: Space.sm, lineSpacing: Space.sm) {
            ForEach(items) { c in
                let on = c.tone == .accent
                Button { pick(c.target) } label: {
                    Text(c.text).font(.bench(TypeScale.sm, c.type.weight))
                        .foregroundStyle(on ? theme.colors.onAccent : theme.colors.text)
                        .padding(.horizontal, Space.md)
                        .frame(height: LabSize.chip)
                        .background(on ? theme.colors.accent : theme.colors.fill(0.06), in: Capsule())
                        .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
    }

    private func pick(_ t: String?) {
        guard let t else { return }
        if t.hasPrefix("area:") { let a = String(t.dropFirst(5)); area = a.isEmpty ? nil : a }
        if t.hasPrefix("state:") { state = AutoFilter(rawValue: String(t.dropFirst(6))) ?? .any }
    }

    private func act(_ t: String?) {
        guard let t else { return }
        if t.hasPrefix("ask:") {
            // Asking lives on the automation's page: its composer is set to it there.
            onOpen("unit:" + t.dropFirst(4))
        } else if t.hasPrefix("allow:") || t.hasPrefix("deny:") {
            let id = Int64(t.split(separator: ":").last ?? "") ?? -1
            if let a = lab.approvals.first(where: { $0.id == id }) { Task { try? await lab.answer(a, allow: t.hasPrefix("allow:")) } }
        } else if t.hasPrefix("session:") {
            onOpen(String(t.dropFirst(8)))
        } else {
            onOpen(t)
        }
    }
}
