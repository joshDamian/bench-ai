import AppKit
import SwiftUI

// Bench's tokens, as SwiftUI reads them. Views take colours from `theme.colors` and sizes
// from Space and TypeScale, never from a literal - CLAUDE.md's rule for the web components.

private struct ThemeKey: EnvironmentKey {
    static let defaultValue: BenchThemeSpec = macDark
}

extension EnvironmentValues {
    var theme: BenchThemeSpec {
        get { self[ThemeKey.self] }
        set { self[ThemeKey.self] = newValue }
    }
}

func themeById(_ id: String) -> BenchThemeSpec { benchThemes.first { $0.id == id } ?? benchThemes[0] }

/// The spacing scale (web/app.css --space-*).
enum Space {
    static let xs: CGFloat = 4
    static let sm: CGFloat = 8
    static let md: CGFloat = 12
    static let lg: CGFloat = 16
    static let xl: CGFloat = 24
    /// --space-7: between the sections of a page.
    static let xxl: CGFloat = 32
    /// --space-half: a hairline's gap.
    static let half: CGFloat = 2
}

/// The type scale (web/app.css --text-*).
enum TypeScale {
    static let xs: CGFloat = 11
    static let sm: CGFloat = 12.5
    static let md: CGFloat = 14
    static let lg: CGFloat = 16
    static let xl: CGFloat = 20
    /// --text-2xl: a page's own name.
    static let xxl: CGFloat = 28
}

struct Themed: ViewModifier {
    @AppStorage("appearance") private var appearance = Appearance.system.rawValue
    @Environment(\.colorScheme) private var scheme
    /// Bumped when the Mac's accent colour changes, so the palette is rebuilt.
    @State private var accentVersion = 0

    func body(content: Content) -> some View {
        let a = Appearance(rawValue: appearance) ?? .system
        let dark = a == .system ? scheme == .dark : a == .dark
        let base = dark ? macDark : macLight
        let t = base.systemAccent()
        let _ = accentVersion
        content
            .environment(\.theme, t)
            .preferredColorScheme(a == .system ? nil : (a == .dark ? .dark : .light))
            .tint(t.colors.accent)
            .onReceive(NotificationCenter.default.publisher(for: NSColor.systemColorsDidChangeNotification)) { _ in accentVersion += 1 }
    }
}

extension View {
    func themed() -> some View { modifier(Themed()) }
}

extension BenchColors {
    func status(_ s: String) -> Color {
        switch s {
        case "running": accent
        case "waiting": warn
        case "error": bad
        default: dotIdle
        }
    }
}

func statusLabel(_ s: String) -> String {
    switch s {
    case "running": "Working"
    case "waiting": "Needs you"
    case "error": "Error"
    default: "Idle"
    }
}

// MARK: - The Lab's tokens (Home, a System, Conversations)

/// Sizes the Lab pages use that are not on the spacing scale: the measures of the Gallery
/// mocks (home-options-v2.html, system-page.html), named so views never carry a number.
enum LabSize {
    /// The widest a Lab page's content grows.
    static let page: CGFloat = 1120
    /// Something stopped on purpose, such as an App paused with its automation: faded, still
    /// readable. The phone uses the same (Tint.quiet).
    static let quiet: Double = 0.5
    /// The side margin of a Lab page.
    static let gutter: CGFloat = 80
    /// Home's composer, centred.
    static let composer: CGFloat = 720
    /// The System page's side column.
    static let side: CGFloat = 352
    /// The Conversations list.
    static let list: CGFloat = 340
    /// The narrowest the reading pane's text column gets, and the widest it grows.
    static let reading: CGFloat = 740
    /// An App card's icon.
    static let appIcon: CGFloat = 48
    /// The health glyph on a card, and in a row.
    static let glyph: CGFloat = 16
    static let glyphSmall: CGFloat = 14
    /// Controls: a chip, a small button, a button, a header button.
    static let chip: CGFloat = 28
    static let control: CGFloat = 32
    static let controlLarge: CGFloat = 36
    /// The top bar.
    static let bar: CGFloat = 52
    /// The search field in the top bar.
    static let search: CGFloat = 300
    /// A command list and the model menu.
    static let menu: CGFloat = 420
    static let modelMenu: CGFloat = 340
    /// The model menu's tallest: past it the list scrolls inside the menu, never the page.
    static let modelMenuHeight: CGFloat = 360
    /// The fade at the top and bottom of a list that scrolls inside a menu.
    static let menuFade: CGFloat = 14
    /// An automation card's least height, so a row of cards lines up.
    static let card: CGFloat = 164
    /// A Needs-you card's least height.
    static let need: CGFloat = 112
    /// A failed job's output popover: room for its last lines.
    static let popoverWidth: CGFloat = 480
    static let popoverHeight: CGFloat = 200
    /// The text column of a cause, a purpose or a Needs-you line.
    static let line: CGFloat = 640
    /// A hairline, and a focus ring or a selected edge.
    static let hairline: CGFloat = 1
    static let ring: CGFloat = 2
    /// How far a card lifts on hover.
    static let lift: CGFloat = 2
    /// The grid of a dashed outline.
    static let dash: CGFloat = 4
    /// A card's soft shadow, at rest and lifted on hover, and how far it falls.
    static let shadow: CGFloat = 3
    static let shadowLift: CGFloat = 14
    static let shadowY: CGFloat = 1
    static let shadowYLift: CGFloat = 6
    /// The composer's text, at least and at most, in lines.
    static let composerLines = 2
    static let composerMaxLines = 8
}

/// The type weights (design-tokens.json font.weight): regular 400, medium 600 and bold 650.
/// 650 is real, between the system's semibold and bold, not SwiftUI's `.bold` (700). Bold is
/// for the page title only, once per screen (docs/UI-RULES.md R15).
enum TypeWeight {
    /// `title` is the token "bold" (650): the page title's weight, and nothing else's.
    case regular, medium, title

    var ns: NSFont.Weight {
        switch self {
        case .regular: .regular
        case .medium: .semibold
        case .title: NSFont.Weight(rawValue: (NSFont.Weight.semibold.rawValue + NSFont.Weight.bold.rawValue) / 2)
        }
    }
}

extension Font {
    /// The interface face at a token size and weight.
    static func bench(_ size: CGFloat, _ weight: TypeWeight = .regular) -> Font {
        Font(NSFont.systemFont(ofSize: size, weight: weight.ns))
    }

    /// The page title: the theme's title face (the system face on the Mac), 2xl, bold.
    static var benchTitle: Font { bench(TypeScale.xxl, .title) }

    /// Monospaced, at a token size and weight, for commands in a list.
    static func benchMono(_ size: CGFloat, _ weight: TypeWeight = .regular) -> Font {
        Font(NSFont.monospacedSystemFont(ofSize: size, weight: weight.ns))
    }
}

/// How long the Lab's changes take. Every animation reads one of these, and none runs under
/// Reduce Motion (`labMotion`).
enum Motion {
    static let fast: Double = 0.12
    static let base: Double = 0.18
    static let slow: Double = 0.26
}

/// An animation that stops under Reduce Motion: the change still happens, at once.
func labMotion(_ duration: Double, reduce: Bool) -> Animation? {
    reduce ? nil : .easeOut(duration: duration)
}

// MARK: - App tints

/// An App icon's colour, the same on every device and in light and dark: these six, in this
/// order (the Android client has the same list), chosen by `appTintIndex(slug, among:)`.
let appTints: [Color] = [
    Color(.sRGB, red: 0x2F / 255.0, green: 0x6B / 255.0, blue: 0xE0 / 255.0, opacity: 1),
    Color(.sRGB, red: 0x1F / 255.0, green: 0x9D / 255.0, blue: 0x55 / 255.0, opacity: 1),
    Color(.sRGB, red: 0xB7 / 255.0, green: 0x79 / 255.0, blue: 0x1F / 255.0, opacity: 1),
    Color(.sRGB, red: 0x7C / 255.0, green: 0x4D / 255.0, blue: 0xDB / 255.0, opacity: 1),
    Color(.sRGB, red: 0x13 / 255.0, green: 0x8A / 255.0, blue: 0x8A / 255.0, opacity: 1),
    Color(.sRGB, red: 0x4A / 255.0, green: 0x4F / 255.0, blue: 0x5A / 255.0, opacity: 1),
]

/// Which of `appTints` an App wears: its slug's place in the alphabetical list of every
/// App's slug (live or not, as the lab returns them), modulo six. Up to six Apps never share
/// a colour. A slug not in the list is placed where it would sort.
func appTintIndex(_ slug: String, among slugs: [String]) -> Int {
    let sorted = Array(Set(slugs.filter { !$0.isEmpty } + [slug])).sorted()
    return (sorted.firstIndex(of: slug) ?? 0) % appTints.count
}
