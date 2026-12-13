import SwiftUI

// The Lab's visual grammar, in one place so every page reads as one product (Design.md).
// Text has a role, not a size; a surface is a card; a state is a word with its icon and
// colour, never a colour alone. Sizes come from TypeScale and Space, colours from the theme.

/// What a piece of text is for. Each role fixes size, weight, tracking and colour.
enum TextRole {
    /// A page's own name: "Good morning", "Meme hunter".
    case display
    /// A section's name: "Needs you", "Promises".
    case heading
    /// The name of one thing in a list or a card.
    case title
    /// Running text.
    case body
    /// Secondary text under a title.
    case callout
    /// Times, counts, areas: the smallest readable text.
    case meta
    /// A label over a number.
    case label
    /// A figure that should line up with the ones above it.
    case figure
}

struct TextRoleStyle: ViewModifier {
    @Environment(\.theme) private var theme
    let role: TextRole
    var muted: Bool?

    func body(content: Content) -> some View {
        switch role {
        case .display:
            content.font(.benchTitle).tracking(-0.4)
                .foregroundStyle(theme.colors.text)
        case .heading:
            // A section label: small, medium, muted (R15).
            content.font(.bench(TypeScale.sm, .medium))
                .foregroundStyle(theme.colors.muted)
        case .title:
            content.font(.bench(TypeScale.md, .medium)).tracking(-0.1)
                .foregroundStyle(muted == true ? theme.colors.muted : theme.colors.text)
        case .body:
            content.font(.bench(TypeScale.md)).lineSpacing(2)
                .foregroundStyle(muted == true ? theme.colors.muted : theme.colors.text)
        case .callout:
            content.font(.bench(TypeScale.sm)).lineSpacing(1.5)
                .foregroundStyle(muted == false ? theme.colors.text : theme.colors.muted)
        case .meta:
            content.font(.bench(TypeScale.xs).monospacedDigit())
                .foregroundStyle(theme.colors.muted)
        case .label:
            content.font(.bench(TypeScale.xs, .medium)).tracking(0.2)
                .foregroundStyle(theme.colors.muted)
        case .figure:
            // A value: regular; its size carries it (R15).
            content.font(.bench(TypeScale.xl).monospacedDigit()).tracking(-0.3)
                .foregroundStyle(theme.colors.text)
        }
    }
}

extension View {
    func role(_ r: TextRole, muted: Bool? = nil) -> some View { modifier(TextRoleStyle(role: r, muted: muted)) }
}

/// A surface: the theme's first surface, a hairline, the theme's radius, a soft shadow in
/// light mode. `accent` draws a bar down the leading edge for something that asks for
/// attention; `interactive` lifts the hairline on hover and answers a press.
struct LabCard: ViewModifier {
    @Environment(\.theme) private var theme
    @Environment(\.colorScheme) private var scheme
    var accent: Color?
    var interactive = false
    var padding: CGFloat = Space.lg
    @State private var hover = false

    func body(content: Content) -> some View {
        let shape = RoundedRectangle(cornerRadius: theme.radius, style: .continuous)
        content
            // The bar sits inside the padding, so a card with one lines up with its neighbours.
            .padding(padding)
            .frame(maxWidth: .infinity, alignment: .topLeading)
            .background(theme.colors.surface1, in: shape)
            .overlay(alignment: .leading) {
                if let accent {
                    Rectangle().fill(accent).frame(width: 3).clipShape(shape)
                }
            }
            .clipShape(shape)
            .overlay(shape.strokeBorder(theme.colors.fill(hover && interactive ? 0.16 : 0.08), lineWidth: 1))
            .shadow(color: .black.opacity(scheme == .dark ? 0 : (hover && interactive ? 0.08 : 0.04)),
                    radius: hover && interactive ? 10 : 3, y: hover && interactive ? 4 : 1)
            .contentShape(shape)
            .onHover { if interactive { hover = $0 } }
            .animation(.easeOut(duration: 0.14), value: hover)
    }
}

extension View {
    func labCard(accent: Color? = nil, interactive: Bool = false, padding: CGFloat = Space.lg) -> some View {
        modifier(LabCard(accent: accent, interactive: interactive, padding: padding))
    }
}

/// The SF Symbol that says a health in shape as well as colour.
func healthSymbol(_ h: Health) -> String {
    switch h {
    case .broken: "xmark.octagon.fill"
    case .atRisk: "exclamationmark.triangle.fill"
    case .recovering: "arrow.triangle.2.circlepath"
    case .kept: "checkmark.circle.fill"
    case .paused: "pause.circle.fill"
    case .unknown: "circle.dashed"
    }
}

/// A health in words, with its icon and colour: "Broken", "Kept". The one way the Lab says
/// how something is doing, so it reads the same on every page.
struct StatusPill: View {
    @Environment(\.theme) private var theme
    let state: String?
    /// Words to use instead of the health's own label, such as "Broken since 5h".
    var text: String? = nil
    var compact = false

    var body: some View {
        let h = healthOf(state)
        let c = h == .unknown ? theme.colors.muted : healthColor(h, theme.colors)
        HStack(spacing: 5) {
            // A state is colour and icon, never weight (R15).
            Image(systemName: healthSymbol(h)).font(.bench(TypeScale.xs))
            Text(text ?? h.label).font(.bench(TypeScale.xs)).lineLimit(1)
        }
        .foregroundStyle(c)
        .padding(.horizontal, compact ? 7 : 9)
        .frame(height: compact ? 20 : 22)
        .background(c.opacity(h == .unknown ? 0.08 : 0.13), in: Capsule())
        .accessibilityElement(children: .combine)
    }
}

/// A section's head: its name, an optional count, and one quiet thing on the right.
struct SectionHeader<Trailing: View>: View {
    @Environment(\.theme) private var theme
    let title: String
    var count: Int? = nil
    var warn = false
    @ViewBuilder var trailing: Trailing

    var body: some View {
        HStack(alignment: .center, spacing: Space.sm) {
            Text(title).role(.heading)
            if let count {
                Text("\(count)")
                    .font(.bench(TypeScale.xs).monospacedDigit())
                    .foregroundStyle(warn ? theme.colors.warn : theme.colors.muted)
                    .padding(.horizontal, 7).frame(minWidth: 20, minHeight: 20)
                    .background((warn ? theme.colors.warn : theme.colors.muted).opacity(0.14), in: Capsule())
            }
            Spacer(minLength: Space.sm)
            trailing
        }
        .frame(minHeight: 24)
    }
}

extension SectionHeader where Trailing == EmptyView {
    init(_ title: String, count: Int? = nil, warn: Bool = false) {
        self.init(title: title, count: count, warn: warn) { EmptyView() }
    }
}

/// A quiet text link: "All history", "3 more in Inbox".
struct QuietLink: View {
    @Environment(\.theme) private var theme
    let title: String
    let action: () -> Void
    @State private var hover = false

    var body: some View {
        Button(action: action) {
            HStack(spacing: 3) {
                Text(title)
                Image(systemName: "chevron.right").font(.bench(TypeScale.xs, .medium))
            }
            .font(.bench(TypeScale.sm, .medium))
            .foregroundStyle(theme.colors.accent.opacity(hover ? 1 : 0.88))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hover = $0 }
    }
}

/// Reading, waiting or empty: one muted line with a small spinner when something is coming.
struct QuietState: View {
    @Environment(\.theme) private var theme
    let text: String
    var busy = false

    var body: some View {
        HStack(spacing: Space.sm) {
            if busy { ProgressView().controlSize(.small) }
            Text(text).role(.callout)
        }
        .padding(.vertical, Space.sm)
    }
}
