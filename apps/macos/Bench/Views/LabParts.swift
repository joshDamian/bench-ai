import SwiftUI

// The Lab's shared parts for the Gallery (Home, a System, Conversations): buttons, glyphs,
// cards, chips and section titles. Every size, colour and timing comes from the theme
// (Theme.swift's Lab tokens); every animation stops under Reduce Motion.

// MARK: - Buttons

// Actions use the app's own styles (Views/Status.swift): PrimaryButton, the accent capsule,
// for the one primary action; TonalButton, a theme capsule, for every other.

extension View {
    /// The app's primary or tonal capsule, chosen by the spec's role.
    @ViewBuilder func actionButton(primary: Bool, height: CGFloat = LabSize.control) -> some View {
        if primary { buttonStyle(PrimaryButton(height: height)) } else { buttonStyle(TonalButton(height: height)) }
    }
}

/// A quiet text link in the accent colour: "Open", "All".
struct QuietLinkStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View { QuietLinkBody(configuration: configuration) }
}

private struct QuietLinkBody: View {
    @Environment(\.theme) private var theme
    let configuration: ButtonStyleConfiguration
    @State private var hover = false
    var body: some View {
        configuration.label
            .font(.bench(TypeScale.sm, .medium))
            .foregroundStyle(theme.colors.accent.opacity(hover || configuration.isPressed ? 1 : 0.85))
            .lineLimit(1)
            .contentShape(Rectangle())
            .onHover { hover = $0 }
    }
}

// MARK: - Glyphs

/// The health glyph: a filled circle with a check, with a cross, a dashed circle for not live.
struct LabGlyph: View {
    @Environment(\.theme) private var theme
    let glyph: SpecGlyph
    var size: CGFloat = LabSize.glyph

    var body: some View {
        Image(systemName: symbol)
            .font(.bench(size, .medium))
            .symbolRenderingMode(.hierarchical)
            .foregroundStyle(color)
            .frame(width: size + Space.xs, height: size + Space.xs)
            .accessibilityLabel(label)
    }

    var symbol: String {
        switch glyph {
        case .ok: "checkmark.circle.fill"
        case .failing: "xmark.circle.fill"
        case .unknown: "circle"
        case .notLive: "circle.dashed"
        case .paused: "pause.circle.fill"
        case .waiting: "exclamationmark.circle"
        case .running: "circle.dotted.circle"
        case .done: "checkmark.circle"
        case .closed: "circle"
        case .app: "square.grid.2x2"
        case .code: "chevron.left.forwardslash.chevron.right"
        case .knowledge: "book.closed"
        case .person: "person.crop.circle.fill"
        case .bench: "b.circle.fill"
        case .agent: "sparkle"
        case .linked: "link.circle.fill"
        }
    }

    var color: Color {
        switch glyph {
        case .ok, .done: theme.colors.good
        case .failing: theme.colors.bad
        case .linked: theme.colors.warn
        case .waiting, .running, .agent: theme.colors.accent
        case .person, .bench, .app, .code, .knowledge: theme.colors.text
        default: theme.colors.muted
        }
    }

    var label: String {
        switch glyph {
        case .ok: "Working"
        case .failing: "Failing"
        case .unknown: "Not checked yet"
        case .notLive: "Not live yet"
        case .paused: "Paused"
        case .waiting: "Waiting for you"
        case .running: "Working"
        case .done: "Answered"
        case .closed: "Closed"
        case .app: "App"
        case .code: "Code"
        case .knowledge: "Knowledge"
        case .person: "You"
        case .bench: "Bench"
        case .agent: "Its agent"
        case .linked: "Waiting on something it uses"
        }
    }
}

extension SpecTone {
    func color(_ t: BenchThemeSpec) -> Color {
        switch self {
        case .plain: t.colors.text
        case .bad: t.colors.bad
        case .good: t.colors.good
        case .muted: t.colors.muted
        case .accent: t.colors.accent
        case .warn: t.colors.warn
        }
    }
}

// MARK: - Surfaces

/// A card on a Lab page: the card colour, a hairline, a soft shadow; `interactive` lifts it
/// on hover. `tint` washes the edge in a state's colour (a problem's red, a wait's blue);
/// `dashed` draws the outline of something not live yet.
struct LabSurface: ViewModifier {
    @Environment(\.theme) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduce
    var tint: Color?
    var interactive = false
    var dashed = false
    var padding: CGFloat = Space.xl
    /// Nil uses the theme's own radius.
    var radius: CGFloat?
    @State private var hover = false

    func body(content: Content) -> some View {
        let shape = RoundedRectangle(cornerRadius: radius ?? theme.radius, style: .continuous)
        let lifted = interactive && hover
        content
            .padding(padding)
            .frame(maxWidth: .infinity, alignment: .topLeading)
            .background(theme.colors.surface1, in: shape)
            .overlay {
                if dashed {
                    shape.strokeBorder(theme.colors.fill(0.22), style: StrokeStyle(lineWidth: LabSize.hairline + 0.5, dash: [LabSize.dash, LabSize.dash - 1]))
                } else {
                    shape.strokeBorder(tint?.opacity(0.3) ?? theme.colors.fill(lifted ? 0.16 : 0.08), lineWidth: LabSize.hairline)
                }
            }
            .shadow(color: (tint ?? .black).opacity(theme.dark ? 0 : (lifted ? 0.1 : tint == nil ? 0.05 : 0.14)),
                    radius: lifted ? LabSize.shadowLift : (tint == nil ? LabSize.shadow : LabSize.shadowLift),
                    y: lifted ? LabSize.shadowYLift : LabSize.shadowY)
            .offset(y: lifted && !reduce ? -LabSize.lift : 0)
            .contentShape(shape)
            .onHover { if interactive { hover = $0 } }
            .animation(labMotion(Motion.base, reduce: reduce), value: hover)
    }
}

extension View {
    func labSurface(tint: Color? = nil, interactive: Bool = false, dashed: Bool = false, padding: CGFloat = Space.xl, radius: CGFloat? = nil) -> some View {
        modifier(LabSurface(tint: tint, interactive: interactive, dashed: dashed, padding: padding, radius: radius))
    }
}

/// A section's title on a page: "Needs you", "Apps", "Automations". A small muted label:
/// sm, medium (R15).
struct LabSectionTitle: View {
    @Environment(\.theme) private var theme
    let text: String
    var body: some View {
        Text(text)
            .font(.bench(TypeScale.sm, .medium))
            .foregroundStyle(theme.colors.muted)
            .accessibilityAddTraits(.isHeader)
    }
}

/// A card's own heading, with a quiet link on the right ("Open", "All").
struct LabCardHeading<Trailing: View>: View {
    @Environment(\.theme) private var theme
    let text: String
    var note: String? = nil
    @ViewBuilder var trailing: Trailing

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
            // A section label, as on Home: sm, medium, muted (R15).
            Text(text).font(.bench(TypeScale.sm, .medium)).foregroundStyle(theme.colors.muted)
                .accessibilityAddTraits(.isHeader)
            if let note { Text(note).font(.bench(TypeScale.sm)).foregroundStyle(theme.colors.muted).lineLimit(1) }
            Spacer(minLength: Space.sm)
            trailing
        }
    }
}

extension LabCardHeading where Trailing == EmptyView {
    init(_ text: String, note: String? = nil) { self.init(text: text, note: note) { EmptyView() } }
}

/// A suggestion: a rounded chip that fills the composer and sends nothing.
/// A capsule option of a set: the chosen one on the accent's soft tint with an accent ring
/// (docs/UI-RULES.md R13). The pause sheet's "Keep open" and "Stop it too".
struct ChoiceCapsule: View {
    @Environment(\.theme) private var theme
    let text: String
    let selected: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(text)
                .font(.bench(TypeScale.sm, .medium))
                .foregroundStyle(selected ? theme.colors.accent : theme.colors.text)
                .lineLimit(1)
                .padding(.horizontal, Space.md + Space.xs)
                .frame(height: LabSize.control)
                .background(selected ? theme.colors.accent.opacity(0.12) : theme.colors.fill(0.06), in: Capsule())
                .overlay(Capsule().strokeBorder(selected ? theme.colors.accent : theme.colors.fill(0.12), lineWidth: LabSize.hairline * 1.5))
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
    }
}

struct SuggestionChip: View {
    @Environment(\.theme) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduce
    let text: String
    let action: () -> Void
    @State private var hover = false

    var body: some View {
        Button(action: action) {
            Text(text)
                .font(.bench(TypeScale.sm))
                .foregroundStyle(theme.colors.text.opacity(hover ? 1 : 0.92))
                .lineLimit(1)
                .padding(.horizontal, Space.md)
                .frame(height: LabSize.chip + Space.xs)
                .background(hover ? theme.colors.surface1 : theme.colors.fill(0.03), in: Capsule())
                .overlay(Capsule().strokeBorder(theme.colors.fill(hover ? 0.16 : 0.12)))
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .onHover { hover = $0 }
        .animation(labMotion(Motion.fast, reduce: reduce), value: hover)
        .help("Fills the box; nothing is sent")
    }
}

/// A divider inside a card.
struct LabRule: View {
    @Environment(\.theme) private var theme
    var body: some View { Rectangle().fill(theme.colors.fill(0.08)).frame(height: LabSize.hairline) }
}

private struct AppSlugsKey: EnvironmentKey { static let defaultValue: [String] = [] }

extension EnvironmentValues {
    /// Every App's slug in the lab, live or not: an App's tint is its place among them.
    var appSlugs: [String] {
        get { self[AppSlugsKey.self] }
        set { self[AppSlugsKey.self] = newValue }
    }
}

/// An App's icon: its initial on a tint drawn from its name, so each App keeps its colour.
struct AppIcon: View {
    @Environment(\.theme) private var theme
    let name: String
    @Environment(\.appSlugs) private var appSlugs
    /// The App's slug, which picks its tint (`appTintIndex`); the name when there is none.
    var slug: String? = nil
    var size: CGFloat = LabSize.appIcon

    var body: some View {
        let tint = appTints[appTintIndex(slug ?? name, among: appSlugs)]
        RoundedRectangle(cornerRadius: theme.radius, style: .continuous)
            .fill(tint)
            .overlay(
                Text(String(name.trimmingCharacters(in: .whitespaces).prefix(1)).uppercased())
                    .font(.bench(AppIcon.initialSize(size), .medium))
                    .foregroundStyle(Color.white)
            )
            .frame(width: size, height: size)
            .accessibilityHidden(true)
    }

    /// The initial's size: the type token nearest to about two fifths of the icon.
    static func initialSize(_ icon: CGFloat) -> CGFloat {
        let scale = [TypeScale.xs, TypeScale.sm, TypeScale.md, TypeScale.lg, TypeScale.xl, TypeScale.xxl]
        return scale.min { abs($0 - icon * 0.42) < abs($1 - icon * 0.42) } ?? TypeScale.md
    }
}
