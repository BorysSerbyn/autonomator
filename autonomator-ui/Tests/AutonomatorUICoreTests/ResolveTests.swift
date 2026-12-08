import Foundation
import Testing

@testable import AutonomatorUICore

private let gapList = """
    [{"occurrence":"2026-11-18T17:00:00Z","at":"2026-11-18T17:00:00Z","trigger":"schedule","outcome":"missed","run":"t/1"},
     {"occurrence":"2026-11-19T17:00:00Z","at":"2026-11-19T17:00:00Z","trigger":"schedule","outcome":"failed","reason":"502","run":"t/2"}]
    """
private let timesheet = """
    {"name":"timesheet","path":"/p","servers":[],"tools":[],"enabled":true,"trusted":true,"timeout":"10m","effort":"default","builtinTools":[],
     "session":"none","source":"","eachRun":"stands-alone","catchUpWindow":"14d","gaps":2,
     "actions":["run","catch-up","dismiss"],"gapList":\(gapList)}
    """

@MainActor
@Test func resolveCatchesUpOrDismissesAll() async throws {
    let (cli, log) = try scriptedCLI([
        "routines show timesheet --json": timesheet,
        "routines catch-up timesheet --dry-run --json":
            #"{"routine":"timesheet","dryRun":true,"left":5,"gaps":\#(gapList)}"#,
        "routines catch-up timesheet --json": #"{"routine":"timesheet","left":5,"gaps":\#(gapList)}"#,
        "routines dismiss timesheet --all --json": "!the history folder is read-only",
    ])
    let resolve = Resolve(name: "timesheet", kind: .routine, cli: cli)
    var resolved = 0
    resolve.resolved = { resolved += 1 }
    await resolve.show(.catchUp)
    #expect(resolve.dialog == .catchUp && resolve.gaps?.count == 2 && resolve.left == 5)
    await resolve.confirm()
    #expect(resolve.dialog == nil && resolved == 1)
    await resolve.show(.dismiss)
    #expect(resolve.gaps?.map(\.occurrence) == ["2026-11-18T17:00:00Z", "2026-11-19T17:00:00Z"] && resolve.left == 0)
    await resolve.confirm()
    #expect(resolve.dialog == .dismiss && resolve.error == "the history folder is read-only" && resolved == 1)
    #expect(
        logged(log) == [
            "routines catch-up timesheet --dry-run --json", "routines catch-up timesheet --json",
            "routines show timesheet --json", "routines dismiss timesheet --all --json",
        ])
}

@Test func resolvingInWords() {
    #expect(ResolveWords.count(1) == "1 missed occurrence" && ResolveWords.count(1000) == "1000+ missed occurrences")
    #expect(ResolveWords.why(3) == "Yellow: 3 missed occurrences to catch up or dismiss.")
    let progress = CatchingUp(done: 1, failed: 1, left: 1, startedAt: Date())
    #expect(ResolveWords.progress(progress) == "Caught up 1 of 3 · 1 failed · 1 to go")
    #expect(ResolveWords.eachRun("stands-alone", window: "14d")?.words == "Each run stands on its own")
    #expect(ResolveWords.eachRun("stands-alone", window: "14d")?.detail.hasSuffix("(for 14d).") == true)
    #expect(ResolveWords.eachRun("supersedes-previous", window: nil)?.words == "Each run replaces the last")
    #expect(ResolveWords.eachRun(nil, window: nil) == nil)
}

@Test func missedOccurrencesReasonOpensResolve() throws {
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion":2,"updatedAt":"2026-11-23T09:00:00Z","health":"attention","busy":false,"routines":[],
             "reasons":[{"routine":"timesheet","text":"timesheet: 2 runs to catch up","gaps":true},
                        {"routine":"tell","hook":true,"text":"tell: 1 run to catch up","gaps":true}]}
            """.utf8))
    #expect(status.reasons?.map(\.target) == [.gaps("timesheet", hook: false), .gaps("tell", hook: true)])
    #expect(status.reasons?.map(\.dot) == [.yellow, .yellow])
}

private func logged(_ log: URL) -> [String] {
    ((try? String(contentsOf: log, encoding: .utf8)) ?? "").split(separator: "\n").map(String.init)
}
