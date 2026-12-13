import XCTest
@testable import Bench

// The composer's drafts (Data/ComposerDrafts.swift): typed words outlive the page and a
// relaunch, files live in memory only, and sending clears them.

final class ComposerDraftsTests: XCTestCase {
    private var suite: String!
    private var defaults: UserDefaults!

    override func setUp() {
        suite = "bench.drafts.test.\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suite)
    }

    override func tearDown() {
        defaults.removePersistentDomain(forName: suite)
    }

    func testKeepsWordsPerPlace() {
        let d = ComposerDrafts(defaults: defaults)
        d.setText("Why is the stream silent", for: ComposerDrafts.session("s1"))
        d.setText("Set up a digest", for: ComposerDrafts.home)
        XCTAssertEqual(d.text(ComposerDrafts.session("s1")), "Why is the stream silent")
        XCTAssertEqual(d.text(ComposerDrafts.home), "Set up a digest")
        XCTAssertEqual(d.text(ComposerDrafts.session("s2")), "", "another session has its own draft")
        XCTAssertEqual(d.text(ComposerDrafts.unit("meme-hunter")), "")
    }

    func testBlankWordsClearThePlace() {
        let d = ComposerDrafts(defaults: defaults)
        d.setText("half a thought", for: ComposerDrafts.home)
        d.setText("  \n", for: ComposerDrafts.home)
        XCTAssertEqual(d.text(ComposerDrafts.home), "")
        XCTAssertNil((defaults.dictionary(forKey: ComposerDrafts.key) as? [String: Any])?[ComposerDrafts.home])
    }

    func testWordsSurviveARelaunch() {
        ComposerDrafts(defaults: defaults).setText("Change the max position to $20", for: ComposerDrafts.unit("trader"))
        let again = ComposerDrafts(defaults: defaults)
        XCTAssertEqual(again.text(ComposerDrafts.unit("trader")), "Change the max position to $20")
    }

    func testFilesAreKeptInMemoryOnly() {
        let d = ComposerDrafts(defaults: defaults)
        let f = [HomeAttachment(url: URL(fileURLWithPath: "/tmp/chart.png"))]
        d.setFiles(f, for: ComposerDrafts.home)
        XCTAssertEqual(d.files(ComposerDrafts.home, as: HomeAttachment.self), f)
        XCTAssertEqual(ComposerDrafts(defaults: defaults).files(ComposerDrafts.home, as: HomeAttachment.self), [], "not saved past the app's life")
    }

    func testSendingClearsWordsAndFiles() {
        let d = ComposerDrafts(defaults: defaults)
        d.setText("Retry the stream", for: ComposerDrafts.session("s1"))
        d.setFiles([HomeAttachment(url: URL(fileURLWithPath: "/tmp/log.txt"))], for: ComposerDrafts.session("s1"))
        d.clear(ComposerDrafts.session("s1"))
        XCTAssertEqual(d.text(ComposerDrafts.session("s1")), "")
        XCTAssertEqual(d.files(ComposerDrafts.session("s1"), as: HomeAttachment.self), [])
        XCTAssertEqual(ComposerDrafts(defaults: defaults).text(ComposerDrafts.session("s1")), "")
    }

    func testTheOldestGoPastTheLimit() {
        let d = ComposerDrafts(defaults: defaults)
        for i in 0...ComposerDrafts.limit { d.setText("draft \(i)", for: ComposerDrafts.session("s\(i)")) }
        let kept = (0...ComposerDrafts.limit).filter { !d.text(ComposerDrafts.session("s\($0)")).isEmpty }
        XCTAssertEqual(kept.count, ComposerDrafts.limit)
        XCTAssertEqual(d.text(ComposerDrafts.session("s\(ComposerDrafts.limit)")), "draft \(ComposerDrafts.limit)", "the newest stays")
    }

    /// The bug Joshua saw: words typed in a session, the page left (its model let go) and opened
    /// again, came back empty.
    @MainActor
    func testASessionsDraftOutlivesItsPage() {
        let id = "draft-test-\(UUID().uuidString)"
        let store = BenchStore(config: ServerConfig(baseURL: "http://127.0.0.1:9", token: nil))
        let first = SessionModel.of(sessionId: id, store: store)
        first.draft = "Look at the fills from last night"
        SessionModel.release(id)
        let again = SessionModel.of(sessionId: id, store: store)
        XCTAssertFalse(first === again, "the page's model was let go and made again")
        XCTAssertEqual(again.draft, "Look at the fills from last night")
        // Sent: the draft goes.
        again.draft = ""
        SessionModel.release(id)
        XCTAssertEqual(SessionModel.of(sessionId: id, store: store).draft, "")
        SessionModel.release(id)
        ComposerDrafts.shared.clear(ComposerDrafts.session(id))
    }
}
