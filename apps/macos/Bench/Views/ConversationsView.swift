import SwiftUI

// A System's conversations (Design-brief.md, "View: Conversations", Mac): the list on the
// left (search, Open, Done, Closed; Close on hover) and the selected conversation on the
// right: its state, when it started and the model, Close conversation or Reopen; under the
// first message what it started from; a request for the person's yes in place; the reply box
// at the foot. A closed one is read-only. Closing archives the session; nothing is deleted.
// The transcript is the session view's own (Transcript, UserMessage, TurnView).

struct ConversationsView: View {
    @Environment(\.theme) private var theme
    @Environment(AppModel.self) private var model
    @Environment(\.accessibilityReduceMotion) private var reduce
    let store: BenchStore
    let lab: LabStore
    let ref: String
    var onOpen: (String) -> Void

    @State private var sessions: [Session] = []
    @State private var fakeApprovals: [Approval] = []
    @State private var selected: String?
    @State private var query = ""
    @State private var reply = ""
    @State private var failed: String?
    @FocusState private var replying: Bool

    private var fake: Bool {
        #if DEBUG
        model.fakeConversations
        #else
        false
        #endif
    }
    private var unitName: String { lab.find(ref)?.name ?? "it" }
    private var approvals: [Approval] { fake ? fakeApprovals : store.approvals }

    var body: some View {
        let chosen = sessions.first { $0.id == selected }
        let spec = ConversationsSpec.of(ConversationsInput(unitName: unitName, sessions: sessions, approvals: approvals,
                                                           selected: selected, query: query, modelLabel: chosen.flatMap(modelLabel), now: Date()))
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

    private func modelLabel(_ s: Session) -> String? {
        guard let id = s.model_id else { return nil }
        return store.providers.flatMap(\.models).first { $0.id == id }?.label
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
                HStack(alignment: .top, spacing: Space.lg) {
                    VStack(alignment: .leading, spacing: Space.sm) {
                        HStack(spacing: Space.sm) {
                            LabGlyph(glyph: st.glyph ?? .done, size: LabSize.glyphSmall)
                            Text(st.text).font(.bench(TypeScale.md, st.type.weight)).foregroundStyle(st.tone.color(theme))
                            if let m = st.secondary.first { Text(m).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted) }
                        }
                        Text(s.element("pane:title")?.text ?? "").font(.benchTitle).foregroundStyle(theme.colors.text)
                            .lineLimit(2)
                    }
                    Spacer(minLength: Space.md)
                    if let b = s.element("pane:reopen") ?? s.element("pane:close") {
                        Button(b.text) { tap(b.target) }.buttonStyle(TonalButton(height: LabSize.controlLarge))
                    }
                }
                .padding(.horizontal, Space.xxl + Space.sm)
                .padding(.top, Space.xl)
                .padding(.bottom, Space.lg + Space.xs)
                LabRule()
                ScrollView {
                    VStack(alignment: .leading, spacing: Space.lg) {
                        if let failed { LabNotice(text: failed) }
                        ConversationTranscript(store: store, session: c, fake: fake, context: s.element("pane:context")?.text)
                        ForEach(s.items("approvals")) { a in approvalCard(a, s) }
                    }
                    .frame(maxWidth: LabSize.reading, alignment: .leading)
                    .padding(.horizontal, Space.xxl + Space.sm)
                    .padding(.vertical, Space.xl)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                if let closed = s.element("pane:closed") {
                    Text(closed.text).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(Space.lg)
                        .background(theme.colors.fill(0.06), in: RoundedRectangle(cornerRadius: theme.radiusSm))
                        .frame(maxWidth: LabSize.reading, alignment: .leading)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, Space.xxl + Space.sm)
                        .padding(.bottom, Space.lg)
                } else if let r = s.element("pane:reply") {
                    // The message column's own leading edge and width.
                    replyBox(r.text, c)
                        .frame(maxWidth: LabSize.reading, alignment: .leading)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, Space.xxl + Space.sm)
                        .padding(.bottom, Space.lg)
                }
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

    private func approvalCard(_ a: SpecElement, _ s: ScreenSpec) -> some View {
        let id = String(a.id.dropFirst("approval:".count))
        return VStack(alignment: .leading, spacing: Space.sm) {
            Text(a.text).font(.bench(TypeScale.md, a.type.weight)).foregroundStyle(theme.colors.text)
            ForEach(a.secondary, id: \.self) { Text($0).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.text.opacity(0.82)) }
            HStack(spacing: Space.sm) {
                ForEach(s.items("approval:\(id)")) { b in
                    Button(b.text) { tap(b.target) }.actionButton(primary: b.role == .primaryAction, height: LabSize.controlLarge)
                }
            }
            .padding(.top, Space.sm)
        }
        .padding(Space.lg + Space.xs)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(theme.colors.surface1, in: RoundedRectangle(cornerRadius: theme.radius, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: theme.radius, style: .continuous).strokeBorder(theme.colors.accent.opacity(0.4)))
    }

    private func replyBox(_ placeholder: String, _ c: Session) -> some View {
        let shape = RoundedRectangle(cornerRadius: theme.radius, style: .continuous)
        return VStack(alignment: .leading, spacing: Space.md) {
            TextField(placeholder, text: $reply, axis: .vertical)
                .textFieldStyle(.plain).font(.bench(TypeScale.lg)).lineLimit(1...6)
                .focused($replying)
            HStack(spacing: Space.sm) {
                Text("/").font(.benchMono(TypeScale.xs, .medium)).foregroundStyle(theme.colors.muted)
                    .frame(width: LabSize.chip - Space.sm, height: LabSize.chip - Space.sm)
                    .background(theme.colors.fill(0.08), in: Capsule())
                    .help("Its own commands")
                Spacer()
                if let m = modelLabel(c) {
                    Text(m).font(.bench(TypeScale.sm)).padding(.horizontal, Space.md - Space.xs)
                        .frame(height: LabSize.control).background(theme.colors.fill(0.06), in: Capsule())
                }
                Button { send(c) } label: {
                    HStack(spacing: Space.xs + Space.half) { Text("Send"); Text("⌘↵").font(.bench(TypeScale.xs)).opacity(0.62) }
                }
                .buttonStyle(PrimaryButton(height: LabSize.control))
                .disabled(reply.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                .keyboardShortcut(.return, modifiers: .command)
            }
        }
        .padding(.horizontal, Space.lg + Space.xs)
        .padding(.vertical, Space.md + Space.half)
        .background(theme.colors.surface1, in: shape)
        .overlay(shape.strokeBorder(replying ? theme.colors.accent.opacity(0.82) : theme.colors.fill(0.12), lineWidth: replying ? LabSize.ring - 0.5 : LabSize.hairline))
        .shadow(color: .black.opacity(theme.dark ? 0 : 0.1), radius: LabSize.shadowLift, y: LabSize.shadowYLift)
    }

    // MARK: acting

    private func tap(_ target: String?) {
        guard let t = target, let colon = t.firstIndex(of: ":") else { return }
        let verb = String(t[..<colon]), id = String(t[t.index(after: colon)...])
        switch verb {
        case "select": withAnimation(labMotion(Motion.fast, reduce: reduce)) { selected = id }
        case "close": archive(id, true)
        case "reopen": archive(id, false)
        case "allow", "always", "deny": answer(id, verb)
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

    private func answer(_ id: String, _ verb: String) {
        let body: [String: Any] = verb == "deny" ? ["allow": false, "message": "The person said no. Do not take that step; ask them what to do instead."]
            : verb == "always" ? ["allow": true, "always": true] : ["allow": true]
        if fake { fakeApprovals.removeAll { $0.id == id }; return }
        guard let a = store.approvals.first(where: { $0.id == id }) else { return }
        Task { @MainActor in
            do { try await store.answer(a, body) } catch { failed = error.shown ?? "That did not work." }
        }
    }

    private func send(_ c: Session) {
        let text = reply.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        if fake { reply = ""; return }
        Task { @MainActor in
            if await SessionModel.of(sessionId: c.id, store: store).send(text) { reply = "" }
        }
    }

    private func load() async {
        #if DEBUG
        if model.fakeConversations {
            let u = lab.find(ref)
            sessions = FakeConversations.sessions(unitId: u?.id ?? ref)
            fakeApprovals = FakeConversations.approvals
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

/// The conversation itself, drawn as the session view draws it, with what it started from
/// under the first message.
private struct ConversationTranscript: View {
    @Environment(\.theme) private var theme
    let store: BenchStore
    let session: Session
    let fake: Bool
    let context: String?
    @State private var model: SessionModel?

    var body: some View {
        // A stack, not a Group: an empty Group never appears, so its task would never run.
        VStack(alignment: .leading, spacing: 0) {
            if let m = model {
                let blocks = drawn(m)
                if m.loading && blocks.isEmpty {
                    TranscriptSkeleton()
                } else {
                    VStack(alignment: .leading, spacing: Space.lg) {
                        let firstUser = blocks.first { if case .user = $0 { true } else { false } }?.id
                        ForEach(blocks) { b in
                            switch b {
                            case .user(let r):
                                if case .user(let id, let text, let attachments) = r {
                                    UserMessage(id: id, text: text, attachments: attachments, model: m)
                                    if b.id == firstUser, let context {
                                        Text(context).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
                                            .frame(maxWidth: .infinity, alignment: .trailing)
                                    }
                                }
                            case .turn(let id, let steps, let reply, let label, let ok, let cost):
                                TurnView(steps: steps, reply: reply, label: label, ok: ok, cost: cost,
                                         live: session.status == "running" && b.id == blocks.last?.id, cwd: session.cwd ?? "", model: m, id: id)
                            case .note(let r):
                                RowView(row: r, cwd: session.cwd ?? "", model: m)
                            }
                        }
                    }
                }
            }
        }
        .task(id: session.id) { await start() }
    }

    /// The blocks to draw: the session's own, or (debug builds) the made-up ones.
    private func drawn(_ m: SessionModel) -> [Block] {
        #if DEBUG
        if fake { return Transcript.blocks(Transcript.rows(FakeConversations.events(session.id))) }
        #endif
        return m.blocks
    }

    private func start() async {
            let m = SessionModel.of(sessionId: session.id, store: store)
            #if DEBUG
            if fake { m.seed(FakeConversations.events(session.id)) } else { m.open() }
            #else
            m.open()
            #endif
            model = m
    }
}

#if DEBUG
/// Debug builds only: made-up conversations, so the pictures of Conversations never start a
/// real one on the test server (`bench://go?to=conversations:<ref>&fake=1`).
enum FakeConversations {
    private static func iso(_ minutesAgo: Double) -> String { LabDate.iso(Date().addingTimeInterval(-minutesAgo * 60)) }

    static func sessions(unitId: String) -> [Session] {
        let rows: [[String: Any]] = [
            ["id": "fake-wait", "title": "Why is the launch stream silent?", "status": "waiting", "created_at": iso(38), "updated_at": iso(30),
             "model_id": "claude-opus-5-5", "unit_context": ["notes": true, "checks": 3, "events": 20],
             "last_said": "I can make the stream retry on that error and start it again. May I?"],
            ["id": "fake-done", "title": "How did it do this week?", "status": "idle", "created_at": iso(60 * 14), "updated_at": iso(60 * 13),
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
                                "reason": "Retry when the websocket closes with 1008, then start the stream. Restarts and changes ask you first."]
        guard let d = try? JSONSerialization.data(withJSONObject: r), let a = try? JSONDecoder().decode(Approval.self, from: d) else { return [] }
        return [a]
    }

    static func events(_ id: String) -> [SessionEvent] {
        let ask: String
        let said: [String]
        switch id {
        case "fake-wait":
            ask = "Why is the launch stream silent?"
            said = ["The stream job stopped on 30 November at 02:14, after the websocket closed with a 1008 policy error. The job exits on that code instead of retrying, so it never came back.",
                    "The scanner and the trader still run on their 2-minute schedule. Only the live launch feed is missing.",
                    "I can make the stream retry on that code and start it again. That changes a job, so I need your approval."]
        case "fake-done":
            ask = "How did it do this week?"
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
