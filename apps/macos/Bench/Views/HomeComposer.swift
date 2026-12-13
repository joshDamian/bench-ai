import AppKit
import SwiftUI
import UniformTypeIdentifiers

// The composer (Design-brief.md, "The composer"): one box that grows with the text. Files sit
// above the text as chips (from +, a drop, or ⌘V of a picture); "/" opens the command list,
// filtered as you type, ↑↓ and ↵; the model menu groups models by provider and keeps a
// provider that is not ready listed with why and its fix. Set to a System, its name is a chip
// at the top. When the default cannot run, the chip shows the model that will, and one line
// under the box says why; when nothing can run, Start is off and the words stay.

/// Where a session will run, and what to say about it.
struct StartChoice: Equatable {
    /// The provider to name when starting, or nil to leave it to the server's default.
    var providerId: String?
    /// The model to name, or nil for the provider's own default.
    var modelId: String?
    /// What the chip shows: "Opus 5.5", "DeepSeek default".
    var label: String
    /// A line under the box when the choice is not the plain default.
    var note: String?
    /// Why Start cannot run at all.
    var blocked: String?
    /// Whether the chip names a fallback, drawn in the accent colour.
    var fallback: Bool { note != nil }
}

/// The rule, in one place: what the person picked if it is ready; else the default when it
/// is ready; else the first ready provider in Settings' order, saying why.
func startChoice(providers: [ProviderInfo], defaults: Defaults, picked: (provider: String, model: String?)?) -> StartChoice {
    func ready(_ p: ProviderInfo) -> Bool { p.enabled && p.ready != false }
    func state(_ p: ProviderInfo) -> String { lowerFirst(providerState(p)) }
    func modelLabel(_ p: ProviderInfo, _ id: String?) -> String {
        if let id, let m = p.models.first(where: { $0.id == id }) { return m.label }
        return "\(p.name) default"
    }

    if let picked, let p = providers.first(where: { $0.id == picked.provider }) {
        if ready(p) {
            return StartChoice(providerId: p.id, modelId: picked.model, label: modelLabel(p, picked.model))
        }
        // Chosen by the person: never swapped behind their back.
        return StartChoice(providerId: p.id, modelId: picked.model, label: modelLabel(p, picked.model),
                           blocked: "\(p.name) is \(state(p) == "not ready" ? "not ready" : state(p)). Pick another model, or set it up in Settings. Your words stay here.")
    }
    let def = providers.first { $0.id == defaults.providerId }
    if let def, ready(def) {
        // Left to the server, so a change of default in Settings applies at once.
        return StartChoice(providerId: nil, modelId: nil, label: modelLabel(def, defaults.modelId))
    }
    if let next = providers.first(where: ready) {
        let name = def?.name ?? "The default model"
        let why = def.map(state) ?? "not set up"
        return StartChoice(providerId: next.id, modelId: nil, label: modelLabel(next, nil),
                           note: "\(name) is \(why) on this server, so this runs on \(next.name).")
    }
    return StartChoice(providerId: nil, modelId: nil, label: "No model",
                       blocked: "No model is ready. Sign in or add a key in Settings, then press Start. Your words stay here.")
}

/// Why a provider cannot run, in plain words. The server's own reason is a command line
/// for an operator ("run claude, then /login"); the screen never shows it (R2).
func providerState(_ p: ProviderInfo) -> String {
    if !p.enabled { return "Turned off" }
    if p.ready != false { return "Ready" }
    let r = (p.reason ?? "").lowercased()
    if r.contains("log") || r.contains("sign") || r.contains("auth") { return "Not signed in" }
    if r.contains("key") || r.contains("token") { return "No key yet" }
    return "Not ready"
}

/// The model menu, as data: each enabled provider with its models, or why it cannot run.
struct ModelMenuGroup: Identifiable, Hashable {
    var id: String
    var title: String
    var ready: Bool
    var models: [ModelInfo]
    /// Plain words when it cannot run; the fix is always "Set up in Settings".
    var why: String?
}

func modelMenu(providers: [ProviderInfo], defaults: Defaults) -> [ModelMenuGroup] {
    providers.filter(\.enabled).map { p in
        let ready = p.ready != false
        let isDefault = p.id == defaults.providerId
        let name = isDefault ? "\(p.name) · Default" : p.name
        return ModelMenuGroup(id: p.id, title: name, ready: ready,
                              models: ready ? p.models.filter(\.enabled) : [], why: ready ? nil : providerState(p))
    }
}

/// A file waiting to go with the first message.
struct HomeAttachment: Identifiable, Hashable {
    let url: URL
    var id: URL { url }
    var name: String { url.lastPathComponent }
    var size: String {
        let n = (try? url.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
        return n > 0 ? ByteCountFormatter.string(fromByteCount: Int64(n), countStyle: .file) : ""
    }
    var isImage: Bool { UTType(filenameExtension: url.pathExtension)?.conforms(to: .image) == true }
}

// MARK: - Commands

/// One of the "/" commands on Home and a System page.
struct ComposerCommand: Identifiable, Hashable {
    var id: String
    var name: String
    var says: String
    /// What the list shows after the words, in the text colour: the problem /fix names.
    var emphasis: String?
    var keys: String?
    /// Whether choosing it asks for one thing from a list next.
    var picks: Bool
}

/// The commands, with /fix naming what fails (Design-brief.md, "Commands on Home").
func composerCommands(units: [LabUnit], projects: [String], now: Date) -> [ComposerCommand] {
    let failing = units.filter { $0.kind == "system" && autoHealth($0) == .failing }
    let fixWhat: String? = failing.first.map { u in
        let p = problemOf(u, now: now)
        return p.map { "\(u.name): \(lowerFirst($0.headline))" } ?? u.name
    }
    return [
        ComposerCommand(id: "ask", name: "/ask", says: "Talk to one of your automations", picks: true),
        ComposerCommand(id: "fix", name: "/fix", says: fixWhat == nil ? "Fix something. Nothing is failing now" : "Fix something:", emphasis: fixWhat, picks: false),
        ComposerCommand(id: "new", name: "/new", says: "Set up something that runs on its own", picks: false),
        ComposerCommand(id: "code", name: "/code", says: projects.count == 1 ? "Change code in \(projects[0]), on its own branch" : "Change code, on its own branch", picks: projects.count != 1),
        ComposerCommand(id: "pause", name: "/pause", says: "Pause or resume checks", picks: true),
        ComposerCommand(id: "open", name: "/open", says: "Open an app", keys: "⌘O", picks: true),
        ComposerCommand(id: "search", name: "/search", says: "Find anything", keys: "⌘K", picks: false),
    ]
}

/// The list "/" shows for what is typed: commands, or the things a command picks from.
enum CommandList: Equatable {
    case commands([ComposerCommand])
    case pick(command: String, items: [PickItem])
}

struct PickItem: Identifiable, Hashable {
    var id: String
    var title: String
    var sub: String
    var glyph: SpecGlyph
}

/// What the "/" list holds for the text typed: nil when the text is not a command.
func commandList(_ text: String, units: [LabUnit], projects: [(id: String, name: String)], now: Date) -> CommandList? {
    guard text.hasPrefix("/"), !text.contains("\n") else { return nil }
    let body = text.dropFirst()
    let all = composerCommands(units: units, projects: projects.map(\.name), now: now)
    if let space = body.firstIndex(of: " ") {
        let word = String(body[..<space]).lowercased()
        let q = body[body.index(after: space)...].trimmingCharacters(in: .whitespaces).lowercased()
        func match(_ s: String) -> Bool { q.isEmpty || s.lowercased().contains(q) }
        let live = units.filter { !$0.isArchived }
        switch word {
        case "ask":
            return .pick(command: "ask", items: live.filter { $0.kind == "system" && match($0.name) }.map {
                PickItem(id: $0.ref, title: $0.name, sub: $0.purpose, glyph: HomeSpec.glyph(autoHealth($0))) })
        case "pause":
            return .pick(command: "pause", items: live.filter { $0.kind == "system" && !$0.isDraft && match($0.name) }.map {
                PickItem(id: $0.ref, title: $0.name, sub: $0.isPaused ? "Paused. Choose it to resume" : "Checked now. Choose it to pause", glyph: HomeSpec.glyph(autoHealth($0))) })
        case "open":
            return .pick(command: "open", items: live.filter { $0.isApp && match($0.name) }.map {
                PickItem(id: $0.ref, title: $0.name, sub: $0.purpose, glyph: .app) })
        case "code":
            return .pick(command: "code", items: projects.filter { match($0.name) }.map {
                PickItem(id: $0.id, title: $0.name, sub: "Change its code on its own branch", glyph: .code) })
        default:
            return nil
        }
    }
    let q = body.lowercased()
    let shown = all.filter { q.isEmpty || $0.id.hasPrefix(q) }
    return shown.isEmpty ? nil : .commands(shown)
}

// MARK: - The composer

/// Set while a composer's model menu is open: the page holding it stops scrolling, so the wheel
/// over the menu moves the menu's own list and never the page behind it.
struct ComposerMenuOpen: PreferenceKey {
    static let defaultValue = false
    static func reduce(value: inout Bool, nextValue: () -> Bool) { value = value || nextValue() }
}

extension View {
    /// The page's scroll, held still while a composer's model menu inside it is open.
    func holdsStillUnderMenus() -> some View { modifier(HoldStill()) }
}

private struct HoldStill: ViewModifier {
    @State private var menu = false
    func body(content: Content) -> some View {
        content
            .scrollDisabled(menu)
            .onPreferenceChange(ComposerMenuOpen.self) { menu = $0 }
    }
}

/// What the composer asks its page to do.
enum ComposerAction {
    case open(String)
    case search
    case pause(String)
}

struct LabComposer: View {
    @Environment(\.theme) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduce
    @Environment(AppModel.self) private var model
    let store: BenchStore
    let lab: LabStore
    @Binding var target: ComposerTarget
    /// The target this page sets: removing the chip goes back to it (a System page's own).
    var home: ComposerTarget = .home
    let placeholder: String
    @Binding var text: String
    @Binding var files: [HomeAttachment]
    var focus: FocusState<Bool>.Binding
    /// Debug builds: the model menu open for a picture.
    var menuOpen = false
    /// The layout check's id for Start, when Start is the page's primary action.
    var startCheck: String? = nil
    /// The composer's own layout id, which Start is drawn inside.
    var startCheckPartOf: String? = nil
    let onAction: (ComposerAction) -> Void

    @State private var picked: (provider: String, model: String?)?
    @State private var importing = false
    @State private var busy: String?
    @State private var failed: String?
    @State private var choosing = false
    @State private var highlight = 0
    @State private var dismissedFor: String?
    @State private var pasteMonitor: Any?
    /// Set when Start was pressed: the model line then shows even at rest.
    @State private var pressed = false
    /// Set when the person clicks into the box. The window gives the first field focus on its
    /// own when a page opens; that is still "at rest", so focus alone does not show the line.
    @State private var engaged = false

    /// Set to a System other than the page's own: "Ask Meme hunter…".
    private var shownPlaceholder: String {
        if target != home, case .unit(_, let name, _) = target { return "Ask \(name)…" }
        return placeholder
    }

    private var choice: StartChoice { startChoice(providers: store.providers, defaults: store.defaults, picked: picked) }
    private var projects: [(id: String, name: String)] { store.projects.map { ($0.id, $0.name) } }
    private var list: CommandList? {
        guard dismissedFor != text else { return nil }
        return commandList(text, units: lab.units, projects: projects, now: Date())
    }

    var body: some View {
        let c = choice
        VStack(alignment: .leading, spacing: Space.sm) {
            box(c)
            // At rest the chip carries it; the line shows once the person writes or presses Start.
            if let line = failed ?? c.blocked ?? c.note, failed != nil || (focus.wrappedValue && engaged) || !text.isEmpty || pressed {
                let bad = failed != nil || c.blocked != nil
                HStack(alignment: .firstTextBaseline, spacing: Space.xs + Space.half) {
                    Image(systemName: bad ? "exclamationmark.triangle" : "info.circle").font(.bench(TypeScale.xs))
                    Text(line).font(.bench(TypeScale.sm)).fixedSize(horizontal: false, vertical: true)
                }
                .foregroundStyle(bad ? theme.colors.bad : theme.colors.muted)
                .padding(.leading, Space.xs)
            }
        }
        .background(GeometryReader { g in Color.clear.onAppear { boxHeight = g.size.height }.onChange(of: g.size.height) { _, h in boxHeight = h } })
        .overlay(alignment: .topLeading) {
            if let list { commandPanel(list).offset(y: boxOffset) }
        }
        .overlay(alignment: .topTrailing) {
            if choosing || menuOpen { modelPanel.offset(y: boxOffset) }
        }
        .zIndex(1)
        .fileImporter(isPresented: $importing, allowedContentTypes: [.item], allowsMultipleSelection: true) { r in
            if case .success(let urls) = r { add(urls) }
        }
        .onAppear { takeDraft(); watchPaste() }
        .onDisappear { if let m = pasteMonitor { NSEvent.removeMonitor(m) }; pasteMonitor = nil }
        .onChange(of: model.homeDraft) { _, _ in takeDraft() }
        .onChange(of: model.homeFiles) { _, _ in takeDraft() }
        .onChange(of: model.homeStartRequest) { _, _ in start() }
        .onChange(of: text) { _, _ in highlight = 0 }
        .onChange(of: focus.wrappedValue) { _, on in if !on { engaged = false } }
    }

    /// The panels open under the box: the box sits near the top of every page.
    private var boxOffset: CGFloat { boxHeight + Space.sm }
    @State private var boxHeight: CGFloat = 0

    // MARK: the box

    private func box(_ c: StartChoice) -> some View {
        let shape = RoundedRectangle(cornerRadius: theme.radius, style: .continuous)
        let on = focus.wrappedValue || model.homeDropCount > 0
        return VStack(alignment: .leading, spacing: Space.md) {
            if case .unit(_, let name, let health) = target { targetChip(name: name, glyph: HomeSpec.glyph(health)) }
            if case .code(_, let name) = target { targetChip(name: name, glyph: .code) }
            if !files.isEmpty { fileChips }
            TextField("", text: $text, prompt: Text(shownPlaceholder).foregroundStyle(theme.colors.muted), axis: .vertical)
                .textFieldStyle(.plain)
                .font(.bench(TypeScale.lg))
                .lineLimit(LabSize.composerLines...LabSize.composerMaxLines)
                .focused(focus)
                .onKeyPress(.upArrow) { move(-1) }
                .onKeyPress(.downArrow) { move(1) }
                .onKeyPress(.escape) {
                    if list != nil { dismissedFor = text; return .handled }
                    if choosing { choosing = false; return .handled }
                    return .ignored
                }
                .onKeyPress(.return, phases: .down) { press in
                    if press.modifiers.contains(.command) { start(); return .handled }
                    if list != nil { chooseHighlighted(); return .handled }
                    return .ignored
                }
                .onKeyPress(.tab) {
                    guard list != nil else { return .ignored }
                    chooseHighlighted()
                    return .handled
                }
                .accessibilityLabel(placeholder)
            HStack(spacing: Space.sm) {
                Button { importing = true } label: {
                    Image(systemName: "plus").font(.bench(TypeScale.lg, .regular))
                        .foregroundStyle(theme.colors.text)
                        .frame(width: LabSize.chip, height: LabSize.chip).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .hoverFill(radius: theme.radiusSm)
                .padding(.leading, -Space.xs)
                .help("Attach files, or drop them here")
                .accessibilityLabel("Attach files")
                Button { if text.isEmpty { text = "/" }; focus.wrappedValue = true } label: {
                    HStack(spacing: Space.xs + Space.half) {
                        Text("/").font(.benchMono(TypeScale.xs, .medium))
                            .frame(width: LabSize.chip - Space.sm, height: LabSize.chip - Space.sm)
                            .background(theme.colors.fill(0.08), in: Capsule())
                        Text("for commands").font(.bench(TypeScale.sm))
                    }
                    .foregroundStyle(theme.colors.muted)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help("Commands: /ask, /fix, /new, /code, /pause, /open, /search")
                Spacer(minLength: Space.sm)
                modelChip(c)
                Button { start() } label: {
                    HStack(spacing: Space.xs + Space.half) {
                        Text(busy ?? "Start")
                        Text("⌘↵").font(.bench(TypeScale.xs)).opacity(0.62)
                    }
                }
                .buttonStyle(PrimaryButton(height: LabSize.control))
                .disabled(!canStart(c))
                .keyboardShortcut(.return, modifiers: .command)
                .uiCheck(startCheck ?? "composer.start", text: "Start", partOf: startCheck == nil ? nil : startCheckPartOf)
            }
        }
        .padding(.horizontal, Space.lg + Space.xs)
        .padding(.top, Space.lg + Space.xs)
        .padding(.bottom, Space.md)
        .background(theme.colors.surface1, in: shape)
        .overlay(shape.strokeBorder(on ? theme.colors.accent.opacity(0.82) : theme.colors.fill(0.12),
                                    lineWidth: on ? LabSize.ring - 0.5 : LabSize.hairline))
        .shadow(color: .black.opacity(theme.dark ? 0 : 0.1), radius: LabSize.shadowLift, y: LabSize.shadowYLift)
        .animation(labMotion(Motion.fast, reduce: reduce), value: on)
        .contentShape(shape)
        // A click anywhere in the box, the field included, is the person's own focus.
        .simultaneousGesture(TapGesture().onEnded { engaged = true; focus.wrappedValue = true })
        .onDrop(of: [.fileURL], isTargeted: nil) { providers in
            for p in providers { _ = p.loadObject(ofClass: URL.self) { url, _ in if let url { Task { @MainActor in add([url]) } } } }
            return true
        }
    }

    private func targetChip(name: String, glyph: SpecGlyph) -> some View {
        HStack(spacing: Space.xs + Space.half) {
            LabGlyph(glyph: glyph, size: LabSize.glyphSmall - Space.half)
            Text(name).font(.bench(TypeScale.sm, .medium))
            Button { target = home == target ? .home : home } label: {
                Image(systemName: "xmark").font(.bench(TypeScale.xs, .medium))
                    .frame(width: LabSize.glyph, height: LabSize.glyph).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(home == target ? "Ask Bench about anything instead" : "Back to \(name)")
            .accessibilityLabel("Remove \(name)")
        }
        .foregroundStyle(theme.colors.accent)
        .padding(.leading, Space.sm)
        .padding(.trailing, Space.xs + Space.half)
        .frame(height: LabSize.chip)
        .background(theme.colors.accent.opacity(0.1), in: Capsule())
    }

    private var fileChips: some View {
        WrapLayout(spacing: Space.sm, lineSpacing: Space.sm) {
            ForEach(files) { f in
                HStack(spacing: Space.sm) {
                    Group {
                        if f.isImage, let img = NSImage(contentsOf: f.url) {
                            Image(nsImage: img).resizable().scaledToFill()
                        } else {
                            Text(f.url.pathExtension.uppercased().prefix(4))
                                .font(.bench(TypeScale.xs, .medium)).foregroundStyle(theme.colors.muted)
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                                .background(theme.colors.surface1)
                        }
                    }
                    .frame(width: LabSize.chip - Space.xs, height: LabSize.chip - Space.xs)
                    .clipShape(Capsule())
                    .overlay(Capsule().strokeBorder(theme.colors.fill(0.08)))
                    Text(f.name).font(.bench(TypeScale.sm, .medium)).lineLimit(1).truncationMode(.middle)
                    if !f.size.isEmpty { Text(f.size).font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.muted).fixedSize() }
                    Button { files.removeAll { $0 == f } } label: {
                        Image(systemName: "xmark").font(.bench(TypeScale.xs, .medium))
                            .frame(width: LabSize.glyph, height: LabSize.glyph).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(theme.colors.muted)
                    .accessibilityLabel("Remove \(f.name)")
                }
                .foregroundStyle(theme.colors.text)
                .padding(.leading, Space.xs + Space.half)
                .padding(.trailing, Space.sm)
                .frame(height: LabSize.controlLarge)
                .frame(maxWidth: LabSize.search)
                .background(theme.colors.fill(0.06), in: Capsule())
            }
        }
    }

    // MARK: the model chip and menu

    private func modelChip(_ c: StartChoice) -> some View {
        let blocked = c.blocked != nil
        let tint = blocked ? theme.colors.warn : c.fallback ? theme.colors.accent : theme.colors.text
        return Button { choosing.toggle() } label: {
            HStack(spacing: Space.xs) {
                if blocked { Image(systemName: "exclamationmark.triangle.fill").font(.bench(TypeScale.xs)) }
                Text(c.label).lineLimit(1)
                Image(systemName: "chevron.down").font(.bench(TypeScale.xs, .medium))
            }
            .font(.bench(TypeScale.sm, .medium))
            .foregroundStyle(tint)
            .padding(.horizontal, Space.md - Space.xs + Space.half)
            .frame(height: LabSize.control)
            .background(blocked ? theme.colors.warn.opacity(0.12) : c.fallback ? theme.colors.accent.opacity(0.1) : theme.colors.fill(0.06), in: Capsule())
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(c.blocked ?? c.note ?? "The model this starts on")
        .accessibilityLabel(blocked ? "Model: no model is ready" : "Model: \(c.label)")
    }

    /// The model menu: its own scrolling list, no taller than `LabSize.modelMenuHeight`, opened
    /// on the chosen model. While it is open the page behind it does not scroll (ComposerMenuOpen).
    private var modelPanel: some View {
        ScrollViewReader { proxy in
            ScrollView {
                modelList.padding(.vertical, Space.xs)
            }
            .scrollDisabled(false)
            .scrollBounceBehavior(.basedOnSize)
            .frame(maxHeight: LabSize.modelMenuHeight)
            .fixedSize(horizontal: false, vertical: true)
            // Rows scrolled past the edges fade out rather than being sliced, as in a session's menu.
            .mask(VStack(spacing: 0) {
                LinearGradient(colors: [.clear, .black], startPoint: .top, endPoint: .bottom).frame(height: LabSize.menuFade)
                Color.black
                LinearGradient(colors: [.black, .clear], startPoint: .top, endPoint: .bottom).frame(height: LabSize.menuFade)
            })
            .onAppear { if let id = chosenRow { proxy.scrollTo(id, anchor: .center) } }
        }
        .padding(Space.sm - Space.half)
        .frame(width: LabSize.modelMenu)
        .background(theme.colors.surface1, in: RoundedRectangle(cornerRadius: theme.radius, style: .continuous)) // ui-lint: allow button-shape the model menu is a card of rows, not a control
        .overlay(RoundedRectangle(cornerRadius: theme.radius, style: .continuous).strokeBorder(theme.colors.fill(0.12))) // ui-lint: allow button-shape the model menu is a card of rows, not a control
        .shadow(color: .black.opacity(theme.dark ? 0.4 : 0.14), radius: LabSize.shadowLift + Space.sm, y: LabSize.shadowYLift + Space.xs)
        .transition(.opacity)
        .preference(key: ComposerMenuOpen.self, value: true)
    }

    /// The row id of the model the chip names, to open the menu on it.
    private var chosenRow: String? {
        let c = choice
        if let p = picked { return "\(p.provider)/\(p.model ?? "")" }
        if let pid = c.providerId { return "\(pid)/\(c.modelId ?? store.providers.first { $0.id == pid }?.models.first?.id ?? "")" }
        guard let d = store.defaults.providerId, let m = store.defaults.modelId else { return nil }
        return "\(d)/\(m)"
    }

    private var modelList: some View {
        let c = choice
        return VStack(alignment: .leading, spacing: Space.half) {
            ForEach(store.providers.filter(\.enabled)) { p in
                let ready = p.ready != false
                let isDefault = p.id == store.defaults.providerId
                Text(isDefault ? "\(p.name) · Default" : p.name)
                    .font(.bench(TypeScale.xs, .medium)).foregroundStyle(theme.colors.muted)
                    .padding(.horizontal, Space.md).padding(.top, Space.sm).padding(.bottom, Space.half)
                if ready {
                    ForEach(p.models.filter(\.enabled)) { m in
                        let on = (picked?.provider == p.id && picked?.model == m.id)
                            || (picked == nil && c.providerId == nil && isDefault && (store.defaults.modelId == m.id))
                            || (picked == nil && c.providerId == p.id && c.modelId == nil && m.id == p.models.first?.id)
                        modelRow(m.label, on: on) {
                            picked = isDefault && m.id == store.defaults.modelId ? nil : (provider: p.id, model: m.id)
                            choosing = false
                        }
                        .id("\(p.id)/\(m.id)")
                    }
                    if p.models.filter(\.enabled).isEmpty {
                        modelRow("\(p.name) default", on: picked?.provider == p.id) { picked = (provider: p.id, model: nil); choosing = false }
                    }
                } else {
                    HStack(spacing: Space.sm) {
                        Text(providerState(p)).font(.bench(TypeScale.sm))
                            .foregroundStyle(theme.colors.muted).lineLimit(2).fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: Space.sm)
                        SettingsLink { Text("Set up in Settings") }
                            .buttonStyle(.plain)
                            .font(.bench(TypeScale.sm, .medium))
                            .foregroundStyle(theme.colors.accent)
                    }
                    .padding(.horizontal, Space.md)
                    .padding(.vertical, Space.xs)
                    .frame(minHeight: LabSize.controlLarge)
                }
            }
            if store.providers.filter(\.enabled).isEmpty {
                Text("No model is set up. Add one in Settings.").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).padding(Space.md)
            }
        }
    }

    private func modelRow(_ title: String, on: Bool, _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack {
                Text(title).font(.bench(TypeScale.md, .medium)).foregroundStyle(theme.colors.text)
                Spacer()
                if on { Image(systemName: "checkmark").font(.bench(TypeScale.sm, .medium)).foregroundStyle(theme.colors.accent) }
            }
            .padding(.horizontal, Space.md)
            .frame(height: LabSize.controlLarge + Space.xs)
            .background(on ? theme.colors.accent.opacity(0.1) : .clear, in: Capsule())
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .hoverFill(radius: theme.radiusSm)
    }

    // MARK: the command list

    private func commandPanel(_ l: CommandList) -> some View {
        VStack(alignment: .leading, spacing: Space.half) {
            switch l {
            case .commands(let cs):
                ForEach(Array(cs.enumerated()), id: \.element.id) { i, cmd in
                    commandRow(i: i, name: cmd.name, says: cmd.says, emphasis: cmd.emphasis, keys: cmd.keys) { choose(cmd) }
                }
            case .pick(let command, let items):
                Text(pickTitle(command)).font(.bench(TypeScale.xs, .medium)).foregroundStyle(theme.colors.muted)
                    .padding(.horizontal, Space.md).padding(.top, Space.sm).padding(.bottom, Space.half)
                if items.isEmpty {
                    Text("Nothing matches.").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).padding(Space.md)
                }
                ForEach(Array(items.prefix(8).enumerated()), id: \.element.id) { i, item in
                    pickRow(i: i, item: item) { pick(command, item) }
                }
            }
        }
        .padding(Space.sm - Space.half)
        .frame(width: LabSize.menu, alignment: .leading)
        .background(theme.colors.surface1, in: RoundedRectangle(cornerRadius: theme.radius, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: theme.radius, style: .continuous).strokeBorder(theme.colors.fill(0.12)))
        .shadow(color: .black.opacity(theme.dark ? 0.4 : 0.14), radius: LabSize.shadowLift + Space.sm, y: LabSize.shadowYLift + Space.xs)
    }

    private func pickTitle(_ command: String) -> String {
        switch command {
        case "ask": "Which automation?"
        case "pause": "Pause or resume which one?"
        case "open": "Open which app?"
        default: "Change code where?"
        }
    }

    private func commandRow(i: Int, name: String, says: String, emphasis: String?, keys: String?, _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(alignment: .firstTextBaseline, spacing: Space.md) {
                Text(name).font(.benchMono(TypeScale.sm, .medium)).foregroundStyle(theme.colors.text)
                    .frame(width: LabSize.chip * 2.6, alignment: .leading)
                (Text(says + (emphasis == nil ? "" : " ")).foregroundStyle(theme.colors.muted)
                 + Text(emphasis ?? "").foregroundStyle(theme.colors.text))
                    .font(.bench(TypeScale.sm))
                    .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: Space.sm)
                if let keys { Text(keys).font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.muted) }
                else if i == highlight { Text("↵").font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.muted) }
            }
            .padding(.horizontal, Space.md)
            .padding(.vertical, Space.sm + Space.half)
            .background(i == highlight ? theme.colors.accent.opacity(0.1) : .clear, in: Capsule())
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { if $0 { highlight = i } }
    }

    private func pickRow(i: Int, item: PickItem, _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: Space.md) {
                LabGlyph(glyph: item.glyph, size: LabSize.glyphSmall)
                VStack(alignment: .leading, spacing: Space.half) {
                    Text(item.title).font(.bench(TypeScale.md, .medium)).foregroundStyle(theme.colors.text)
                    if !item.sub.isEmpty { Text(item.sub).font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.muted).lineLimit(1) }
                }
                Spacer(minLength: Space.sm)
                if i == highlight { Text("↵").font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.muted) }
            }
            .padding(.horizontal, Space.md)
            .padding(.vertical, Space.sm)
            .background(i == highlight ? theme.colors.accent.opacity(0.1) : .clear, in: Capsule())
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { if $0 { highlight = i } }
    }

    private func move(_ d: Int) -> KeyPress.Result {
        guard let l = list else { return .ignored }
        let n: Int
        switch l {
        case .commands(let c): n = c.count
        case .pick(_, let items): n = min(items.count, 8)
        }
        guard n > 0 else { return .handled }
        highlight = (highlight + d + n) % n
        return .handled
    }

    private func chooseHighlighted() {
        switch list {
        case .commands(let c) where c.indices.contains(highlight): choose(c[highlight])
        case .pick(let command, let items) where items.indices.contains(highlight): pick(command, items[highlight])
        default: break
        }
    }

    private func choose(_ c: ComposerCommand) {
        highlight = 0
        switch c.id {
        case "fix":
            if let u = lab.units.first(where: { $0.kind == "system" && autoHealth($0) == .failing }) {
                target = .unit(ref: u.ref, name: u.name, health: .failing)
                text = problemOf(u, now: Date())?.fix ?? "Find out what is wrong with \(u.name) and fix it."
            } else {
                text = "Find what needs fixing and fix it."
            }
        case "new":
            target = .home
            text = "Set up something that runs on its own: "
        case "code" where projects.count == 1:
            target = .code(projectId: projects[0].id, name: projects[0].name)
            text = ""
        case "search":
            text = ""
            onAction(.search)
        default:
            text = "\(c.name) "
        }
        focus.wrappedValue = true
    }

    private func pick(_ command: String, _ item: PickItem) {
        highlight = 0
        text = ""
        switch command {
        case "ask":
            if let u = lab.find(item.id) { target = .unit(ref: u.ref, name: u.name, health: autoHealth(u)) }
        case "code":
            target = .code(projectId: item.id, name: item.title)
        case "open":
            onAction(.open("app:\(item.id)"))
        case "pause":
            onAction(.pause(item.id))
        default: break
        }
        focus.wrappedValue = true
    }

    // MARK: files

    private func takeDraft() {
        guard let d = model.homeDraft else {
            if !model.homeFiles.isEmpty { add(model.homeFiles); model.homeFiles = [] }
            return
        }
        model.homeDraft = nil
        text = d
        add(model.homeFiles)
        model.homeFiles = []
    }

    private func add(_ urls: [URL]) {
        for u in urls where !files.contains(where: { $0.url == u }) { files.append(HomeAttachment(url: u)) }
    }

    /// ⌘V of a picture while the box has the focus attaches it; text pastes as text.
    private func watchPaste() {
        guard pasteMonitor == nil else { return }
        pasteMonitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { e in
            guard e.modifierFlags.intersection(.deviceIndependentFlagsMask) == .command,
                  e.charactersIgnoringModifiers == "v" else { return e }
            let urls = MainActor.assumeIsolated { focus.wrappedValue ? PastedImage.take(from: .general) : [] }
            guard !urls.isEmpty else { return e }
            MainActor.assumeIsolated { add(urls) }
            return nil
        }
    }

    private func canStart(_ c: StartChoice) -> Bool {
        busy == nil && c.blocked == nil && !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && list == nil
    }

    // MARK: Start

    /// Starts the conversation the box is set to, brings the files, and opens it. A System's
    /// conversation carries the person's words only; the server adds what the System knows.
    private func start() {
        let c = choice
        let said = text.trimmingCharacters(in: .whitespacesAndNewlines)
        pressed = true
        guard canStart(c) else { return }
        failed = nil
        busy = "Starting…"
        let title = titleFrom(said)
        let sending = files
        let to = target
        let context = labContext(units: lab.units)
        Task { @MainActor in
            defer { busy = nil }
            do {
                var id: String
                switch to {
                case .unit(let ref, _, _):
                    let s = try await store.api.createUnitSession(unit: ref, prompt: said, title: title, providerId: c.providerId, modelId: c.modelId)
                    store.apply(s)
                    id = s.id
                    if !sending.isEmpty { try await upload(sending, to: s.id, text: "") }
                case .code(let pid, _):
                    let s = try await store.api.createTask(project: pid, title: title, prompt: said, mode: .default)
                    store.apply(s)
                    id = s.task_id.map { "task:\($0)" } ?? s.id
                    if !sending.isEmpty { try await upload(sending, to: s.id, text: "") }
                case .home:
                    if sending.isEmpty {
                        let s = try await store.api.createSession(prompt: said, title: title, providerId: c.providerId, modelId: c.modelId, context: context)
                        store.apply(s)
                        id = s.id
                    } else {
                        let s = try await store.api.createSession(prompt: nil, title: title, providerId: c.providerId, modelId: c.modelId)
                        store.apply(s)
                        id = s.id
                        try await upload(sending, to: s.id, text: said, context: context)
                    }
                }
                text = ""
                files = []
                onAction(.open(id))
            } catch {
                failed = error.shown ?? "Bench could not start it. Your words are still here."
            }
        }
    }

    private func upload(_ sending: [HomeAttachment], to id: String, text: String, context: String? = nil) async throws {
        var refs: [UploadRef] = []
        for (i, f) in sending.enumerated() {
            busy = sending.count == 1 ? "Sending the file…" : "Sending files…"
            _ = i
            refs.append(try await store.api.upload(id, file: f.url) { _ in })
        }
        busy = "Starting…"
        try await store.api.send(id, text: text, uploads: refs, context: context)
    }
}
