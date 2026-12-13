import AppKit
import SwiftUI
import WebKit

// An App, running in its own frame (Design-brief.md, "The App frame"). The page is the App
// itself, served by Bench through a gateway on loopback so the App keeps its own origin and
// its own cookies; Bench's token never enters the page. When the App is down, the frame says
// what its Unit last said instead of showing a browser error.

struct LabAppFrameView: View {
    @Environment(\.theme) private var theme
    @Environment(AppModel.self) private var model
    let lab: LabStore
    let ref: String
    var onOpen: (String) -> Void
    var onBack: () -> Void

    @State private var unit: LabUnit?
    @State private var open: LabOpen?
    @State private var gateway: AppGateway?
    @State private var page: URL?
    @State private var error: String?
    @State private var opening = true
    @State private var slow = false
    @State private var pageFailed: String?
    @State private var loadID = 0
    @State private var resuming = false
    @State private var resumeFailed: String?

    var body: some View {
        // The App takes the whole page; its name, Reload and Open in browser are in the top
        // bar (Design-brief.md, "View: an App").
        content
            .background(theme.colors.bg)
            .navigationTitle(unit?.name ?? "App")
            .task(id: ref) { await start() }
            .onDisappear { closeGateway() }
            .onChange(of: model.appReload) { _, _ in reload() }
            .onChange(of: model.appBrowser) { _, _ in openInBrowser() }
    }

    private var bar: some View {
        HStack(spacing: Space.sm) {
            Button(action: onBack) {
                Image(systemName: "chevron.left").font(.bench(TypeScale.sm, .medium)).frame(width: 26, height: 26).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(theme.colors.muted)
            .help("Back to the Lab")
            .accessibilityLabel("Back")
            HealthDot(state: unit?.state, size: 8)
            Text(unit?.name ?? "App").font(.bench(TypeScale.sm, .medium)).lineLimit(1)
            if !opening, error == nil, let unit {
                Text(kindLabel(unit.kind)).font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.muted)
            }
            Spacer(minLength: Space.sm)
            Button { reload() } label: {
                Image(systemName: "arrow.clockwise").font(.bench(TypeScale.sm)).frame(width: 26, height: 26).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(theme.colors.muted)
            .help("Reload (⌘R)")
            .keyboardShortcut("r", modifiers: .command)
            .accessibilityLabel("Reload")
            Button { openInBrowser() } label: {
                Image(systemName: "safari").font(.bench(TypeScale.sm)).frame(width: 26, height: 26).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(theme.colors.muted)
            .disabled(open == nil)
            .help("Open in your browser")
            .accessibilityLabel("Open in your browser")
        }
        .padding(.horizontal, 12)
        .frame(height: 44)
        .background(theme.colors.surfaceRail)
        .background(WindowDragArea())
    }

    @ViewBuilder private var content: some View {
        let spec = AppFrameSpec.of(unit)
        if unit != nil, !AppFrameSpec.opens(unit) {
            paused(spec)
        } else {
            VStack(spacing: 0) {
                // Kept open while its automation is paused: a slim, untoned note across the top.
                if let note = spec.element("system-paused") {
                    HStack(spacing: Space.sm) {
                        LabGlyph(glyph: .paused, size: LabSize.glyphSmall)
                        Text(note.text).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).lineLimit(1)
                        Spacer(minLength: 0)
                    }
                    .padding(.horizontal, Space.md)
                    .padding(.vertical, Space.sm)
                    .background(theme.colors.surfaceRail)
                    .overlay(alignment: .bottom) { Rectangle().fill(theme.colors.fill(0.08)).frame(height: LabSize.hairline) }
                    .accessibilityElement(children: .combine)
                }
                frame
            }
        }
    }

    @ViewBuilder private var frame: some View {
        if let page = page, let gateway = gateway {
            ZStack(alignment: .top) {
                AppWebView(url: page, gateway: gateway, reloadID: loadID) { message in
                    pageFailed = message
                }
                if let pageFailed {
                    HStack(spacing: Space.sm) {
                        Text(pageFailed).font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.warn).lineLimit(2)
                        Spacer(minLength: Space.sm)
                        Button("Try again") { reload() }.buttonStyle(TonalButton(height: 24))
                    }
                    .padding(.horizontal, Space.md)
                    .padding(.vertical, 6)
                    .background(theme.colors.surface3)
                    .overlay(alignment: .bottom) { Rectangle().fill(theme.colors.fill(0.08)).frame(height: 1) }
                }
            }
        } else if let shown = error {
            down(shown)
        } else {
            VStack(spacing: Space.sm) {
                ProgressView().controlSize(.small)
                Text(slow ? "Still opening \(unit?.name ?? "the App")…" : "Opening…")
                    .font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    /// Stopped with its automation, or paused on its own: a calm state whose one action resumes
    /// it (AppFrameSpec), never the down page.
    private func paused(_ s: ScreenSpec) -> some View {
        VStack(spacing: Space.md) {
            LabGlyph(glyph: .paused, size: LabSize.controlLarge)
            if let st = s.element("state") { Text(st.text).font(.bench(TypeScale.xl, st.type.weight)) }
            if let why = s.element("why") ?? s.element("pause-card") {
                Text(why.text).font(.bench(TypeScale.md)).foregroundStyle(theme.colors.muted)
                    .multilineTextAlignment(.center).frame(maxWidth: LabSize.line / 1.4)
            }
            if let p = s.primary.first {
                Button(resuming ? "Resuming…" : p.text) { resume(p.target) }
                    .buttonStyle(PrimaryButton(height: LabSize.control))
                    .disabled(resuming)
                    .padding(.top, Space.xs)
            }
            if let failed = resumeFailed {
                Text(failed).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.bad)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func resume(_ target: String?) {
        guard let t = target, t.hasPrefix("resume:") else { return }
        let ref = String(t.dropFirst("resume:".count))
        resuming = true
        resumeFailed = nil
        Task { @MainActor in
            defer { resuming = false }
            do {
                try await lab.lifecycle(ref, "resume")
                await start()
            } catch {
                resumeFailed = error.shown ?? "That did not work."
            }
        }
    }

    /// The App is not answering: the frame says what its Unit last said, and what to do.
    private func down(_ error: String) -> some View {
        VStack(spacing: Space.md) {
            HealthDot(state: unit?.state, size: 12)
            Text("The \(unit?.name ?? "App") is not answering")
                .font(.bench(TypeScale.xl, .medium))
            Text(saidInstead(error))
                .font(.bench(TypeScale.sm))
                .foregroundStyle(theme.colors.muted)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 460)
            HStack(spacing: Space.sm) {
                Button("Try again") { Task { await start() } }.buttonStyle(PrimaryButton(height: 32))
                if let unit = unit {
                    Button("Open the \(unit.name)'s page") { onOpen("unit:\(unit.ref)") }.buttonStyle(TonalButton(height: 32))
                }
            }
            .padding(.top, 4)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    /// The Unit's own words for why, when its promises know; otherwise what failed.
    private func saidInstead(_ error: String) -> String {
        if let u = unit, let p = failingPromise(u), let state = p.state {
            let fact = promiseFact(p)
            let says = p.says.isEmpty ? p.name : p.says
            if !fact.isEmpty { return "\(says): \(fact)." }
            if let detail = state.result?.summary, !detail.isEmpty { return detail }
        }
        return error
    }

    private func failingPromise(_ u: LabUnit) -> LabPromise? {
        let order = ["broken": 0, "at_risk": 1, "unknown": 2, "recovering": 3]
        return u.promises
            .filter { ($0.state?.state ?? "unknown") != "kept" }
            .min { (order[$0.state?.state ?? "unknown"] ?? 4) < (order[$1.state?.state ?? "unknown"] ?? 4) }
    }

    // MARK: opening

    private func start() async {
        opening = true
        error = nil
        pageFailed = nil
        open = nil
        page = nil
        closeGateway()
        unit = lab.find(ref)
        slow = false
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(6))
            if opening { slow = true }
        }
        do {
            let u = try await lab.read(ref)
            unit = u
            // An App stopped with its automation is not opened at all: the frame shows its
            // paused state instead (AppFrameSpec).
            guard AppFrameSpec.opens(u) else {
                opening = false
                slow = false
                return
            }
            let o = try await lab.open(ref)
            open = o
            guard let g = AppGateway(api: lab.api, ref: ref, ticket: o.ticket) else {
                error = "Could not open a local connection for this App."
                opening = false
                return
            }
            g.start()
            gateway = g
            page = g.url(appStartPath(o))
            loadID += 1
        } catch let thrown {
            guard let shown = thrown.shown else { return }
            self.error = shown
        }
        opening = false
        slow = false
    }

    private func reload() {
        pageFailed = nil
        if gateway != nil, let open {
            page = gateway?.url(appStartPath(open))
            loadID += 1
            return
        }
        Task { await start() }
    }

    private func openInBrowser() {
        guard let url = open.flatMap({ URL(string: $0.url) }) else { return }
        NSWorkspace.shared.open(url)
    }

    private func closeGateway() {
        gateway?.close()
        gateway = nil
    }
}

/// The App's own page. Navigating inside the App's origin stays in the frame; a link to
/// anywhere else opens in the browser, as a Mac app should.
private struct AppWebView: NSViewRepresentable {
    let url: URL
    let gateway: AppGateway
    let reloadID: Int
    let onFail: (String) -> Void

    func makeCoordinator() -> Nav { Nav(gateway: gateway, onFail: onFail, reloadID: reloadID) }

    func makeNSView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        // The App's cookies live and die with this frame, never in Bench's own jar.
        config.websiteDataStore = .nonPersistent()
        let web = WKWebView(frame: .zero, configuration: config)
        web.navigationDelegate = context.coordinator
        web.uiDelegate = context.coordinator.dialogs
        web.allowsBackForwardNavigationGestures = false
        web.load(URLRequest(url: url))
        return web
    }

    func updateNSView(_ web: WKWebView, context: Context) {
        context.coordinator.onFail = onFail
        guard context.coordinator.reloadID != reloadID else { return }
        context.coordinator.reloadID = reloadID
        web.load(URLRequest(url: url))
    }

    final class Nav: NSObject, WKNavigationDelegate {
        let gateway: AppGateway
        var onFail: (String) -> Void
        var reloadID = 0
        /// Held here: a web view keeps its uiDelegate weakly.
        let dialogs = AppWebDialogs()

        init(gateway: AppGateway, onFail: @escaping (String) -> Void, reloadID: Int) {
            self.gateway = gateway
            self.onFail = onFail
            self.reloadID = reloadID
        }

        private func isGateway(_ url: URL) -> Bool {
            url.scheme == "http" && url.host == "127.0.0.1" && url.port == Int(gateway.port)
        }

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
            guard let url = action.request.url else { decisionHandler(.allow); return }
            if isGateway(url) || url.scheme == "about" || url.scheme == "blob" || url.scheme == "data" {
                decisionHandler(.allow)
            } else if url.scheme == "http" || url.scheme == "https" || url.scheme == "mailto" {
                NSWorkspace.shared.open(url)
                decisionHandler(.cancel)
            } else {
                decisionHandler(.allow)
            }
        }

        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
            fail(error)
        }

        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
            fail(error)
        }

        private func fail(_ error: Error) {
            // A navigation the person cancelled, or one WebKit replaced with another, is not the
            // App failing to answer. -999 is WebKit's cancelled.
            let code = (error as NSError).code
            if (error as NSError).domain == NSURLErrorDomain && code == NSURLErrorCancelled { return }
            let message = error.localizedDescription
            Task { @MainActor in self.onFail(message) }
        }
    }
}
