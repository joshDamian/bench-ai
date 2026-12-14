import SwiftUI

// The lab shell (Design-brief.md, "The lab shell"): a top bar over one full-width page. On
// the left, Back, Forward and where you are; on the right, Search and Settings. No
// sidebar, no rail, no tabs: the work is the Systems, and everything else is one ⌘K away.

/// One step of the crumb: what it says, and where a click on it goes.
struct CrumbStep: Hashable {
    var title: String
    var target: String?
    var state: String?
}

extension AppModel {
    /// Where the page on screen sits, as the crumb draws it: "Meme hunter › Why is the stream
    /// quiet?". The last step is the page itself and is not a link.
    func crumb() -> [CrumbStep] {
        guard let id = selection, let store else { return [CrumbStep(title: "Home")] }
        let home = CrumbStep(title: "Home", target: Place.lab.rawValue)
        func unitStep(_ ref: String?) -> CrumbStep? {
            guard let ref, let u = lab?.find(ref) else { return nil }
            return CrumbStep(title: u.name, target: "unit:\(u.ref)")
        }
        func projectStep(_ pid: String?) -> CrumbStep? {
            guard let p = store.project(pid) else { return nil }
            return CrumbStep(title: p.name, target: "project:\(p.id)")
        }
        if id == Place.lab.rawValue { return [CrumbStep(title: "Home")] }
        if id == "projects" { return [home, CrumbStep(title: "All code")] }
        if id == "all:needs" { return [home, CrumbStep(title: "Needs you")] }
        if id == "all:apps" { return [home, CrumbStep(title: "Apps")] }
        if id.hasPrefix("all:automations") { return [home, CrumbStep(title: "Automations")] }
        if id == "archived" { return [home, CrumbStep(title: "Archived")] }
        if let p = Place(rawValue: id) { return [home, CrumbStep(title: p.title)] }
        if id.hasPrefix("conversations:") {
            let ref = String(id.dropFirst("conversations:".count))
            let u = lab?.find(ref)
            return [home, CrumbStep(title: u?.name ?? "Automation", target: "unit:\(ref)"), CrumbStep(title: "Conversations")]
        }
        if id.hasPrefix("unit:") {
            let ref = String(id.dropFirst(5))
            return [home, CrumbStep(title: lab?.find(ref)?.name ?? "Automation")]
        }
        if id.hasPrefix("app:") {
            let ref = String(id.dropFirst(4))
            return [home, CrumbStep(title: lab?.find(ref)?.name ?? "App", state: lab?.find(ref)?.state)]
        }
        if id.hasPrefix("project:") {
            return [home, CrumbStep(title: store.project(String(id.dropFirst(8)))?.name ?? "Code")]
        }
        if id.hasPrefix("files:") {
            let pid = String(id.dropFirst(6))
            return [home] + [projectStep(pid)].compactMap { $0 } + [CrumbStep(title: "Files")]
        }
        if id.hasPrefix("task:") {
            let t = store.task(String(id.dropFirst(5)))
            return [home] + [projectStep(t?.project_id)].compactMap { $0 } + [CrumbStep(title: t?.title ?? "Task")]
        }
        if id.hasPrefix("research:") {
            return [home, CrumbStep(title: store.session(String(id.dropFirst(9)))?.title ?? "Research")]
        }
        if let n = NoteRef(tab: id) {
            let title = notes.title(n) ?? "Note"
            return [home] + [projectStep(n.project)].compactMap { $0 } + [CrumbStep(title: title)]
        }
        if let s = store.session(id) {
            // A session belongs to what it worked on: its System first, then its task, then
            // its project. A question about the whole lab belongs to Home.
            var steps = [home]
            if let u = unitStep(s.unit_id) {
                steps.append(u)
                steps.append(CrumbStep(title: "Conversations", target: "conversations:\(s.unit_id ?? "")"))
            }
            else if let t = s.task_id, let task = store.task(t) {
                if let p = projectStep(task.project_id) { steps.append(p) }
                steps.append(CrumbStep(title: task.title, target: "task:\(task.id)"))
            } else if let p = projectStep(s.project_id) { steps.append(p) }
            steps.append(CrumbStep(title: s.title))
            return steps
        }
        return [home]
    }

}

struct LabTopBar: View {
    @Environment(AppModel.self) private var model
    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: Space.sm) {
            TrafficLights().padding(.leading, Space.lg + Space.xs).padding(.trailing, Space.md)
            HStack(spacing: Space.half) {
                barButton("chevron.left", help: "Back (⌘[)", enabled: !model.back.isEmpty) { model.goBack() }
                    .uiCheck(model.selection?.hasPrefix("unit:") == true ? "system.back" : "shell.back", text: "Back")
                barButton("chevron.right", help: "Forward (⌘])", enabled: !model.forward.isEmpty) { model.goForward() }
            }
            crumb.padding(.leading, Space.xs)
            Spacer(minLength: Space.md)
            if model.selection?.hasPrefix("app:") == true {
                if let lab = model.lab, let u = lab.find(String((model.selection ?? "").dropFirst(4))) {
                    Menu { PinButton(lab: lab, kind: "unit", id: u.id) } label: {
                        Image(systemName: "ellipsis").font(.bench(TypeScale.md, .medium))
                    }
                    .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
                    .tint(theme.colors.text)
                    .frame(width: LabSize.chip, height: LabSize.chip)
                    .help("Pin to Home")
                }
                barButton("arrow.clockwise", help: "Reload (⌘R)", enabled: true) { model.appReload += 1 }
                    .keyboardShortcut("r", modifiers: .command)
                Button { model.appBrowser += 1 } label: {
                    Text("Open in browser").font(.bench(TypeScale.sm)).padding(.horizontal, 10).frame(height: 28)
                        .background(theme.colors.fill(0.05), in: RoundedRectangle(cornerRadius: 8))
                }
                .buttonStyle(.plain)
                .foregroundStyle(theme.colors.text)
            } else {
                searchButton.uiCheck(model.selection == Place.lab.rawValue ? "home.search" : "shell.search", text: "Search")
                settingsButton.uiCheck(model.selection == Place.lab.rawValue ? "home.settings" : "shell.settings", text: "Settings")
            }
        }
        .padding(.trailing, Space.md)
        .frame(height: LabSize.bar)
        .background(theme.colors.bg)
        .background(WindowDragArea())
        .overlay(alignment: .bottom) { Rectangle().fill(theme.colors.fill(0.08)).frame(height: 1) }
    }

    private var settingsButton: some View {
            SettingsLink {
                Image(systemName: "gearshape").font(.bench(TypeScale.lg)).frame(width: LabSize.control, height: LabSize.control).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(theme.colors.muted)
            .help("Settings (⌘,)")
            .accessibilityLabel("Settings")
    }

    private var crumb: some View {
        let steps = model.crumb()
        return HStack(spacing: 6) {
            ForEach(Array(steps.enumerated()), id: \.offset) { i, step in
                if i > 0 {
                    Image(systemName: "chevron.right").font(.bench(TypeScale.xs, .medium)).foregroundStyle(theme.colors.muted.opacity(0.62))
                }
                let last = i == steps.count - 1
                Group {
                    if let target = step.target, !last {
                        Button { model.selection = target } label: { crumbLabel(step, last: false) }
                            .buttonStyle(.plain)
                    } else {
                        crumbLabel(step, last: last)
                    }
                }
                // The page's own name may shrink; the way back may not.
                .layoutPriority(last ? 0 : 1)
            }
        }
    }

    private func crumbLabel(_ step: CrumbStep, last: Bool) -> some View {
        HStack(spacing: 6) {
            if let state = step.state { HealthDot(state: state, size: 7).frame(width: 8) }
            Text(step.title)
                .font(.bench(TypeScale.md, last ? .medium : .regular))
                .foregroundStyle(last ? theme.colors.text : theme.colors.muted)
                .lineLimit(1)
                .truncationMode(.tail)
        }
        .contentShape(Rectangle())
    }

    private var searchButton: some View {
        Button { model.showQuickOpen = true } label: {
            HStack(spacing: Space.sm) {
                Image(systemName: "magnifyingglass").font(.bench(TypeScale.sm, .medium))
                Text("Search").font(.bench(TypeScale.md))
                Spacer(minLength: Space.sm)
                Text("⌘K").font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.muted.opacity(0.82))
            }
            .padding(.horizontal, Space.md)
            .frame(width: LabSize.search, height: LabSize.control)
            .background(theme.colors.fill(0.06), in: Capsule())
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(theme.colors.muted)
        .help("Search everything (⌘K)")
    }

    private func barButton(_ icon: String, help: String, enabled: Bool, _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: icon).font(.bench(TypeScale.md, .medium)).frame(width: LabSize.chip, height: LabSize.chip).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(enabled ? theme.colors.text : theme.colors.muted.opacity(0.4))
        .disabled(!enabled)
        .help(help)
        .accessibilityLabel(help.components(separatedBy: " (").first ?? help)
    }
}

/// All Projects: every codebase on the server, reached from Home's Projects and from search.
struct AllProjectsView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.theme) private var theme
    let store: BenchStore
    let lab: LabStore

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.lg) {
                HStack {
                    Text("All code").font(.benchTitle)
                    Spacer()
                    Button("Add Project…") { model.showAddProject = true }.buttonStyle(PrimaryButton(height: 32))
                }
                if store.projects.isEmpty {
                    Text("No projects yet. Add a git repository on the server; tasks in it each get their own branch.")
                        .font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
                } else {
                    ProjectRows(store: store, lab: lab, projects: store.projects) { model.selection = "project:\($0)" }
                }
            }
            .frame(maxWidth: 1100, alignment: .leading)
            .padding(.horizontal, 36)
            .padding(.vertical, Space.xl)
            .frame(maxWidth: .infinity)
        }
        .background(theme.colors.bg)
    }
}

/// What a project has in flight, in one line, and how much it needs the person.
struct ProjectPulse {
    var line: String
    /// "broken" when a check failed, "at_risk" when something waits for review or an answer,
    /// "kept" while work runs, nil when nothing is going on.
    var state: String?
    var rank: Int

    @MainActor
    static func of(_ p: Project, store: BenchStore) -> ProjectPulse {
        let tasks = store.tasks.filter { $0.project_id == p.id && $0.state == "active" }
        // As the phone counts them: a conversation that belongs to an automation is not the code's work.
        let sessions = store.sessions.filter { $0.project_id == p.id && $0.archived_at == nil && $0.unit_id == nil }
        let failed = tasks.filter { $0.check_status == "failed" }.count
        let review = tasks.filter { $0.check_status == "passed" }.count
        let asking = sessions.filter { Mark.of($0, store: store) == .needs }.count
        let running = sessions.filter { $0.status == "running" }.count
        // The phone's words for a project (HomeCode, projectLine on Android), so All code reads the same.
        let line: String
        if failed > 0 { line = failed == 1 ? "1 change fails its checks" : "\(failed) changes fail their checks" }
        else if review > 0 { line = review == 1 ? "1 change waits for your review" : "\(review) changes wait for your review" }
        else if running > 0 { line = "Bench is changing it now" }
        else if !tasks.isEmpty { line = tasks.count == 1 ? "1 change in progress" : "\(tasks.count) changes in progress" }
        else { line = "No changes in progress" }
        if failed > 0 { return ProjectPulse(line: line, state: "broken", rank: 0) }
        if review > 0 || asking > 0 { return ProjectPulse(line: line, state: "at_risk", rank: 1) }
        if running > 0 || !tasks.isEmpty { return ProjectPulse(line: line, state: "kept", rank: 2) }
        return ProjectPulse(line: line, state: nil, rank: 3)
    }
}

/// Projects as compact rows: dot, name, what is in flight, and what it ships.
struct ProjectRows: View {
    @Environment(\.theme) private var theme
    let store: BenchStore
    let lab: LabStore
    let projects: [Project]
    let onOpen: (String) -> Void

    var body: some View {
        let rows = projects.map { ($0, ProjectPulse.of($0, store: store)) }
            .sorted { $0.1.rank != $1.1.rank ? $0.1.rank < $1.1.rank : ($0.0.last_used_at ?? "") > ($1.0.last_used_at ?? "") }
        VStack(spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.element.0.id) { i, row in
                if i > 0 { Rectangle().fill(theme.colors.fill(0.06)).frame(height: 1) }
                ProjectRow(project: row.0, pulse: row.1, ships: lab.ships(project: row.0.id)) { onOpen(row.0.id) }
            }
        }
        .labCard(padding: 0)
    }
}

private struct ProjectRow: View {
    @Environment(\.theme) private var theme
    let project: Project
    let pulse: ProjectPulse
    let ships: [LabUnit]
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: Space.md) {
                HealthDot(state: pulse.state ?? "none", size: 8)
                    .opacity(pulse.state == nil ? 0.5 : 1)
                Text(project.name).role(.title).lineLimit(1)
                    .frame(width: 200, alignment: .leading)
                Text(pulse.line).font(.bench(TypeScale.sm))
                    .foregroundStyle(pulse.state == "broken" ? theme.colors.bad : theme.colors.muted)
                    .lineLimit(1)
                Spacer(minLength: Space.md)
                if !ships.isEmpty {
                    Text("Runs " + shipsWords).role(.meta).lineLimit(1)
                }
                Image(systemName: "chevron.right").font(.bench(TypeScale.xs, .medium)).foregroundStyle(theme.colors.muted.opacity(0.62))
            }
            .padding(.horizontal, Space.lg)
            .frame(height: 50)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .hoverFill(radius: 0)
        .accessibilityLabel("\(project.name). \(pulse.line)")
    }

    private var shipsWords: String {
        let names = ships.prefix(2).map(\.name)
        let more = ships.count - names.count
        return names.joined(separator: " and ") + (more > 0 ? " and \(more) more" : "")
    }
}

/// Archived Systems and Apps: out of the way, with their history kept, and one click from live.
struct ArchivedView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.theme) private var theme
    let lab: LabStore
    @State private var busy: String?
    @State private var failed: String?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.xxl) {
                VStack(alignment: .leading, spacing: Space.sm) {
                    Text("Archived").role(.display)
                    Text("Stopped and no longer checked. Their history, notes and conversations are saved; Restore brings one back.")
                        .role(.body, muted: true)
                }
                if let failed { LabNotice(text: failed) }
                if lab.archived.isEmpty {
                    Text("Nothing is archived.").role(.callout)
                } else {
                    VStack(spacing: 0) {
                        ForEach(Array(lab.archived.enumerated()), id: \.element.id) { i, u in
                            if i > 0 { Rectangle().fill(theme.colors.fill(0.06)).frame(height: 1) }
                            HStack(spacing: Space.md) {
                                Image(systemName: "archivebox").foregroundStyle(theme.colors.muted)
                                Button { model.go("unit:\(u.ref)") } label: {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(u.name).role(.title)
                                        Text(u.purpose.isEmpty ? kindLabel(u.kind) : u.purpose).role(.callout).lineLimit(1)
                                    }
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                                Button(busy == u.ref ? "Restoring…" : "Restore") { restore(u) }
                                    .buttonStyle(TonalButton(height: 28))
                                    .disabled(busy != nil)
                            }
                            .padding(.horizontal, Space.lg)
                            .frame(minHeight: 56)
                        }
                    }
                    .labCard(padding: 0)
                }
            }
            .frame(maxWidth: LabLayout.page, alignment: .leading)
            .padding(.horizontal, LabLayout.gutter)
            .padding(.vertical, Space.xxl)
            .frame(maxWidth: .infinity)
        }
        .background(theme.colors.bg)
        .navigationTitle("Archived")
    }

    private func restore(_ u: LabUnit) {
        busy = u.ref
        failed = nil
        Task { @MainActor in
            defer { busy = nil }
            do { try await lab.lifecycle(u.ref, "restore") } catch { failed = error.shown }
        }
    }
}
