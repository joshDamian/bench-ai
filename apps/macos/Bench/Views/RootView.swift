import CoreSpotlight
import SwiftUI

struct RootView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.theme) private var theme

    var body: some View {
        Group {
            if let store = model.store {
                MainView(store: store)
                    .onChange(of: store.unauthorized) { _, gone in
                        // A token the server no longer knows (revoked elsewhere) goes back to pairing.
                        if gone && !store.api.config.isLoopback { model.unpair() }
                    }
            } else {
                PairView()
            }
        }
        .background(theme.colors.bg)
    }
}

struct MainView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.theme) private var theme
    @Environment(\.openSettings) private var openSettings
    let store: BenchStore

    var body: some View {
        @Bindable var model = model
        // The lab shell (Design-brief.md): a top bar over one full-width page. No title bar;
        // the traffic lights sit in the top bar.
        VStack(spacing: 0) {
            LabTopBar()
            detail
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .background(theme.colors.bg)
        .collectsUIChecks()
        .ignoresSafeArea()
        .safeAreaInset(edge: .top, spacing: 0) {
            if !store.connected && store.dropped {
                Text(store.error ?? "Reconnecting…")
                    .font(.system(size: TypeScale.sm, weight: .medium))
                    .foregroundStyle(theme.colors.warn)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, Space.xs)
                    .background(theme.colors.warn.opacity(0.12))
            }
        }
        .sheet(isPresented: $model.showNewSession) {
            NewSessionSheet(store: store, project: model.newSessionProject) { id in model.selection = id }
                .environment(\.theme, theme)
        }
        .sheet(isPresented: $model.showAddProject) {
            AddProjectSheet(store: store) { id in model.selection = "project:\(id)" }
                .environment(\.theme, theme)
        }
        .sheet(isPresented: $model.showQuickOpen) {
            CommandPalette(store: store)
                .environment(\.theme, theme)
        }
        // The lab is read with the window, not with Home: every page names Systems, and the
        // crumb, the Inbox count and a Project's Ships need the list wherever the window opens.
        .task(id: store.api.config.baseURL) {
            guard let lab = model.lab else { return }
            await lab.load()
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(20))
                if Task.isCancelled { break }
                await lab.load(quiet: true)
            }
        }
        .onChange(of: model.settingsRequest) { _, _ in openSettings() }
        .onAppear {
            model.panel.hide()
            // Every window opens to Home: the lab, and what needs you (Design-brief.md).
            if model.selection == nil { model.selection = Place.lab.rawValue }
        }
        #if DEBUG
        // Debug builds only: `open "bench://go?to=unit:x"` moves the window, and
        // `open "bench://snapshot?file=/tmp/x.png"` saves a picture of it. Proof for UI
        // changes without asking for the screen-recording permission (verify-ui).
        .onOpenURL { url in DebugLinks.handle(url, model: model) }
        // The same links from BENCH_DEBUG_LINKS ("link | link | …", one every 4 seconds) when
        // the binary is started directly, for a Mac where `open` cannot reach this build.
        .task {
            guard model.primary, let list = ProcessInfo.processInfo.environment["BENCH_DEBUG_LINKS"] else { return }
            for s in list.split(separator: "|") {
                try? await Task.sleep(nanoseconds: 4_000_000_000)
                if let u = URL(string: s.trimmingCharacters(in: .whitespaces)) { DebugLinks.handle(u, model: model) }
            }
        }
        #endif
        // A session picked in Spotlight.
        .onContinueUserActivity(CSSearchableItemActionType) { a in
            if let id = a.userInfo?[CSSearchableItemActivityIdentifier] as? String { model.selection = id }
        }
    }

    @ViewBuilder private var detail: some View {
        if let id = model.selection, id == Place.lab.rawValue, let lab = model.lab {
            LabHomeView(store: store, lab: lab, onOpen: { model.goLab($0) })
                .id("place:lab")
        } else if let id = model.selection, id.hasPrefix("conversations:"), let lab = model.lab {
            ConversationsView(store: store, lab: lab, ref: String(id.dropFirst("conversations:".count)), onOpen: { model.goLab($0) })
                .id(id)
        } else if let id = model.selection, id.hasPrefix("unit:"), let lab = model.lab {
            LabUnitView(store: store, lab: lab, ref: String(id.dropFirst("unit:".count)),
                        onOpen: { model.goLab($0) }, onBack: { model.go(Place.lab.rawValue) })
                .id(id)
        } else if let id = model.selection, id.hasPrefix("app:"), let lab = model.lab {
            LabAppFrameView(lab: lab, ref: String(id.dropFirst("app:".count)),
                            onOpen: { model.goLab($0) }, onBack: { model.go(Place.lab.rawValue) })
                .id(id)
                // Home orders Apps by when this Mac last opened them.
                .onAppear { AppOpened.record(lab.find(String(id.dropFirst("app:".count)))?.id ?? String(id.dropFirst("app:".count))) }
        } else if model.selection == "archived", let lab = model.lab {
            ArchivedView(lab: lab)
        } else if let id = model.selection, id.hasPrefix("all:"), let lab = model.lab {
            HomeAllView(store: store, lab: lab, place: id, onOpen: { model.goLab($0) })
                .id(id)
        } else if model.selection == "projects", let lab = model.lab {
            AllProjectsView(store: store, lab: lab)
        } else if let id = model.selection, let place = Place(rawValue: id), place == .schedules {
            SchedulesView(store: store)
        } else if let id = model.selection, let place = Place(rawValue: id), place == .activity {
            ActivityView(store: store)
        } else if let id = model.selection, id.hasPrefix("research:") {
            ResearchView(store: store, sessionId: String(id.dropFirst("research:".count))).id(id)
        } else if let id = model.selection, let place = Place(rawValue: id) {
            PlaceView(store: store, place: place)
        } else if let id = model.selection, id.hasPrefix("project:") {
            let pid = String(id.dropFirst("project:".count))
            ProjectView(store: store, projectId: pid).id(pid)
        } else if let id = model.selection, let note = NoteRef(tab: id) {
            NoteView(store: store, ref: note).id(id)
        } else if let id = model.selection, id.hasPrefix("files:") {
            let pid = String(id.dropFirst("files:".count))
            FilesView(store: store, projectId: pid).id(pid)
        } else if let id = model.selection, id.hasPrefix("task:") {
            let tid = String(id.dropFirst("task:".count))
            TaskView(store: store, taskId: tid).id(tid)
        } else if let id = model.selection, let s = store.session(id) {
            if let t = s.task_id, store.task(t) != nil {
                TaskView(store: store, taskId: t, sessionId: id).id(t)
            } else {
                SessionView(store: store, sessionId: id).id(id)
            }
        } else {
            EmptyDetail(store: store)
        }
    }
}

/// First run, or nothing chosen: one thing to do next.
private struct EmptyDetail: View {
    @Environment(AppModel.self) private var model
    @Environment(\.theme) private var theme
    let store: BenchStore

    var body: some View {
        let empty = store.projects.isEmpty
        VStack(spacing: 18) {
            Text(empty ? "No sessions yet" : "Nothing open").font(.system(size: 20, weight: .semibold))
            Text(empty ? "Add a project from your server, then start a session in it. Or ask Bench something without a project."
                       : "Choose a session in the sidebar, or start a new one.")
                .font(.system(size: 13.5))
                .foregroundStyle(theme.colors.muted)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 380)
            HStack(spacing: 10) {
                if empty {
                    Button("Ask Bench") { model.newSession() }.buttonStyle(TonalButton(height: 34))
                    Button("Add Project…") { model.showAddProject = true }.buttonStyle(PrimaryButton(height: 34))
                } else {
                    Button("Add Project…") { model.showAddProject = true }.buttonStyle(TonalButton(height: 34))
                    Button("New Session") { model.newSession() }.buttonStyle(PrimaryButton(height: 34))
                }
            }
            .padding(.top, 6)
            Text("⌘N new session · ⌘K go anywhere").font(.system(size: 12)).foregroundStyle(theme.colors.muted).padding(.top, Space.sm)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(theme.colors.bg)
    }
}

/// Needs you, Running and All sessions.
struct PlaceView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.theme) private var theme
    let store: BenchStore
    let place: Place

    var body: some View {
        let live = store.sessions.filter { $0.archived_at == nil }.sorted { ($0.updated_at ?? "") > ($1.updated_at ?? "") }
        VStack(spacing: 0) {
        PaneHeader { HeaderTitle(title: place == .needs ? "Inbox" : place.title, sub: "") } trailing: { EmptyView() }
        ScrollView {
            VStack(alignment: .leading, spacing: Space.lg) {
                switch place {
                case .needs:
                    if store.approvals.isEmpty && (model.lab?.approvals.isEmpty ?? true) {
                        Text("Nothing needs you. Questions, plans, permission requests and what the lab's agents ask before they act show up here.")
                            .font(.system(size: 13)).foregroundStyle(theme.colors.muted)
                    }
                    if let lab = model.lab {
                        ForEach(lab.approvals) { a in GateApprovalRow(approval: a, lab: lab) }
                    }
                    ForEach(store.approvals) { a in
                        let s = store.session(a.session_id)
                        ApprovalCard(approval: a, cwd: s?.cwd ?? "",
                                     sessionTitle: [store.project(s?.project_id)?.name ?? "Ask Bench", s?.title, Format.ago(a.created_at)].compactMap { $0 }.joined(separator: " · "),
                                     inbox: true, openSession: { model.selection = a.session_id }, busy: false) { body in
                            Task { try? await store.answer(a, body) }
                        }
                    }
                case .running:
                    let running = live.filter { $0.status == "running" }
                    if running.isEmpty { Text("Nothing is running.").font(.system(size: 13)).foregroundStyle(theme.colors.muted) }
                    list(running)
                case .all:
                    list(live)
                case .schedules, .activity, .lab:
                    EmptyView()
                }
            }
            .frame(maxWidth: 760, alignment: .leading)
            .padding(.horizontal, 32)
            .padding(.vertical, Space.lg)
            .frame(maxWidth: .infinity)
        }
        }
        .background(theme.colors.bg)
        .navigationTitle(place.title)
    }

    private func list(_ sessions: [Session]) -> some View {
        Group2 {
            ForEach(Array(sessions.enumerated()), id: \.element.id) { i, s in
                Button { model.selection = s.id } label: {
                    HStack(spacing: Space.sm) {
                        MarkView(mark: Mark.of(s, store: store))
                        Text(s.title).font(.system(size: 13)).lineLimit(1)
                        Text(store.project(s.project_id)?.name ?? "Ask Bench").font(.system(size: 12)).foregroundStyle(theme.colors.muted).lineLimit(1)
                        Spacer(minLength: Space.sm)
                        Text(Describe.session(s, store: store)).font(.system(size: 12)).foregroundStyle(theme.colors.muted).fixedSize()
                    }
                    .padding(.horizontal, 12)
                    .frame(height: 38)
                    .overlay(alignment: .top) { if i > 0 { Rectangle().fill(theme.colors.fill(0.07)).frame(height: 1) } }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .contextMenu { SessionMenu(store: store, session: s) }
            }
        }
    }
}

extension View {
    /// The header draws its own title; the window keeps one for the Window menu.
    @ViewBuilder func hideToolbarTitle() -> some View {
        if #available(macOS 15.0, *) { toolbar(removing: .title) } else { self }
    }
}

/// One of the gate's questions in the Inbox: who wants to do what, why, and the answer.
struct GateApprovalRow: View {
    @Environment(AppModel.self) private var model
    @Environment(\.theme) private var theme
    let approval: LabApproval
    let lab: LabStore
    @State private var busy = false
    @State private var failed: String?

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(alignment: .firstTextBaseline) {
                Text(approval.sentence).font(.system(size: TypeScale.md, weight: .semibold))
                Spacer(minLength: Space.sm)
                Text(ago(approval.at)).font(.system(size: TypeScale.xs)).foregroundStyle(theme.colors.muted)
            }
            Text(failed ?? (approval.reason.isEmpty ? "Your rule asks you first." : approval.reason))
                .font(.system(size: TypeScale.sm))
                .foregroundStyle(failed == nil ? theme.colors.muted : theme.colors.bad)
            HStack(spacing: Space.sm) {
                Button("Approve") { answer(true) }.buttonStyle(PrimaryButton(height: 28)).disabled(busy)
                Button("Decline") { answer(false) }.buttonStyle(TonalButton(height: 28)).disabled(busy)
                Button("Always allow this") { answer(true, always: true) }
                    .buttonStyle(.plain).font(.system(size: TypeScale.xs)).foregroundStyle(theme.colors.muted).disabled(busy)
                Spacer()
                if let u = lab.find(approval.unitId) {
                    Button("Open \(u.name)") { model.selection = "unit:\(u.ref)" }
                        .buttonStyle(.plain).font(.system(size: TypeScale.xs)).foregroundStyle(theme.colors.accent)
                }
            }
        }
        .padding(Space.lg)
        .background(theme.colors.warn.opacity(0.08), in: RoundedRectangle(cornerRadius: theme.radius))
        .overlay(RoundedRectangle(cornerRadius: theme.radius).strokeBorder(theme.colors.warn.opacity(0.22)))
    }

    private func answer(_ allow: Bool, always: Bool = false) {
        busy = true
        failed = nil
        Task { @MainActor in
            defer { busy = false }
            do { try await lab.answer(approval, allow: allow, always: always) } catch { failed = error.shown }
        }
    }
}

#if DEBUG
@MainActor
enum DebugLinks {
    static func handle(_ url: URL, model: AppModel) {
        guard url.scheme == "bench" else { return }
        let q = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
        func item(_ n: String) -> String? { q.first { $0.name == n }?.value }
        switch url.host {
        case "go":
            model.fakeConversations = item("fake") == "1"
            model.debugModelMenu = false
            model.homeDropCount = 0
            if let sel = item("select") { model.conversationSelection = sel }
            if let to = item("to") { model.selection = to }
        case "layout":
            // The essentials' frames in window points, top-left origin (docs/UI-RULES.md R9).
            guard let file = item("file"), file.hasPrefix("/tmp/") else { return }
            let delay = Double(item("after") ?? "") ?? 1.0
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) {
                let sel = model.selection ?? ""
                let screen = sel == Place.lab.rawValue ? "home" : sel.hasPrefix("unit:") ? "system" : sel.hasPrefix("conversations:") ? "conversations" : sel
                try? UICheckRegistry.shared.json(screen: screen)?.write(to: URL(fileURLWithPath: file))
            }
        case "states":
            // Made-up waiting, agent and one-off states (Data/LabPreviewStates.swift).
            LabPreviewStates.on = item("on") != "0"
            LabPreviewStates.appsPaused = Int(item("paused") ?? "") ?? 2
            if LabPreviewStates.on, let store = model.store {
                store.projects = LabPreviewStates.projects()
                store.tasks = LabPreviewStates.tasks()
                store.providers = LabPreviewStates.providers()
                store.defaults = Defaults(providerId: "claude", modelId: "claude:Claude Sonnet 5.5")
            }
            if let lab = model.lab { Task { await lab.load() } }
        case "settings":
            model.settingsRequest += 1
        case "size":
            // The window at a set size in points, for pictures at a known width.
            let w = Double(item("w") ?? "") ?? 1280, h = Double(item("h") ?? "") ?? 800
            if let win = NSApp.windows.first(where: { $0.isVisible && $0.identifier?.rawValue.hasPrefix("main") == true }) ?? NSApp.mainWindow {
                var f = win.frame
                f.origin.y += f.height - h
                f.size = NSSize(width: w, height: h)
                win.setFrame(f, display: true)
            }
        case "back":
            model.goBack()
        case "lifecycle":
            // The same store call the System page's menu makes.
            if let ref = item("ref"), let action = item("action"), let lab = model.lab {
                Task { try? await lab.lifecycle(ref, action, reason: item("reason"), apps: item("apps")) }
            }
        case "pause":
            // The System page's pause sheet, with its App choice ("apps=stop" chooses Stop it too).
            if let ref = item("ref") {
                model.debugPauseStop = item("apps") == "stop"
                model.pauseRequest = ref
                model.selection = "unit:\(ref)"
            }
        case "home":
            model.selection = Place.lab.rawValue
            model.homeFiles = q.filter { $0.name == "file" }.compactMap { $0.value }.filter { $0.hasPrefix("/tmp/") }.map { URL(fileURLWithPath: $0) }
            if let t = item("text") { model.homeDraft = t }
            model.homeDropCount = Int(item("drop") ?? "") ?? 0
            model.debugModelMenu = item("menu") == "model"
            if item("start") == "1" { DispatchQueue.main.asyncAfter(deadline: .now() + 0.6) { model.homeStartRequest += 1 } }
        case "wheel":
            // A scroll wheel turn at a point of the window (points, top-left origin), given to the
            // innermost scroll view under it, as the wheel would: shows what scrolls there (the
            // model menu's list, not the page behind it).
            let x = Double(item("x") ?? "") ?? 640, y = Double(item("y") ?? "") ?? 400
            let dy = Int32(item("dy") ?? "") ?? -600
            DispatchQueue.main.async {
                guard let win = NSApp.windows.first(where: { $0.isVisible && $0.identifier?.rawValue.hasPrefix("main") == true }) ?? NSApp.mainWindow,
                      let root = win.contentView else { return }
                let point = NSPoint(x: x, y: root.bounds.height - y)
                func scrolls(_ v: NSView) -> [NSScrollView] { ((v as? NSScrollView).map { [$0] } ?? []) + v.subviews.flatMap(scrolls) }
                let under = scrolls(root).filter { !$0.isHidden && $0.convert($0.bounds, to: nil).contains(point) }
                // The innermost: the one with the most scroll views around it.
                guard let target = under.max(by: { a, b in
                    func depth(_ v: NSView) -> Int { var n = 0, s = v.superview; while let p = s { if p is NSScrollView { n += 1 }; s = p.superview }; return n }
                    return depth(a) < depth(b)
                }) else { return }
                for _ in 0..<12 {
                    guard let cg = CGEvent(scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 1, wheel1: dy / 12, wheel2: 0, wheel3: 0),
                          let e = NSEvent(cgEvent: cg) else { return }
                    target.scrollWheel(with: e)
                }
            }
        case "search":
            model.showQuickOpen = item("open") != "0"
        case "snapshot":
            guard let file = item("file"), file.hasPrefix("/tmp/") || file.hasPrefix(NSTemporaryDirectory()) else { return }
            // A moment for the page to read and draw what it was sent to.
            let delay = Double(item("after") ?? "") ?? 1.5
            let full = item("full") == "1"
            let key = item("window") == "key"
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) { key ? saveKey(to: file) : full ? saveScrolled(to: file) : save(to: file) }
        default:
            break
        }
    }

    /// The key window's own pixels (Settings is a window of its own).
    private static func saveKey(to file: String) {
        let settings = NSApp.windows.first { $0.isVisible && ($0.identifier?.rawValue.localizedCaseInsensitiveContains("settings") == true || $0.title.localizedCaseInsensitiveContains("settings") || $0.title == "General") }
        guard let window = settings ?? NSApp.keyWindow ?? NSApp.windows.last(where: \.isVisible),
              let view = window.contentView?.superview ?? window.contentView,
              let rep = view.bitmapImageRepForCachingDisplay(in: view.bounds) else { return }
        view.cacheDisplay(in: view.bounds, to: rep)
        if let png = rep.representation(using: .png, properties: [:]) { try? png.write(to: URL(fileURLWithPath: file)) }
    }

    /// The page's whole scrolled content, top to bottom: the tallest scroll view's document.
    private static func saveScrolled(to file: String) {
        guard let root = (NSApp.windows.first(where: { $0.isVisible && $0.identifier?.rawValue.hasPrefix("main") == true }) ?? NSApp.mainWindow)?.contentView else { return }
        func scrolls(_ v: NSView) -> [NSScrollView] { (v as? NSScrollView).map { [$0] } ?? [] + v.subviews.flatMap(scrolls) }
        guard let sv = scrolls(root).max(by: { ($0.documentView?.bounds.height ?? 0) < ($1.documentView?.bounds.height ?? 0) }),
              let doc = sv.documentView,
              let rep = doc.bitmapImageRepForCachingDisplay(in: doc.bounds) else { save(to: file); return }
        doc.cacheDisplay(in: doc.bounds, to: rep)
        if let png = rep.representation(using: .png, properties: [:]) { try? png.write(to: URL(fileURLWithPath: file)) }
    }

    /// The main window's own pixels, as it draws them: no screen capture involved.
    private static func save(to file: String) {
        guard let window = NSApp.windows.first(where: { $0.isVisible && $0.identifier?.rawValue.hasPrefix("main") == true })
                ?? NSApp.mainWindow ?? NSApp.windows.first(where: \.isVisible),
              let view = window.contentView?.superview ?? window.contentView,
              let rep = view.bitmapImageRepForCachingDisplay(in: view.bounds) else { return }
        view.cacheDisplay(in: view.bounds, to: rep)
        // Sheets (search) are their own windows: draw the frontmost one over the page.
        if let sheet = window.attachedSheet, let sv = sheet.contentView,
           let srep = sv.bitmapImageRepForCachingDisplay(in: sv.bounds) {
            sv.cacheDisplay(in: sv.bounds, to: srep)
            let img = NSImage(size: view.bounds.size)
            img.lockFocus()
            rep.draw(in: view.bounds)
            let x = (view.bounds.width - sv.bounds.width) / 2
            let y = view.bounds.height - sv.bounds.height - 36
            srep.draw(in: NSRect(x: x, y: y, width: sv.bounds.width, height: sv.bounds.height))
            img.unlockFocus()
            if let tiff = img.tiffRepresentation, let r = NSBitmapImageRep(data: tiff),
               let png = r.representation(using: .png, properties: [:]) {
                try? png.write(to: URL(fileURLWithPath: file))
            }
            return
        }
        if let png = rep.representation(using: .png, properties: [:]) {
            try? png.write(to: URL(fileURLWithPath: file))
        }
    }
}
#endif
