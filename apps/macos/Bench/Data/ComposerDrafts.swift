import Foundation

/// What is typed in a composer and not sent yet, per place: a session ("session:<id>"), Home
/// ("home") and a System page ("unit:<ref>"). The words are kept for the app's life and saved
/// in the app's defaults, so they come back after a relaunch; attached files are kept in memory
/// only. Sending clears the place's draft. The phone has the same (data/Drafts.kt).
final class ComposerDrafts: @unchecked Sendable {
    static let shared = ComposerDrafts(defaults: .standard)

    static let home = "home"
    static func session(_ id: String) -> String { "session:\(id)" }
    static func unit(_ ref: String) -> String { "unit:\(ref)" }

    /// The defaults key the words are saved under.
    static let key = "composerDrafts"
    /// At most this many places keep words; the oldest go first.
    static let limit = 200

    private let defaults: UserDefaults?
    private let lock = NSLock()
    private var texts: [String: String]
    /// When each place's words last changed, so the oldest can go past `limit`.
    private var touched: [String: Double]
    private var files: [String: Any] = [:]

    /// `defaults` nil keeps the words in memory only (tests).
    init(defaults: UserDefaults?) {
        self.defaults = defaults
        let saved = defaults?.dictionary(forKey: Self.key) as? [String: [String: Any]] ?? [:]
        texts = saved.compactMapValues { $0["text"] as? String }
        touched = saved.compactMapValues { $0["at"] as? Double }
    }

    func text(_ place: String) -> String {
        lock.lock(); defer { lock.unlock() }
        return texts[place] ?? ""
    }

    /// Keeps the words; blank words clear the place.
    func setText(_ text: String, for place: String) {
        lock.lock()
        if text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            guard texts.removeValue(forKey: place) != nil else { lock.unlock(); return }
            touched.removeValue(forKey: place)
        } else {
            guard texts[place] != text else { lock.unlock(); return }
            texts[place] = text
            touched[place] = Date().timeIntervalSince1970
            if texts.count > Self.limit, let oldest = touched.min(by: { $0.value < $1.value })?.key {
                texts.removeValue(forKey: oldest)
                touched.removeValue(forKey: oldest)
            }
        }
        let snapshot = texts.reduce(into: [String: [String: Any]]()) { out, kv in out[kv.key] = ["text": kv.value, "at": touched[kv.key] ?? 0] }
        lock.unlock()
        defaults?.set(snapshot, forKey: Self.key)
    }

    /// The files attached to the place's draft, kept in memory only.
    func files<T>(_ place: String, as: T.Type = T.self) -> [T] {
        lock.lock(); defer { lock.unlock() }
        return files[place] as? [T] ?? []
    }

    func setFiles<T>(_ list: [T], for place: String) {
        lock.lock(); defer { lock.unlock() }
        if list.isEmpty { files.removeValue(forKey: place) } else { files[place] = list }
    }

    /// The message was sent: its words and files go.
    func clear(_ place: String) {
        setText("", for: place)
        setFiles([Any](), for: place)
    }
}
