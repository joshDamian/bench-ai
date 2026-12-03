import MarkdownUI
import SwiftUI

/// Parsed Markdown, kept by its text. `Markdown(String)` parses again every time a view is
/// made, and the thread makes every reply's view again each time a session is opened.
@MainActor
enum ParsedMarkdown {
    private final class Box { let content: MarkdownContent; init(_ c: MarkdownContent) { content = c } }
    private static let cache: NSCache<NSString, Box> = { let c = NSCache<NSString, Box>(); c.countLimit = 400; return c }()

    static func of(_ text: String) -> MarkdownContent {
        let key = text as NSString
        if let hit = cache.object(forKey: key) { return hit.content }
        let content = MarkdownContent(text)
        cache.setObject(Box(content), forKey: key)
        return content
    }
}

/// Claude's replies, typeset for reading: 14.5pt with generous leading, headings that
/// step down clearly, roomy lists, code and tables on tonal wells.
struct BenchMarkdown: View {
    @Environment(\.theme) private var theme
    @Environment(\.findQuery) private var find
    @Environment(\.findCurrent) private var current
    let text: String
    /// Text still streaming in changes at every flush: kept, it would push finished replies out.
    var cached = true

    var body: some View {
        let c = theme.colors
        let shown = find.isEmpty ? text : FindMark.mark(text, find)
        Markdown(cached ? ParsedMarkdown.of(shown) : MarkdownContent(shown))
            .markdownCodeSyntaxHighlighter(BenchHighlighter(dark: theme.dark, base: c.wellText))
            .markdownTextStyle { FontFamily(.custom(BenchFont.reading)); ForegroundColor(c.text); FontSize(15) }
            // While a search is on, matches arrive as ~~ ~~ and are drawn as highlights;
            // otherwise strikethrough is strikethrough.
            .markdownTextStyle(\.strikethrough) {
                if find.isEmpty {
                    StrikethroughStyle(.single)
                } else if current {
                    BackgroundColor(c.warn); ForegroundColor(Color.black.opacity(0.85))
                } else {
                    BackgroundColor(c.warn.opacity(0.3))
                }
            }
            .markdownTextStyle(\.code) {
                FontFamily(.custom(BenchFont.mono)); FontSize(.em(0.86))
                ForegroundColor(c.text); BackgroundColor(c.fill(0.08))
            }
            .markdownTextStyle(\.strong) { FontWeight(.semibold) }
            .markdownTextStyle(\.link) { ForegroundColor(Color(nsColor: .linkColor)) }  // macOS's link blue, whatever the accent
            .markdownBlockStyle(\.paragraph) { b in
                b.label.relativeLineSpacing(.em(0.42)).markdownMargin(top: 0, bottom: 12)
            }
            .markdownBlockStyle(\.heading1) { b in
                b.label.markdownTextStyle { FontSize(21); FontWeight(.semibold) }
                    .relativeLineSpacing(.em(0.15)).markdownMargin(top: 22, bottom: 10)
            }
            .markdownBlockStyle(\.heading2) { b in
                b.label.markdownTextStyle { FontSize(18); FontWeight(.semibold) }
                    .relativeLineSpacing(.em(0.15)).markdownMargin(top: 20, bottom: 8)
            }
            .markdownBlockStyle(\.heading3) { b in
                b.label.markdownTextStyle { FontSize(15.5); FontWeight(.semibold) }
                    .markdownMargin(top: 16, bottom: 6)
            }
            .markdownBlockStyle(\.heading4) { b in
                b.label.markdownTextStyle { FontSize(14.5); FontWeight(.semibold) }
                    .markdownMargin(top: 14, bottom: 4)
            }
            .markdownBlockStyle(\.listItem) { b in b.label.markdownMargin(top: 4, bottom: 4) }
            .markdownBlockStyle(\.blockquote) { b in
                b.label
                    .markdownTextStyle { ForegroundColor(c.muted) }
                    .padding(.leading, 14)
                    .overlay(alignment: .leading) { RoundedRectangle(cornerRadius: 1.5).fill(c.fill(0.2)).frame(width: 3) }
                    .markdownMargin(top: 4, bottom: 12)
            }
            .markdownBlockStyle(\.codeBlock) { b in
                VStack(alignment: .leading, spacing: 0) {
                    HStack {
                        Text(b.language?.isEmpty == false ? b.language! : "code").font(.system(size: 11)).foregroundStyle(c.muted)
                        Spacer()
                        CopyButton(text: b.content)
                    }
                    .padding(.horizontal, 12).frame(height: 30)
                    Rectangle().fill(c.fill(0.06)).frame(height: 1)
                    ScrollView(.horizontal, showsIndicators: false) {
                        b.label
                            .markdownTextStyle { FontFamily(.custom(BenchFont.mono)); FontSize(12.5) }
                            .relativeLineSpacing(.em(0.3))
                            .padding(12)
                    }
                }
                .background(c.wellBg, in: RoundedRectangle(cornerRadius: 10))
                .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(c.fill(0.07)))
                .markdownMargin(top: 4, bottom: 14)
            }
            .markdownBlockStyle(\.table) { b in
                b.label
                    .markdownTableBorderStyle(.init(color: c.fill(0.1)))
                    .markdownTableBackgroundStyle(.alternatingRows(.clear, c.fill(0.03), header: c.fill(0.06)))
                    .markdownMargin(top: 4, bottom: 14)
            }
            .markdownBlockStyle(\.tableCell) { b in
                b.label
                    .markdownTextStyle { FontWeight(b.row == 0 ? .semibold : .regular); FontSize(13.5) }
                    .padding(.horizontal, 10).padding(.vertical, 7)
                    .relativeLineSpacing(.em(0.25))
            }
            .markdownBlockStyle(\.thematicBreak) { _ in
                Rectangle().fill(c.fill(0.1)).frame(height: 1).markdownMargin(top: 12, bottom: 12)
            }
            .textSelection(.enabled)
    }
}

/// Copies a code block, and says so for a moment.
struct CopyButton: View {
    @Environment(\.theme) private var theme
    let text: String
    @State private var done = false

    var body: some View {
        Button {
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(text, forType: .string)
            done = true
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { done = false }
        } label: {
            Label(done ? "Copied" : "Copy", systemImage: done ? "checkmark" : "doc.on.doc")
                .font(.system(size: 11)).foregroundStyle(theme.colors.muted)
        }
        .buttonStyle(.plain)
    }
}

/// Your message: a soft bubble; on hover, Edit & resend, Copy and when you sent it.
struct UserMessage: View {
    @Environment(\.theme) private var theme
    let id: String
    let text: String
    let attachments: [String]
    let model: SessionModel
    @State private var hover = false

    var body: some View {
        VStack(alignment: .trailing, spacing: 3) {
            HStack {
                Spacer(minLength: 0)
                VStack(alignment: .leading, spacing: Space.xs) {
                    if !attachments.isEmpty {
                        HStack { ForEach(attachments, id: \.self) { Pill(text: $0, color: theme.colors.info) } }
                    }
                    if !text.isEmpty { BenchMarkdown(text: text) }
                }
                .padding(.horizontal, 15)
                .padding(.vertical, 10)
                .background(theme.colors.fill(theme.dark ? 0.07 : 0.05), in: UnevenRoundedRectangle(topLeadingRadius: 18, bottomLeadingRadius: 18, bottomTrailingRadius: 6, topTrailingRadius: 18))
                .frame(maxWidth: 520, alignment: .trailing)
            }
            HoverActions(items: [
                ("Edit & resend", { model.editDraft = text }),
                ("Copy", { NSPasteboard.general.clearContents(); NSPasteboard.general.setString(text, forType: .string) }),
            ], trailing: model.time(of: id).map(TurnTime.clock))
            .opacity(hover ? 1 : 0)
        }
        .contentShape(Rectangle())
        .onHover { hover = $0 }
    }
}

struct RowView: View {
    @Environment(\.theme) private var theme
    let row: Row
    let cwd: String
    let model: SessionModel

    var body: some View {
        switch row {
        case .user(let id, let text, let attachments):
            UserMessage(id: id, text: text, attachments: attachments, model: model)
        case .text(_, let text, let sub):
            BenchMarkdown(text: text).padding(.leading, sub ? Space.lg : 0)
        case .thinking(let id, let eventId, let index, let length, let text):
            Disclosure(head: { Text("Thinking" + (length > 0 ? " · \(length) characters" : "")).foregroundStyle(theme.colors.muted) },
                       onOpen: { model.openThinking(id: id, eventId: eventId, index: index) }) {
                let body = text ?? model.thinking[id]
                if let body, !body.isEmpty { BenchMarkdown(text: body) } else { Text("Loading…").foregroundStyle(theme.colors.muted) }
            }
        case .tools(_, let calls, let sub):
            ToolRunView(calls: calls, cwd: cwd).padding(.leading, sub ? Space.lg : 0)
        case .turnEnd(_, let ok, let label, let reply, _):
            HStack {
                Text(label).font(.system(size: TypeScale.xs, weight: .medium)).foregroundStyle(ok ? theme.colors.muted : theme.colors.bad)
                Spacer()
                if !reply.isEmpty {
                    Button { NSPasteboard.general.clearContents(); NSPasteboard.general.setString(reply, forType: .string) } label: {
                        Image(systemName: "doc.on.doc")
                    }
                    .buttonStyle(.borderless)
                    .foregroundStyle(theme.colors.muted)
                    .help("Copy reply")
                }
            }
        case .system(_, let text, let tone):
            Text(text)
                .font(.system(size: TypeScale.sm))
                .foregroundStyle(tone == .bad ? theme.colors.bad : tone == .info ? theme.colors.info : theme.colors.muted)
                .textSelection(.enabled)
        case .check(_, let ok, let head, let command, let output):
            Disclosure(head: {
                Pill(text: head, color: ok ? theme.colors.good : theme.colors.bad)
                Text(command).font(BenchFont.mono(TypeScale.sm)).lineLimit(1)
            }) { CodeBlock(text: output) }
        }
    }
}

/// One turn as the design draws it: "› Worked for 2m 54s · 14 steps", the reply, then
/// its cost and a copy button. While it runs, the line is the step in progress.
struct TurnView: View {
    @Environment(\.theme) private var theme
    let steps: [Row]
    let reply: String
    let label: String?
    let ok: Bool
    let cost: String?
    let live: Bool
    let cwd: String
    let model: SessionModel
    var id: String = ""
    @State private var open = false
    @State private var hover = false

    var body: some View {
        let count = Transcript.stepCount(steps)
        let done = label != nil
        let changed = TurnChanges.of(steps, cwd: cwd)
        let prose = done ? [] : steps.compactMap { r -> String? in if case .text(_, let t, false) = r { t } else { nil } }
        VStack(alignment: .leading, spacing: 10) {
            if live && !done {
                ActivityStrip(steps: steps, cwd: cwd, since: model.store.runningSince[model.sessionId])
            } else if done || count > 0 {
                Button { withAnimation(.easeOut(duration: 0.15)) { open.toggle() } } label: {
                    HStack(spacing: Space.sm) {
                        if live && !done, let current = steps.reversed().lazy.compactMap({ r -> ToolCall? in
                            if case .tools(_, let c, _) = r { c.last(where: \.pending) } else { nil } }).first {
                            LiveDot()
                            Text("Running").foregroundStyle(theme.colors.text.opacity(0.8))
                            Text(Transcript.headline(current, cwd: cwd))
                                .font(BenchFont.mono(TypeScale.sm))
                                .lineLimit(1).truncationMode(.middle)
                            Text("· step \(count)").fixedSize()
                        } else if live && !done {
                            LiveDot()
                            Text("Working · step \(count)")
                        } else {
                            Image(systemName: "chevron.right")
                                .font(.system(size: 9, weight: .semibold))
                                .rotationEffect(.degrees(open ? 90 : 0))
                            let files = changed.count
                            Text([label, count > 0 ? "\(count) step\(count == 1 ? "" : "s")" : nil, files > 0 ? "\(files) file\(files == 1 ? "" : "s")" : nil].compactMap { $0 }.joined(separator: " · "))
                                .foregroundStyle(ok ? theme.colors.muted : theme.colors.bad)
                        }
                    }
                    .font(.system(size: TypeScale.sm))
                    .foregroundStyle(theme.colors.muted)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            if open {
                VStack(alignment: .leading, spacing: Space.sm) {
                    ForEach(steps) { r in
                        switch r {
                        case .tools(_, let calls, _): ForEach(calls) { ToolCallView(call: $0, cwd: cwd) }
                        default: RowView(row: r, cwd: cwd, model: model)
                        }
                    }
                }
                .padding(.leading, Space.lg)
                .overlay(alignment: .leading) { Rectangle().fill(theme.colors.line).frame(width: 1) }
            }
            ForEach(Array(prose.enumerated()), id: \.offset) { _, t in BenchMarkdown(text: t) }
            if !reply.isEmpty { BenchMarkdown(text: reply) }
            if done {
                if !changed.isEmpty { ChangedFilesCard(files: changed) }
            }
            // Cost and actions only on hover: repeated on every turn they were noise.
            if done {
                HoverActions(items: footerItems, trailing: [cost, model.time(of: id).map(TurnTime.clock)].compactMap { $0 }.joined(separator: " · "))
                    .padding(.leading, -7)
                    .opacity(hover ? 1 : 0)
            }
        }
        .contentShape(Rectangle())
        .onHover { hover = $0 }
    }
}

extension TurnView {
    /// Copy (when there's a reply) and Retry, for the hover row.
    var footerItems: [(String, () -> Void)] {
        var items: [(String, () -> Void)] = []
        let text = reply
        if !text.isEmpty { items.append(("Copy", { NSPasteboard.general.clearContents(); NSPasteboard.general.setString(text, forType: .string) })) }
        let m = model, turn = id
        items.append(("Retry", { m.retry(turn: turn) }))
        return items
    }
}

/// The accent dot with a soft ring: something is happening now.
struct LiveDot: View {
    @Environment(\.theme) private var theme
    var body: some View {
        Circle().fill(theme.colors.accent).frame(width: 7, height: 7)
            .background(Circle().fill(theme.colors.accent.opacity(0.25)).frame(width: 13, height: 13))
    }
}

/// A row that opens to show more.
struct Disclosure<Head: View, Content: View>: View {
    @Environment(\.theme) private var theme
    @ViewBuilder let head: () -> Head
    var flag: AnyView? = nil
    var onOpen: () -> Void = {}
    @ViewBuilder let content: () -> Content
    @State private var open = false

    init(@ViewBuilder head: @escaping () -> Head, flag: AnyView? = nil, onOpen: @escaping () -> Void = {}, @ViewBuilder content: @escaping () -> Content) {
        self.head = head
        self.flag = flag
        self.onOpen = onOpen
        self.content = content
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                withAnimation(.easeOut(duration: 0.15)) { open.toggle() }
                if open { onOpen() }
            } label: {
                HStack(spacing: Space.sm) {
                    Image(systemName: "chevron.right")
                        .rotationEffect(.degrees(open ? 90 : 0))
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(theme.colors.muted)
                    HStack(spacing: Space.sm) { head() }
                    Spacer(minLength: 0)
                    flag
                }
                .contentShape(Rectangle())
                .padding(Space.sm)
            }
            .buttonStyle(.plain)
            if open {
                content().padding([.horizontal, .bottom], Space.sm)
            }
        }
        .background(theme.colors.surface1, in: RoundedRectangle(cornerRadius: theme.radiusSm))
    }
}

/// What Claude did between two pieces of prose, folded to one quiet line. While it runs,
/// the line is the step in progress; open, it lists every step.
struct ToolRunView: View {
    @Environment(\.theme) private var theme
    let calls: [ToolCall]
    let cwd: String
    @State private var open = false

    var body: some View {
        let current = calls.last(where: \.pending)
        VStack(alignment: .leading, spacing: Space.sm) {
            Button { withAnimation(.easeOut(duration: 0.15)) { open.toggle() } } label: {
                HStack(spacing: Space.sm) {
                    Image(systemName: "chevron.right")
                        .font(.system(size: 9, weight: .semibold))
                        .rotationEffect(.degrees(open ? 90 : 0))
                    if let current {
                        StatusDot(status: "running")
                        Text(Transcript.headline(current, cwd: cwd))
                            .font(.system(size: TypeScale.sm, design: current.name == "Bash" ? .monospaced : .default))
                            .lineLimit(1)
                        Text("· step \(calls.filter { $0.name != "Thinking" }.count)")
                    } else {
                        Text(Transcript.summary(calls))
                        if calls.contains(where: \.failed) { Pill(text: "error", color: theme.colors.bad) }
                    }
                }
                .font(.system(size: TypeScale.sm))
                .foregroundStyle(theme.colors.muted)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if open {
                VStack(alignment: .leading, spacing: Space.xs) {
                    ForEach(calls) { ToolCallView(call: $0, cwd: cwd) }
                }
                .padding(.leading, Space.lg)
            }
        }
    }
}

struct RunFlag: View {
    @Environment(\.theme) private var theme
    let pending: Bool
    let failed: Bool
    var body: some View {
        if pending { StatusDot(status: "running") }
        else if failed { Pill(text: "error", color: theme.colors.bad) }
    }
}

struct ToolCallView: View {
    @Environment(\.theme) private var theme
    let call: ToolCall
    let cwd: String

    var body: some View {
        let i = call.input
        Disclosure(head: {
            Text(Transcript.headline(call, cwd: cwd))
                .font(.system(size: TypeScale.sm, design: call.name == "Bash" ? .monospaced : .default))
                .foregroundStyle(theme.colors.text)
                .lineLimit(2)
        }, flag: AnyView(RunFlag(pending: call.pending, failed: call.failed))) {
            VStack(alignment: .leading, spacing: Space.sm) {
                switch call.name {
                case "Edit", "MultiEdit":
                    let edits = call.name == "MultiEdit" ? i["edits"].array : [i]
                    MiniDiff(edits: edits.map { ($0["old_string"].string ?? "", $0["new_string"].string ?? "") })
                case "Write":
                    CodeBlock(text: i["content"].string ?? "")
                case "TodoWrite":
                    VStack(alignment: .leading, spacing: 2) {
                        ForEach(Array(i["todos"].array.enumerated()), id: \.offset) { _, t in
                            let st = t["status"].string
                            Text((st == "completed" ? "✓ " : st == "in_progress" ? "▸ " : "○ ") + (t["content"].string ?? ""))
                                .font(.system(size: TypeScale.sm))
                                .foregroundStyle(st == "completed" ? theme.colors.muted : theme.colors.text)
                        }
                    }
                case "Bash", "Read", "Glob", "Grep", "WebFetch", "WebSearch":
                    EmptyView()
                default:
                    if !i.object.isEmpty { CodeBlock(text: i.pretty) }
                }
                if let r = call.result, !r.text.isEmpty {
                    let lines = r.text.split(separator: "\n", omittingEmptySubsequences: false)
                    let text = lines.count > 300 ? lines.prefix(300).joined(separator: "\n") + "\n… \(lines.count - 300) more lines" : r.text
                    CodeBlock(text: text, color: r.isError ? theme.colors.bad : theme.colors.wellText)
                }
            }
        }
    }
}

struct CodeBlock: View {
    @Environment(\.theme) private var theme
    let text: String
    var color: Color? = nil

    var body: some View {
        ScrollView(.horizontal) {
            Text(text)
                .font(BenchFont.mono(TypeScale.sm))
                .foregroundStyle(color ?? theme.colors.wellText)
                .textSelection(.enabled)
                .fixedSize(horizontal: true, vertical: false)
                .padding(Space.sm)
        }
        .frame(maxHeight: 420)
        .background(theme.colors.wellBg, in: RoundedRectangle(cornerRadius: theme.radiusSm))
    }
}

struct MiniDiff: View {
    @Environment(\.theme) private var theme
    let edits: [(String, String)]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(edits.enumerated()), id: \.offset) { _, e in
                ForEach(Array(e.0.split(separator: "\n", omittingEmptySubsequences: false).enumerated()), id: \.offset) { _, l in
                    line("-" + l, theme.colors.bad)
                }
                ForEach(Array(e.1.split(separator: "\n", omittingEmptySubsequences: false).enumerated()), id: \.offset) { _, l in
                    line("+" + l, theme.colors.good)
                }
            }
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(theme.colors.wellBg, in: RoundedRectangle(cornerRadius: theme.radiusSm))
    }

    private func line(_ s: String, _ c: Color) -> some View {
        Text(s)
            .font(BenchFont.mono(TypeScale.sm))
            .foregroundStyle(c)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(c.opacity(0.10))
            .textSelection(.enabled)
    }
}

struct Pill: View {
    let text: String
    let color: Color
    var body: some View {
        Text(text)
            .font(.system(size: TypeScale.xs, weight: .medium))
            .foregroundStyle(color)
            .padding(.horizontal, Space.sm)
            .padding(.vertical, 2)
            .background(color.opacity(0.10), in: Capsule())
            .overlay(Capsule().strokeBorder(color.opacity(0.45)))
    }
}
