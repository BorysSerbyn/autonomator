import Foundation
import Testing

@testable import AutonomatorUICore

private let gapList = """
    [{"occurrence":"2026-11-18T17:00:00Z","at":"2026-11-18T17:00:00Z","origin":"schedule","outcome":"missed","run":"t/1"},
     {"occurrence":"2026-11-19T17:00:00Z","at":"2026-11-19T17:00:00Z","origin":"schedule","outcome":"failed","reason":"502","run":"t/2"}]
    """
private let timesheet = """
    {"name":"timesheet","path":"/p","called":"prompt","section":"routines","sectionTitle":"Routine","noun":"routine","icon":"clock","target":{"action":"show-run"},"listText":"","about":"","fileTitle":"Prompt file","readOnlyNote":"","accessTitle":"What it can reach","when":"By hand","dependencies":[],"tools":[],"enabled":true,"trusted":true,"timeout":"10m","effort":"default","builtinTools":[],
     "session":"none","source":"","eachRun":"stands-alone","catchUpWindow":"14d","gaps":2,
     \(actions(("run", "run timesheet --detach"), ("catch-up", "routines catch-up timesheet"), ("dismiss", "routines dismiss timesheet"))),
     "gapList":\(gapList)}
    """

@MainActor
@Test func resolveCatchesUpOrDismissesAll() async throws {
    let (cli, log) = try scriptedCLI([
        "automations show --json -- timesheet": timesheet,
        "routines catch-up timesheet --dry-run --json":
            #"{"routine":"timesheet","dryRun":true,"left":5,"gaps":\#(gapList)}"#,
        "routines catch-up timesheet --json": #"{"routine":"timesheet","left":5,"gaps":\#(gapList)}"#,
        "routines dismiss timesheet --all --json": "!the history folder is read-only",
    ])
    let view = try CoreJSON.decoder().decode(HookView.self, from: Data(timesheet.utf8))
    let resolve = Resolve(name: "timesheet", cli: cli)
    resolve.view = { view }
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
            "automations show --json -- timesheet", "routines dismiss timesheet --all --json",
        ])
}

@Test func missedOccurrencesReasonOpensResolve() throws {
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion":5,"updatedAt":"2026-11-23T09:00:00Z",
             "nodes":[{"key":"core","name":"","status":{"health":"attention","idling":true},"target":{"action":"show-app"},
              "problemsBelow":[{"action":"show-run","routine":"timesheet","text":"timesheet: 2 runs to catch up","gaps":true,"health":"attention"},
                               {"action":"show-run","routine":"tell","text":"tell: 1 run to catch up","gaps":true,"health":"attention"}]}]}
            """.utf8))
    #expect(
        status.reaching.map(\.target) == [
            .show(.automation("timesheet"), gaps: true), .show(.automation("tell"), gaps: true),
        ])
    #expect(status.reaching.map(\.dot) == [.yellow, .yellow])
}

private func logged(_ log: URL) -> [String] {
    ((try? String(contentsOf: log, encoding: .utf8)) ?? "").split(separator: "\n").map(String.init)
}
