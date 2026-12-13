import SwiftUI
import UserNotifications

/// What every window shares: the server's store, the notes lists, the approval panel.
@MainActor
@Observable
final class AppCore {
    var store: BenchStore?
    let notes = NotesStore()
    @ObservationIgnored let panel = ApprovalPanel()
    /// Whether a main window is using the first window's model, the one that is saved.
    @ObservationIgnored var primaryInUse = false
}

/// One main window's navigation - its tabs, rail, panels - over the data every window shares.
/// The first main window's is saved between launches; a further window starts at the Inbox.
@MainActor
@Observable
final class AppModel {
    let core: AppCore
    /// Whether this is the first window's model: the one that is saved, and serves the menu
    /// bar, Settings and session windows.
    let primary: Bool
    var store: BenchStore? {
        get { core.store }
        set { core.store = newValue }
    }
    /// The Lab's index and reads, alive exactly as long as the store beside it.
    var lab: LabStore?
    /// What the current tab shows. Opening anything from anywhere - ⌘K, Spotlight, a
    /// notification, the sidebar - also shows its project in the rail, sidebar open or not.
    var selection: String? {
        didSet {
            // The Inbox is gone: Home's Needs you holds everything that needs the person.
            if selection == Place.needs.rawValue {
                if let old = oldValue, !walking { back.append(old) }
                selection = Place.lab.rawValue
                return
            }
            guard selection != oldValue else { return }
            // Back and Forward: every move is a step on the path, unless it is one of them.
            if !walking, let old = oldValue, old != Place.needs.rawValue {
                back.append(old)
                if back.count > 100 { back.removeFirst(back.count - 100) }
                forward.removeAll()
            }
            syncRail()
            // The tab strip and "open where you left off" follow too, whichever window is open.
            follow(oldValue, selection)
            if primary, let v = selection { UserDefaults.standard.set(v, forKey: "lastSelection") }
        }
    }

    private func syncRail() {
        guard let v = selection, let store else { return }
        if let s = store.session(v) { rail = s.project_id.flatMap { store.project($0) != nil ? $0 : nil } ?? "ask" }
        else if v.hasPrefix("task:"), let t = store.task(String(v.dropFirst(5))), let p = t.project_id { rail = p }
        else if v.hasPrefix("project:") { rail = String(v.dropFirst(8)) }
        else if v == Place.lab.rawValue || v.hasPrefix("unit:") || v.hasPrefix("app:") { rail = "lab" }
        else if v.hasPrefix("files:") { rail = String(v.dropFirst(6)) }
        else if v.hasPrefix("research:") { rail = "research" }
        else if let n = NoteRef(tab: v) { rail = n.project ?? "notes" }
    }
    /// The places behind and ahead of this one, for Back (⌘[) and Forward (⌘]).
    var back: [String] = []
    var forward: [String] = []
    /// Set while Back or Forward moves, so the move is not itself recorded as a step.
    @ObservationIgnored private var walking = false

    func goBack() {
        guard let to = back.popLast() else { return }
        walking = true
        if let here = selection { forward.append(here) }
        selection = to
        walking = false
    }

    func goForward() {
        guard let to = forward.popLast() else { return }
        walking = true
        if let here = selection { back.append(here) }
        selection = to
        walking = false
    }

    /// Debug builds' `bench://home?text=…&start=1`: words for Home's input, and a press of Start.
    var homeDraft: String?
    var homeFiles: [URL] = []
    var homeStartRequest = 0

    /// How many files are being dragged over Home, for "Drop to start a request with N files".
    var homeDropCount = 0
    /// A System page should open its Pause sheet: set by the composer's /pause.
    var pauseRequest: String?
    /// Debug builds: the composer's model menu held open, and the conversations drawn from
    /// made-up sessions, for pictures that must not start a real conversation.
    var debugModelMenu = false
    /// Debug links only (`bench://pause?apps=stop`): the pause sheet opens with "Stop it too" chosen.
    var debugPauseStop = false
    var fakeConversations = false
    /// Debug builds: open Settings, for its picture.
    var settingsRequest = 0
    /// The conversation the Conversations page should open on.
    var conversationSelection: String?

    /// The App page's Reload and Open in browser, which live in the top bar.
    var appReload = 0
    var appBrowser = 0

    /// Home: the lab, which every window opens to.
    func goHome() { selection = Place.lab.rawValue }

    var showNewSession = false
    /// The project the next New Session sheet starts on.
    var newSessionProject: String?
    var showAddProject = false
    var showQuickOpen = false
    /// ⌘J and ⇧⌘T, per tab: each tab keeps its own inspector and terminal. A tab that hasn't
    /// chosen shows the inspector as it was last left anywhere, and no terminal.
    private var inspectorFor: [String: Bool] = [:]
    private var terminalFor: Set<String> = []
    private var inspectorDefault = UserDefaults.standard.object(forKey: "inspector") as? Bool ?? true {
        didSet { UserDefaults.standard.set(inspectorDefault, forKey: "inspector") }
    }
    var showInspector: Bool {
        get { inspectorFor[selection ?? ""] ?? inspectorDefault }
        set { inspectorFor[selection ?? ""] = newValue; inspectorDefault = newValue }
    }
    var showTerminal: Bool {
        get { terminalFor.contains(selection ?? "") }
        set { if newValue { terminalFor.insert(selection ?? "") } else { terminalFor.remove(selection ?? "") } }
    }
    /// The lab shell has no sidebar (Design-brief.md, "The lab shell"). Kept as a flag so
    /// views that once made room for it read one value.
    var showSidebar = false
    /// Asks the task on screen to open its ship sheet (⇧⌘M).
    var shipRequest = 0
    var panel: ApprovalPanel { core.panel }

    /// The model of the main window last in front, for App Intents, Services, the quick
    /// prompt and notifications: what they open goes there.
    static weak var shared: AppModel?

    /// The main window's tabs: what each shows (a session, task, project or place), in order.
    /// The selected one is `selection`; picking something in the sidebar changes that tab.
    var tabs: [String] = [] {
        didSet { if primary { UserDefaults.standard.set(tabs, forKey: "tabs") } }
    }
    /// A second session beside the first, in the same window.
    var split: String?
    /// What the sidebar's list shows: "inbox", "ask", or a project's id (the rail's selection).
    var rail: String = "inbox" {
        didSet { if primary { UserDefaults.standard.set(rail, forKey: "rail") } }
    }

    /// Files dropped on a sidebar row, waiting for that session's composer to take them.
    var pendingAttachments: [String: [URL]] = [:]
    /// ⌘F in a session, ⌥⌘↑ / ⌥⌘↓ between turns, ⇧⌘A approve: counters the session on screen watches.
    var findRequest = 0
    var turnUp = 0
    var turnDown = 0
    var approveRequest = 0
    var stopRequest = 0

    /// True when XCTest launched the app to host its tests.
    static let isTestHost = ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil

    /// The first window's model, which loads the saved server.
    init() {
        core = AppCore()
        primary = true
        tabs = UserDefaults.standard.stringArray(forKey: "tabs") ?? []
        rail = UserDefaults.standard.string(forKey: "rail") ?? "inbox"
        // As a test host the app must not read the person's keychain or reach their server:
        // a new build's signature makes macOS ask first, and no one is there to answer.
        #if DEBUG
        // Debug builds: BENCH_DEBUG_SERVER names a server without the keychain, for pictures.
        if let s = ProcessInfo.processInfo.environment["BENCH_DEBUG_SERVER"] {
            use(ServerConfig(baseURL: s, token: "debug"))
            AppModel.shared = self
            return
        }
        #endif
        if !AppModel.isTestHost, let c = SavedServer.load() { use(c) }
        AppModel.shared = self
    }

    /// Another main window's, over the same data.
    init(core: AppCore) {
        self.core = core
        primary = false
    }

    func use(_ c: ServerConfig?) {
        store?.stop()
        store = nil
        lab = nil
        guard let c else { return }
        let s = BenchStore(config: c)
        s.onNewApproval = { [weak s, weak self] a in
            guard let s, let self else { return }
            // In front, the card is on screen. Elsewhere: the floating panel, or a banner.
            guard !NSApp.isActive else { return }
            if UserDefaults.standard.object(forKey: "alert.panel") as? Bool ?? true {
                self.panel.show(a, store: s, model: self)
            } else if UserDefaults.standard.object(forKey: "alert.needs") as? Bool ?? true {
                Notifications.approval(a, sessionTitle: s.session(a.session_id)?.title ?? "Session",
                                       project: s.project(s.session(a.session_id)?.project_id)?.name)
            }
        }
        s.onTurnEnded = { [weak s] ses in
            guard let s, !NSApp.isActive else { return }
            let errors = UserDefaults.standard.object(forKey: "alert.errors") as? Bool ?? true
            let done = UserDefaults.standard.object(forKey: "alert.finished") as? Bool ?? true
            if (ses.status == "error" && errors) || (ses.status != "error" && done) {
                Notifications.finished(ses, project: s.project(ses.project_id)?.name)
            }
        }
        s.onGlanceChange = { [weak s] in if let s { SystemReach.publish(s) } }
        store = s
        lab = LabStore(api: s.api)
        s.start()
    }

    func pair(_ c: ServerConfig) {
        SavedServer.save(c)
        use(c)
    }

    /// Forgets the current server, then moves to another saved one if there is one.
    func unpair() {
        use(SavedServer.forget())
    }

    /// Switches to another saved server.
    func switchServer(_ base: String) {
        guard base != store?.api.config.baseURL else { return }
        SavedServer.setCurrent(base)
        use(SavedServer.config(base))
    }

    /// Bumped to put the cursor in the project page's task box.
    var focusTaskBox = 0
    /// Text for that box to start with: a note handed over as a task's prompt.
    var taskDraft: String?
    /// The notes the sidebar lists.
    var notes: NotesStore { core.notes }
    /// The tab of a note just made, which opens in Edit.
    var editingNote: String?

    /// A new task in a project: its page, with the task box ready to type in.
    func startTask(in project: String) {
        // A project page already showing this project keeps its tab; otherwise a new one.
        if selection == "project:\(project)" { } else { openNew("project:\(project)") }
        focusTaskBox += 1
    }

    func newSession(in project: String? = nil) {
        newSessionProject = project
        showNewSession = true
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate, UNUserNotificationCenterDelegate {
    var model: AppModel?

    func applicationDidFinishLaunching(_ notification: Notification) {
        Notifications.setUp(delegate: self)
        NSApp.servicesProvider = ServicesProvider()
        NSUpdateDynamicServices()
        Task { @MainActor in QuickPrompt.shared.registerHotKey() }
        // Tabs are Bench's own (in the main window); the system's window tabs would add a
        // second tab bar and "Show Tab Bar" / "Show All Tabs" to the View menu.
        NSWindow.allowsAutomaticWindowTabbing = false
    }

    /// Closing the window keeps Bench in the menu bar, if Settings say so.
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        !(UserDefaults.standard.object(forKey: "keepRunning") as? Bool ?? true)
    }

    // Allow and Deny on the banner answer the approval without opening the window.
    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        let info = response.notification.request.content.userInfo
        guard let sessionId = info["session"] as? String else { return }
        let approvalId = info["approval"] as? String ?? ""
        let question = info["question"] as? String ?? ""
        let typed = (response as? UNTextInputNotificationResponse)?.userText
        await MainActor.run {
            guard let model, let store = model.store else { return }
            switch response.actionIdentifier {
            case Notifications.allow, Notifications.deny:
                let allow = response.actionIdentifier == Notifications.allow
                Task { try? await store.api.answer(approvalId, allow ? ["allow": true] : ["allow": false, "message": ""]) }
            case Notifications.reply:
                Task { try? await store.api.answer(approvalId, ["allow": true, "answers": [question: typed ?? ""]]) }
            case Notifications.approvePlan:
                Task { try? await store.api.answer(approvalId, ["allow": true, "mode": "acceptEdits"]) }
            default:
                (AppModel.shared ?? model).go(sessionId)
                NSApp.activate(ignoringOtherApps: true)
            }
        }
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        UserDefaults.standard.bool(forKey: "alert.sound") ? [.banner, .sound] : [.banner]
    }
}

@main
struct BenchMacApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var model = AppModel()

    init() { BenchFont.register() }
    @AppStorage("menuBar") private var menuBar = true

    var body: some Scene {
        WindowGroup("Bench", id: "main") {
            MainWindow(first: model)
                .themed()
                .onAppear { delegate.model = model }
                // bench:// links (the widget) bring this window forward instead of opening another.
                .handlesExternalEvents(preferring: ["*"], allowing: ["*"])
        }
        .windowStyle(.hiddenTitleBar)
        .defaultSize(width: 1320, height: 840)
        .commands { BenchCommands(first: model) }

        // A session in its own window (or tab, with Window › Merge All Windows). Windows come
        // back on relaunch showing the same session.
        WindowGroup("Session", id: "session", for: String.self) { $id in
            SessionWindow(sessionId: id)
                .environment(model)
                .themed()
        }
        .defaultSize(width: 860, height: 780)
        .windowToolbarStyle(.unifiedCompact(showsTitle: true))

        Window("Dashboard", id: "dashboard") {
            DashboardView()
                .environment(model)
                .themed()
        }
        .defaultSize(width: 1080, height: 760)

        // The menu bar: what needs you and what is running, answerable without the window.
        MenuBarExtra(isInserted: $menuBar) {
            MenuBarView()
                .environment(model)
                .themed()
        } label: {
            MenuBarLabel(model: model)
        }
        .menuBarExtraStyle(.window)

        Settings {
            SettingsView()
                .environment(model)
                .themed()
        }
    }
}

struct MenuBarLabel: View {
    let model: AppModel
    var body: some View {
        let n = model.store?.needsYouCount ?? 0
        let running = model.store?.sessions.contains { $0.status == "running" && $0.archived_at == nil } ?? false
        HStack(spacing: 2) {
            Image(systemName: n > 0 ? "exclamationmark.bubble.fill" : running ? "bolt.horizontal.circle.fill" : "rectangle.split.3x1")
                .symbolEffect(.pulse, options: .repeating, isActive: running && n == 0)
            if n > 0 { Text("\(n)") }
        }
        .onChange(of: n) { _, v in Notifications.setBadge(v) }
    }
}

struct BenchCommands: Commands {
    /// The first window's model, for when no main window is in front.
    let first: AppModel
    @FocusedValue(\.windowModel) private var focused
    @Environment(\.openWindow) private var openWindow

    /// The main window in front: its tabs and rail are the ones the menus act on.
    private var model: AppModel { focused ?? AppModel.shared ?? first }

    private var selectedSession: String? {
        guard let id = model.selection, model.store?.session(id) != nil else { return nil }
        return id
    }
    private var recent: [Session] {
        (model.store?.sessions ?? []).filter { $0.archived_at == nil }.sorted { ($0.updated_at ?? "") > ($1.updated_at ?? "") }
    }

    var body: some Commands {
        CommandGroup(after: .newItem) {
            Button("New Session…") { model.newSession() }
                .keyboardShortcut("n", modifiers: [.command])
                .disabled(model.store == nil)
            Button("Add Project…") { model.showAddProject = true }
                .keyboardShortcut("n", modifiers: [.command, .shift])
                .disabled(model.store == nil)
            Button("Close Window") { NSApp.keyWindow?.performClose(nil) }
                .keyboardShortcut("w", modifiers: [.command])
        }
        CommandMenu("Go") {
            Button("Back") { model.goBack() }
                .keyboardShortcut("[", modifiers: [.command])
                .disabled(model.back.isEmpty)
            Button("Forward") { model.goForward() }
                .keyboardShortcut("]", modifiers: [.command])
                .disabled(model.forward.isEmpty)
            Divider()
            Button("Search…") { model.showQuickOpen = true }
                .keyboardShortcut("k", modifiers: [.command])
                .disabled(model.store == nil)
            Button("Home") { model.goHome() }.keyboardShortcut("1", modifiers: [.command])
            Divider()
            Button("All Projects") { model.selection = "projects" }
            Button("Running Sessions") { model.selection = Place.running.rawValue }
            Button("All Sessions") { model.selection = Place.all.rawValue }
            Button("Schedules") { model.selection = Place.schedules.rawValue }
            Button("Activity") { model.selection = Place.activity.rawValue }
            Divider()
            Button("Dashboard") { openWindow(id: "dashboard") }.keyboardShortcut("d", modifiers: [.command, .shift])
        }
        CommandGroup(after: .sidebar) {
            Button(model.showInspector ? "Hide Inspector" : "Show Inspector") { model.showInspector.toggle() }
                .keyboardShortcut("j", modifiers: [.command])
            Button(model.showTerminal ? "Hide Terminal" : "Show Terminal") { model.showTerminal.toggle() }
                .keyboardShortcut("t", modifiers: [.command, .shift])
            Divider()
        }
        CommandGroup(after: .pasteboard) {
            Divider()
            Button("Find in Conversation…") { model.findRequest += 1 }
                .keyboardShortcut("f", modifiers: [.command])
        }
        CommandMenu("Session") {
            Button("Approve Request") { model.approveRequest += 1 }
                .keyboardShortcut("a", modifiers: [.command, .shift])
                .disabled((model.store?.approvals.isEmpty ?? true))
            Button("Stop Claude") { model.stopRequest += 1 }
                .keyboardShortcut(".", modifiers: [.command])
            Divider()
            Button("Previous Turn") { model.turnUp += 1 }
                .keyboardShortcut(.upArrow, modifiers: [.command, .option])
            Button("Next Turn") { model.turnDown += 1 }
                .keyboardShortcut(.downArrow, modifiers: [.command, .option])
            Divider()
            Button("Open in New Window") { if let id = selectedSession { openWindow(id: "session", value: id) } }
                .keyboardShortcut("o", modifiers: [.command, .option])
                .disabled(selectedSession == nil)
            Button("Quick Prompt (\(QuickPrompt.label))") { QuickPrompt.shared.show() }
            Divider()
            // ⌥⌘1–9: the nine most recent sessions, as the sidebar orders them.
            ForEach(Array(recent.prefix(9).enumerated()), id: \.element.id) { i, s in
                Button(s.title) { model.selection = s.id }
                    .keyboardShortcut(KeyEquivalent(Character("\(i + 1)")), modifiers: [.command, .option])
            }
        }
        CommandMenu("Projects") {
            ForEach(Array((model.store?.projects ?? []).prefix(9).enumerated()), id: \.element.id) { i, p in
                Button(p.name) { model.selection = "project:\(p.id)" }
                    .keyboardShortcut(KeyEquivalent(Character("\(i + 1)")), modifiers: [.control])
            }
            Divider()
            Button("Browse Files") { if let p = model.store?.project(model.projectOf(model.selection)) { model.selection = "files:\(p.id)" } }
                .keyboardShortcut("f", modifiers: [.control, .shift])
                .disabled(model.store?.project(model.projectOf(model.selection)) == nil)
        }
        CommandMenu("Task") {
            Button("Merge or Ship…") { model.shipRequest += 1 }
                .keyboardShortcut("m", modifiers: [.command, .shift])
                .disabled(!(model.selection?.hasPrefix("task:") ?? false))
        }
    }
}


/// One session on its own: the same view as in the main window, without the sidebar.
struct SessionWindow: View {
    @Environment(AppModel.self) private var model
    @Environment(\.theme) private var theme
    let sessionId: String?

    var body: some View {
        Group {
            if let store = model.store, let id = sessionId, store.session(id) != nil {
                SessionView(store: store, sessionId: id, showsTitle: false).id(id)
                    .navigationTitle(store.session(id)?.title ?? "Session")
                    .navigationSubtitle(store.project(store.session(id)?.project_id)?.name ?? "Ask Bench")
            } else if model.store?.ready == false {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                Text("This session isn't available.").foregroundStyle(theme.colors.muted)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .frame(minWidth: 560, minHeight: 480)
        .background(theme.colors.bg)
    }
}

/// A main window: the first one uses the saved model; each further one gets its own tabs,
/// rail and panels over the same data, so two windows are two workspaces.
struct MainWindow: View {
    let first: AppModel
    @State private var mine: AppModel?
    @Environment(\.controlActiveState) private var active

    var body: some View {
        Group {
            if let mine {
                RootView()
                    .environment(mine)
                    .focusedSceneValue(\.windowModel, mine)
            }
        }
        .onAppear {
            guard mine == nil else { return }
            if !first.core.primaryInUse {
                first.core.primaryInUse = true
                mine = first
            } else {
                mine = AppModel(core: first.core)
            }
        }
        .onDisappear { if mine === first { first.core.primaryInUse = false } }
        // What opens from outside the windows - a notification, the quick prompt - goes to
        // the window last in front.
        .onChange(of: active) { _, a in if a == .key, let mine { AppModel.shared = mine } }
    }
}

private struct WindowModelKey: FocusedValueKey { typealias Value = AppModel }

extension FocusedValues {
    var windowModel: AppModel? {
        get { self[WindowModelKey.self] }
        set { self[WindowModelKey.self] = newValue }
    }
}
