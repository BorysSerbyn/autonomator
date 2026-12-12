import Foundation
import Testing

@testable import AutonomatorUICore

@Test func decodesSharedContractExample() throws {
    let url = URL(filePath: #filePath)
        .deletingLastPathComponent()
        .appending(path: "../../../contracts/examples/run-status.json")
    let status = try RunStatus.decode(Data(contentsOf: url))
    #expect(status.schemaVersion == RunStatus.supportedSchemaVersion)
    #expect(status.health == .error)
    #expect(status.validUntil != nil)
}

@Test func decodesWhatTheCoreWrites() throws {
    let json = """
        {"schemaVersion":2,"updatedAt":"2026-11-18T11:28:03.713458-05:00",
         "validUntil":"2026-11-18T11:29:03.713458-05:00","health":"ok","busy":false,
         "routines":[{"name":"standup","enabled":true,"nextRunAt":"2026-11-19T09:20:00-05:00",
           "lastRun":{"startedAt":"2026-11-18T09:20:01.5Z","outcome":"success"}}]}
        """
    let status = try RunStatus.decode(Data(json.utf8))
    #expect(status.health == .ok)
    #expect(status.validUntil == CoreJSON.parseDate("2026-11-18T16:29:03.713458Z"))
    #expect(status.routines.first?.lastRun?.outcome == .success)
}

@Test func lightShowsTheCoresVerdictWhileItResponds() throws {
    func status(_ health: String, validUntil: String? = "2026-11-18T09:31:00Z") throws -> RunStatus {
        let valid = validUntil.map { #""validUntil":"\#($0)","# } ?? ""
        return try RunStatus.decode(
            Data(
                """
                {"schemaVersion":2,"updatedAt":"2026-11-18T09:30:00Z",\(valid)"health":"\(health)","busy":false,"routines":[]}
                """.utf8))
    }
    let now = try #require(CoreJSON.parseDate("2026-11-18T09:30:30Z"))
    #expect(RunStatus.light(for: try status("ok"), now: now) == .green)
    #expect(RunStatus.light(for: try status("error"), now: now) == .red)
    #expect(RunStatus.light(for: try status("none"), now: now) == .grey)
    #expect(RunStatus.light(for: nil, now: now) == .red)
    #expect(RunStatus.light(for: try status("ok", validUntil: "2026-11-18T09:30:00Z"), now: now) == .red)
    #expect(RunStatus.light(for: try status("ok", validUntil: nil), now: now) == .red)
}

@Test func unsupportedSchemaIsUnknown() {
    let line = Data(#"{"schemaVersion":99,"updatedAt":"2026-11-18T09:31:00Z","health":"ok","routines":[]}"#.utf8)
    #expect(StatusStream.status(from: line) == nil)
    #expect(StatusStream.status(from: Data("not json".utf8)) == nil)
}

@Test func cliRunsCommandsAndReportsFailure() throws {
    let echo = CLI(executable: URL(filePath: "/bin/echo")).exec(["hi"])
    #expect(echo.ok && String(decoding: echo.stdout, as: UTF8.self) == "hi\n")
    #expect(!CLI(executable: URL(filePath: "/usr/bin/false")).exec([]).ok)
    #expect(!CLI(executable: URL(filePath: "/nonexistent")).exec([]).ok)
    let sh = CLI(executable: URL(filePath: "/bin/sh")).exec([
        "-c", "echo out; echo 'Error: no such routine' >&2; exit 1",
    ])
    #expect(!sh.ok && sh.failure.message == "no such routine")
}

@Test func cliStopsACommandThatHangs() {
    var cli = CLI(executable: URL(filePath: "/bin/sleep"))
    cli.timeout = 0.5
    let started = Date()
    let hung = cli.exec(["30"])
    #expect(!hung.ok && hung.failure.message.hasSuffix(" 30 didn't answer in 1 second"))
    #expect(Date().timeIntervalSince(started) < 10)
    #expect(cli.exec(["0.1"], timeout: .infinity).ok)
    #expect(CLI.duration(120) == "2 minutes" && CLI.duration(30) == "30 seconds")
}

@Test func failureIsTheCoresErrorObject() {
    func output(_ stdout: String, _ stderr: String) -> CLI.Output {
        CLI.Output(stdout: Data(stdout.utf8), stderr: stderr, ok: false)
    }
    let multiline = "ui: launchctl failed\nscheduler: launchctl failed"
    let json = output(#"{"error":"ui: launchctl failed\nscheduler: launchctl failed"}"#, "Error: ui: …")
    #expect(json.failure.message == multiline)
    #expect(output("", "Error: \(multiline)\n").failure.message == multiline)
    #expect(output("", "panic: boom").failure.message == "panic: boom")
    #expect(output("", "").failure.message == "autono failed")
}

@Test func eachReasonOpensWhatItsAbout() throws {
    let json = """
        {"schemaVersion":2,"updatedAt":"2026-11-22T14:55:10Z","health":"error","busy":false,"routines":[],
         "hooks":[{"name":"home-joke","enabled":true,"stream":"home-key",
                   "streamProblem":"home-key is failing: can't listen to the keyboard",
                   "problem":"its stream home-key is failing: can't listen to the keyboard","health":"error"}],
         "reasons":[{"stream":"home-key",
                     "text":"home-key is failing: can't listen to the keyboard (home-joke and say-hi listen to it)"},
                    {"routine":"say-hi","hook":true,"text":"say-hi failed","run":"say-hi/r1","failed":true},
                    {"routine":"wave","hook":true,"text":"wave can't run","detail":"it isn't trusted"},
                    {"routine":"standup","text":"standup failed","run":"standup/r2","failed":true},
                    {"routine":"digest","text":"digest can't be scheduled"},
                    {"text":"The scheduler can't work"},{"text":"Finish Setup (1 to do)…","setup":true}]}
        """
    let status = try RunStatus.decode(Data(json.utf8))
    #expect(
        status.reasons?.map(\.target) == [
            .stream("home-key"), .hook("say-hi", run: "say-hi/r1"), .hook("wave", run: nil),
            .routine("standup", run: "standup/r2"), .routine("digest", run: nil), nil, .setup,
        ])
    #expect(status.reasons?.map(\.isFailed) == [false, true, false, true, false, false, false])
    #expect(status.hook("home-joke")?.stream == "home-key")
}

@Test func pulsesOnlyWhileTheCoreSaysBusyAndResponds() throws {
    func status(busy: Bool, validUntil: String) throws -> RunStatus {
        try RunStatus.decode(
            Data(
                """
                {"schemaVersion":2,"updatedAt":"2026-11-18T09:30:00Z","validUntil":"\(validUntil)",
                 "health":"ok","busy":\(busy),"routines":[]}
                """.utf8))
    }
    let now = try #require(CoreJSON.parseDate("2026-11-18T09:30:30Z"))
    #expect(RunStatus.pulsing(for: try status(busy: true, validUntil: "2026-11-18T09:31:00Z"), now: now))
    #expect(!RunStatus.pulsing(for: try status(busy: false, validUntil: "2026-11-18T09:31:00Z"), now: now))
    #expect(!RunStatus.pulsing(for: try status(busy: true, validUntil: "2026-11-18T09:30:00Z"), now: now))
    #expect(!RunStatus.pulsing(for: nil, now: now))
}

@Test func statusStreamSplitsLines() {
    let one = #"{"schemaVersion":2,"updatedAt":"2026-11-18T09:30:00Z","health":"ok","busy":false,"routines":[]}"#
    var buffer = Data((one + "\n" + one.prefix(20)).utf8)
    let lines = StatusStream.lines(from: &buffer)
    #expect(lines.count == 1)
    #expect(StatusStream.status(from: lines[0])?.health == .ok)
    buffer.append(Data((one.dropFirst(20) + "\n").utf8))
    #expect(StatusStream.lines(from: &buffer).count == 1)
    #expect(buffer.isEmpty)
}

private func fakeCLI(failStop: Bool = false) throws -> (CLI, URL) {
    let dir = FileManager.default.temporaryDirectory.appending(path: "autonomator-ui-test-\(UUID().uuidString)")
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    let log = dir.appending(path: "log")
    let script = dir.appending(path: "autono")
    let fail =
        failStop
        ? #"[ "$*" = "login-items stop --json" ] && { echo '{"error":"launchctl bootout failed"}'; exit 1; }"# : ""
    try """
    #!/bin/sh
    echo "$*" >> '\(log.path)'
    \(fail)
    echo '{"scheduler":"running","changed":true}'
    """.write(to: script, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)
    return (CLI(executable: script), log)
}

private func ran(_ log: URL) -> [String] {
    ((try? String(contentsOf: log, encoding: .utf8)) ?? "").split(separator: "\n").map(String.init)
}

@Test func reopeningShowsSetupWhileSetupIsLeftElseSettings() throws {
    func status(_ setupLeft: String) throws -> RunStatus {
        try RunStatus.decode(
            Data(
                """
                {"schemaVersion":2,"updatedAt":"2026-11-18T09:30:00Z","health":"ok","busy":false,"routines":[]\(setupLeft)}
                """.utf8))
    }
    #expect(Lifecycle.reopenWindow(for: try status(#","setupLeft":["backend"]"#)) == .setup)
    #expect(Lifecycle.reopenWindow(for: try status(#","setupLeft":[]"#)) == .settings)
    #expect(Lifecycle.reopenWindow(for: try status("")) == .settings)
    #expect(Lifecycle.reopenWindow(for: nil) == .settings)
}

@Test func openingTheAppStartsTheScheduler() async throws {
    let (cli, log) = try fakeCLI()
    #expect(await Lifecycle.opened(cli) == nil)
    #expect(ran(log) == ["login-items start --json"])
}

@MainActor
@Test func quitStopsTheSchedulerThenTerminates() async throws {
    var events: [String] = []
    let (cli, log) = try fakeCLI()
    await Lifecycle.quit(
        cli, failed: { events.append("failed: \($0.message)") }, terminate: { events.append("terminate") })
    #expect(ran(log) == ["login-items stop --json"])
    #expect(events == ["terminate"])
    events = []
    let (failing, _) = try fakeCLI(failStop: true)
    await Lifecycle.quit(
        failing, failed: { events.append("failed: \($0.message)") }, terminate: { events.append("terminate") })
    #expect(events == ["failed: launchctl bootout failed", "terminate"])
}

@Test func aHooksRunKeepsItsEventsAsPlainText() throws {
    let run = """
        {"id":"open-meet/2026-11-22T093000","routine":"open-meet","hook":true,"kind":"program","trigger":"event",
         "startedAt":"2026-11-22T09:30:00Z","outcome":"success",
         "events":[{"id":"m1","type":"meeting.started","at":"2026-11-22T09:30:00Z","stream":"cal",
                    "data":{"title":"**Standup** <b>now</b>","link":"https://meet.google.com/abc"}},
                   {"id":"m2","type":"meeting.started","at":"2026-11-22T09:31:00Z"}]}
        """
    let e = try CoreJSON.decoder().decode(Components.Schemas.Entry.self, from: Data(run.utf8))
    #expect(e.hook == true && e.trigger == "event")
    let events = try #require(e.events)
    #expect(events[0].dataText.contains(#""title" : "**Standup** <b>now</b>""#))
    #expect(events[0].dataText.contains("https://meet.google.com/abc"))
    #expect(events[1].dataText.isEmpty)
}

private func loggingCLI(reply: String) throws -> (CLI, URL) {
    let dir = FileManager.default.temporaryDirectory.appending(path: "autonomator-ui-test-\(UUID().uuidString)")
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    let log = dir.appending(path: "log")
    let script = dir.appending(path: "autono")
    try """
    #!/bin/sh
    echo "$*" >> '\(log.path)'
    echo '\(reply)'
    """.write(to: script, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)
    return (CLI(executable: script), log)
}

@Test func hooksAndStreamsRunTheirOwnCommands() throws {
    let (cli, log) = try loggingCLI(reply: "{}")
    _ = cli.hooks()
    _ = cli.hook("open-meet")
    _ = cli.hookTrustCheck("open-meet")
    _ = cli.trustHook("open-meet", turnOn: false)
    _ = cli.trustHook("open-meet", turnOn: true)
    _ = cli.setHookPaused("open-meet", true)
    _ = cli.setHookPaused("open-meet", false)
    _ = cli.deleteHook("open-meet")
    _ = cli.fireHook("open-meet", event: #"{"id":"1","type":"meeting.started"}"#, dryRun: true)
    _ = cli.fireHook("open-meet", event: #"{"id":"1","type":"meeting.started"}"#, dryRun: false)
    _ = cli.streams()
    _ = cli.stream("cal")
    _ = cli.streamTrustCheck("cal")
    _ = cli.trustStream("cal")
    _ = cli.setStreamPaused("cal", true)
    _ = cli.setStreamPaused("cal", false)
    _ = cli.deleteStream("cal")
    #expect(cli.signIn("cal", kind: "stream") == nil)
    #expect(
        ran(log) == [
            "hooks list --json", "hooks show open-meet --json", "hooks trust open-meet --check --json",
            "hooks trust open-meet --yes --json", "hooks trust open-meet --yes --resume --json",
            "hooks pause open-meet --json", "hooks resume open-meet --json", "hooks delete open-meet --json",
            #"hooks fire open-meet --event-json {"id":"1","type":"meeting.started"} --dry-run --json"#,
            #"hooks fire open-meet --event-json {"id":"1","type":"meeting.started"} --json"#,
            "streams list --json", "streams show cal --json", "streams trust cal --check --json",
            "streams trust cal --yes --json", "streams pause cal --json", "streams resume cal --json",
            "streams delete cal --json", "auth login cal --browser --kind stream",
        ])
}

func scriptedCLI(_ replies: [String: String]) throws -> (CLI, URL) {
    let dir = FileManager.default.temporaryDirectory.appending(path: "autonomator-ui-test-\(UUID().uuidString)")
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    let log = dir.appending(path: "log")
    var cases = ""
    for (index, (args, reply)) in replies.enumerated() {
        let file = dir.appending(path: "reply\(index)")
        let failing = reply.hasPrefix("!")
        let body = failing ? #"{"error":"\#(reply.dropFirst())"}"# : reply
        try body.write(to: file, atomically: true, encoding: .utf8)
        cases += "  '\(args)') cat '\(file.path)'; exit \(failing ? 1 : 0) ;;\n"
    }
    let script = dir.appending(path: "autono")
    try """
    #!/bin/sh
    echo "$*" >> '\(log.path)'
    case "$*" in
    \(cases)  *) echo '{}' ;;
    esac
    """.write(to: script, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)
    return (CLI(executable: script), log)
}

private let hookReview = """
    {"name":"open-meet","kind":"program","path":"/h","servers":[],"tools":[],"builtinTools":[],"effort":"","session":"",
     "enabled":false,"timeout":"5m","trusted":false,
     "program":{"executable":"/h/act","checksum":"be2b","args":[],"writes":false,"secrets":[]},
     "on":{"stream":"cal","watcher":"cal","type":"meeting.started"},
     "stream":{"name":"cal","enabled":true,"hooks":["open-meet"],"trusted":false,"trustedToo":true,"untrusted":"not trusted yet","mode":"poll","description":"My calendar",
       "program":{"executable":"/w/watch","checksum":"4ef3","args":[],"writes":false,
         "secrets":[{"name":"cal-token","env":"CAL_TOKEN","stored":false}]}},
     "signIns":[{"name":"cal","kind":"stream","fix":"autono auth login cal"}]}
    """

@MainActor
@Test func turningAHookOnIsOneReviewAndOneConfirm() async throws {
    let on = hookReview.replacingOccurrences(
        of: #""timeout":"5m","trusted":false"#, with: #""timeout":"5m","trusted":true,"resumed":true"#)
    let (cli, log) = try scriptedCLI([
        "hooks trust open-meet --check --json": hookReview,
        "hooks trust open-meet --yes --resume --json": on,
    ])
    let turnOn = TurnOn(name: "open-meet", kind: .hook, cli: cli)
    var reloaded = 0
    turnOn.turnedOn = { reloaded += 1 }
    turnOn.showing = true
    await turnOn.load()
    let review = try #require(turnOn.review)
    #expect(review.needsTrust && review.confirmTitle == "Trust and Turn On")
    #expect(review.streamToTrust?.program?.executable == "/w/watch")
    #expect(review.missingStream == nil)
    #expect(review.signIns?.map(\.name) == ["cal"] && review.signIns?.first?.kind == .stream)
    await turnOn.confirm()
    #expect(!turnOn.showing && turnOn.error == nil && reloaded == 1)
    #expect(ran(log) == ["hooks trust open-meet --check --json", "hooks trust open-meet --yes --resume --json"])
}

@MainActor
@Test func turningARoutineOnSaysWhyItCouldnt() async throws {
    let review =
        #"{"name":"digest","path":"/p","servers":[],"tools":[],"builtinTools":[],"effort":"default","session":"discard","enabled":false,"timeout":"20m","trusted":true}"#
    let (cli, log) = try scriptedCLI([
        "routines trust digest --check --json": review,
        "routines trust digest --yes --resume --json": "!the config file is locked",
        "routines trust gone --check --json": "!no routine named gone",
    ])
    let turnOn = TurnOn(name: "digest", kind: .routine, cli: cli)
    turnOn.showing = true
    await turnOn.load()
    #expect(turnOn.review?.confirmTitle == "Turn On")
    await turnOn.confirm()
    #expect(turnOn.showing && turnOn.error == "the config file is locked" && !turnOn.working)
    #expect(ran(log).last == "routines trust digest --yes --resume --json")
    let gone = TurnOn(name: "gone", kind: .routine, cli: cli)
    await gone.load()
    #expect(gone.review == nil && gone.loadError == "no routine named gone")
}

@MainActor
@Test func turningOnOneWithNothingToTrustIsResuming() async throws {
    let on =
        #"{"name":"digest","path":"/p","servers":[],"tools":[],"builtinTools":[],"effort":"default","session":"discard","enabled":false,"timeout":"20m","trusted":true}"#
    let (cli, log) = try scriptedCLI([
        "routines trust digest --check --json": on,
        "routines trust digest --yes --resume --json": on,
        "routines trust locked --check --json": on,
        "routines trust locked --yes --resume --json": "!the config file is locked",
    ])
    let turnOn = TurnOn(name: "digest", kind: .routine, cli: cli)
    turnOn.trusted = { true }
    var reloaded = 0
    turnOn.turnedOn = { reloaded += 1 }
    #expect(TurnOn.title(trusted: true) == "Turn On" && TurnOn.title(trusted: false) == "Turn On…")
    turnOn.startReview()
    #expect(!turnOn.showing && ran(log).isEmpty)
    turnOn.start()
    try await until { reloaded == 1 }
    #expect(!turnOn.showing && turnOn.error == nil)
    #expect(ran(log) == ["routines trust digest --yes --resume --json"])
    let locked = TurnOn(name: "locked", kind: .routine, cli: cli)
    locked.trusted = { true }
    locked.start()
    try await until { locked.review != nil }
    #expect(locked.showing && locked.error == "the config file is locked")
    let list = ListTurnOn(kind: .routine, cli: cli)
    var reads = 0
    list.done = { reads += 1 }
    await list.start("digest")
    #expect(list.error == nil && list.working == "digest" && reads == 1)
    list.loaded()
    #expect(list.working == nil)
    await list.start("locked")
    #expect(list.error == "Couldn't turn on locked: the config file is locked" && list.working == nil)
}

@MainActor
@Test func turningOnWaitsUntilItReadsAsOn() async throws {
    let on =
        #"{"name":"digest","path":"/p","servers":[],"tools":[],"builtinTools":[],"effort":"default","session":"discard","enabled":false,"timeout":"20m","trusted":true}"#
    let (cli, _) = try scriptedCLI(["routines trust digest --yes --resume --json": on])
    let pending = PendingAction()
    let turnOn = TurnOn(name: "digest", kind: .routine, cli: cli, pending: pending)
    turnOn.trusted = { true }
    var needed = true
    var reloaded = 0
    turnOn.needed = { needed }
    turnOn.turnedOn = { reloaded += 1 }
    await turnOn.confirm()
    #expect(reloaded == 1 && turnOn.working && pending.busy && pending.pending?.label == "Turning On…")
    needed = false
    pending.settle()
    #expect(!turnOn.working && !pending.busy && turnOn.error == nil)
}

@MainActor
private func until(_ done: () -> Bool) async throws {
    for _ in 0..<300 where !done() { try await Task.sleep(for: .milliseconds(10)) }
    try #require(done())
}

private let logsReply = """
    {"path":"/r/standup-logs-20261127-0920.zip","name":"standup","runs":["standup/2026-11-27T092000"],
     "files":[{"name":"standup.prompt","bytes":812},{"name":"runs/2026-11-27T092000.json","bytes":4096}]}
    """

private func reportReply(opened: Bool, logs: Bool) -> String {
    """
    {"repo":"acme/autonomator","url":"https://github.com/acme/autonomator/issues/new?title=x","title":"Posts twice",
     "body":"It posted twice.","opened":\(opened)\(logs ? #","logs":"# + logsReply : "")}
    """
}

@MainActor
@Test func exportingLogsShowsTheZipOrWhyNot() async throws {
    let (cli, log) = try scriptedCLI([
        "routines logs standup --json": logsReply,
        "hooks logs gone --json": "!no hook named gone",
    ])
    let report = BugReport(name: "standup", kind: .routine, cli: cli)
    var revealed: [URL] = []
    report.reveal = { revealed.append($0) }
    await report.exportLogs()
    #expect(revealed == [URL(filePath: "/r/standup-logs-20261127-0920.zip")])
    #expect(report.exportError == nil && !report.exporting)
    let gone = BugReport(name: "gone", kind: .hook, cli: cli)
    gone.reveal = { revealed.append($0) }
    await gone.exportLogs()
    #expect(gone.exportError == "no hook named gone" && revealed.count == 1)
    #expect(ran(log) == ["routines logs standup --json", "hooks logs gone --json"])
    let logs = try CoreJSON.decoder().decode(LogsOutput.self, from: Data(logsReply.utf8))
    #expect(logs.runs == ["standup/2026-11-27T092000"] && logs.files.map(\.bytes) == [812, 4096] && logs.hook == nil)
}

@MainActor
@Test func reportingABugSaysWhereItGoesThenOpensIt() async throws {
    let (cli, log) = try scriptedCLI([
        "routines report standup --title= --description= --dry-run --json": reportReply(opened: false, logs: false),
        "routines report standup --title=Posts twice --description=It posted twice. --json":
            reportReply(opened: true, logs: false),
        "routines report standup --title=Posts twice --description=It posted twice. --include-logs --json":
            reportReply(opened: true, logs: true),
    ])
    let report = BugReport(name: "standup", kind: .routine, cli: cli)
    var revealed: [URL] = []
    report.reveal = { revealed.append($0) }
    report.showing = true
    await report.load()
    #expect(report.repo == "acme/autonomator" && report.loadError == nil)
    #expect(report.whereText?.contains("on acme/autonomator") == true)
    report.title = "Posts twice"
    report.description = "It posted twice."
    await report.open()
    #expect(!report.showing && report.error == nil && report.title.isEmpty && report.logsToDrag == nil)
    report.showing = true
    report.title = "Posts twice"
    report.description = "It posted twice."
    report.includeLogs = true
    await report.open()
    #expect(report.showing && report.logsToDrag == "standup-logs-20261127-0920.zip" && report.unopened == nil)
    #expect(report.dragText?.hasPrefix("Drag standup-logs-20261127-0920.zip from the Finder window") == true)
    #expect(revealed.isEmpty)
    report.finish()
    #expect(!report.showing && !report.includeLogs && report.logsToDrag == nil)
    #expect(
        ran(log) == [
            "routines report standup --title= --description= --dry-run --json",
            "routines report standup --title=Posts twice --description=It posted twice. --json",
            "routines report standup --title=Posts twice --description=It posted twice. --include-logs --json",
        ])
}

private func permission(_ json: String) throws -> PermissionView {
    try CoreJSON.decoder().decode(PermissionView.self, from: Data(json.utf8))
}

private let inputMonitoring = """
    {"permission":"input-monitoring","label":"Input Monitoring","state":"missing","by":[{"kind":"stream","name":"home-key"}],
     "where":"in System Settings > Privacy & Security > Input Monitoring",
     "settingsUrl":"x-apple.systempreferences:com.apple.preference.security?Privacy_ListenEvent"}
    """

@MainActor
@Test func grantAsksThenOpensTheSettingsPage() async throws {
    let prompted = inputMonitoring.replacingOccurrences(of: #""by""#, with: #""asked":true,"by""#)
    let refused = inputMonitoring.replacingOccurrences(of: "input-monitoring", with: "camera")
        .replacingOccurrences(of: #""by""#, with: #""asked":false,"why":"asked before","by""#)
    let (cli, log) = try scriptedCLI([
        "permissions request input-monitoring --json": prompted,
        "permissions request camera --json": refused,
        "permissions request notifications --json":
            #"{"permission":"notifications","label":"Notifications","state":"granted","asked":true,"by":[]}"#,
        "permissions request accessibility --json": "!the scheduler isn't running",
    ])
    let granter = PermissionGranter(cli: cli, app: "Acme")
    var opened: [URL] = []
    var asked = 0
    granter.openURL = { opened.append($0) }
    granter.asked = { asked += 1 }
    await granter.grant("input-monitoring")
    #expect(opened.isEmpty)
    #expect(
        granter.notes["input-monitoring"]
            == "Answer the prompt, or switch on Acme in System Settings > Privacy & Security > Input Monitoring.")
    await granter.grant("camera")
    #expect(
        opened.map(\.absoluteString) == ["x-apple.systempreferences:com.apple.preference.security?Privacy_ListenEvent"])
    await granter.grant("notifications")
    #expect(opened.count == 1 && granter.notes["notifications"] == nil)
    await granter.grant("accessibility")
    #expect(granter.errors["accessibility"] == "the scheduler isn't running" && granter.granting == nil)
    #expect(asked == 4)
    #expect(ran(log).allSatisfy { $0.hasPrefix("permissions request ") })
}

private let waitingNote = """
    [{"id":"n7","at":"2026-11-23T09:00:00Z","kind":"run","title":"Scout found a match","body":"3 new listings",
      "routine":"marco-scout","run":"marco-scout/2026-11-23T090000","acknowledge":true,"source":"run","waiting":true}]
    """

private func notesJSON(_ count: Int, source: String = "system") -> String {
    let notes = (1...max(count, 1)).prefix(count).map {
        #"{"id":"n\#($0)","at":"2026-11-23T09:00:00Z","kind":"app","title":"Note \#($0)","source":"\#(source)","waiting":false}"#
    }
    return "[\(notes.joined(separator: ","))]"
}

private func waitingStatus(_ ids: [String]) throws -> RunStatus {
    try RunStatus.decode(
        Data(
            """
            {"schemaVersion":2,"updatedAt":"2026-11-23T09:00:00Z","health":"error","busy":false,"routines":[],
             "waiting":[\(ids.map { #"{"id":"\#($0)","title":"t"}"# }.joined(separator: ","))]}
            """.utf8))
}

@Test func attentionIsYellow() throws {
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion":2,"updatedAt":"2026-11-23T09:00:00Z","validUntil":"2026-11-23T09:01:00Z",
             "health":"attention","busy":false,"routines":[],"waiting":[{"id":"n7","title":"a"}],
             "reasons":[{"text":"Needs acknowledgement","detail":"a","acknowledge":true},
                        {"routine":"standup","text":"standup failed","run":"standup/r1","failed":true},
                        {"routine":"digest","text":"digest can't be scheduled"}]}
            """.utf8))
    let now = try #require(CoreJSON.parseDate("2026-11-23T09:00:30Z"))
    #expect(RunStatus.light(for: status, now: now) == .yellow)
    #expect(status.reasons?.map(\.dot) == [.yellow, .red, nil])
    let later = try #require(CoreJSON.parseDate("2026-11-23T09:02:00Z"))
    #expect(RunStatus.light(for: status, now: later) == .red)
}

@MainActor
@Test func notificationsLoadAPageAndShowMore() async throws {
    let (cli, log) = try scriptedCLI([
        "notifications list --limit 51 --json": notesJSON(51),
        "notifications list --limit 101 --json": notesJSON(60),
    ])
    let model = NotificationsModel(cli: cli)
    await model.update(try waitingStatus(["n7", "n8"]))
    #expect(model.waitingCount == 2)
    #expect(model.notes.count == 50 && model.more && model.notes.first?.id == "n1")
    await model.showMore()
    #expect(model.notes.count == 60 && !model.more)
    #expect(
        ran(log) == ["notifications list --limit 51 --json", "notifications list --limit 101 --json"])
}

@MainActor
@Test func aPillFiltersAndChosenAgainShowsEveryOne() async throws {
    let (cli, log) = try scriptedCLI([
        "notifications list --limit 51 --json": notesJSON(3),
        "notifications list --waiting --limit 51 --json": waitingNote,
        "notifications list --source system --limit 51 --json": notesJSON(2),
        "notifications list --source run --limit 51 --json": "[]",
    ])
    let model = NotificationsModel(cli: cli)
    await model.load()
    await model.choose(.waiting)
    #expect(model.filter == .waiting && model.notes.map(\.id) == ["n7"])
    await model.choose(.system)
    #expect(model.filter == .system && model.notes.count == 2)
    await model.choose(.run)
    #expect(model.notes.isEmpty && model.loaded)
    await model.choose(.run)
    #expect(model.filter == nil && model.notes.count == 3)
    #expect(
        ran(log) == [
            "notifications list --limit 51 --json", "notifications list --waiting --limit 51 --json",
            "notifications list --source system --limit 51 --json",
            "notifications list --source run --limit 51 --json", "notifications list --limit 51 --json",
        ])
}

@MainActor
@Test func acknowledgingAndClickingRunTheCoresCommands() async throws {
    let (cli, log) = try scriptedCLI([
        "notifications list --limit 51 --json": waitingNote,
        "notifications ack n7 --json": #"{"acknowledged":[]}"#,
        "notifications ack --all --json": "!the notifications file is locked",
        "notifications open n7 --json":
            #"{"notification":"n7","action":"show-run","routine":"marco-scout","run":"marco-scout/2026-11-23T090000"}"#,
    ])
    let model = NotificationsModel(cli: cli)
    await model.acknowledge("n7")
    #expect(model.error == nil && model.acknowledging.isEmpty)
    await model.acknowledgeAll()
    #expect(model.error == "the notifications file is locked")
    let click = await model.click("n7")
    #expect(click?.action == .show_hyphen_run && click?.routine == "marco-scout" && model.error == nil)
    #expect(
        ran(log) == [
            "notifications ack n7 --json", "notifications list --limit 51 --json",
            "notifications ack --all --json", "notifications list --limit 51 --json",
            "notifications open n7 --json",
        ])
}

@MainActor
@Test func aPendingActionWaitsForItsState() async throws {
    let pending = PendingAction()
    var running = false
    let isRunning: @MainActor () -> Bool = { running }
    let failure = await pending.run("run", label: "Starting…", until: isRunning) { nil }
    #expect(failure == nil && pending.isPending("run") && pending.busy)
    #expect(pending.pending?.label == "Starting…")
    pending.settle()
    #expect(pending.isPending("run"))
    running = true
    pending.settle()
    #expect(!pending.busy)
    let never: @MainActor () -> Bool = { false }
    let refused = await pending.run("stop", label: "Stopping…", until: never) { "standup isn't running" }
    #expect(refused == "standup isn't running" && !pending.busy)
    await pending.run("dry-run", label: "Starting dry run…") { nil }
    #expect(!pending.busy)
}

@Test func theMenuListsMineThenMyRemotesRowsWithTheirRemoteRunningAndProblemsFirstWhenItCantShowAll() throws {
    let rows = try CoreJSON.decoder().decode(
        [Components.Schemas.HookView].self,
        from: Data(
            #"""
            [{"name":"standup","path":"/p","servers":[],"tools":[],"enabled":true,"timeout":"20m","effort":"default","session":"discard","builtinTools":[],"trusted":true},
             {"name":"homelab:backup","path":"","servers":[],"tools":[],"enabled":true,"timeout":"20m","effort":"default","session":"discard","builtinTools":[],"trusted":true,
              "remote":"homelab","remoteState":"connected","health":"ok","summary":"Running since 09:30","running":true},
             {"name":"nas:sync","path":"","servers":[],"tools":[],"enabled":true,"timeout":"20m","effort":"default","session":"discard","builtinTools":[],"trusted":true,
              "remote":"nas","remoteState":"unreachable","health":"error"}]
            """#.utf8))
    let status = try RunStatus.decode(
        Data(
            #"""
            {"schemaVersion":2,"updatedAt":"2026-12-05T09:30:00Z","health":"ok","busy":true,
             "routines":[{"name":"standup","enabled":true,"health":"ok","summary":"Next: 09:20"}]}
            """#.utf8))
    let row = { (name: String, summary: String?, health: String?, running: Bool) in
        MenuRow(name: name, summary: summary, health: health, running: running)
    }
    #expect(
        MenuRow.list(mine: status.routines, theirs: rows).rows == [
            row("standup", "Next: 09:20", "ok", false), nil,
            row("homelab:backup", "Running since 09:30", "ok", true), row("nas:sync", nil, "error", false),
        ])
    #expect(MenuRow.list(mine: [], theirs: rows).rows.first == row("homelab:backup", "Running since 09:30", "ok", true))
    #expect(MenuRow.list(mine: status.routines, theirs: [Components.Schemas.HookView]()).rows.count == 1)
    let many = (1...11).map { Components.Schemas.RunStatusRoutine(enabled: true, health: "ok", name: "r\($0)") }
    let bounded = MenuRow.list(mine: many, theirs: rows)
    #expect(bounded.more == 3)
    let shown: [String] = bounded.rows.compactMap { $0?.name }
    #expect(shown == (1...8).map { "r\($0)" } + ["homelab:backup", "nas:sync"])
    #expect(rows[1].shownRunning(nil) && !rows[2].shownRunning(nil))
    #expect(!rows[0].shownRunning(status.routines[0]))
}

@Test func remoteReasonsOpenWhatTheyreAboutThere() throws {
    let json = """
        {"schemaVersion":2,"updatedAt":"2026-12-05T09:30:00Z","health":"error","busy":false,"routines":[],
         "reasons":[{"routine":"standup","text":"standup failed","run":"standup/r1","failed":true},
                    {"remote":"homelab","text":"homelab can't be reached (since 2 minutes)"},
                    {"remote":"homelab","routine":"homelab:digest","text":"homelab: digest failed","run":"homelab:digest/r2"},
                    {"remote":"nas","routine":"nas:backup","text":"nas: backup can't be scheduled"}],
         "remotes":[{"name":"homelab","state":"unreachable","since":"2026-12-05T09:28:00Z","schedulerAlive":false,
                     "health":"error","rowsRevision":3,"notificationsRevision":1,"lastSeen":"2026-12-05T09:28:00Z"},
                    {"name":"nas","state":"connected","since":"2026-12-05T08:00:00Z","schedulerAlive":true,
                     "health":"error","rowsRevision":7,"notificationsRevision":2}]}
        """
    let status = try RunStatus.decode(Data(json.utf8))
    let reasons = status.reasons ?? []
    #expect(
        reasons.map(\.target) == [
            .routine("standup", run: "standup/r1"), .remotes, .routine("homelab:digest", run: "homelab:digest/r2"),
            .routine("nas:backup", run: nil),
        ])
    #expect(status.rowsRevisions == ["homelab": 3, "nas": 7])
    #expect(status.remote("homelab")?.lastSeen != nil && status.remote("nas")?.lastSeen == nil)
}

@Test func aRowOffersExactlyItsActions() throws {
    let hook = { (name: String, extra: String) in
        #"{"name":"\#(name)","path":"/p","on":{"stream":"cal","watcher":"cal"},"enabled":false,"staleness":"10m","timeout":"5m","rate":10,"servers":[],"tools":[],"builtinTools":[],"effort":"","session":"","trusted":false,"turnOn":true,"source":"","stream":{"name":"cal","path":"/w","mode":"poll","program":{"executable":"/x","args":[],"writes":false,"secrets":[]},"enabled":true,"trusted":true,"hooks":[]}\#(extra)}"#
    }
    let decode = { (json: String) in
        try CoreJSON.decoder().decode(Components.Schemas.HookView.self, from: Data(json.utf8))
    }
    let mine = try decode(hook("tell", #","actions":["fire","turn-on","edit","delete"]"#))
    let remote = try decode(
        hook(
            "homelab:tell",
            #","remote":"homelab","remoteState":"connected","actions":["fire","logs"],"health":"error","summary":"tell failed""#
        ))
    let unreachable = try decode(hook("homelab:tell", #","remote":"homelab","remoteState":"unreachable""#))
    #expect(mine.can("turn-on") && mine.can("edit") && !mine.can("pause"))
    #expect(remote.can("fire") && remote.can("logs") && !remote.can("turn-on") && !remote.can("edit"))
    #expect(remote.doneOnRemote == "Done on homelab")
    #expect(unreachable.actionNames.isEmpty && !unreachable.can("run"))
    #expect(remote.shownHealth(nil) == "error" && remote.shownSummary(nil) == "tell failed")
    #expect(mine.shownHealth(nil) == nil)
}

@Test func putsAProgramsFactsInWords() {
    typealias Program = Components.Schemas.ProgramInfo
    typealias Secret = Components.Schemas.ProgramSecret
    let writes = Program(
        args: [], checksum: "9f86d081884c7d659a2f", executable: "/p/b",
        secrets: [Secret(env: "A", name: "a", stored: true), Secret(env: "B", name: "b", stored: false)], writes: true)
    #expect(writes.dryRunText.contains("--dry-run"))
    #expect(writes.needsSignIn)
    let reads = Program(args: [], checksum: "", executable: "/p/b", secrets: [], writes: false)
    #expect(reads.dryRunText == "It doesn't write: Dry Run runs it as it is.")
    #expect(!reads.needsSignIn)
}
