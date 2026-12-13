import SwiftUI
import UniformTypeIdentifiers

// Home (Design-brief.md, "View: Home", Mac: Gallery): the date, the greeting and the
// composer, centred, with three suggestions from the lab's state; then Needs you, Apps,
// every automation in one grid worst first, Not live yet and Code and knowledge. The page
// draws `HomeSpec`; it decides no words of its own. Files dropped anywhere on it go to the
// composer.

struct LabHomeView: View {
    @Environment(\.theme) private var theme
    @Environment(AppModel.self) private var model
    @Environment(\.accessibilityReduceMotion) private var reduce
    let store: BenchStore
    let lab: LabStore
    /// Opens a System, an App, a Project or a session.
    var onOpen: (String) -> Void

    /// The draft comes back when Home does (ComposerDrafts): the words also after a relaunch.
    @State private var text = homeDraftText()
    @State private var files: [HomeAttachment] = ComposerDrafts.shared.files(ComposerDrafts.home)
    @State private var target: ComposerTarget = ComposerDrafts.shared.files(ComposerDrafts.home + ":target", as: ComposerTarget.self).first ?? .home
    @State private var seeded = false
    @FocusState private var typing: Bool

    var body: some View {
        let spec = HomeSpec.of(homeInput(store: store, lab: lab, now: Date()))
        ScrollViewReader { proxy in
            ScrollView {
                VStack(spacing: 0) {
                    hero(spec).id("top")
                    VStack(alignment: .leading, spacing: Space.xxl + Space.sm) {
                        notices(spec)
                        needs(spec)
                        apps(spec)
                        grid(spec, section: "section:automations", group: "automations", id: "home.automations")
                        if let line = spec.element("notlive:line") { MoreLink(element: line) { act(target: line.target) } }
                        grid(spec, section: "section:code", group: "code", id: nil)
                    }
                    .padding(.top, Space.xxl + Space.lg)
                }
                .frame(maxWidth: LabSize.page)
                .padding(.horizontal, LabSize.gutter)
                .padding(.top, Space.xxl + Space.sm)
                .padding(.bottom, Space.xxl * 2)
                .frame(maxWidth: .infinity)
                .background(theme.colors.bg)
            }
            .holdsStillUnderMenus()
            .onChange(of: target) { _, _ in withAnimation(labMotion(Motion.base, reduce: reduce)) { proxy.scrollTo("top", anchor: .top) } }
        }
        .background(theme.colors.bg)
        .overlay { if model.homeDropCount > 0 { dropVeil } }
        .onDrop(of: [.fileURL], delegate: HomeDrop(model: model) { urls in
            for u in urls where !files.contains(where: { $0.url == u }) { files.append(HomeAttachment(url: u)) }
            typing = true
        })
        .animation(labMotion(Motion.fast, reduce: reduce), value: model.homeDropCount)
        .navigationTitle("Home")
        .environment(\.appSlugs, lab.units.filter(\.isApp).map(\.slug))
        .task { await lab.load(quiet: lab.loaded) }
        .onAppear { seed(spec) }
        // The empty lab's own fill is Bench's words, not the person's: never kept as a draft.
        .onChange(of: text) { _, t in ComposerDrafts.shared.setText(t == HomeSpec.emptyFill ? "" : t, for: ComposerDrafts.home) }
        .onChange(of: files) { _, f in ComposerDrafts.shared.setFiles(f, for: ComposerDrafts.home) }
        .onChange(of: target) { _, t in ComposerDrafts.shared.setFiles(t == .home ? [] : [t], for: ComposerDrafts.home + ":target") }
        .onChange(of: lab.loaded) { _, _ in seed(HomeSpec.of(homeInput(store: store, lab: lab, now: Date()))) }
        .onKeyPress("/") {
            guard !typing else { return .ignored }
            typing = true
            text = "/"
            return .handled
        }
        .background {
            // ⌘O: the apps, from the composer's /open.
            Button("") { text = "/open "; typing = true }.keyboardShortcut("o", modifiers: .command).hidden()
        }
    }

    /// An empty lab fills the composer with the one thing worth doing first.
    private func seed(_ s: ScreenSpec) {
        guard !seeded, let fill = s.element("composer")?.secondary.first else { return }
        seeded = true
        if text.isEmpty { text = fill }
    }

    // MARK: the hero

    private func hero(_ s: ScreenSpec) -> some View {
        VStack(spacing: Space.sm) {
            Text(s.element("date")?.text ?? "").font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted)
            Text(s.element("greeting")?.text ?? "")
                .font(.benchTitle).tracking(-0.4)
                .foregroundStyle(theme.colors.text)
                .uiCheck("home.header", text: s.element("greeting")?.text ?? "")
            LabComposer(store: store, lab: lab, target: $target, placeholder: s.element("composer")?.text ?? "",
                        text: $text, files: $files, focus: $typing, menuOpen: model.debugModelMenu) { act($0) }
                .frame(width: LabSize.composer)
                .padding(.top, Space.lg + Space.xs)
                .uiCheck("home.composer", text: s.element("composer")?.text ?? "")
                .zIndex(2)
            HStack(spacing: Space.sm) {
                ForEach(s.all(.suggestion)) { e in
                    SuggestionChip(text: e.text) { suggest(e) }
                }
            }
            .padding(.top, Space.sm)
        }
        .frame(maxWidth: .infinity)
        .zIndex(2)
    }

    // MARK: sections

    @ViewBuilder private func notices(_ s: ScreenSpec) -> some View {
        if let f = s.element("failed") {
            LabNotice(text: f.text, retry: { Task { await lab.load() } })
        }
    }

    @ViewBuilder private func needs(_ s: ScreenSpec) -> some View {
        let cards = s.items("needs").filter { $0.role == .needs }
        if !cards.isEmpty {
            VStack(alignment: .leading, spacing: Space.md) {
                LabSectionTitle(text: s.element("section:needs")?.text ?? "")
                ForEach(cards) { e in
                    NeedsCard(element: e, actions: s.items("needs:\(e.id)")) { act(target: $0) }
                        .uiCheck("home.needs", text: e.text)
                }
                if let more = s.element("needs:more") { MoreLink(element: more) { act(target: more.target) } }
            }
        }
    }

    private func apps(_ s: ScreenSpec) -> some View {
        let tiles = s.items("apps")
        return VStack(alignment: .leading, spacing: Space.md) {
            LabSectionTitle(text: s.element("section:apps")?.text ?? "")
            if tiles.allSatisfy({ $0.role != .tile }) {
                ForEach(tiles) { Text($0.text).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted) }
            } else {
                Grid(horizontalSpacing: Space.lg, verticalSpacing: Space.lg) {
                    ForEach(Array(chunks(tiles, 4).enumerated()), id: \.offset) { _, row in
                        GridRow {
                            ForEach(row) { e in
                                if e.id == "apps:all" { AllAppsCard(element: e) { act(target: e.target) } }
                                else { AppCard(element: e) { act(target: e.target) } }
                            }
                            ForEach(0..<(4 - row.count), id: \.self) { _ in Color.clear.gridCellUnsizedAxes([.horizontal, .vertical]) }
                        }
                    }
                }
            }
        }
        .uiCheck("home.apps", text: s.element("section:apps")?.text ?? "")
    }

    @ViewBuilder private func grid(_ s: ScreenSpec, section: String, group: String, id: String?) -> some View {
        let cards = s.items(group)
        VStack(alignment: .leading, spacing: Space.md) {
            Group {
                if let id { LabSectionTitle(text: s.element(section)?.text ?? "").uiCheck(id, text: s.element(section)?.text ?? "") }
                else { LabSectionTitle(text: s.element(section)?.text ?? "") }
            }
            if cards.allSatisfy({ $0.role == .meta }) {
                ForEach(cards) { Text($0.text).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted) }
            } else {
                Grid(horizontalSpacing: Space.lg, verticalSpacing: Space.lg) {
                    ForEach(Array(chunks(cards, 3).enumerated()), id: \.offset) { _, row in
                        GridRow {
                            ForEach(row) { e in
                                if e.id == "code:all" || e.id == "autos:all" {
                                    AllCodeCard(element: e) { act(target: e.target) }
                                } else {
                                    AutomationCard(element: e, onOpen: { act(target: e.target) },
                                                   onAsk: e.glyph == .notLive || e.group == "code" ? nil : { act(target: "ask:" + (e.target ?? "").replacingOccurrences(of: "unit:", with: "")) })
                                }
                            }
                            ForEach(0..<(3 - row.count), id: \.self) { _ in Color.clear.gridCellUnsizedAxes([.horizontal, .vertical]) }
                        }
                    }
                }
            }
        }
    }

    private var dropVeil: some View {
        let n = model.homeDropCount
        return ZStack {
            theme.colors.bg.opacity(0.82)
            VStack(spacing: Space.md) {
                Image(systemName: "arrow.down.doc").font(.bench(TypeScale.xxl, .regular)).foregroundStyle(theme.colors.accent)
                Text(n == 1 ? "Drop to start a request with 1 file" : "Drop to start a request with \(n) files")
                    .font(.bench(TypeScale.xl, .medium)).foregroundStyle(theme.colors.text)
                Text("They go with what you write in the box.").font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted)
            }
            .padding(Space.xxl * 2)
            .background(theme.colors.surface1, in: RoundedRectangle(cornerRadius: theme.radius, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: theme.radius, style: .continuous)
                .strokeBorder(theme.colors.accent, style: StrokeStyle(lineWidth: LabSize.ring, dash: [LabSize.dash * 2, LabSize.dash + 2])))
        }
        .allowsHitTesting(false)
        .transition(.opacity)
    }

    // MARK: acting

    private func suggest(_ e: SpecElement) {
        guard let t = e.target else { return }
        if t.hasPrefix("ask:"), let u = lab.find(String(t.dropFirst(4))) {
            target = .unit(ref: u.ref, name: u.name, health: autoHealth(u))
            text = e.text
        } else if t == "fill:new" {
            target = .home
            text = "Set up something that runs on its own: "
        } else {
            text = e.text
        }
        typing = true
    }

    private func act(target t: String?) {
        guard let t else { return }
        if t.hasPrefix("ask:"), let u = lab.find(String(t.dropFirst(4))) {
            target = .unit(ref: u.ref, name: u.name, health: autoHealth(u))
            typing = true
        } else if t.hasPrefix("allow:") || t.hasPrefix("deny:") {
            let allow = t.hasPrefix("allow:")
            let id = Int64(t.split(separator: ":").last ?? "") ?? -1
            if let a = lab.approvals.first(where: { $0.id == id }) { Task { try? await lab.answer(a, allow: allow) } }
        } else if t.hasPrefix("session:") {
            onOpen(String(t.dropFirst(8)))
        } else {
            onOpen(t)
        }
    }

    private func act(_ a: ComposerAction) {
        switch a {
        case .open(let id): onOpen(id)
        case .search: model.showQuickOpen = true
        case .pause(let ref):
            model.pauseRequest = ref
            onOpen("unit:\(ref)")
        }
    }
}

/// Home's kept draft, unless it is only the empty lab's fill.
private func homeDraftText() -> String {
    let t = ComposerDrafts.shared.text(ComposerDrafts.home)
    return t == HomeSpec.emptyFill ? "" : t
}

func chunks<T>(_ a: [T], _ n: Int) -> [[T]] {
    stride(from: 0, to: a.count, by: n).map { Array(a[$0..<min($0 + n, a.count)]) }
}

/// Home's input from the stores: the lab, its questions, the conversations waiting for the
/// person, the codebases, and where a conversation would run.
@MainActor
func homeInput(store: BenchStore, lab: LabStore, now: Date) -> HomeInput {
    let waiting = store.sessions.filter { s in
        s.archived_at == nil && (s.status == "waiting" || store.approvals.contains { $0.session_id == s.id })
    }
    let asks = waiting.map { s in
        HomeAsk(id: s.id, title: conversationTitle(s), unitName: s.unit_id.flatMap { lab.find($0)?.name },
                unitRef: s.unit_id, at: s.updated_at)
    }
    let projects = store.projects.map { p in homeProject(p, store: store, lab: lab) }
    return HomeInput(units: lab.units, gate: lab.approvals, asks: asks, projects: projects,
                     choice: startChoice(providers: store.providers, defaults: store.defaults, picked: nil),
                     loaded: lab.loaded, failed: lab.error, now: now, pins: lab.pins, appOpened: AppOpened.all())
}

/// A codebase as Home weighs it: its open changes, the conversations working in it now, when
/// any of them last changed, and what runs from it.
@MainActor
func homeProject(_ p: Project, store: BenchStore, lab: LabStore) -> HomeProject {
    let tasks = store.tasks.filter { $0.project_id == p.id && $0.state == "active" }
    let sessions = store.sessions.filter { $0.project_id == p.id && $0.archived_at == nil && $0.unit_id == nil }
    let times = tasks.compactMap(\.updated_at) + sessions.compactMap(\.updated_at) + [p.last_used_at].compactMap { $0 }
    let last = times.max { (LabDate.parse($0) ?? .distantPast) < (LabDate.parse($1) ?? .distantPast) }
    return HomeProject(id: p.id, name: p.name, active: tasks.count,
                       review: tasks.filter { $0.check_status == "passed" }.count,
                       failed: tasks.filter { $0.check_status == "failed" }.count,
                       running: sessions.filter { $0.status == "running" }.count,
                       lastAt: last, runs: lab.ships(project: p.id).map(\.name))
}

/// Files dragged over Home: how many, for the veil, and where they go when dropped.
struct HomeDrop: DropDelegate {
    let model: AppModel
    let add: ([URL]) -> Void

    func dropEntered(info: DropInfo) { model.homeDropCount = max(1, info.itemProviders(for: [.fileURL]).count) }
    func dropExited(info: DropInfo) { model.homeDropCount = 0 }
    func validateDrop(info: DropInfo) -> Bool { info.hasItemsConforming(to: [.fileURL]) }
    func performDrop(info: DropInfo) -> Bool {
        model.homeDropCount = 0
        for p in info.itemProviders(for: [.fileURL]) {
            _ = p.loadObject(ofClass: URL.self) { url, _ in
                if let url { Task { @MainActor in add([url]) } }
            }
        }
        return true
    }
}

// MARK: - Cards

/// A Needs-you card: the problem as a headline, "<name> · since <time>", one line per fact,
/// and its actions on the right.
struct NeedsCard: View {
    @Environment(\.theme) private var theme
    let element: SpecElement
    let actions: [SpecElement]
    let act: (String?) -> Void

    var body: some View {
        let tint = element.tone.color(theme)
        HStack(alignment: .top, spacing: Space.lg) {
            LabGlyph(glyph: element.glyph ?? .failing, size: LabSize.glyph + Space.xs)
            VStack(alignment: .leading, spacing: Space.xs + Space.half) {
                Text(element.text).font(.bench(TypeScale.lg, element.type.weight)).foregroundStyle(theme.colors.text)
                    .fixedSize(horizontal: false, vertical: true)
                if let first = element.secondary.first {
                    Text(first).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
                }
                ForEach(Array(element.secondary.dropFirst().enumerated()), id: \.offset) { _, l in
                    Text(l).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.text.opacity(0.88))
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: LabSize.line, alignment: .leading)
            Spacer(minLength: Space.lg)
            HStack(spacing: Space.sm) {
                ForEach(actions) { a in
                    Button(a.text) { act(a.target) }
                        .actionButton(primary: a.tone == .accent, height: LabSize.controlLarge)
                }
            }
        }
        .labSurface(tint: tint, padding: Space.xl)
        .contentShape(Rectangle())
        .onTapGesture { act(element.target) }
        .accessibilityElement(children: .contain)
    }
}

/// An App on Home: a 48pt icon, its name and what it belongs to.
struct AppCard: View {
    @Environment(\.theme) private var theme
    let element: SpecElement
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: Space.md + Space.half) {
                // An App whose automation is paused carries the pause mark on its icon; one stopped
                // with it is quieter, icon and name faded (Design-brief.md, "View: Home").
                AppIcon(name: element.text, slug: element.slug)
                    .opacity(quiet ? LabSize.quiet : 1)
                    .overlay(alignment: .topTrailing) {
                        if element.glyph == .paused {
                            LabGlyph(glyph: .paused, size: LabSize.glyphSmall)
                                .background(theme.colors.surface1, in: Circle())
                                .offset(x: Space.xs, y: -Space.xs)
                        }
                    }
                VStack(alignment: .leading, spacing: Space.half) {
                    Text(element.text).font(.bench(TypeScale.md, element.type.weight))
                        .foregroundStyle(quiet ? theme.colors.muted : theme.colors.text).lineLimit(1)
                    Text(element.secondary.first ?? "").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).lineLimit(1)
                }
                Spacer(minLength: 0)
                // Pinned to Home: the pin mark, as on the phone.
                if element.pinned {
                    Image(systemName: "pin.fill").font(.bench(TypeScale.xs, .regular)).foregroundStyle(theme.colors.muted)
                        .accessibilityLabel("Pinned")
                }
            }
            .labSurface(interactive: true, padding: Space.md + Space.half)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(element.glyph == .paused ? "Open \(element.text). \(element.secondary.first ?? "")" : "Open \(element.text)")
    }

    private var quiet: Bool { element.tone == .muted
    }
}

/// An automation, a not-live one, or a codebase: the glyph (and Ask on hover), the name, its
/// purpose in two lines, the pulse on the left of the footer and the area on its right.
struct AutomationCard: View {
    @Environment(\.theme) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduce
    let element: SpecElement
    let onOpen: () -> Void
    var onAsk: (() -> Void)?
    @State private var hover = false

    var body: some View {
        let e = element
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                LabGlyph(glyph: e.glyph ?? .unknown)
                Spacer()
                if let onAsk, hover {
                    Button(action: onAsk) {
                        HStack(spacing: Space.xs) {
                            Image(systemName: "bubble.left").font(.bench(TypeScale.xs, .medium))
                            Text("Ask")
                        }
                    }
                    .buttonStyle(PrimaryButton(height: LabSize.chip))
                    .help("Ask \(e.text)")
                    .transition(.opacity)
                }
            }
            .frame(height: LabSize.chip)
            Text(e.text).font(.bench(TypeScale.lg, e.type.weight)).foregroundStyle(theme.colors.text)
                .lineLimit(1).padding(.top, Space.sm)
            Text(e.secondary.first ?? " ").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
                .lineLimit(2, reservesSpace: true).padding(.top, Space.xs)
                .multilineTextAlignment(.leading)
            Spacer(minLength: Space.lg)
            HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                Text(e.badge ?? "")
                    .font(.bench(TypeScale.sm, .regular))
                    .foregroundStyle(e.tone == .bad ? theme.colors.bad : e.tone == .warn ? theme.colors.warn : theme.colors.text.opacity(0.88))
                    .lineLimit(1)
                Spacer(minLength: Space.sm)
                if let t = e.trailing { Text(t).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).fixedSize() }
            }
        }
        .frame(minHeight: LabSize.card - Space.xl * 2, alignment: .topLeading)
        .labSurface(tint: e.tone == .bad ? theme.colors.bad : nil, interactive: true, dashed: e.glyph == .notLive, padding: Space.lg + Space.half)
        .onHover { hover = $0 }
        .animation(labMotion(Motion.fast, reduce: reduce), value: hover)
        .onTapGesture(perform: onOpen)
        .accessibilityElement(children: .combine)
        .accessibilityLabel([e.text, LabGlyph(glyph: e.glyph ?? .unknown).label, e.badge].compactMap { $0 }.joined(separator: ", "))
        .accessibilityAddTraits(.isButton)
        .accessibilityAction { onOpen() }
    }
}

/// The last card of Code and knowledge: "All code · 14", which opens every project.
struct AllCodeCard: View {
    @Environment(\.theme) private var theme
    let element: SpecElement
    let onOpen: () -> Void

    var body: some View {
        Button(action: onOpen) {
            VStack(alignment: .leading, spacing: 0) {
                HStack {
                    if element.glyph == .code { LabGlyph(glyph: .code) }
                    else { Image(systemName: "square.grid.2x2").font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted) }
                    Spacer()
                    Image(systemName: "chevron.right").font(.bench(TypeScale.sm, .medium)).foregroundStyle(theme.colors.muted)
                }
                .frame(height: LabSize.chip)
                Text(element.text).font(.bench(TypeScale.lg, element.type.weight)).foregroundStyle(theme.colors.text)
                    .lineLimit(1).padding(.top, Space.sm)
                Spacer(minLength: 0)
            }
            .frame(maxWidth: .infinity, minHeight: LabSize.card - Space.xl * 2, alignment: .topLeading)
            .labSurface(interactive: true, padding: Space.lg + Space.half)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(element.text)
    }
}

/// The last App card: "All Apps · 12", the size of an App card.
struct AllAppsCard: View {
    @Environment(\.theme) private var theme
    let element: SpecElement
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: Space.md + Space.half) {
                Image(systemName: "square.grid.2x2").font(.bench(TypeScale.xl, .regular)).foregroundStyle(theme.colors.muted)
                    .frame(width: LabSize.appIcon, height: LabSize.appIcon)
                    .background(theme.colors.fill(0.06), in: RoundedRectangle(cornerRadius: theme.radius, style: .continuous))
                VStack(alignment: .leading, spacing: Space.half) {
                    Text(element.text).font(.bench(TypeScale.md, element.type.weight)).foregroundStyle(theme.colors.text).lineLimit(1)
                    // Which Apps are paused, said once (the phone says the same).
                    if let line = element.secondary.first {
                        // Two names can be long: the line wraps to a second line rather than end in "…".
                        Text(line).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).lineLimit(2)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                Spacer(minLength: 0)
                Image(systemName: "chevron.right").font(.bench(TypeScale.sm, .medium)).foregroundStyle(theme.colors.muted)
            }
            .labSurface(interactive: true, padding: Space.md + Space.half)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(([element.text] + element.secondary).joined(separator: ". "))
    }
}

/// A quiet line that opens a full view: "2 more need you", "3 not live yet".
struct MoreLink: View {
    @Environment(\.theme) private var theme
    let element: SpecElement
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: Space.sm) {
                if let g = element.glyph { LabGlyph(glyph: g, size: LabSize.glyphSmall) }
                Text(element.text).font(.bench(TypeScale.md, element.type.weight))
                Image(systemName: "chevron.right").font(.bench(TypeScale.xs, .medium))
            }
            .foregroundStyle(element.tone == .muted ? theme.colors.muted : theme.colors.accent)
            .padding(.vertical, Space.xs)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(element.text)
    }
}

// MARK: - words kept from the old Home

/// "5m ago", "just now", or nothing when the time is unknown.
func ago(_ iso: String?, now: Date = Date()) -> String {
    guard let t = LabDate.parse(iso) else { return "" }
    if now.timeIntervalSince(t) < 60 { return "just now" }
    return sinceWords(iso, now: now) + " ago"
}

func money(_ dollars: Double) -> String {
    dollars < 0.005 ? "$0" : String(format: "$%.2f", dollars)
}

/// "Paused 3h ago: moving it to the new box."
func pausedLine(_ u: LabUnit) -> String {
    guard let p = u.paused else { return "" }
    let when = ago(p.at)
    var s = when.isEmpty ? "Paused" : "Paused \(when)"
    let reason = p.reason.trimmingCharacters(in: .whitespacesAndNewlines)
    if !reason.isEmpty { s += ": " + (reason.hasSuffix(".") ? String(reason.dropLast()) : reason) }
    return s
}

/// The Lab's page measures, kept for the pages not yet on the Gallery.
enum LabLayout {
    static let page: CGFloat = LabSize.page
    static let gutter: CGFloat = LabSize.gutter / 2
}

/// A small section label, kept for pages not yet on SectionHeader.
struct SectionLabel: View {
    let title: String
    var count: Int? = nil
    var warn = false
    var trailing: String? = nil

    var body: some View {
        SectionHeader(title: title, count: count, warn: warn) {
            if let trailing { Text(trailing).role(.meta) }
        }
    }
}
