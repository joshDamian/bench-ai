import SwiftUI

// The Lab's small shared parts: a health dot, the pill that names a promise's state, a
// section heading, and the notice a failed read leaves. Colours come from the theme; sizes
// from Space and TypeScale, as Design.md asks.

func healthColor(_ health: Health, _ c: BenchColors) -> Color {
    switch health {
    case .broken: c.bad
    case .atRisk: c.warn
    case .recovering: c.info
    case .kept: c.good
    case .paused: c.info
    case .unknown: c.dotIdle
    }
}

/// A Unit's health as the window's session marks know it (Rail and tabs already speak Mark).
func labMarkFor(_ state: String?) -> Mark {
    switch state {
    case "broken": .failed
    case "at_risk": .needs
    case "recovering": .running
    default: .idle
    }
}

/// A promise's or a Unit's health as a dot. Always the same width, so rows line up.
struct HealthDot: View {
    @Environment(\.theme) private var theme
    let state: String?
    var size: CGFloat = 8

    var body: some View {
        Circle()
            .fill(healthColor(healthOf(state), theme.colors))
            .frame(width: size, height: size)
            .frame(width: 14)
            .accessibilityLabel(healthOf(state).label)
    }
}

/// The words for a promise's state, as a tinted pill.
struct HealthBadge: View {
    @Environment(\.theme) private var theme
    let state: String?

    var body: some View {
        let h = healthOf(state)
        HStack(spacing: 5) {
            Circle().fill(healthColor(h, theme.colors)).frame(width: 6, height: 6)
            Text(h.label)
        }
        .font(.bench(TypeScale.xs))
        .foregroundStyle(h == .unknown ? theme.colors.muted : healthColor(h, theme.colors))
        .padding(.horizontal, 9)
        .frame(height: 21)
        .background(healthColor(h, theme.colors).opacity(h == .unknown ? 0 : 0.12), in: Capsule())
        .overlay(Capsule().strokeBorder(healthColor(h, theme.colors).opacity(h == .unknown ? 0.2 : 0.25)))
        .accessibilityLabel("\(h.label)")
    }
}

/// A quiet badge for a kind, a stage or an area.
struct LabTag: View {
    @Environment(\.theme) private var theme
    let text: String
    var warn = false
    /// A Draft: the accent, because it is a proposal waiting on the person, not a fault.
    var accent = false

    var body: some View {
        let tint: Color? = warn ? theme.colors.warn : accent ? theme.colors.accent : nil
        Text(text)
            .font(.bench(TypeScale.xs))
            .foregroundStyle(tint ?? theme.colors.muted)
            .padding(.horizontal, 8)
            .frame(height: 20)
            .background(tint.map { $0.opacity(0.12) } ?? theme.colors.fill(0.06), in: Capsule())
            .overlay(Capsule().strokeBorder(tint.map { $0.opacity(0.3) } ?? theme.colors.fill(0.09)))
    }
}

/// A section heading: its name, how many, and one thing on the right when there is one.
struct LabSectionHead<Trailing: View>: View {
    @Environment(\.theme) private var theme
    let title: String
    var count: Int? = nil
    @ViewBuilder var trailing: Trailing

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
            Text(title).font(.bench(TypeScale.sm, .medium)).foregroundStyle(theme.colors.muted)
            if let count {
                Text("\(count)").font(.bench(TypeScale.xs)).foregroundStyle(theme.colors.muted)
            }
            Spacer(minLength: Space.sm)
            trailing
        }
        .padding(.bottom, 2)
    }
}

extension LabSectionHead where Trailing == EmptyView {
    init(_ title: String, count: Int? = nil) {
        self.init(title: title, count: count) { EmptyView() }
    }
}

/// A read that failed: what happened, and how stale what is on screen is.
struct LabNotice: View {
    @Environment(\.theme) private var theme
    let text: String
    var since: String?
    var retry: (() -> Void)?

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
            Image(systemName: "exclamationmark.triangle.fill").font(.bench(TypeScale.sm))
            VStack(alignment: .leading, spacing: 2) {
                Text(text).font(.bench(TypeScale.sm))
                if let since {
                    Text("Showing the lab as it was \(since) ago.").font(.bench(TypeScale.xs)).opacity(0.8)
                }
            }
            Spacer(minLength: Space.sm)
            if let retry {
                Button("Try again", action: retry)
                    .buttonStyle(.plain)
                    .font(.bench(TypeScale.xs, .medium))
                    .padding(.horizontal, 10).frame(height: 24)
                    .background(theme.colors.bad.opacity(0.16), in: Capsule())
            }
        }
        .foregroundStyle(theme.colors.bad)
        .padding(.horizontal, Space.md)
        .padding(.vertical, 10)
        .background(theme.colors.bad.opacity(0.09), in: RoundedRectangle(cornerRadius: theme.radiusSm))
        .overlay(RoundedRectangle(cornerRadius: theme.radiusSm).strokeBorder(theme.colors.bad.opacity(0.25)))
    }
}

/// A row that reads as one thing and takes one click: used by tiles, chips and list rows.
struct HoverFill: ViewModifier {
    @Environment(\.theme) private var theme
    var radius: CGFloat = 10
    @State private var hover = false

    func body(content: Content) -> some View {
        content
            .background(hover ? theme.colors.fill(0.05) : .clear, in: RoundedRectangle(cornerRadius: radius))
            .contentShape(Rectangle())
            .onHover { hover = $0 }
    }
}

extension View {
    func hoverFill(radius: CGFloat = 10) -> some View { modifier(HoverFill(radius: radius)) }
}

/// Lays its children out in rows, wrapping to the next line when one is full: chips that
/// would otherwise be squeezed on one line until they cannot be read.
struct WrapLayout: Layout {
    var spacing: CGFloat = 6
    var lineSpacing: CGFloat = 6

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? .infinity
        var x: CGFloat = 0, y: CGFloat = 0, line: CGFloat = 0, widest: CGFloat = 0
        for v in subviews {
            let s = v.sizeThatFits(.unspecified)
            if x > 0 && x + s.width > width {
                y += line + lineSpacing
                x = 0
                line = 0
            }
            x += s.width + spacing
            line = max(line, s.height)
            widest = max(widest, x - spacing)
        }
        return CGSize(width: proposal.width ?? widest, height: y + line)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX, y = bounds.minY, line: CGFloat = 0
        for v in subviews {
            let s = v.sizeThatFits(.unspecified)
            if x > bounds.minX && x + s.width > bounds.maxX {
                y += line + lineSpacing
                x = bounds.minX
                line = 0
            }
            v.place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(s))
            x += s.width + spacing
            line = max(line, s.height)
        }
    }
}
