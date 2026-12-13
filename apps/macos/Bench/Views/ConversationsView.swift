import SwiftUI

// A System's conversations (Design-brief.md, "View: Conversations", Mac): the list on the
// left (search, Open, Done, Closed; Close on hover) and the selected conversation on the
// right: its state and when it started, Close conversation or Reopen, and under them the
// conversation itself. A conversation is a session, so it is the session view, embedded: the
// same thread (streaming, steps, the request for a yes) and the same composer (attach, @, /,
// model and effort, Stop) as any session. What is the System's own: the header, what it
// started from under the first message, "Reply to <System>", and a closed one being
// read-only. Closing archives the session; nothing is deleted.

struct ConversationsView: View {
    @Environment(\.theme) private var theme
    @Environment(AppModel.self) private var model
    @Environment(\.accessibilityReduceMotion) private var reduce
    let store: BenchStore
    let lab: LabStore
    let ref: String
    var onOpen: (String) -> Void

    @State private var sessions: [Session] = []
    @State private var selected: String?
    @State private var query = ""
    @State private var failed: String?

    private var fake: Bool {
        #if DEBUG
        model.fakeConversations
        #else
        false
        #endif
    }
    private var unitName: String { lab.find(ref)?.name ?? "it" }
    /// Made-up ones (debug pictures) live in their seeded session models, answered there.
    private var approvals: [Approval] {
        fake ? sessions.flatMap { SessionModel.of(sessionId: $0.id, store: store).approvals } : store.approvals
    }

    /// The list as last read, kept current by the store: a reply sent here turns its
    /// conversation to Working at once, in the header and in the list alike.
    private var live: [Session] { withLiveState(sessions) { store.session($0) } }

    var body: some View {
        let sessions = live
        let chosen = sessions.first { $0.id == selected }
        let spec = ConversationsSpec.of(ConversationsInput(unitName: unitName, sessions: sessions, approvals: approvals,
                                                           selected: selected, query: query, now: Date()))
        HStack(spacing: 0) {
            list(spec)
                .frame(width: LabSize.list)
                .uiCheck("conversations.list", text: "Conversations")
            Rectangle().fill(theme.colors.fill(0.08)).frame(width: LabSize.hairline)
            pane(spec, chosen)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .uiCheck("conversations.pane", text: spec.element("pane")?.text ?? "")
        }
        .background(theme.colors.bg)
        .navigationTitle("Conversations")
        .task(id: ref) { await load() }
        .onChange(of: model.fakeConversations) { _, _ in Task { await load() } }
    }

    // MARK: the list

    private func list(_ s: ScreenSpec) -> some View {
        VStack(alignment: .leading, spacing: Space.md) {
            HStack(spacing: Space.sm) {
                Image(systemName: "magnifyingglass").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
                TextField(s.element("search")?.text ?? "", text: $query).textFieldStyle(.plain).font(.bench(TypeScale.md))
            }
            .padding(.horizontal, Space.md)
            .frame(height: LabSize.control)
            .background(theme.colors.fill(0.06), in: Capsule())
            .uiCheck("conversations.search", text: "Search conversations")
            ScrollView {
                VStack(alignment: .leading, spacing: Space.xs) {
                    ForEach(s.items("list")) { e in
                        if e.role == .section {
                            Text(e.text).font(.bench(TypeScale.sm, .medium)).foregroundStyle(theme.colors.muted)
                                .padding(.horizontal, Space.sm + Space.half).padding(.top, Space.md).padding(.bottom, Space.xs)
                            ForEach(s.items("list:\(e.text)")) { row in
                                ConversationRow(element: row, action: s.items("hover:\(row.id.dropFirst(4))").first,
                                                on: row.target == "select:\(selected ?? "")") { t in tap(t) }
                            }
                        } else {
                            Text(e.text).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).padding(Space.sm)
                        }
                    }
                }
            }
        }
        .padding(Space.lg)
        .background(theme.colors.fill(0.02))
    }

    // MARK: the reading pane

    @ViewBuilder private func pane(_ s: ScreenSpec, _ chosen: Session?) -> some View {
        if let c = chosen, let st = s.element("pane:state") {
            VStack(spacing: 0) {
                // The state line and Close (or Reopen) share one row; the conversation's name
                // under them is a name, not the page's title (R15): xl, medium, at most two lines.
                VStack(alignment: .leading, spacing: Space.sm) {
                    HStack(spacing: Space.sm) {
                        LabGlyph(glyph: st.glyph ?? .done, size: LabSize.glyphSmall)
                        Text(st.text).font(.bench(TypeScale.md, st.type.weight)).foregroundStyle(st.tone.color(theme))
                        if let m = st.secondary.first { Text(m).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted) }
                        Spacer(minLength: Space.md)
                        if let b = s.element("pane:reopen") ?? s.element("pane:close") {
                            Button(b.text) { tap(b.target) }.buttonStyle(TonalButton(height: LabSize.controlLarge))
                        }
                    }
                    if let t = s.element("pane:title") {
                        Text(t.text).font(.bench(TypeScale.xl, t.type.weight)).foregroundStyle(theme.colors.text)
                            .lineLimit(2).truncationMode(.tail)
                            .fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                // The session thread's own column (680 inside the composer's 720), so the
                // header, the messages and the composer share one left edge.
                .padding(.horizontal, Space.lg + Space.xs)
                .frame(maxWidth: LabSize.composer)
                .padding(.horizontal, Space.xxl + Space.sm)
                .frame(maxWidth: .infinity)
                .padding(.top, Space.xl)
                .padding(.bottom, Space.lg + Space.xs)
                LabRule()
                SessionView(store: store, sessionId: c.id, embedded: true,
                            context: s.element("pane:context")?.text,
                            placeholder: s.element("pane:reply")?.text,
                            closedNote: s.element("pane:closed")?.text)
                    .overlay(alignment: .top) { if let failed { LabNotice(text: failed).padding(Space.lg) } }
            }
            .id(c.id)
        } else {
            VStack(spacing: Space.sm) {
                Image(systemName: "bubble.left.and.bubble.right").font(.bench(TypeScale.xxl)).foregroundStyle(theme.colors.muted)
                Text(s.items("list").first { $0.role == .meta }?.text ?? s.element("pane:none")?.text ?? "")
                    .font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted)
            }
        }
    }

    // MARK: acting

    private func tap(_ target: String?) {
        guard let t = target, let colon = t.firstIndex(of: ":") else { return }
        let verb = String(t[..<colon]), id = String(t[t.index(after: colon)...])
        switch verb {
        case "select": withAnimation(labMotion(Motion.fast, reduce: reduce)) { selected = id }
        case "close": archive(id, true)
        case "reopen": archive(id, false)
        default: break
        }
    }

    private func archive(_ id: String, _ on: Bool) {
        failed = nil
        if fake {
            if let i = sessions.firstIndex(where: { $0.id == id }) { sessions[i].archived_at = on ? LabDate.iso(Date()) : nil }
            return
        }
        Task { @MainActor in
            do {
                try await store.api.archive(id, on)
                await load()
            } catch { failed = error.shown ?? "That did not work." }
        }
    }

    private func load() async {
        #if DEBUG
        if model.fakeConversations {
            let u = lab.find(ref)
            let made = FakeConversations.sessions(unitId: u?.id ?? ref)
            // Seeded before the session view opens them, so none of them reaches the server.
            for c in made {
                SessionModel.of(sessionId: c.id, store: store)
                    .seed(FakeConversations.events(c.id), session: c, approvals: FakeConversations.approvals.filter { $0.session_id == c.id })
            }
            sessions = made
            if selected == nil || !sessions.contains(where: { $0.id == selected }) { selected = model.conversationSelection ?? sessions.first?.id }
            model.conversationSelection = nil
            return
        }
        #endif
        if let s = try? await lab.api.unitSessions(ref) { sessions = s }
        if let want = model.conversationSelection { selected = want; model.conversationSelection = nil }
        if selected == nil {
            selected = sessions.first { conversationState($0, approvals: store.approvals).isOpen }?.id ?? sessions.first?.id
        }
    }
}

/// A row in the list: its glyph, title and state; Close (or Reopen) on hover.
private struct ConversationRow: View {
    @Environment(\.theme) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduce
    let element: SpecElement
    let action: SpecElement?
    let on: Bool
    let tap: (String?) -> Void
    @State private var hover = false

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: theme.radiusSm, style: .continuous)
        HStack(spacing: Space.md) {
            LabGlyph(glyph: element.glyph ?? .done, size: LabSize.glyphSmall)
            VStack(alignment: .leading, spacing: Space.half) {
                Text(element.text).font(.bench(TypeScale.md, element.type.weight))
                    .foregroundStyle(element.tone == .muted ? theme.colors.muted : theme.colors.text).lineLimit(1)
                Text(element.secondary.first ?? "").font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).lineLimit(1)
            }
            Spacer(minLength: Space.xs)
            if hover, let action {
                Button(action.text) { tap(action.target) }.buttonStyle(TonalButton(height: LabSize.chip)).transition(.opacity)
            }
        }
        .padding(.horizontal, Space.sm + Space.half)
        .padding(.vertical, Space.sm + Space.half)
        .background(on ? theme.colors.surface1 : hover ? theme.colors.fill(0.06) : .clear, in: shape)
        .overlay(shape.strokeBorder(theme.colors.fill(on ? 0.16 : 0)))
        .shadow(color: .black.opacity(on && !theme.dark ? 0.05 : 0), radius: LabSize.shadow, y: LabSize.shadowY)
        .contentShape(shape)
        .onTapGesture { tap(element.target) }
        .onHover { hover = $0 }
        .animation(labMotion(Motion.fast, reduce: reduce), value: hover)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
    }
}

#if DEBUG
/// Debug builds only: made-up conversations, so the pictures of Conversations never start a
/// real one on the test server (`bench://go?to=conversations:<ref>&fake=1`).
enum FakeConversations {
    private static func iso(_ minutesAgo: Double) -> String { LabDate.iso(Date().addingTimeInterval(-minutesAgo * 60)) }

    static func sessions(unitId: String) -> [Session] {
        let rows: [[String: Any]] = [
            ["id": "fake-run", "title": "Why was the proposal made three times?", "status": "running", "created_at": iso(4), "updated_at": iso(1),
             "model_id": "claude-opus-5-5", "unit_context": ["notes": true, "checks": 3, "events": 20]],
            ["id": "fake-wait", "title": "Why is the launch stream silent?", "status": "waiting", "created_at": iso(38), "updated_at": iso(30),
             "model_id": "claude-opus-5-5", "unit_context": ["notes": true, "checks": 3, "events": 20],
             "last_said": "I can make the stream retry on that error and start it again. May I?"],
            ["id": "fake-done", "title": "What has the state of the node been today? Did we get any fills overnight, and is the reserve still above ten dollars?", "status": "idle", "created_at": iso(60 * 14), "updated_at": iso(60 * 13),
             "model_id": "claude-opus-5-5", "unit_context": ["notes": true, "checks": 3, "events": 20],
             "last_said": "A quiet week: 41 signals, 6 paper trades, up a little."],
            ["id": "fake-closed", "title": "Change the max position to $20", "status": "idle", "created_at": iso(60 * 24 * 10), "updated_at": iso(60 * 24 * 10),
             "archived_at": iso(60 * 24 * 10), "model_id": "claude-opus-5-5"],
            ["id": "fake-closed-2", "title": "Set up the multichain recorder", "status": "idle", "created_at": iso(60 * 24 * 15), "updated_at": iso(60 * 24 * 15),
             "archived_at": iso(60 * 24 * 15)],
        ]
        return rows.compactMap { r in
            var r = r
            r["project_id"] = NSNull()
            r["unit_id"] = unitId
            guard let d = try? JSONSerialization.data(withJSONObject: r) else { return nil }
            return try? JSONDecoder().decode(Session.self, from: d)
        }
    }

    static var approvals: [Approval] {
        let r: [String: Any] = ["id": "fake-approval", "session_id": "fake-wait", "tool": "Bash",
                                "title": "Meme hunter asks to change the Launch stream job",
                                "reason": "Retry when the websocket closes with 1008, then start the stream. Restarts and changes ask you first.",
                                "input": ["command": "bench part restart launch-stream"]]
        guard let d = try? JSONSerialization.data(withJSONObject: r), let a = try? JSONDecoder().decode(Approval.self, from: d) else { return [] }
        return [a]
    }

    static func events(_ id: String) -> [SessionEvent] {
        let ask: String
        let said: [String]
        switch id {
        case "fake-run":
            // Working: its first step done, the second still running, no reply yet.
            let rows: [[String: Any]] = [
                ["id": 1, "session_id": id, "kind": "user", "data": ["text": "Why was the proposal made three times?"]],
                ["id": 2, "session_id": id, "kind": "assistant", "data": ["content": [["type": "tool_use", "id": "t1", "name": "Read", "input": ["file_path": "the proposals log"]]]]],
                ["id": 3, "session_id": id, "kind": "tool_result", "data": ["results": [["tool_use_id": "t1", "content": "ok"]]]],
                ["id": 4, "session_id": id, "kind": "assistant", "data": ["content": [["type": "tool_use", "id": "t2", "name": "Grep", "input": ["pattern": "repost"]]]]],
            ]
            return rows.compactMap { r in
                guard let d = try? JSONSerialization.data(withJSONObject: r) else { return nil }
                return try? JSONDecoder().decode(SessionEvent.self, from: d)
            }
        case "fake-wait":
            ask = "Why is the launch stream silent?"
            said = ["The stream job stopped on 30 November at 02:14, after the websocket closed with a 1008 policy error. The job exits on that code instead of retrying, so it never came back.",
                    "The scanner and the trader still run on their 2-minute schedule. Only the live launch feed is missing.",
                    "I can make the stream retry on that code and start it again. That changes a job, so I need your approval."]
        case "fake-done":
            ask = "What has the state of the node been today? Did we get any fills overnight, and is the reserve still above ten dollars?"
            said = ["A quiet week: 41 signals, 6 paper trades, up a little. The stream gap is the only problem."]
        default:
            ask = "Change the max position to $20"
            said = ["Done. The trader now caps each position at $20. I wrote the rule into the notes so the next conversation starts from it."]
        }
        var out: [[String: Any]] = [
            ["id": 1, "session_id": id, "kind": "user", "data": ["text": ask]],
            ["id": 2, "session_id": id, "kind": "assistant", "data": ["content": [["type": "tool_use", "id": "t1", "name": "Read", "input": ["file_path": "the stream log"]]]]],
            ["id": 3, "session_id": id, "kind": "tool_result", "data": ["results": [["tool_use_id": "t1", "content": "ok"]]]],
            ["id": 4, "session_id": id, "kind": "assistant", "data": ["content": said.map { ["type": "text", "text": $0] }]],
        ]
        if id != "fake-wait" { out.append(["id": 5, "session_id": id, "kind": "result", "data": ["is_error": false, "duration_ms": 42000]]) }
        return out.compactMap { r in
            guard let d = try? JSONSerialization.data(withJSONObject: r) else { return nil }
            return try? JSONDecoder().decode(SessionEvent.self, from: d)
        }
    }
}
#endif
