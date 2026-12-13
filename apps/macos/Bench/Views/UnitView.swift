import SwiftUI

// A System (Design-brief.md, "View: a System", Mac: two columns). The header says how it is
// (the state line), its name and purpose, with Open <App>, the one primary action and "…".
// An open conversation leads as a slim strip; then the composer set to the System, with
// suggestions. The main column holds the cause, the checks, the jobs and the history; the
// side column its conversations, notes, cost, what it uses and the rare actions. The page
// draws `SystemSpec`; it decides no words of its own.

struct LabUnitView: View {
    @Environment(\.theme) private var theme
    @Environment(AppModel.self) private var model
    @Environment(\.accessibilityReduceMotion) private var reduce
    let store: BenchStore
    let lab: LabStore
    let ref: String
    var onOpen: (String) -> Void
    var onBack: () -> Void

    @State private var unit: LabUnit?
    @State private var error: String?
    @State private var events: [LabEvent] = []
    @State private var sessions: [Session] = []
    @State private var notes: LabRunbook?
    @State private var budget: LabBudget?

    @State private var text = ""
    @State private var files: [HomeAttachment] = []
    @State private var target: ComposerTarget = .home
    @FocusState private var typing: Bool

    @State private var showFile = false
    /// The job whose popover is open: a failed one-off's last output.
    @State private var jobOpen: String?
    @State private var showNotes = false
    @State private var pausing = false
    @State private var pauseReason = ""
    /// The pause sheet's choice for the System's Apps: false keeps them open (the default).
    @State private var pauseStop = false
    @State private var confirmArchive = false
    @State private var busy: String?
    @State private var failed: String?

    init(store: BenchStore, lab: LabStore, ref: String, onOpen: @escaping (String) -> Void, onBack: @escaping () -> Void) {
        self.store = store
        self.lab = lab
        self.ref = ref
        self.onOpen = onOpen
        self.onBack = onBack
        let u = lab.find(ref)
        _unit = State(initialValue: u)
        if let u { _target = State(initialValue: .unit(ref: u.ref, name: u.name, health: autoHealth(u))) }
        // The draft comes back when the page does (ComposerDrafts): the words also after a relaunch.
        _text = State(initialValue: ComposerDrafts.shared.text(ComposerDrafts.unit(ref)))
        _files = State(initialValue: ComposerDrafts.shared.files(ComposerDrafts.unit(ref)))
    }

    private var own: ComposerTarget {
        guard let u = unit else { return .home }
        return .unit(ref: u.ref, name: u.name, health: autoHealth(u))
    }

    var body: some View {
        Group {
            if let u = unit {
                page(SystemSpec.of(input(u)), u)
            } else if let error {
                VStack(spacing: Space.md) {
                    Text("Bench cannot find this automation").font(.bench(TypeScale.xl, .medium))
                    Text(error).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted)
                    Button("Home") { onBack() }.buttonStyle(TonalButton(height: LabSize.control))
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .background(theme.colors.bg)
        .navigationTitle(unit?.name ?? "Automation")
        .environment(\.appSlugs, lab.units.filter(\.isApp).map(\.slug))
        .sheet(isPresented: $showFile) { if let u = unit { ManifestSheet(unit: u).environment(\.theme, theme) } }
        .sheet(isPresented: $showNotes) {
            if let u = unit {
                VStack(alignment: .trailing, spacing: Space.md) {
                    ScrollView { UnitRunbookSection(lab: lab, unit: u).padding(Space.xl) }
                    Button("Done") { showNotes = false }.buttonStyle(TonalButton(height: LabSize.control)).keyboardShortcut(.cancelAction).padding(Space.lg)
                }
                .frame(width: LabSize.reading, height: LabSize.reading * 0.8)
                .environment(\.theme, theme)
            }
        }
        .sheet(isPresented: $pausing) { if let u = unit { pauseSheet(u) } }
        .confirmationDialog("Archive \(unit?.name ?? "it")?", isPresented: $confirmArchive, titleVisibility: .visible) {
            Button("Archive", role: .destructive) { if let u = unit { act(u, "archive") } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Bench stops checking it and keeps its history, notes and conversations. Restore brings it back.")
        }
        .task(id: ref) { await loop() }
        .onAppear { takePause() }
        .onChange(of: text) { _, t in ComposerDrafts.shared.setText(t, for: ComposerDrafts.unit(ref)) }
        .onChange(of: files) { _, f in ComposerDrafts.shared.setFiles(f, for: ComposerDrafts.unit(ref)) }
        .onChange(of: model.pauseRequest) { _, _ in takePause() }
        .onChange(of: model.fakeConversations) { _, _ in Task { await readSessions() } }
    }

    private func input(_ u: LabUnit) -> SystemInput {
        let app = (u.links?.apps ?? []).compactMap { l in l.found ? lab.find(l.id ?? l.slug ?? l.ref) : nil }.first
            ?? lab.units.first { $0.isApp && ($0.owner == u.slug || $0.owner == u.id || $0.owner == u.key) }
        let uses = (u.links?.uses ?? []).filter(\.found).map { l -> SystemUse in
            let found = lab.find(l.id ?? l.slug ?? l.ref)
            let line = found.map { f in String(f.purpose.split(separator: ".").first ?? "") } ?? ""
            return SystemUse(ref: l.identifier, slug: l.slug ?? found?.slug, name: l.name ?? found?.name ?? l.ref, line: line, app: (l.kind ?? found?.kind) == "app")
        }
        return SystemInput(unit: u, events: events, sessions: sessions, approvals: store.approvals, notes: notes, budget: budget,
                           app: app, uses: uses, projectName: u.project?.name,
                           choice: startChoice(providers: store.providers, defaults: store.defaults, picked: nil), now: Date())
    }

    // MARK: the page

    private func page(_ s: ScreenSpec, _ u: LabUnit) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.xl) {
                header(s)
                if let f = failed { LabNotice(text: f) }
                if let e = error { LabNotice(text: e, retry: { Task { await read() } }) }
                if let strip = s.first(.strip) { conversationStrip(strip, s) }
                VStack(alignment: .leading, spacing: Space.md) {
                    LabComposer(store: store, lab: lab, target: $target, home: own, placeholder: s.element("composer")?.text ?? "",
                                text: $text, files: $files, focus: $typing, menuOpen: model.debugModelMenu,
                                startCheck: s.element("start")?.ui, startCheckPartOf: "system.composer") { act($0) }
                        .uiCheck("system.composer", text: s.element("composer")?.text ?? "")
                    HStack(spacing: Space.sm) {
                        ForEach(s.all(.suggestion)) { e in SuggestionChip(text: e.text) { text = e.text; target = own; typing = true } }
                    }
                }
                .zIndex(2)
                HStack(alignment: .top, spacing: Space.xl) {
                    VStack(alignment: .leading, spacing: Space.lg + Space.xs) { mainColumn(s, u) }
                        .frame(maxWidth: .infinity, alignment: .topLeading)
                    VStack(alignment: .leading, spacing: Space.lg + Space.xs) { sideColumn(s, u) }
                        .frame(width: LabSize.side, alignment: .topLeading)
                }
                .padding(.top, Space.sm)
            }
            .frame(maxWidth: LabSize.page, alignment: .leading)
            .padding(.horizontal, LabSize.gutter)
            .padding(.top, Space.xxl + Space.sm)
            .padding(.bottom, Space.xxl * 2)
            .frame(maxWidth: .infinity)
            .background(theme.colors.bg)
        }
        .holdsStillUnderMenus()
    }

    private func header(_ s: ScreenSpec) -> some View {
        HStack(alignment: .top, spacing: Space.xl) {
            VStack(alignment: .leading, spacing: Space.sm) {
                if let st = s.element("state") {
                    HStack(spacing: Space.xs + Space.half) {
                        LabGlyph(glyph: st.glyph ?? .unknown, size: LabSize.glyphSmall)
                        Text(st.text).font(.bench(TypeScale.md, st.type.weight)).foregroundStyle(st.tone.color(theme))
                    }
                    .uiCheck("system.state", text: st.text)
                }
                Text(s.element("name")?.text ?? "").font(.benchTitle).tracking(-0.4)
                    .foregroundStyle(theme.colors.text).lineLimit(1).truncationMode(.tail)
                if let p = s.element("purpose") {
                    Text(p.text).font(.bench(TypeScale.lg)).foregroundStyle(theme.colors.text.opacity(0.88))
                        .lineSpacing(Space.half + 1).fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: LabSize.reading - Space.xxl, alignment: .leading)
                }
            }
            Spacer(minLength: Space.lg)
            HStack(spacing: Space.sm) {
                if let open = s.element("open-app") {
                    Button { tap(open.target) } label: {
                        HStack(spacing: Space.sm) {
                            AppIcon(name: String(open.text.dropFirst(5)), slug: open.slug, size: LabSize.glyph + Space.xs)
                            Text(open.text)
                        }
                    }
                    .buttonStyle(TonalButton(height: LabSize.controlLarge))
                }
                if let p = s.element("primary") {
                    Button(busy ?? p.text) { tap(p.target) }
                        .buttonStyle(PrimaryButton(height: LabSize.controlLarge))
                        .disabled(busy != nil)
                        .uiCheck("system.primary", text: p.text)
                }
                Menu {
                    if let u = unit { PinButton(lab: lab, kind: "unit", id: u.id); Divider() }
                    ForEach(s.all(.menuItem)) { m in
                        Button(m.text, role: m.tone == .bad ? .destructive : nil) { tap(m.target) }
                    }
                } label: {
                    Image(systemName: "ellipsis").font(.bench(TypeScale.md, .medium))
                }
                .menuStyle(.borderlessButton)
                .menuIndicator(.hidden)
                .tint(theme.colors.text)
                .frame(width: LabSize.controlLarge, height: LabSize.controlLarge)
                .background(theme.colors.fill(0.08), in: Capsule())
                .help("Pause, show its file, archive")
                .accessibilityLabel("More")
                .uiCheck("system.menu", text: "More")
            }
            .padding(.top, Space.lg + Space.xs)
        }
    }

    private func conversationStrip(_ e: SpecElement, _ s: ScreenSpec) -> some View {
        let open = s.element("conversation-open")
        return HStack(spacing: Space.lg) {
            HStack(spacing: Space.xs + Space.half) {
                LabGlyph(glyph: e.glyph ?? .waiting, size: LabSize.glyphSmall - Space.half)
                Text(e.trailing ?? "").font(.bench(TypeScale.sm))
            }
            .foregroundStyle(theme.colors.accent)
            .fixedSize()
            VStack(alignment: .leading, spacing: Space.half) {
                Text(e.text).font(.bench(TypeScale.md, e.type.weight)).foregroundStyle(theme.colors.text).lineLimit(1)
                if let said = e.secondary.first {
                    Text(said).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.text.opacity(0.82)).lineLimit(1)
                }
            }
            Spacer(minLength: Space.md)
            if let open {
                if open.role == .primaryAction {
                    // With a conversation open, it is the page's one primary action (R6).
                    Button(open.text) { tap(open.target) }.buttonStyle(PrimaryButton(height: LabSize.controlLarge))
                        .uiCheck("system.primary", text: open.text)
                } else {
                    Button(open.text) { tap(open.target) }.buttonStyle(TonalButton(height: LabSize.controlLarge))
                }
            }
        }
        .padding(.horizontal, Space.lg + Space.xs)
        .padding(.vertical, Space.md + Space.half)
        .background(theme.colors.surface1, in: RoundedRectangle(cornerRadius: theme.radius, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: theme.radius, style: .continuous).strokeBorder(theme.colors.accent.opacity(0.4)))
        .contentShape(Rectangle())
        .onTapGesture { tap(e.target) }
        .uiCheck("system.conversation", text: e.text)
    }

    // MARK: the main column

    @ViewBuilder private func mainColumn(_ s: ScreenSpec, _ u: LabUnit) -> some View {
        if let c = s.element("cause") {
            if c.target != nil {
                // Waiting on another automation: its name is the way to the fix.
                Button { tap(c.target) } label: {
                    HStack(alignment: .center, spacing: Space.md) {
                        LabGlyph(glyph: c.glyph ?? .linked, size: LabSize.glyphSmall)
                        causeText(c, name: u.waitingOn.first?.name ?? "")
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: Space.md)
                        Image(systemName: "chevron.right").font(.bench(TypeScale.sm, .medium)).foregroundStyle(theme.colors.accent)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .labSurface(tint: c.tone.color(theme), interactive: true, padding: Space.lg + Space.xs)
                .accessibilityLabel(c.text)
                .accessibilityHint("Opens its page")
            } else {
                Text(c.text).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.text)
                    .fixedSize(horizontal: false, vertical: true)
                    .labSurface(tint: theme.colors.bad, padding: Space.lg + Space.xs)
            }
        }
        if let p = s.element("pause-card") {
            VStack(alignment: .leading, spacing: Space.sm) {
                Text(p.text).font(.bench(TypeScale.lg, p.type.weight)).foregroundStyle(theme.colors.text)
                    .fixedSize(horizontal: false, vertical: true)
                ForEach(p.secondary, id: \.self) { Text($0).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted).fixedSize(horizontal: false, vertical: true) }
            }
            .labSurface(padding: Space.lg + Space.xs)
        }
        if let st = s.element("steps") {
            VStack(alignment: .leading, spacing: Space.lg) {
                LabCardHeading(st.text)
                ForEach(s.items("steps").filter { $0.role == .step }) { e in
                    HStack(alignment: .top, spacing: Space.md) {
                        Text(e.trailing ?? "").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
                            .frame(width: LabSize.control - Space.sm, height: LabSize.control - Space.sm)
                            .background(theme.colors.fill(0.08), in: Circle())
                        VStack(alignment: .leading, spacing: Space.half) {
                            Text(e.text).font(.bench(TypeScale.md, e.type.weight)).foregroundStyle(theme.colors.text)
                            Text(e.secondary.first ?? "").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
                        }
                        Spacer()
                        if e.glyph == .ok { LabGlyph(glyph: .ok, size: LabSize.glyphSmall) }
                    }
                }
                if let note = s.element("steps-note") {
                    Text(note.text).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).fixedSize(horizontal: false, vertical: true)
                }
            }
            .labSurface(padding: Space.xl)
        }
        if let checks = s.element("section:checks") {
            let items = s.items("checks")
            VStack(alignment: .leading, spacing: 0) {
                // The heading and the worst check are the health the first screen must hold.
                VStack(alignment: .leading, spacing: Space.md) {
                    LabCardHeading(checks.text)
                    rows(Array(items.prefix(1)))
                }
                .uiCheck("system.health", text: checks.text)
                if items.count > 1 {
                    LabRule()
                    rows(Array(items.dropFirst()))
                }
            }
            .labSurface(padding: Space.xl)
        }
        if let jobs = s.element("section:jobs") {
            VStack(alignment: .leading, spacing: Space.md) {
                LabCardHeading(jobs.text, note: jobs.secondary.first)
                rows(s.items("jobs"))
            }
            .labSurface(padding: Space.xl)
        }
        if let history = s.element("section:history") {
            VStack(alignment: .leading, spacing: Space.sm) {
                LabCardHeading(history.text)
                ForEach(s.items("history")) { e in
                    if e.role == .meta {
                        Text(e.text).font(.bench(TypeScale.sm, .medium)).foregroundStyle(theme.colors.muted).padding(.top, Space.sm)
                    } else {
                        HStack(alignment: .firstTextBaseline, spacing: Space.md) {
                            Text(e.trailing ?? "").font(.bench(TypeScale.sm).monospacedDigit()).foregroundStyle(theme.colors.muted)
                                .frame(width: LabSize.controlLarge + Space.sm, alignment: .leading)
                            LabGlyph(glyph: e.glyph ?? .bench, size: LabSize.glyphSmall - Space.xs).alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + Space.xs }
                            VStack(alignment: .leading, spacing: Space.half) {
                                Text(e.text).font(.bench(TypeScale.md)).foregroundStyle(e.tone == .bad ? theme.colors.bad : theme.colors.text)
                                ForEach(e.secondary, id: \.self) { Text($0).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted) }
                            }
                            Spacer(minLength: 0)
                        }
                        .padding(.vertical, Space.xs)
                        .contentShape(Rectangle())
                        .onTapGesture { tap(e.target) }
                    }
                }
            }
            .labSurface(padding: Space.xl)
        }
    }

    /// "Vault, which it uses, is failing." with the name in the link colour.
    private func causeText(_ c: SpecElement, name: String) -> Text {
        guard !name.isEmpty, let r = c.text.range(of: name) else { return Text(c.text).font(.bench(TypeScale.md)).foregroundColor(theme.colors.text) }
        return Text(String(c.text[..<r.lowerBound])).font(.bench(TypeScale.md)).foregroundColor(theme.colors.text)
            + Text(name).font(.bench(TypeScale.md, .medium)).foregroundColor(theme.colors.accent)
            + Text(String(c.text[r.upperBound...])).font(.bench(TypeScale.md)).foregroundColor(theme.colors.text)
    }

    /// A failed one-off's popover: how its run ended, in its own last lines. The only place they show.
    @ViewBuilder private func jobPopover(_ e: SpecElement) -> some View {
        let part = unit?.parts.first { "job:\($0.name)" == e.id }
        VStack(alignment: .leading, spacing: Space.md) {
            VStack(alignment: .leading, spacing: Space.half) {
                Text(e.text).font(.bench(TypeScale.lg, .medium)).foregroundStyle(theme.colors.text)
                Text(e.trailing ?? "").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.bad)
            }
            Text("Its last output").font(.bench(TypeScale.sm, .medium)).foregroundStyle(theme.colors.muted)
            ScrollView([.vertical, .horizontal]) {
                Text(part.flatMap(jobTail) ?? "").font(.benchMono(TypeScale.sm)).foregroundStyle(theme.colors.text)
                    .textSelection(.enabled).fixedSize().frame(maxWidth: .infinity, alignment: .leading).padding(Space.md)
            }
            .frame(width: LabSize.popoverWidth, height: LabSize.popoverHeight)
            .background(theme.colors.fill(0.06), in: RoundedRectangle(cornerRadius: theme.radiusSm, style: .continuous))
            Text("Bench runs this job once, to the end. It runs again when its file changes or you ask.")
                .font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).fixedSize(horizontal: false, vertical: true)
                .frame(width: LabSize.popoverWidth, alignment: .leading)
        }
        .padding(Space.lg)
        .uiCheck("system.job.output", text: e.text)
    }

    /// Checks and jobs: the title, the line under it, the state on the right.
    private func rows(_ items: [SpecElement]) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(items.enumerated()), id: \.element.id) { i, e in
                if i > 0 { LabRule() }
                if e.role == .meta {
                    Text(e.text).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted).padding(.vertical, Space.md)
                } else {
                    HStack(alignment: .center, spacing: Space.md) {
                        if e.group == "checks" { LabGlyph(glyph: e.glyph ?? .unknown, size: LabSize.glyphSmall) }
                        VStack(alignment: .leading, spacing: Space.xs) {
                            HStack(spacing: Space.sm) {
                                Text(e.text).font(.bench(TypeScale.md, e.type.weight)).foregroundStyle(theme.colors.text)
                                    .fixedSize(horizontal: false, vertical: true)
                                if let b = e.badge {
                                    Text(b).font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.text.opacity(0.82))
                                        .padding(.horizontal, Space.sm - Space.half).frame(height: LabSize.chip - Space.sm)
                                        .background(theme.colors.fill(0.08), in: Capsule())
                                }
                            }
                            ForEach(e.secondary, id: \.self) { l in
                                Text(l).font(.bench(TypeScale.sm, .regular))
                                    .foregroundStyle(e.tone == .bad && e.group == "checks" ? theme.colors.bad : theme.colors.muted)
                            }
                        }
                        Spacer(minLength: Space.md)
                        if let t = e.trailing {
                            if e.group == "jobs" {
                                HStack(spacing: Space.xs + Space.half) {
                                    Circle().fill(e.tone == .bad ? theme.colors.bad : (e.glyph == .ok || e.glyph == .running) ? theme.colors.good : theme.colors.dotIdle)
                                        .frame(width: Space.sm - Space.half, height: Space.sm - Space.half)
                                    Text(t).font(.bench(TypeScale.md)).foregroundStyle(e.tone == .bad ? theme.colors.bad : theme.colors.text)
                                    if e.target != nil {
                                        Image(systemName: "chevron.down").font(.bench(TypeScale.xs, .medium)).foregroundStyle(theme.colors.muted)
                                    }
                                }
                                .contentShape(Rectangle())
                                .onTapGesture { if e.target != nil { jobOpen = e.id } }
                                .popover(isPresented: Binding(get: { jobOpen == e.id }, set: { if !$0 { jobOpen = nil } }), arrowEdge: .bottom) {
                                    jobPopover(e)
                                }
                                .accessibilityAddTraits(e.target != nil ? .isButton : [])
                            } else {
                                Text(t).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).multilineTextAlignment(.trailing)
                            }
                        }
                    }
                    .padding(.vertical, Space.md)
                }
            }
        }
    }

    // MARK: the side column

    @ViewBuilder private func sideColumn(_ s: ScreenSpec, _ u: LabUnit) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            LabCardHeading(text: s.element("section:conversations")?.text ?? "") {
                Button("All") { onOpen("conversations:\(u.ref)") }.buttonStyle(QuietLinkStyle())
            }
            ForEach(Array(s.items("conversations").enumerated()), id: \.element.id) { i, e in
                if i > 0 { LabRule() }
                if e.role == .meta {
                    Button { tap(e.target) } label: {
                        Text(e.text).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).frame(maxWidth: .infinity, alignment: .leading)
                            .padding(.vertical, Space.sm).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                } else {
                    Button { tap(e.target) } label: {
                        HStack(alignment: .top, spacing: Space.md) {
                            LabGlyph(glyph: e.glyph ?? .done, size: LabSize.glyphSmall)
                            VStack(alignment: .leading, spacing: Space.half) {
                                Text(e.text).font(.bench(TypeScale.md, e.type.weight)).foregroundStyle(theme.colors.text).lineLimit(2)
                                Text(e.secondary.first ?? "").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
                            }
                            Spacer(minLength: 0)
                        }
                        .padding(.vertical, Space.sm)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .labSurface(padding: Space.xl)

        VStack(alignment: .leading, spacing: Space.md) {
            LabCardHeading(text: s.element("section:notes")?.text ?? "") {
                if s.element("notes") != nil { Button("Open") { showNotes = true }.buttonStyle(QuietLinkStyle()) }
            }
            if let n = s.element("notes") {
                HStack(spacing: Space.sm) {
                    Image(systemName: "doc.text").font(.bench(TypeScale.md)).foregroundStyle(theme.colors.text)
                    Text(n.text).font(.bench(TypeScale.md, n.type.weight)).foregroundStyle(theme.colors.text).lineLimit(1)
                }
                ForEach(n.secondary, id: \.self) { l in
                    Text(l).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.text)
                        .lineSpacing(Space.half).fixedSize(horizontal: false, vertical: true)
                }
                if let t = n.trailing { Text(t).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted) }
            } else {
                ForEach(s.items("notes")) { Text($0.text).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).fixedSize(horizontal: false, vertical: true) }
            }
        }
        .labSurface(padding: Space.xl)

        VStack(alignment: .leading, spacing: Space.md) {
            LabCardHeading(s.element("section:cost")?.text ?? "")
            HStack(alignment: .top) {
                ForEach(s.items("cost")) { e in
                    VStack(alignment: .leading, spacing: Space.half) {
                        Text(e.text).font(.bench(TypeScale.xl, e.type.weight).monospacedDigit()).foregroundStyle(theme.colors.text)
                        Text(e.secondary.first ?? "").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        }
        .labSurface(padding: Space.xl)

        if let uses = s.element("section:uses") {
            VStack(alignment: .leading, spacing: Space.sm) {
                LabCardHeading(uses.text)
                ForEach(Array(s.items("uses").enumerated()), id: \.element.id) { i, e in
                    if i > 0 { LabRule() }
                    Button { tap(e.target) } label: {
                        HStack(spacing: Space.md) {
                            if e.glyph == .app { AppIcon(name: e.text, slug: e.slug, size: LabSize.chip) } else { LabGlyph(glyph: .knowledge, size: LabSize.glyphSmall).frame(width: LabSize.chip) }
                            VStack(alignment: .leading, spacing: Space.half) {
                                Text(e.text).font(.bench(TypeScale.md, e.type.weight)).foregroundStyle(theme.colors.text)
                                if let l = e.secondary.first { Text(l).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).lineLimit(1) }
                            }
                            Spacer(minLength: 0)
                        }
                        .padding(.vertical, Space.sm)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            .labSurface(padding: Space.xl)
        }

        VStack(alignment: .leading, spacing: Space.sm) {
            LabCardHeading(s.element("section:about")?.text ?? "")
            ForEach(s.items("about")) { e in
                HStack(alignment: .firstTextBaseline, spacing: Space.md) {
                    Text(e.trailing ?? "").font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted).frame(width: LabSize.chip * 3.5, alignment: .leading)
                    Text(e.text).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.text).fixedSize(horizontal: false, vertical: true)
                }
            }
            LabRule().padding(.vertical, Space.sm)
            ForEach(s.items("about-actions")) { e in
                Button { tap(e.target) } label: {
                    HStack(spacing: Space.md) {
                        Image(systemName: icon(e.target)).font(.bench(TypeScale.sm)).frame(width: LabSize.glyph)
                        Text(e.text).font(.bench(TypeScale.md))
                        Spacer()
                    }
                    .foregroundStyle(e.tone == .bad ? theme.colors.bad : theme.colors.text)
                    .padding(.vertical, Space.xs + Space.half)
                    .padding(.horizontal, Space.xs)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .hoverFill(radius: theme.radiusSm)
            }
        }
        .labSurface(padding: Space.xl)
    }

    private func icon(_ target: String?) -> String {
        switch target {
        case "action:pause": "pause"
        case "action:resume": "play"
        case "action:file": "doc.text"
        case "action:archive": "archivebox"
        default: "arrow.uturn.backward"
        }
    }

    // MARK: acting

    private func tap(_ target: String?) {
        guard let t = target, let u = unit else { return }
        switch t {
        case "action:ask":
            self.target = own
            typing = true
        case "action:setup":
            self.target = own
            text = "Set up \(u.name) so it can go live: "
            typing = true
        case "action:pause": pauseReason = ""; pauseStop = false; pausing = true
        case "action:resume": act(u, "resume")
        case "action:restore": act(u, "restore")
        case "action:archive": confirmArchive = true
        case "action:file": showFile = true
        case "action:notes": showNotes = true
        case "conversations": onOpen("conversations:\(u.ref)")
        default:
            if t.hasPrefix("session:") {
                // A conversation on a System opens in its Conversations, beside the others.
                model.conversationSelection = String(t.dropFirst(8))
                onOpen("conversations:\(u.ref)")
            } else {
                onOpen(t)
            }
        }
    }

    private func act(_ a: ComposerAction) {
        switch a {
        case .open(let id): onOpen(id)
        case .search: model.showQuickOpen = true
        case .pause(let r):
            if r == unit?.ref { pauseReason = ""; pauseStop = false; pausing = true } else { model.pauseRequest = r; onOpen("unit:\(r)") }
        }
    }

    private func takePause() {
        guard let r = model.pauseRequest, r == ref || r == unit?.ref || r == unit?.slug else { return }
        model.pauseRequest = nil
        if unit?.isPaused == true { if let u = unit { act(u, "resume") } } else { pauseReason = ""; pauseStop = model.debugPauseStop; pausing = true }
        model.debugPauseStop = false
    }

    /// The pause sheet (Design-brief.md, "The pause sheet"), drawn from SystemSpec.pauseSheet:
    /// when the System has Apps, the person chooses each time to keep them open or stop them too.
    private func pauseSheet(_ u: LabUnit) -> some View {
        let apps = SystemSpec.pausableApps(u, units: lab.units)
        let s = SystemSpec.pauseSheet(u, apps: apps, stop: pauseStop)
        return VStack(alignment: .leading, spacing: Space.md) {
            if let t = s.element("title") { Text(t.text).font(.bench(TypeScale.xl, t.type.weight)) }
            if let e = s.element("effect") {
                Text(e.text).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted).fixedSize(horizontal: false, vertical: true)
            }
            TextField(s.element("reason")?.text ?? "", text: $pauseReason)
                .textFieldStyle(.roundedBorder)
            if let label = s.element("apps-label") {
                VStack(alignment: .leading, spacing: Space.sm) {
                    Text(label.text).font(.bench(TypeScale.sm, label.type.weight)).foregroundStyle(theme.colors.muted)
                    if let names = s.element("apps-names") { Text(names.text).font(.bench(TypeScale.md)) }
                    HStack(spacing: Space.sm) {
                        ForEach(s.items("apps").filter { $0.role == .action }) { c in
                            ChoiceCapsule(text: c.text, selected: c.tone == .accent) { pauseStop = c.target == "apps:stop" }
                        }
                    }
                    if let effect = s.element("apps-effect") {
                        Text(effect.text).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).fixedSize(horizontal: false, vertical: true)
                    }
                }
                .padding(.top, Space.sm)
            }
            HStack {
                Spacer()
                Button(s.element("cancel")?.text ?? "") { pausing = false }.buttonStyle(TonalButton(height: LabSize.control)).keyboardShortcut(.cancelAction)
                Button(s.element("pause")?.text ?? "") {
                    pausing = false
                    act(u, "pause", reason: pauseReason, apps: apps.isEmpty ? nil : (pauseStop ? "stop" : "keep"))
                }
                .buttonStyle(PrimaryButton(height: LabSize.control)).keyboardShortcut(.defaultAction)
            }
            .padding(.top, Space.sm)
        }
        .padding(Space.xl)
        .frame(width: LabSize.menu + Space.xl)
        .foregroundStyle(theme.colors.text)
        .background(theme.colors.surface1)
        .environment(\.theme, theme)
    }

    private func act(_ u: LabUnit, _ action: String, reason: String? = nil, apps: String? = nil) {
        failed = nil
        busy = ["pause": "Pausing…", "resume": "Resuming…", "archive": "Archiving…", "restore": "Restoring…"][action]
        Task { @MainActor in
            defer { busy = nil }
            do {
                var next = try await lab.lifecycle(u.ref, action, reason: reason, apps: apps)
                if next.manifest == nil { next.manifest = unit?.manifest }
                unit = next
                target = own
            } catch {
                failed = error.shown ?? "That did not work."
            }
        }
    }

    // MARK: reading

    private func loop() async {
        await read()
        async let a: Void = readEvents()
        async let b: Void = readSessions()
        async let c: Void = readExtras()
        _ = await (a, b, c)
        while !Task.isCancelled {
            try? await Task.sleep(for: .seconds(10))
            if Task.isCancelled { break }
            await read()
            await readEvents()
            await readSessions()
        }
    }

    private func read() async {
        do {
            let u = try await lab.read(ref)
            let first = unit == nil
            unit = u
            if first || target == .home { target = own }
            error = nil
        } catch {
            guard let shown = error.shown else { return }
            self.error = shown
        }
    }

    private func readEvents() async {
        if let r = try? await lab.events(unit: ref, limit: 30) { events = r.events }
    }

    private func readSessions() async {
        #if DEBUG
        if model.fakeConversations, let u = unit { sessions = FakeConversations.sessions(unitId: u.id); return }
        #endif
        if let s = try? await lab.api.unitSessions(ref) { sessions = s }
    }

    private func readExtras() async {
        async let n = try? lab.api.unitRunbook(ref)
        async let b = try? lab.api.unitBudget(ref)
        notes = await n
        budget = await b
    }
}


/// The manifest as committed, read-only, for the rare time it is needed.
struct ManifestSheet: View {
    @Environment(\.theme) private var theme
    @Environment(\.dismiss) private var dismiss
    let unit: LabUnit

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            HStack {
                VStack(alignment: .leading, spacing: Space.half) {
                    Text("\(unit.name): its file").font(.bench(TypeScale.lg, .medium))
                    Text(unit.path) // ui-lint: allow path "Show its file" is the one place a path may show, behind a tap (R2)
                        .font(BenchFont.mono(TypeScale.xs)).foregroundStyle(theme.colors.muted)
                }
                Spacer()
                Button("Done") { dismiss() }.buttonStyle(TonalButton(height: 28)).keyboardShortcut(.cancelAction)
            }
            ScrollView {
                Text(unit.manifest ?? unit.declared?.pretty ?? "") // ui-lint: allow manifest the file itself, behind "Show its file" (R2)
                    .font(BenchFont.mono(TypeScale.xs))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(Space.md)
            }
            .background(theme.colors.wellBg, in: RoundedRectangle(cornerRadius: theme.radiusSm))
        }
        .padding(Space.lg)
        .frame(width: LabSize.reading, height: LabSize.reading * 0.7)
    }
}

// MARK: - Notes

struct UnitRunbookSection: View {
    @Environment(\.theme) private var theme
    let lab: LabStore
    let unit: LabUnit
    @State private var runbook: LabRunbook?
    @State private var error: String?
    @State private var whole = false

    /// How much of a runbook is drawn as Markdown. A runbook past this is a report, and
    /// drawing all of it as rich text stalls the window; the rest is one click away as plain text.
    private static let richLimit = 12_000

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            HStack(alignment: .firstTextBaseline) {
                SectionLabel(title: "Notes")
                if let r = runbook, r.found {
                    Text(r.modifiedAt.map { "Changed \(ago($0))" } ?? "")
                        .font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.muted)
                }
            }
            if let error {
                LabNotice(text: error, retry: { Task { await load() } })
            } else if let r = runbook {
                if r.found {
                    let (head, rest) = Self.split(r.text)
                    VStack(alignment: .leading, spacing: Space.md) {
                        BenchMarkdown(text: head)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        if !rest.isEmpty {
                            if whole {
                                Text(rest)
                                    .font(BenchFont.mono(TypeScale.xs))
                                    .foregroundStyle(theme.colors.text)
                                    .textSelection(.enabled)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                            } else {
                                Button("Show the rest (\(rest.split(separator: "\n").count) more lines, as plain text)") { whole = true }
                                    .buttonStyle(TonalButton(height: 28))
                            }
                        }
                    }
                    .padding(Space.lg)
                    .labCard(padding: 0)
                    if r.truncated {
                        Text("The notes are longer than Bench shows here; the rest is in the file.")
                            .font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.muted)
                    }
                } else {
                    empty(r)
                }
            } else {
                Text("Reading…").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
            }
        }
        .task(id: unit.ref) { await load() }
    }

    /// The first part of a runbook, cut at a line, and what is left.
    static func split(_ text: String) -> (String, String) {
        guard text.count > richLimit else { return (text, "") }
        let cut = text.index(text.startIndex, offsetBy: richLimit)
        let at = text[..<cut].lastIndex(of: "\n") ?? cut
        return (String(text[..<at]), String(text[at...]).trimmingCharacters(in: .newlines))
    }

    private func empty(_ r: LabRunbook) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(r.path.isEmpty ? "No notes yet" : "The notes file is missing")
                .font(.bench(TypeScale.md, .medium))
            Text(r.error ?? (r.path.isEmpty
                 ? "It writes them the first time it fixes something. Notes say what to do when a check fails."
                 : "Its file names notes that are not in the code yet."))
                .font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
        }
        .padding(Space.lg)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(theme.colors.surface1, in: RoundedRectangle(cornerRadius: theme.radius))
        .overlay(RoundedRectangle(cornerRadius: theme.radius).strokeBorder(theme.colors.fill(0.08), style: StrokeStyle(lineWidth: 1, dash: [4, 3])))
    }

    private func load() async {
        do {
            runbook = try await lab.api.unitRunbook(unit.ref)
            error = nil
        } catch {
            guard let shown = error.shown else { return }
            self.error = shown
        }
    }
}

