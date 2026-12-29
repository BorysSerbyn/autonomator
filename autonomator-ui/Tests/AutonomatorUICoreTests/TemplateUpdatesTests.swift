import Foundation
import Testing

@testable import AutonomatorUICore

private let outdated = """
    [{"id":"automation:standup","name":"standup","kind":"routine","template":"standup","installedVersion":"1.0","version":"1.2","changes":"Posts to the thread","edited":"yes"},
     {"id":"automation:digest","name":"digest","kind":"routine","template":"digest","version":"2","edited":"unknown"},
     {"id":"automation:open-meet","name":"open-meet","kind":"routine","template":"open-meet","installedVersion":"1","version":"2","edited":"no","with":["stream:cal"],"withText":"Also updates the stream cal."},
     {"id":"automation:sync","name":"sync","kind":"routine","template":"sync","edited":"no","blocked":"its template has no program now"}]
    """

private func fakeCLI(failOverride: Bool = false) throws -> (CLI, URL) {
    let dir = FileManager.default.temporaryDirectory.appending(path: "autonomator-ui-test-\(UUID().uuidString)")
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    let log = dir.appending(path: "log")
    let script = dir.appending(path: "autono")
    let failed = dir.appending(path: "failed")
    let override =
        failOverride
        ? #"touch '\#(failed.path)'; echo '{"error":"building sync: go not found"}'; exit 1"#
        : #"echo '{"overridden":[{"id":"automation:standup","name":"standup","kind":"routine","version":"1.2","trusted":true},{"id":"automation:open-meet","name":"open-meet","kind":"routine","version":"2","trusted":false}]}'"#
    try """
    #!/bin/sh
    echo "$*" >> '\(log.path)'
    case "$1 $2" in
    "templates outdated")
        if [ -e '\(failed.path)' ]; then
            echo '[{"id":"automation:digest","name":"digest","kind":"routine","template":"digest","edited":"unknown"}]'
        else
            cat <<'EOF'
    \(outdated)
    EOF
        fi ;;
    "templates override") \(override) ;;
    "templates skip") echo '{"skipped":[]}' ;;
    esac
    """.write(to: script, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)
    return (CLI(executable: script), log)
}

private func ran(_ log: URL) -> [String] {
    ((try? String(contentsOf: log, encoding: .utf8)) ?? "").split(separator: "\n").map(String.init)
}

@MainActor
private func loaded(failOverride: Bool = false) async throws -> (TemplateUpdates, URL) {
    let (cli, log) = try fakeCLI(failOverride: failOverride)
    let model = TemplateUpdates(cli: cli)
    await model.load()
    return (model, log)
}

@MainActor
@Test func templateUpdatesStartUnticked() async throws {
    let (model, _) = try await loaded()
    #expect(model.updates.map(\.name) == ["standup", "digest", "open-meet", "sync"])
    #expect(model.ticked.isEmpty && !model.canOverride && model.undecided)
    #expect(model.updates[2].withText == "Also updates the stream cal.")
    #expect(model.updates[3].blockedReason == "its template has no program now")
}

@MainActor
@Test func overrideReplacesTheTickedAndSkipsTheRest() async throws {
    let (model, log) = try await loaded()
    model.setTicked("automation:standup", true)
    model.setTicked("automation:open-meet", true)
    await model.override()
    #expect(
        ran(log) == [
            "templates outdated --json", "templates override --skip-rest --json -- automation:standup automation:open-meet",
        ])
    #expect(model.phase == .done && model.error == nil && !model.undecided)
    #expect(model.overridden.map(\.name) == ["standup", "open-meet"])
    #expect(model.overridden.map(\.trusted) == [true, false])
}

@MainActor
@Test func failedOverrideShowsWhatsLeft() async throws {
    let (model, log) = try await loaded(failOverride: true)
    model.selectAll()
    await model.override()
    #expect(model.error == "building sync: go not found")
    #expect(model.phase == .choosing && model.updates.map(\.name) == ["digest"])
    #expect(model.ticked == ["automation:digest"])
    #expect(!ran(log).contains { $0.hasPrefix("templates skip") })
}

@MainActor
@Test func notNowSkipsThemAll() async throws {
    let (model, log) = try await loaded()
    model.setTicked("automation:standup", true)
    #expect(await model.notNow())
    #expect(model.phase == .done && !model.undecided)
    #expect(await model.notNow())
    #expect(ran(log) == ["templates outdated --json", "templates skip --all --json"])
}
