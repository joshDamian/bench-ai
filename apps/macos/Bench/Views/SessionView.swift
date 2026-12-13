import QuickLook
import MarkdownUI
import SwiftUI
import UniformTypeIdentifiers

/// A session, as the Mac v2 Session board draws it: the transcript in the middle with a
/// floating composer, model and permissions in the toolbar, the inspector (⌘J) on the
/// right and the terminal (⇧⌘T) underneath. Inside a task, the task draws the toolbar.
struct SessionView: View {
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme
    let store: BenchStore
    let sessionId: String
    var embedded = false
    /// The split's second pane has no inspector of its own; one is enough.
    var showsInspector = true
    /// Shown as × in the header: closes the split pane.
    var onClose: (() -> Void)?
    /// In a window of its own, the window and its tab already name the session.
    var showsTitle = true
    /// A System's conversation (ConversationsView): what the session started from, shown under
    /// the first message; the composer's "Reply to <System>"; and, once closed, the note that
    /// stands where the composer was.
    var context: String?
    var placeholder: String?
    var closedNote: String?
    @State private var model: SessionModel
    @State private var files: SessionFiles
    @State private var follow = true
    @State private var dropTargeted = false
    @FocusState private var composerFocused: Bool
    @Environment(\.controlActiveState) private var active
    /// ⌘F: the find bar's query, and which match is showing.
    @State private var finding = false
    @State private var query = ""
    @State private var hit = 0
    @FocusState private var findFocused: Bool
    /// The turn ⌥⌘↑ / ⌥⌘↓ last moved to, and how many blocks there were when you last saw the end.
    @State private var turnIndex: Int?
    @State private var seen = 0
    /// Whether the thread has scrolled under the header: then the header shows its edge.
    @State private var scrolled = false
    /// How many of the newest blocks are drawn. The thread is a plain stack, not a lazy
    /// one: a lazy list guesses the heights of rows it hasn't drawn, and when it guesses
    /// wrong after a jump it shows a blank pane until something makes it lay out again.
    /// Drawing everything is only affordable for a bounded tail, so older ones wait for a tap.
    @State private var shown = 80
    @State private var composerHeight: CGFloat = 110
    @State private var position = ScrollPosition(idType: String.self)
    /// The artifact panel's width, as last dragged.
    @AppStorage("artifactPanelWidth") private var panelWidth: Double = 640

    init(store: BenchStore, sessionId: String, embedded: Bool = false, showsInspector: Bool = true, onClose: (() -> Void)? = nil, showsTitle: Bool = true,
         context: String? = nil, placeholder: String? = nil, closedNote: String? = nil) {
        self.context = context
        self.placeholder = placeholder
        self.closedNote = closedNote
        self.embedded = embedded
        self.showsInspector = showsInspector
        self.onClose = onClose
        self.showsTitle = showsTitle
        self.store = store
        self.sessionId = sessionId
        _model = State(initialValue: SessionModel.of(sessionId: sessionId, store: store))
        _files = State(initialValue: SessionFiles.of(api: store.api, sessionId: sessionId))
    }

    /// The artifact viewer: beside the conversation, or filling the session with the composer under it.
    @ViewBuilder private func sidePanel() -> some View {
        if let t = files.page {
            PreviewPanel(files: files, target: t) { port in
                model.editDraft = "The preview of localhost:\(port) says nothing is listening there. Start the dev server on :\(port) again."
            }
        } else if let f = files.viewing {
            ArtifactPanel(files: files, file: f)
        }
    }

    /// The end of a thread, once its rows have been measured: a lazy list estimates the
    /// heights of rows it hasn't drawn, so one jump lands short of the end on a long thread.
    private func settleAtEnd(_ proxy: ScrollViewProxy) {
        proxy.scrollTo("bottom", anchor: .bottom)
        for delay in [0.05, 0.2, 0.5] {
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) {
                if model.followingEnd || delay == 0.05 { proxy.scrollTo("bottom", anchor: .bottom) }
            }
        }
    }

    private func restoreScroll(_ proxy: ScrollViewProxy) {
        if !model.followingEnd, let a = model.scrollAnchor {
            DispatchQueue.main.async { proxy.scrollTo(a, anchor: .top) }
        } else {
            model.followingEnd = true
            settleAtEnd(proxy)
        }
        // A lazy list can land on an offset where it has drawn nothing - its estimate of the
        // rows it hasn't measured was wrong - and stays blank until something lays it out
        // again. If no row is in view once it has settled, try the place again, then the end.
        for (delay, last) in [(0.35, false), (0.9, true)] {
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) {
                guard !model.rows.isEmpty, !nothingInView else { return }
                if !last, !model.followingEnd, let a = model.scrollAnchor { proxy.scrollTo(a, anchor: .top) }
                else { model.followingEnd = true; settleAtEnd(proxy) }
            }
        }
    }

    /// No drawn block reaches into the visible part of the thread.
    private var nothingInView: Bool {
        let h = model.viewport > 0 ? model.viewport : 800
        return !model.tops.values.contains { $0 < h && $0 > -6000 } && !model.atEnd
    }

    /// The start of Claude's last reply, for the floating composer's context line.
    private var lastReply: String? {
        for b in model.blocks.reversed() {
            if case .turn(_, _, let reply, _, _, _) = b, !reply.isEmpty {
                return reply.replacingOccurrences(of: #"[*_`#>]+"#, with: "", options: .regularExpression)
                    .components(separatedBy: .newlines).first { !$0.trimmingCharacters(in: .whitespaces).isEmpty }
            }
        }
        return nil
    }

    @ViewBuilder private func artifactSide() -> some View {
        if files.full {
            sidePanel()
                .overlay {
                    FloatingComposer(files: files, lastReply: lastReply) {
                        Composer(model: model, draft: $model.draft, running: model.session?.status == "running", embedded: true, focused: $composerFocused, floating: true, placeholder: placeholder)
                    } onOpen: { composerFocused = true }
                }
        } else {
            PanelDivider(width: $panelWidth)
            // As wide as dragged, but never at the conversation's expense: it keeps 420 points.
            sidePanel()
                .frame(minWidth: 380, idealWidth: panelWidth, maxWidth: panelWidth)
                .layoutPriority(1)
        }
    }

    var body: some View {
        @Bindable var app = app
        let session = model.session
        HStack(spacing: 0) {
            if !(files.full && files.hasSide && !embedded) {
            VStack(spacing: 0) {
                if !embedded {
                    PaneHeader {
                        if showsTitle { HeaderTitle(title: session?.title ?? "Session", sub: subtitle(session)) }
                    } trailing: {

                        HeaderToggle(icon: "terminal", help: "Terminal (⇧⌘T)", on: $app.showTerminal)
                        if showsInspector && hasInspector(session) {
                            HeaderToggle(icon: "sidebar.right", help: "Inspector (⌘J)", on: $app.showInspector)
                        }
                        if let onClose {
                            Button(action: onClose) {
                                Image(systemName: "xmark").font(.system(size: 10, weight: .semibold)).frame(width: 26, height: 26)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .foregroundStyle(theme.colors.muted)
                            .help("Close This Side")
                            .accessibilityLabel("Close this side")
                        }
                    }
                }
                if !embedded { CallBar(store: store, sessionId: sessionId) }
                if !embedded && app.showTerminal {
                    VSplitView {
                        conversation.frame(minHeight: 260)
                        RemoteTerminalView(store: store, query: "session=\(BenchAPI.enc(sessionId))&shell=1", place: session?.cwd ?? "Shell", onClose: { app.showTerminal = false })
                            .frame(minHeight: 140, idealHeight: 250)
                    }
                } else {
                    conversation
                }
            }
            .frame(minWidth: files.hasSide && !embedded ? 420 : nil)
            }
            if !embedded && files.hasSide { artifactSide() }
            if !embedded && showsInspector && app.showInspector && hasInspector(session) && !files.hasSide {
                Rectangle().fill(theme.colors.fill(0.08)).frame(width: 1)
                SessionInspector(store: store, sessionId: sessionId, files: files)
                    .frame(width: 340)
                    .transition(.move(edge: .trailing))
            }
        }
        // A hairline under the header once the thread is underneath it, carried on under the
        // inspector's tabs so the header reads as one framed band.
        .overlay(alignment: .top) {
            if !embedded {
                // 8pt past the left edge, over the sidebar card's margin, so it meets the card.
                Rectangle().fill(theme.colors.fill(0.08)).frame(height: 1)
                    .padding(.leading, app.showSidebar ? -8 : 0)
                    // Stops where the viewer starts: it draws its own header line.
                    .padding(.trailing, !files.hasSide ? 0 : (files.full ? 0 : panelWidth + 1))
                    .padding(.top, 54)
                    .opacity(scrolled && !(files.full && files.hasSide) ? 1 : 0)
                    .animation(.easeOut(duration: 0.15), value: scrolled)
                    .allowsHitTesting(false)
            }
        }
        .animation(.snappy, value: app.showInspector)
        .navigationTitle(session?.title ?? "Session")
        .environment(files)
        .overlay(alignment: .bottom) { ToastView(files: files) }
        // Links to the server's own dev servers open in the preview; the rest of the web in the browser.
        .environment(\.openURL, OpenURLAction { url in
            guard !embedded, let t = PreviewTarget.from(url, hosts: files.serverHosts) else { return .systemAction }
            files.open(t)
            return .handled
        })
        // No animated layout: the conversation reflowing at every frame of a slide was the
        // drag. The panel appears at once and its contents ease in instead.
        .alert("Something went wrong", isPresented: Binding(get: { model.error != nil }, set: { if !$0 { model.error = nil } })) {
            Button("OK") { model.error = nil }
        } message: { Text(model.error ?? "") }
        .onAppear { model.open(); composerFocused = true }
        // Kept following while the session has a tab; closing the tab lets it go.
        .onDisappear {
            let task = model.session?.task_id.map { "task:\($0)" }
            if !app.tabs.contains(sessionId) && app.split != sessionId && !(task.map(app.tabs.contains) ?? false) {
                SessionModel.release(sessionId)
            }
        }
        .task(id: model.rows.count) {
            let replies: [String] = model.blocks.compactMap { (b: Block) -> String? in
                if case .turn(_, _, let reply, _, _, _) = b { return reply }
                return nil
            }
            await files.stat(replies)
        }
    }

    private var conversation: some View {
        let session = model.session
        let cwd = session?.cwd ?? ""
        let approvals = model.approvals
        let running = session?.status == "running"
        return ScrollViewReader { proxy in
            VStack(spacing: 0) {
            if finding { findBar(proxy) }
            ScrollView {
                VStack(alignment: .leading, spacing: 22) {
                    // At the very top of the thread: visible means nothing is under the header.
                    Color.clear.frame(height: 1).padding(.bottom, -22)
                        .onAppear { scrolled = false }
                        .onDisappear { scrolled = true }
                    if model.blocks.count > shown || model.hasOlder {
                        Button("Show earlier messages") {
                            if model.blocks.count > shown { shown += 80 } else { Task { await model.loadOlder() } }
                        }
                            .buttonStyle(.link)
                            .frame(maxWidth: .infinity)
                    }
                    if model.loading && model.rows.isEmpty {
                        TranscriptSkeleton()
                    } else if model.rows.isEmpty {
                        Text("Nothing here yet. Tell Claude what to work on.")
                            .foregroundStyle(theme.colors.muted)
                            .frame(maxWidth: .infinity)
                            .padding(Space.xl)
                    }
                    let blocks = Array(model.blocks.suffix(shown))
                    let currentHit = currentMatch
                    let firstUser = context == nil ? nil : model.blocks.first { if case .user = $0 { true } else { false } }?.id
                    ForEach(Array(blocks.enumerated()), id: \.element.id) { i, b in
                        // A time at the top, and wherever the session paused for an hour or more.
                        if let d = divider(i, blocks) { TimeDivider(text: d) }
                        blockView(b, live: running && b.id == blocks.last?.id, cwd: cwd, context: b.id == firstUser ? context : nil)
                            .environment(\.findCurrent, currentHit == b.id)
                            .id(b.id)
                            .onAppear { model.visible.insert(b.id) }
                            .onDisappear { model.visible.remove(b.id); model.tops[b.id] = nil }
                            .onGeometryChange(for: CGFloat.self, of: { $0.frame(in: .scrollView).minY }) { model.tops[b.id] = $0 }
                    }
                    if !model.streamText.isEmpty || !model.streamThinking.isEmpty {
                        VStack(alignment: .leading, spacing: Space.xs) {
                            if model.streamText.isEmpty {
                                Text("Thinking…").foregroundStyle(theme.colors.muted).font(.system(size: TypeScale.sm))
                            } else {
                                BenchMarkdown(text: model.streamText)
                            }
                        }
                        .id("stream")
                    }
                    if let p = session?.pause {
                        Text(p.message ?? "Paused by the usage limit")
                            .font(.system(size: TypeScale.sm))
                            .foregroundStyle(theme.colors.warn)
                    }
                    if let a = approvals.first {
                        VStack(alignment: .leading, spacing: Space.xs) {
                            if approvals.count > 1 {
                                Text("1 of \(approvals.count) waiting").font(.system(size: TypeScale.xs)).foregroundStyle(theme.colors.muted)
                            }
                            ApprovalCard(approval: a, cwd: cwd, busy: model.busyApprovals.contains(a.id)) { body in model.answer(a, body) }
                                .id(a.id)
                        }
                        .id("approval")
                    }
                    Color.clear.frame(height: approvals.isEmpty ? max(150, composerHeight + 40) : 24).id("bottom")
                        .onAppear { follow = true; model.followingEnd = true }
                        .onDisappear { follow = false; model.followingEnd = model.atEnd }
                }
                .environment(\.findQuery, finding ? query : "")
                .frame(maxWidth: 680)
                .padding(.horizontal, 40)
                .padding(.top, Space.md)
                .frame(maxWidth: .infinity)
            }
            .scrollContentBackground(.hidden)
            .defaultScrollAnchor(.bottom)
            .scrollPosition($position)
            .onScrollGeometryChange(for: CGFloat.self, of: { $0.contentOffset.y }) { _, y in model.offsetY = y }
            .onScrollGeometryChange(for: [CGFloat].self, of: { [$0.contentOffset.y + $0.containerSize.height, $0.contentSize.height, $0.containerSize.height] }) { _, g in
                model.atEnd = g[0] >= g[1] - 80
                model.viewport = g[2]
            }
            .background(theme.colors.bg)
            // Back to where the tab was left, or to the end on a first open.
            .onAppear { restoreScroll(proxy) }
            .onDisappear {
                // The block crossing the top edge (or the first one below it), and how far
                // the view had scrolled into it.
                let shown = model.blocks.filter { model.visible.contains($0.id) }.compactMap { b in model.tops[b.id].map { (b.id, $0) } }
                let anchor = shown.filter { $0.1 <= 1 }.max { $0.1 < $1.1 } ?? shown.min { $0.1 < $1.1 }
                model.scrollAnchor = anchor?.0
                model.followingEnd = model.atEnd
            }
            .onChange(of: model.rows.count) { was, _ in
                // The rows came in after the tab opened: place the thread now they are here.
                if was == 0 { restoreScroll(proxy) } else if follow { proxy.scrollTo("bottom", anchor: .bottom) }
            }
            // Find searches the whole thread, so draw all of it while the bar is open.
            .onChange(of: finding) { _, on in if on { shown = max(shown, model.blocks.count) } }
            .onChange(of: model.streamText.count / 120) { _, _ in if follow { proxy.scrollTo("bottom", anchor: .bottom) } }
            .onChange(of: approvals.first?.id) { _, _ in withAnimation { proxy.scrollTo("bottom", anchor: .bottom) } }
            // A taller composer: the end of the thread stays in view if that's where you were.
            .onChange(of: composerHeight) { _, _ in if follow { proxy.scrollTo("bottom", anchor: .bottom) } }
            .onChange(of: model.loading) { _, loading in if !loading && model.followingEnd { settleAtEnd(proxy) } }
            .modifier(SessionKeys(proxy: proxy, follow: follow, seen: $seen, finding: $finding, findFocused: $findFocused,
                                  model: model, jump: { jumpTurn($0, proxy) }))
            .overlay(alignment: .bottom) {
                if let closedNote {
                    ClosedNote(text: closedNote)
                        .onGeometryChange(for: CGFloat.self, of: { $0.size.height }) { composerHeight = $0 }
                } else if approvals.isEmpty {
                    Composer(model: model, draft: $model.draft, running: running, embedded: embedded, focused: $composerFocused, placeholder: placeholder)
                        // The thread keeps room for the composer however tall it grows.
                        .onGeometryChange(for: CGFloat.self, of: { $0.size.height }) { composerHeight = $0 }
                        .padding(.top, 28)
                        .background(alignment: .bottom) {
                            VStack(spacing: 0) {
                                LinearGradient(colors: [theme.colors.bg.opacity(0), theme.colors.bg], startPoint: .top, endPoint: .bottom).frame(height: 40)
                                theme.colors.bg
                            }
                            .allowsHitTesting(false)
                        }
                }
            }
            .overlay(alignment: .topTrailing) {
                let q = finding ? query.trimmingCharacters(in: .whitespaces) : ""
                let mine = model.blocks.compactMap { b -> (id: String, text: String, time: Date?, hit: Bool)? in
                    guard case .user(let r) = b, case .user(_, let t, _) = r else { return nil }
                    return (b.id, t, model.time(of: b.id), false)
                }
                if mine.count > 2 {
                    let hits = Set(matches)
                    ConversationOutline(items: mine.map { ($0.id, $0.text, $0.time, !q.isEmpty && hits.contains($0.id)) },
                                        current: currentMatch,
                                        go: { id in withAnimation(.snappy) { proxy.scrollTo(id, anchor: .top) } })
                        .padding(.trailing, 14).padding(.top, 16)
                }
            }
            .overlay(alignment: .bottomTrailing) {
                if !follow {
                    let unseen = max(0, model.blocks.count - seen)
                    Button { withAnimation { proxy.scrollTo("bottom", anchor: .bottom) } } label: {
                        HStack(spacing: 5) {
                            Image(systemName: "arrow.down").font(.system(size: 12, weight: .semibold))
                            if unseen > 0 { Text("\(unseen) new").font(.system(size: 12, weight: .medium)) }
                        }
                        .padding(.horizontal, unseen > 0 ? 12 : 0)
                        .frame(minWidth: 30, minHeight: 30)
                        .foregroundStyle(unseen > 0 ? theme.colors.onAccent : theme.colors.text)
                        .background(unseen > 0 ? theme.colors.accent : theme.colors.surface3, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(unseen > 0 ? "Jump to \(unseen) new messages" : "Jump to latest")
                    .padding(.trailing, Space.lg)
                    .padding(.bottom, approvals.isEmpty ? 150 : Space.lg)
                    .help("Jump to latest")
                }
            }
        }
            }
        .onAppear { takePending() }
        .onChange(of: model.editDraft) { _, v in
            guard let v else { return }
            model.draft = v; model.editDraft = nil; composerFocused = true
        }
        .onChange(of: app.pendingAttachments[sessionId]?.count ?? 0) { _, _ in takePending() }
        .onDrop(of: [.fileURL, .image], isTargeted: $dropTargeted) { providers in
            for p in providers where p.hasItemConformingToTypeIdentifier(UTType.image.identifier) && !p.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) {
                _ = p.loadDataRepresentation(forTypeIdentifier: UTType.png.identifier) { d, _ in
                    if let d, let url = PastedImage.write(d) { Task { @MainActor in model.attach([url]) } }
                }
            }
            for p in providers {
                _ = p.loadObject(ofClass: URL.self) { url, _ in
                    if let url { Task { @MainActor in model.attach([url]) } }
                }
            }
            return true
        }
        .overlay {
            if dropTargeted {
                RoundedRectangle(cornerRadius: theme.radius)
                    .strokeBorder(theme.colors.accent, style: StrokeStyle(lineWidth: 2, dash: [6]))
                    .padding(Space.sm)
                    .allowsHitTesting(false)
            }
        }
    }

    /// Ask Bench sessions have no checkout: nothing for the inspector to show.
    private func hasInspector(_ s: Session?) -> Bool { s?.project_id != nil || !files.known.isEmpty }

    private func takePending() {
        guard let urls = app.pendingAttachments[sessionId], !urls.isEmpty else { return }
        app.pendingAttachments[sessionId] = nil
        model.attach(urls)
    }

    /// The text a block can be found by.
    private func text(_ b: Block) -> String {
        switch b {
        case .user(let r), .note(let r):
            if case .user(_, let t, _) = r { return t }
            if case .system(_, let t, _) = r { return t }
            return ""
        case .turn(_, let steps, let reply, _, _, _):
            let prose = steps.compactMap { r -> String? in if case .text(_, let t, _) = r { t } else { nil } }
            return ([reply] + prose).joined(separator: "\n")
        }
    }

    @ViewBuilder private func blockView(_ b: Block, live: Bool, cwd: String, context: String? = nil) -> some View {
        switch b {
        case .user(let r), .note(let r):
            if let context {
                VStack(alignment: .trailing, spacing: Space.sm) {
                    RowView(row: r, cwd: cwd, model: model)
                    Text(context).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
                }
            } else {
                RowView(row: r, cwd: cwd, model: model)
            }
        case .turn(_, let steps, let reply, let label, let ok, let cost):
            VStack(alignment: .leading, spacing: Space.md) {
                TurnView(steps: steps, reply: reply, label: label, ok: ok, cost: cost, live: live, cwd: cwd, model: model, id: b.id)
                ArtifactCards(reply: reply)
                PreviewChips(reply: reply)
            }
        }
    }

    /// The block the find bar is on.
    private var currentMatch: String? {
        let m = matches
        guard finding, !m.isEmpty else { return nil }
        return m[m.count - 1 - min(hit, m.count - 1)]
    }

    private func divider(_ i: Int, _ blocks: [Block]) -> String? {
        guard let t = model.time(of: blocks[i].id) else { return nil }
        if i == 0 { return TurnTime.label(t) }
        guard let prev = model.time(of: blocks[i - 1].id) else { return nil }
        return TurnTime.gap(from: prev, to: t)
    }

    private var matches: [String] {
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { return [] }
        return model.blocks.filter { text($0).localizedCaseInsensitiveContains(q) }.map(\.id)
    }

    @ViewBuilder private func findBar(_ proxy: ScrollViewProxy) -> some View {
        let m = matches
        HStack(spacing: Space.sm) {
            Image(systemName: "magnifyingglass").foregroundStyle(theme.colors.muted)
            TextField("", text: $query, prompt: Text("Find in conversation"))
                .textFieldStyle(.plain)
                .focused($findFocused)
                .onSubmit { step(1, m, proxy) }
                .onChange(of: query) { _, _ in hit = 0; if let first = matches.last { withAnimation { proxy.scrollTo(first, anchor: .center) } } }
                .onKeyPress(.escape) { finding = false; query = ""; composerFocused = true; return .handled }
            Text(m.isEmpty ? (query.isEmpty ? "" : "No matches") : "\(m.count - hit) of \(m.count)")
                .font(.system(size: TypeScale.xs).monospacedDigit()).foregroundStyle(theme.colors.muted).fixedSize()
            Button { step(-1, m, proxy) } label: { Image(systemName: "chevron.up") }.buttonStyle(.plain).disabled(m.isEmpty)
                .help("Previous (⇧Return)").keyboardShortcut(.return, modifiers: .shift)
            Button { step(1, m, proxy) } label: { Image(systemName: "chevron.down") }.buttonStyle(.plain).disabled(m.isEmpty)
                .help("Next (Return)")
            Button("Done") { finding = false; query = ""; composerFocused = true }.buttonStyle(.plain).foregroundStyle(theme.colors.accent)
        }
        .font(.system(size: TypeScale.sm))
        .padding(.horizontal, Space.lg).frame(height: 36)
        .background(theme.colors.surface1)
        .overlay(alignment: .bottom) { Rectangle().fill(theme.colors.fill(0.07)).frame(height: 1) }
    }

    /// Return walks from the newest match back; ⇧Return walks forward again.
    private func step(_ dir: Int, _ m: [String], _ proxy: ScrollViewProxy) {
        guard !m.isEmpty else { return }
        hit = (hit + (dir > 0 ? 1 : -1) + m.count) % m.count
        let id = m[m.count - 1 - hit]
        withAnimation { proxy.scrollTo(id, anchor: .center) }
    }

    /// ⌥⌘↑ / ⌥⌘↓: from turn to turn, starting from the end.
    private func jumpTurn(_ dir: Int, _ proxy: ScrollViewProxy) {
        let turns = model.blocks.enumerated().filter { if case .turn = $0.element { true } else { false } }.map(\.offset)
        guard !turns.isEmpty else { return }
        let current = turnIndex ?? (dir < 0 ? turns.count : -1)
        let next = max(0, min(turns.count - 1, current + dir))
        turnIndex = next
        withAnimation(.snappy) { proxy.scrollTo(model.blocks[turns[next]].id, anchor: .top) }
        if next == turns.count - 1 && dir > 0 { turnIndex = nil; proxy.scrollTo("bottom", anchor: .bottom) }
    }

    private func subtitle(_ s: Session?) -> String {
        guard let s else { return "" }
        let project = store.project(s.project_id)?.name ?? (s.project_id == nil ? "Ask Bench" : nil)
        let branch = store.task(s.task_id)?.branch
        return [project, branch].compactMap { $0 }.joined(separator: " · ")
    }
}

struct Composer: View {
    @Environment(\.theme) private var theme
    let model: SessionModel
    @Binding var draft: String
    let running: Bool
    var embedded = false
    var focused: FocusState<Bool>.Binding
    /// Inside the full view's floating window, which draws the card itself.
    var floating = false
    /// Who a reply goes to, when not Claude: "Reply to Meme hunter" in a System's conversation.
    var placeholder: String?
    @State private var importing = false
    @State private var pasteMonitor: Any?

    @State private var pick = 0

    private var canSend: Bool { !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || model.attachments.contains { $0.ref != nil } }

    /// Typing "/name" with no space yet lists the matching commands.
    private var matches: [SlashCommand] {
        guard draft.hasPrefix("/"), !draft.contains(" "), !draft.contains("\n") else { return [] }
        let q = draft.dropFirst().lowercased()
        let all = model.commands.filter { q.isEmpty || $0.name.lowercased().hasPrefix(q) }
        let rest = model.commands.filter { !q.isEmpty && !$0.name.lowercased().hasPrefix(q) && $0.name.lowercased().contains(q) }
        return Array((all + rest).prefix(8))
    }

    private func choose(_ c: SlashCommand) {
        draft = "/\(c.name) "
        pick = 0
    }

    /// The "@word" being typed at the end of the draft, without the "@".
    private var atQuery: String? {
        guard let at = draft.lastIndex(of: "@") else { return nil }
        if at != draft.startIndex, let b = draft[..<at].last, !b.isWhitespace { return nil }
        let q = draft[draft.index(after: at)...]
        return q.contains(where: \.isWhitespace) ? nil : String(q)
    }

    private var fileMatches: [String] { atQuery == nil ? [] : model.paths }

    private func choose(path: String) {
        guard let at = draft.lastIndex(of: "@") else { return }
        draft = String(draft[..<at]) + "@" + path + " "
        pick = 0
    }

    private var count: Int { matches.isEmpty ? fileMatches.count : matches.count }

    /// Return or Tab: the highlighted command or file, if a list is showing.
    private func accept() -> Bool {
        if let c = matches[safe: pick] { choose(c); return true }
        if let p = fileMatches[safe: pick] { choose(path: p); return true }
        return false
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            let list = matches
            if !list.isEmpty {
                VStack(alignment: .leading, spacing: 1) {
                    ForEach(Array(list.enumerated()), id: \.offset) { i, c in
                        Button { choose(c) } label: {
                            HStack(spacing: 10) {
                                Text("/\(c.name)").font(BenchFont.mono(13)).fixedSize()
                                Text(c.description ?? "").font(.system(size: 12)).foregroundStyle(theme.colors.muted).lineLimit(1)
                                Spacer(minLength: 0)
                            }
                            .padding(.horizontal, 10).frame(height: 30)
                            .background(i == min(pick, list.count - 1) ? theme.colors.fill(0.1) : .clear, in: RoundedRectangle(cornerRadius: 8))
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(6)
                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 14))
                .background(theme.colors.surface3.opacity(0.6), in: RoundedRectangle(cornerRadius: 14))
                .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(theme.colors.fill(0.1)))
            } else if !fileMatches.isEmpty {
                let files = fileMatches
                VStack(alignment: .leading, spacing: 1) {
                    ForEach(Array(files.enumerated()), id: \.element) { i, p in
                        Button { choose(path: p) } label: {
                            HStack(spacing: 8) {
                                if p.hasPrefix("note:") {
                                    // One of the person's notes, by its title.
                                    Image(systemName: "note.text").font(.system(size: 11)).foregroundStyle(theme.colors.accent)
                                    Text(model.noteTitles[p] ?? String(p.dropFirst(5))).font(.system(size: 13)).lineLimit(1)
                                    Text("note").font(.system(size: 12)).foregroundStyle(theme.colors.muted)
                                } else {
                                    Image(systemName: "doc").font(.system(size: 11)).foregroundStyle(theme.colors.muted)
                                    Text((p as NSString).lastPathComponent).font(BenchFont.mono(13)).fixedSize()
                                    Text((p as NSString).deletingLastPathComponent).font(BenchFont.mono(12)).foregroundStyle(theme.colors.muted).lineLimit(1).truncationMode(.head)
                                }
                                Spacer(minLength: 0)
                            }
                            .padding(.horizontal, 10).frame(height: 30)
                            .background(i == min(pick, files.count - 1) ? theme.colors.fill(0.1) : .clear, in: RoundedRectangle(cornerRadius: 8))
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(6)
                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 14))
                .background(theme.colors.surface3.opacity(0.6), in: RoundedRectangle(cornerRadius: 14))
                .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(theme.colors.fill(0.1)))
            }
            if !model.suggestion.isEmpty && !running && draft.isEmpty {
                Button(model.suggestion) { draft = model.suggestion }
                    .buttonStyle(TonalButton(height: 26))
                    .lineLimit(1)
            }
            VStack(alignment: .leading, spacing: Space.sm) {
                if !model.attachments.isEmpty {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: Space.sm) {
                            ForEach(model.attachments) { a in
                                HStack(spacing: Space.xs) {
                                    if a.ref == nil && a.error == nil { ProgressView(value: a.progress).frame(width: 36) }
                                    Text(a.error.map { "\(a.name): \($0)" } ?? a.name)
                                        .foregroundStyle(a.error == nil ? theme.colors.text : theme.colors.bad)
                                        .lineLimit(1)
                                    Button { model.remove(a.id) } label: { Image(systemName: "xmark.circle.fill") }
                                        .buttonStyle(.plain)
                                        .foregroundStyle(theme.colors.muted)
                                }
                                .font(.system(size: TypeScale.sm))
                                .padding(.horizontal, Space.sm)
                                .padding(.vertical, Space.xs)
                                .background(theme.colors.fill(0.08), in: Capsule())
                            }
                        }
                    }
                }
                GrowingEditor(text: $draft, placeholder: running ? "Queue a message, @ for files, / for commands" : "\(placeholder ?? "Reply to Claude"), @ for files, / for commands",
                              size: TypeScale.md, minLines: 2, maxLines: 10) {
                    if !accept() { send() }
                }
                    .focused(focused)
                    .onChange(of: draft) { _, _ in pick = 0; model.lookUpPaths(atQuery) }
                    .onKeyPress(.downArrow) { guard count > 0 else { return .ignored }; pick = min(pick + 1, count - 1); return .handled }
                    .onKeyPress(.upArrow) { guard count > 0 else { return .ignored }; pick = max(pick - 1, 0); return .handled }
                    .onKeyPress(.tab) { accept() ? .handled : .ignored }
                    .onKeyPress(.escape) {
                        if !matches.isEmpty { draft = ""; return .handled }
                        if !fileMatches.isEmpty { draft += " "; return .handled }
                        return .ignored
                    }
                HStack(spacing: Space.sm) {
                    Button { importing = true } label: { Image(systemName: "plus").font(.system(size: 13, weight: .medium)).frame(width: 26, height: 26) }
                        .buttonStyle(.plain)
                        .foregroundStyle(theme.colors.muted)
                        .help("Attach Files")
                    Button { insert("@") } label: { Text("@").font(.system(size: 13, weight: .medium)).frame(width: 22, height: 26) }
                        .buttonStyle(.plain).foregroundStyle(theme.colors.muted).help("Mention a file")
                    Button { insert("/") } label: { Text("/").font(.system(size: 13, weight: .medium)).frame(width: 22, height: 26) }
                        .buttonStyle(.plain).foregroundStyle(theme.colors.muted).help("Commands")
                    // Model and permissions live in the composer, beside what they apply to.
                    if let s = model.session {
                        ModelMenu(store: model.store, session: s, capsule: true)
                        ModeMenu(store: model.store, session: s)
                    }
                    Spacer()
                    if running {
                        Group {
                            if let since = model.store.runningSince[model.sessionId] { Text("Working · ") + Text(since, style: .timer) } else { Text("Working") }
                        }
                        .font(.system(size: 12).monospacedDigit())
                        .foregroundStyle(theme.colors.muted)
                    }
                    if running {
                        Button(action: model.interrupt) {
                            RoundedRectangle(cornerRadius: 2).fill(theme.colors.bg).frame(width: 10, height: 10)
                                .frame(width: 30, height: 30)
                                .background(theme.colors.text, in: Circle())
                        }
                        .buttonStyle(.plain)
                        .keyboardShortcut(".", modifiers: .command)
                        .help("Stop (⌘.)")
                    }
                    if !running || canSend {
                        Button(action: send) {
                            Image(systemName: "arrow.up").font(.system(size: 12, weight: .bold))
                                .foregroundStyle(theme.colors.onAccent)
                                .frame(width: 30, height: 30)
                                .background(canSend ? theme.colors.accent : theme.colors.accent.opacity(0.35), in: Circle())
                        }
                        .buttonStyle(.plain)
                        .keyboardShortcut(.return, modifiers: .command)
                        .disabled(!canSend)
                        .help("Send (Return)")
                    }
                }
            }
            .padding(.leading, floating ? 14 : 18)
            .padding([.top, .trailing], floating ? Space.sm : Space.md)
            .padding(.bottom, 10)
            .modifier(ComposerCard(on: !floating))
        }
        .frame(maxWidth: 720)
        .padding(.horizontal, floating ? 0 : 40)
        .padding(.bottom, floating ? 0 : 18)
        .frame(maxWidth: .infinity)
        .fileImporter(isPresented: $importing, allowedContentTypes: [.item], allowsMultipleSelection: true) { r in
            if case .success(let urls) = r { model.attach(urls) }
        }
        // ⌘V with an image or copied files on the clipboard attaches them; text pastes as usual.
        .onAppear {
            guard pasteMonitor == nil else { return }
            pasteMonitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { e in
                guard focused.wrappedValue, e.modifierFlags.intersection(.deviceIndependentFlagsMask) == .command,
                      e.charactersIgnoringModifiers == "v" else { return e }
                let urls = PastedImage.take(from: .general)
                if urls.isEmpty { return e }
                model.attach(urls)
                return nil
            }
        }
        .onDisappear { if let m = pasteMonitor { NSEvent.removeMonitor(m) }; pasteMonitor = nil }
    }

    /// @ and /: start a mention or a command where the text ends.
    private func insert(_ c: String) {
        if c == "/" && draft.isEmpty { draft = "/" }
        else { draft += (draft.isEmpty || draft.hasSuffix(" ") || draft.hasSuffix("\n") ? "" : " ") + c }
        focused.wrappedValue = true
    }

    private func send() {
        let text = draft
        guard canSend else { return }
        draft = ""
        Task { if !(await model.send(text)) { draft = text } }
    }
}

/// "Opus · High": the session's model and effort, chosen in a popover as the board draws
/// it: models grouped by provider with a check on the current one, effort underneath.
struct ModelMenu: View {
    @Environment(\.theme) private var theme
    let store: BenchStore
    let session: Session
    var capsule = true
    @State private var open = false

    var body: some View {
        Button { open.toggle() } label: {
            HStack(spacing: 6) {
                Text(label).lineLimit(1)
                Image(systemName: "chevron.down").font(.system(size: 8, weight: .semibold))
            }
            .foregroundStyle(capsule ? theme.colors.text : theme.colors.muted)
            .modifier(CapsuleIf(on: capsule))
        }
        .buttonStyle(.plain)
        .help("Model and effort")
        .popover(isPresented: $open, arrowEdge: .bottom) {
            ModelPopover(store: store, session: session).environment(\.theme, theme)
        }
    }

    private var label: String {
        let m = store.providers.flatMap(\.models).first { $0.id == session.model_id }
        let name = m?.label ?? store.providers.first { $0.id == session.provider_id }?.name ?? "Default model"
        guard let e = session.effort.flatMap(Effort.init(rawValue:)) else { return name }
        return "\(name) · \(e.label)"
    }
}

private struct CapsuleIf: ViewModifier {
    let on: Bool
    func body(content: Content) -> some View {
        if on { content.toolbarCapsule() } else { content.font(.system(size: TypeScale.xs)) }
    }
}

private struct ModelPopover: View {
    @Environment(\.theme) private var theme
    let store: BenchStore
    let session: Session
    @State private var effort: String = ""

    var body: some View {
        let providers = store.providers.filter { $0.enabled && $0.ready != false && !$0.models.filter(\.enabled).isEmpty }
        VStack(alignment: .leading, spacing: 0) {
            ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 1) {
                    ForEach(providers) { p in
                        Text(p.name).font(.system(size: 11, weight: .semibold)).foregroundStyle(theme.colors.muted)
                            .padding(.horizontal, 10).padding(.top, 8).padding(.bottom, 3)
                        ForEach(p.models.filter(\.enabled)) { m in
                            let on = m.id == session.model_id
                            Button { set(["providerId": p.id, "modelId": m.id]) } label: {
                                HStack(spacing: 8) {
                                    Image(systemName: "checkmark").font(.system(size: 10, weight: .bold)).opacity(on ? 1 : 0).frame(width: 14)
                                    Text(m.label).font(.system(size: 13))
                                    Spacer()
                                }
                                .padding(.horizontal, 10)
                                .frame(height: 28)
                                .background(on ? theme.colors.fill(0.08) : .clear, in: RoundedRectangle(cornerRadius: 7))
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .id(m.id)
                        }
                    }
                }
                .padding(6)
            }
            .frame(maxHeight: 360)
            // Rows scrolled past the edges fade out rather than being sliced.
            .mask(VStack(spacing: 0) {
                LinearGradient(colors: [.clear, .black], startPoint: .top, endPoint: .bottom).frame(height: 14)
                Color.black
                LinearGradient(colors: [.black, .clear], startPoint: .top, endPoint: .bottom).frame(height: 14)
            })
            .onAppear { if let id = session.model_id { proxy.scrollTo(id, anchor: .center) } }
            }
            Rectangle().fill(theme.colors.fill(0.08)).frame(height: 1).padding(.horizontal, 10)
            VStack(alignment: .leading, spacing: 8) {
                Text("Effort").font(.system(size: 11, weight: .semibold)).foregroundStyle(theme.colors.muted)
                Segments(options: [("", "Default")] + Effort.allCases.map { ($0.rawValue, $0 == .xhigh ? "XHigh" : $0.label) },
                         selection: Binding(get: { effort }, set: { v in effort = v; set(["effort": v.isEmpty ? NSNull() : v]) }), fill: true, compact: true)
                Text("Applies from your next message.").font(.system(size: 11.5)).foregroundStyle(theme.colors.muted)
            }
            .padding(14)
        }
        .frame(width: 420)
        // Solid, not the system's see-through material: the transcript behind made the names hard to read.
        .background(theme.colors.surface2)
        .presentationBackground(theme.colors.surface2)
        .onAppear { effort = session.effort ?? "" }
    }

    private func set(_ body: [String: Any]) {
        Task { try? await store.api.patchSession(session.id, body) }
    }
}

/// The session's permission mode, as a toolbar capsule.
struct ModeMenu: View {
    @Environment(\.theme) private var theme
    let store: BenchStore
    let session: Session

    var body: some View {
        Menu {
            ForEach(Mode.allCases) { m in
                Button { Task { try? await store.api.setMode(session.id, m) } } label: {
                    if m == session.mode { Label(m.label, systemImage: "checkmark") } else { Text(m.label) }
                }
            }
        } label: {
            HStack(spacing: 6) {
                Text(session.mode.label)
                Image(systemName: "chevron.down").font(.system(size: 8, weight: .semibold))
            }
            .foregroundStyle(theme.colors.text)
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .tint(theme.colors.text)
        .fixedSize()
        .toolbarCapsule()
        .help("Permissions")
    }
}

extension View {
    /// The capsule older views put their controls in.
    func pill(_ theme: BenchThemeSpec) -> some View {
        background(theme.colors.fill(0.08), in: Capsule())
    }
}

extension Array {
    subscript(safe i: Int) -> Element? { indices.contains(i) ? self[i] : nil }
}


/// The window-key-only responses to the Session menu and ⌘F, kept apart so the
/// conversation's modifier chain stays small enough for the compiler.
private struct SessionKeys: ViewModifier {
    @Environment(AppModel.self) private var app
    @Environment(\.controlActiveState) private var active
    let proxy: ScrollViewProxy
    let follow: Bool
    @Binding var seen: Int
    @Binding var finding: Bool
    var findFocused: FocusState<Bool>.Binding
    let model: SessionModel
    let jump: (Int) -> Void

    func body(content: Content) -> some View {
        content
            .onChange(of: follow) { _, f in if f { seen = model.blocks.count } }
            .onChange(of: model.blocks.count) { _, n in if follow { seen = n } }
            .onChange(of: app.findRequest) { _, _ in
                guard active == .key else { return }
                finding = true
                findFocused.wrappedValue = true
            }
            .onChange(of: app.turnUp) { _, _ in if active == .key { jump(-1) } }
            .onChange(of: app.turnDown) { _, _ in if active == .key { jump(1) } }
            .onChange(of: app.approveRequest) { _, _ in approve() }
            .onChange(of: app.stopRequest) { _, _ in
                if active == .key && model.session?.status == "running" { model.interrupt() }
            }
    }

    private func approve() {
        guard active == .key, let a = model.approvals.first else { return }
        if a.tool == "ExitPlanMode" {
            model.answer(a, ["allow": true, "mode": "acceptEdits"])
        } else if PanelText.answerable(a) {
            model.answer(a, ["allow": true])
        }
    }
}

/// Where the composer stands once a System's conversation is closed: it is read-only (R7).
private struct ClosedNote: View {
    @Environment(\.theme) private var theme
    let text: String
    var body: some View {
        Text(text).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(Space.lg)
            .background(theme.colors.fill(0.06), in: RoundedRectangle(cornerRadius: theme.radiusSm))
            // The composer's own width and margin, in the place it stood.
            .frame(maxWidth: LabSize.composer)
            .padding(.horizontal, Space.xxl + Space.sm)
            .padding(.bottom, Space.lg)
            .frame(maxWidth: .infinity)
            .background(theme.colors.bg)
    }
}

/// The composer's card: material, edge and shadow, unless something around it draws one.
struct ComposerCard: ViewModifier {
    @Environment(\.theme) private var theme
    let on: Bool
    func body(content: Content) -> some View {
        if on {
            content
                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 22))
                .background(theme.colors.surface3.opacity(0.6), in: RoundedRectangle(cornerRadius: 22))
                .overlay(RoundedRectangle(cornerRadius: 22).strokeBorder(theme.colors.fill(0.1)))
                .shadow(color: .black.opacity(0.22), radius: 18, y: 8)
        } else {
            content
        }
    }
}
