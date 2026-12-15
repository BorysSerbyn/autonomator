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
        {"schemaVersion":3,"updatedAt":"2026-11-18T11:28:03.713458-05:00",
         "validUntil":"2026-11-18T11:29:03.713458-05:00","health":"ok","busy":false,
         "routines":[{"name":"standup","section":"routines","sectionTitle":"Routine","noun":"routine","icon":"clock","target":{"action":"show-run"},"enabled":true,"nextRunAt":"2026-11-19T09:20:00-05:00",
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
                {"schemaVersion":3,"updatedAt":"2026-11-18T09:30:00Z",\(valid)"health":"\(health)","busy":false,"routines":[]}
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
        {"schemaVersion":3,"updatedAt":"2026-11-22T14:55:10Z","health":"error","busy":false,
         "routines":[{"name":"home-joke","section":"hooks","sectionTitle":"Hook","noun":"hook","icon":"bolt","target":{"action":"show-run"},"enabled":true,"stream":"home-key","health":"error",
                      "problems":[{"text":"home-key is failing: can't listen to the keyboard","stream":"home-key"}]}],
         "reasons":[{"action":"show-stream","stream":"home-key","health":"error",
                     "text":"home-key is failing: can't listen to the keyboard (home-joke and say-hi listen to it)"},
                    {"action":"show-run","routine":"say-hi","section":"hooks","text":"say-hi failed","run":"say-hi/r1","failed":true,"health":"error"},
                    {"action":"show-run","routine":"timesheet","text":"timesheet: 2 runs to catch up","gaps":true,"health":"attention"},
                    {"action":"show-app","text":"The scheduler can't work","health":"error"},
                    {"action":"show-setup","text":"Finish Setup (1 to do)…","health":"error"},
                    {"action":"show-notifications","text":"Needs acknowledgement","health":"attention"},
                    {"action":"open-url","url":"https://example.com/r","text":"See it","health":"attention"}]}
        """
    let status = try RunStatus.decode(Data(json.utf8))
    #expect(
        status.reasons?.map(\.target) == [
            .show(.stream("home-key")), .show(.automation("say-hi"), run: "say-hi/r1"),
            .show(.automation("timesheet"), gaps: true), .show(.automations), .show(.setup), .show(.notifications),
            .url(URL(string: "https://example.com/r")!),
        ])
    #expect(status.reasons?.map(\.dot) == [.red, .red, .yellow, .red, .red, .yellow, .yellow])
    #expect(status.routine("home-joke")?.stream == "home-key")
    #expect(status.routines.map(\.destination) == [.automation("home-joke")])
}

@Test func aNotificationClickOpensWhatItsAboutKeepingItsGaps() throws {
    let click = try CoreJSON.decoder().decode(
        ClickOutput.self,
        from: Data(#"{"notification":"n1","action":"show-run","routine":"timesheet","gaps":true}"#.utf8))
    #expect(click.target == .show(.automation("timesheet"), gaps: true))
    let hook = try CoreJSON.decoder().decode(
        ClickOutput.self,
        from: Data(#"{"notification":"n2","action":"show-run","routine":"open-meet","section":"hooks","run":"r"}"#.utf8)
    )
    #expect(hook.target == .show(.automation("open-meet"), run: "r"))
    let review = try CoreJSON.decoder().decode(
        ClickOutput.self,
        from: Data(#"{"notification":"n3","action":"show-run","routine":"standup","review":true}"#.utf8))
    #expect(review.target == .show(.automation("standup"), review: true))
}

@Test func pulsesOnlyWhileTheCoreSaysBusyAndResponds() throws {
    func status(busy: Bool, validUntil: String) throws -> RunStatus {
        try RunStatus.decode(
            Data(
                """
                {"schemaVersion":3,"updatedAt":"2026-11-18T09:30:00Z","validUntil":"\(validUntil)",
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
    let one = #"{"schemaVersion":3,"updatedAt":"2026-11-18T09:30:00Z","health":"ok","busy":false,"routines":[]}"#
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
                {"schemaVersion":3,"updatedAt":"2026-11-18T09:30:00Z","health":"ok","busy":false,"routines":[]\(setupLeft)}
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

@Test func anEventRunKeepsItsEventsAsPlainText() throws {
    let run = """
        {"id":"open-meet/2026-11-22T093000","routine":"open-meet","origin":"event",
         "startedAt":"2026-11-22T09:30:00Z","outcome":"success",
         "events":[{"id":"m1","type":"meeting.started","at":"2026-11-22T09:30:00Z","stream":"cal",
                    "data":{"title":"**Standup** <b>now</b>","link":"https://meet.google.com/abc"}},
                   {"id":"m2","type":"meeting.started","at":"2026-11-22T09:31:00Z"}]}
        """
    let e = try CoreJSON.decoder().decode(Components.Schemas.RunRecord.self, from: Data(run.utf8))
    #expect(e.origin == "event")
    let events = try #require(e.events)
    #expect(events[0].dataText.contains(#""title" : "**Standup** <b>now</b>""#))
    #expect(events[0].dataText.contains("https://meet.google.com/abc"))
    #expect(events[1].dataText.isEmpty)
}

func actions(_ actions: (name: String, command: String)...) -> String {
    let list = actions.map { action in
        let command = action.command.split(separator: " ").map { #""\#($0)""# }.joined(separator: ",")
        return #"{"name":"\#(action.name)","label":"\#(action.name)","command":[\#(command)]}"#
    }
    return #""actions":[\#(list.joined(separator: ","))]"#
}

@Test func anActionRunsTheCommandItsViewGives() throws {
    let (cli, log) = try scriptedCLI([:])
    let view = try CoreJSON.decoder().decode(
        StreamView.self,
        from: Data(
            #"{"name":"cal","enabled":true,"trusted":false,"fileTitle":"Stream file","readOnlyNote":"","listText":"No hook listens","hooksTitle":"Hooks listening","hooksText":"No hook listens to it, so it doesn't run.","trustNote":"",\#(actions(("turn-on", "streams trust cal --yes"), ("sign-in", "auth login cal")))}"#
                .utf8))
    #expect(cli.take(view.action("turn-on")) == nil)
    #expect(cli.signIn(view.action("sign-in")) == nil)
    #expect(cli.take(view.action("pause"))?.message == CLI.notOffered.message)
    #expect(ran(log) == ["streams trust cal --yes --json", "auth login cal --browser"])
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

private let eventReview = """
    {"name":"open-meet","called":"program","section":"hooks","sectionTitle":"Hook","noun":"hook","icon":"bolt","target":{"action":"show-run"},"listText":"","problemsTitle":"Can't run","about":"","fileTitle":"Prompt file","readOnlyNote":"","accessTitle":"What it can reach","path":"/h","tools":[],"builtinTools":[],"effort":"","session":"",
     "when":"When a meeting.started event (from cal)","enabled":false,"timeout":"5m","trusted":false,
     "actions":[{"name":"turn-on","label":"Trust and Turn On…","review":true,"command":["routines","trust","open-meet","--yes","--resume"]}],
     "program":{"executable":"/h/act","checksum":"be2b","args":[],"writes":false,"writesText":"It doesn't write","secrets":[]},
     "on":{"stream":"cal","type":"meeting.started"},
     "dependencies":[
       {"name":"cal","called":"stream","title":"Its stream, cal","by":["it"],"trustedToo":true,
        "stream":{"name":"cal","enabled":true,"trusted":false,"fileTitle":"Stream file","readOnlyNote":"","listText":"No hook listens","hooksTitle":"Hooks listening","hooksText":"No hook listens to it, so it doesn't run.","trustNote":"","untrusted":"not trusted yet","mode":"poll"}},
       {"name":"cal","called":"sign-in","title":"Its sign-in, cal","by":["its stream cal"],
        "signIn":{"name":"cal","signedIn":false,"fix":"autono auth login cal"}},
       {"name":"slack","called":"sign-in","title":"Its sign-in, slack","by":["it"],"signIn":{"name":"slack","signedIn":true,"fix":""}}]}
    """

private func reviewable(_ name: String, _ actions: String) throws -> HookView {
    try CoreJSON.decoder().decode(
        HookView.self, from: Data(digest(actions).replacingOccurrences(of: "digest", with: name).utf8))
}

@MainActor
@Test func turningOnSomethingUntrustedIsOneReviewAndOneConfirm() async throws {
    let on = eventReview.replacingOccurrences(of: #""trusted":false,"#, with: #""trusted":true,"resumed":true,"#)
    let (cli, log) = try scriptedCLI([
        "routines trust open-meet --check --json": eventReview,
        "routines trust open-meet --yes --resume --json": on,
    ])
    let view = try reviewable("open-meet", actions(("review", "routines trust open-meet --check")))
    let turnOn = TurnOn<HookView>(name: "open-meet", cli: cli) { $0.automation("open-meet") }
    turnOn.view = { view }
    var reloaded = 0
    turnOn.turnedOn = { reloaded += 1 }
    turnOn.showing = true
    await turnOn.load()
    let review = try #require(turnOn.review)
    #expect(turnOn.action?.label == "Trust and Turn On…" && turnOn.action?.review == true)
    #expect(review.rows.notSignedIn.map(\.name) == ["cal"] && review.rows.trustedToo.map(\.called) == ["stream"])
    await turnOn.confirm()
    #expect(!turnOn.showing && turnOn.error == nil && reloaded == 1)
    #expect(ran(log) == ["routines trust open-meet --check --json", "routines trust open-meet --yes --resume --json"])
}

private func digest(_ actions: String) -> String {
    #"{"name":"digest","called":"prompt","section":"routines","sectionTitle":"Routine","noun":"routine","icon":"clock","target":{"action":"show-run"},"listText":"","problemsTitle":"Can't run","about":"","fileTitle":"Prompt file","readOnlyNote":"","accessTitle":"What it can reach","path":"/p","tools":[],"builtinTools":[],"dependencies":[],"when":"By hand","effort":"default","session":"discard","enabled":false,"timeout":"20m","trusted":true,\#(actions)}"#
}

@MainActor
@Test func turningOnWithNoScreenReadsItFirstAndSaysWhyItCouldnt() async throws {
    let (cli, log) = try scriptedCLI([
        "automations show digest --json": digest(actions(("review", "routines trust digest --check"))),
        "routines trust digest --check --json": digest(actions(("turn-on", "routines trust digest --yes --resume"))),
        "routines trust digest --yes --resume --json": "!the config file is locked",
        "automations show gone --json": "!no routine named gone",
    ])
    let turnOn = TurnOn<HookView>(name: "digest", cli: cli) { $0.automation("digest") }
    turnOn.showing = true
    await turnOn.load()
    #expect(turnOn.action?.name == .turn_hyphen_on)
    await turnOn.confirm()
    #expect(turnOn.showing && turnOn.error == "the config file is locked" && !turnOn.working)
    #expect(
        ran(log) == [
            "automations show digest --json", "routines trust digest --check --json",
            "routines trust digest --yes --resume --json",
        ])
    let gone = TurnOn<HookView>(name: "gone", cli: cli) { $0.automation("gone") }
    await gone.load()
    #expect(gone.review == nil && gone.loadError == "no routine named gone")
}

@MainActor
@Test func turningOnOneWithNothingToTrustTakesItAtOnceAndOneToReviewOpensItsReview() async throws {
    func view(_ name: String) throws -> HookView {
        try reviewable(
            name,
            actions(
                ("review", "routines trust \(name) --check"), ("turn-on", "routines trust \(name) --yes --resume")))
    }
    let (cli, log) = try scriptedCLI([
        "routines trust digest --yes --resume --json": digest(""),
        "routines trust locked --check --json": digest(""),
        "routines trust locked --yes --resume --json": "!the config file is locked",
    ])
    let digestView = try view("digest")
    let turnOn = TurnOn<HookView>(name: "digest", cli: cli) { $0.automation("digest") }
    turnOn.view = { digestView }
    var reloaded = 0
    turnOn.turnedOn = { reloaded += 1 }
    turnOn.start()
    try await until { reloaded == 1 }
    #expect(!turnOn.showing && turnOn.error == nil)
    #expect(ran(log) == ["routines trust digest --yes --resume --json"])
    let lockedView = try view("locked")
    let locked = TurnOn<HookView>(name: "locked", cli: cli) { $0.automation("locked") }
    locked.view = { lockedView }
    locked.start()
    try await until { locked.review != nil }
    #expect(locked.showing && locked.error == "the config file is locked")
    let untrusted = try CoreJSON.decoder().decode(HookView.self, from: Data(eventReview.utf8))
    let listed = TurnOn<HookView>(name: "open-meet", cli: cli) { $0.automation("open-meet") }
    listed.view = { untrusted }
    var reviewed = 0
    listed.reviewElsewhere = { reviewed += 1 }
    let before = ran(log)
    listed.start()
    #expect(reviewed == 1 && !listed.showing && ran(log) == before)
    for unreviewed in [
        try view("quiet").json(replacing: #""trusted":true"#, with: #""trusted":false"#),
        try view("quiet").json(
            replacing: #""dependencies":[]"#,
            with:
                #""dependencies":[{"name":"cal","called":"stream","title":"Its stream, cal","by":["it"],"trustedToo":true}]"#
        ),
    ] {
        let quiet = TurnOn<HookView>(name: "quiet", cli: cli) { $0.automation("quiet") }
        quiet.view = { unreviewed }
        var opened = 0
        quiet.reviewElsewhere = { opened += 1 }
        quiet.start()
        #expect(opened == 1 && ran(log) == before)
    }
}

extension HookView {
    fileprivate func json(replacing old: String, with new: String) throws -> HookView {
        let text = String(decoding: try JSONEncoder().encode(self), as: UTF8.self)
        return try CoreJSON.decoder().decode(
            HookView.self, from: Data(text.replacingOccurrences(of: old, with: new).utf8))
    }
}

@MainActor
@Test func turningOnWaitsUntilItReadsAsOn() async throws {
    let (cli, _) = try scriptedCLI(["routines trust digest --yes --resume --json": digest("")])
    var view = try reviewable("digest", actions(("turn-on", "routines trust digest --yes --resume")))
    let pending = PendingAction()
    let turnOn = TurnOn<HookView>(name: "digest", cli: cli, pending: pending) { $0.automation("digest") }
    var reloaded = 0
    turnOn.view = { view }
    turnOn.turnedOn = { reloaded += 1 }
    await turnOn.confirm()
    #expect(reloaded == 1 && turnOn.working && pending.busy && pending.pending?.label == "Turning On…")
    view.actions = []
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

private func reportable(_ name: String) throws -> HookView {
    try CoreJSON.decoder().decode(
        HookView.self,
        from: Data(
            digest(actions(("logs", "routines logs \(name)"), ("report", "routines report \(name)")))
                .replacingOccurrences(of: "digest", with: name).utf8))
}

@MainActor
@Test func exportingLogsShowsTheZipOrWhyNot() async throws {
    let (cli, log) = try scriptedCLI([
        "routines logs standup --json": logsReply,
        "routines logs gone --json": "!no routine named gone",
    ])
    let report = BugReport(name: "standup", cli: cli)
    let standup = try reportable("standup")
    report.view = { standup }
    var revealed: [URL] = []
    report.reveal = { revealed.append($0) }
    await report.exportLogs()
    #expect(revealed == [URL(filePath: "/r/standup-logs-20261127-0920.zip")])
    #expect(report.exportError == nil && !report.exporting)
    let gone = BugReport(name: "gone", cli: cli)
    let goneView = try reportable("gone")
    gone.view = { goneView }
    gone.reveal = { revealed.append($0) }
    await gone.exportLogs()
    #expect(gone.exportError == "no routine named gone" && revealed.count == 1)
    #expect(ran(log) == ["routines logs standup --json", "routines logs gone --json"])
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
    let report = BugReport(name: "standup", cli: cli)
    let standup = try reportable("standup")
    report.view = { standup }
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

private func request(_ permission: String, state: String, asked: Bool, instructions: String? = nil) -> String {
    let blocks = state != "granted"
    let text = instructions.map { #","instructions":"\#($0)""# } ?? ""
    return
        #"{"permission":"\#(permission)","label":"L","state":"\#(state)","stateText":"S","blocks":\#(blocks),"shown":true,"asked":\#(asked),"settingsUrl":"x-apple.systempreferences:\#(permission)"\#(text)}"#
}

@MainActor
@Test func grantAsksThenOpensTheSettingsPage() async throws {
    let (cli, log) = try scriptedCLI([
        "permissions request input-monitoring --json": request(
            "input-monitoring", state: "missing", asked: true, instructions: "Answer the prompt."),
        "permissions request camera --json": request("camera", state: "missing", asked: false),
        "permissions request notifications --json": request("notifications", state: "granted", asked: true),
        "permissions request accessibility --json": "!the scheduler isn't running",
    ])
    let granter = PermissionGranter(cli: cli)
    var opened: [URL] = []
    var asked = 0
    var granted: [String] = []
    granter.openURL = { opened.append($0) }
    granter.asked = { asked += 1 }
    granter.granted = { granted.append($0) }
    await granter.grant("input-monitoring")
    #expect(opened.isEmpty && granter.notes["input-monitoring"] == "Answer the prompt.")
    await granter.grant("camera")
    #expect(opened.map(\.absoluteString) == ["x-apple.systempreferences:camera"])
    await granter.grant("notifications")
    #expect(opened.count == 1 && granter.notes["notifications"] == nil && granted == ["notifications"])
    await granter.grant("accessibility")
    #expect(granter.errors["accessibility"] == "the scheduler isn't running" && granter.granting == nil)
    #expect(asked == 4)
    #expect(ran(log).allSatisfy { $0.hasPrefix("permissions request ") })
}

private let waitingNote = """
    [{"id":"n7","at":"2026-11-23T09:00:00Z","action":"show-run","title":"Scout found a match","body":"3 new listings",
      "routine":"marco-scout","run":"marco-scout/2026-11-23T090000","acknowledge":true,"source":"run","icon":"bolt","section":"hooks","waiting":true}]
    """

private func notesJSON(_ count: Int, source: String = "system") -> String {
    let notes = (1...max(count, 1)).prefix(count).map {
        #"{"id":"n\#($0)","at":"2026-11-23T09:00:00Z","action":"show-app","title":"Note \#($0)","source":"\#(source)","icon":"\#(source == "system" ? "gear" : "clock")","waiting":false}"#
    }
    return "[\(notes.joined(separator: ","))]"
}

private func waitingStatus(_ ids: [String]) throws -> RunStatus {
    try RunStatus.decode(
        Data(
            """
            {"schemaVersion":3,"updatedAt":"2026-11-23T09:00:00Z","health":"error","busy":false,"routines":[],
             "pendingAcknowledgements":\(ids.count),"waiting":[\(ids.map { #"{"id":"\#($0)","title":"t"}"# }.joined(separator: ","))]}
            """.utf8))
}

@Test func attentionIsYellow() throws {
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion":3,"updatedAt":"2026-11-23T09:00:00Z","validUntil":"2026-11-23T09:01:00Z",
             "health":"attention","busy":false,"routines":[],"waiting":[{"id":"n7","title":"a"}],
             "reasons":[{"action":"show-notifications","text":"Needs acknowledgement","detail":"a","health":"attention"},
                        {"action":"show-run","routine":"standup","text":"standup failed","run":"standup/r1","failed":true,"health":"error"}]}
            """.utf8))
    let now = try #require(CoreJSON.parseDate("2026-11-23T09:00:30Z"))
    #expect(RunStatus.light(for: status, now: now) == .yellow)
    #expect(status.reasons?.map(\.dot) == [.yellow, .red])
    let later = try #require(CoreJSON.parseDate("2026-11-23T09:02:00Z"))
    #expect(RunStatus.light(for: status, now: later) == .red)
}

private let notificationWords = """
    {"config":"","data":"","automations":"","runStatus":"","history":"","notifications":"","mcpChanges":"","frontendLog":"",
     "sections":[{"name":"notifications","noun":"notification","title":"Notifications","empty":"Nothing yet.","emptyTitle":"No notifications",
                  "errorTitle":"Couldn't read the notifications","staleTitle":"","staleText":"",
                  "filters":[{"filter":"waiting","title":"Needs acknowledgement","emptyTitle":"All caught up","empty":"Nothing waits."},
                             {"filter":"run","title":"From runs","emptyTitle":"None from runs","empty":""}]}]}
    """

@MainActor
@Test func notificationsLoadAPageAndShowMore() async throws {
    let (cli, log) = try scriptedCLI([
        "paths --json": notificationWords,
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
        ran(log) == [
            "paths --json", "notifications list --limit 51 --json", "notifications list --limit 101 --json",
        ])
}

@MainActor
@Test func aNotificationTheAppCantReadIsLeftOutNotTheList() async throws {
    let unreadable =
        #"{"id":"bad","at":"2026-11-23T09:00:00Z","action":"","title":"Autonomator updated to 7.0.0","source":"","icon":"gear","waiting":false}"#
    let list = notesJSON(2).replacingOccurrences(of: "},{", with: "},\(unreadable),{")
    let (cli, _) = try scriptedCLI([
        "paths --json": notificationWords,
        "notifications list --limit 51 --json": list,
    ])
    let model = NotificationsModel(cli: cli)
    await model.load()
    #expect(model.notes.map(\.id) == ["n1", "n2"])
}

@MainActor
@Test func aPillFiltersAndChosenAgainShowsEveryOne() async throws {
    let (cli, log) = try scriptedCLI([
        "paths --json": notificationWords,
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
    #expect(model.title(.run) == "From runs" && model.words(.run).title == "None from runs")
    #expect(model.words(nil).title == "No notifications" && model.words(.waiting).text == "Nothing waits.")
    await model.choose(.run)
    #expect(model.filter == nil && model.notes.count == 3)
    #expect(
        ran(log) == [
            "paths --json", "notifications list --limit 51 --json", "notifications list --waiting --limit 51 --json",
            "notifications list --source system --limit 51 --json",
            "notifications list --source run --limit 51 --json", "notifications list --limit 51 --json",
        ])
}

@MainActor
@Test func acknowledgingAndClickingRunTheCoresCommands() async throws {
    let (cli, log) = try scriptedCLI([
        "paths --json": notificationWords,
        "notifications list --limit 51 --json": waitingNote,
        "notifications ack n7 --json": "!the notifications file is locked",
        "notifications list --waiting --limit 0 --json": waitingNote,
        "notifications open n7 --json":
            #"{"notification":"n7","action":"show-run","routine":"marco-scout","run":"marco-scout/2026-11-23T090000"}"#,
    ])
    let model = NotificationsModel(cli: cli)
    await model.acknowledge("n7")
    #expect(model.error == "the notifications file is locked" && model.acknowledging.isEmpty)
    await model.acknowledgeAll()
    #expect(model.error == "the notifications file is locked" && model.acknowledging.isEmpty)
    let click = await model.click("n7")
    #expect(click?.action == .show_hyphen_run && click?.routine == "marco-scout" && model.error == nil)
    #expect(
        ran(log) == [
            "notifications ack n7 --json", "paths --json", "notifications list --limit 51 --json",
            "notifications list --waiting --limit 0 --json", "notifications ack n7 --json",
            "notifications list --limit 51 --json", "notifications open n7 --json",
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
        [HookView].self,
        from: Data(
            #"""
            [{"name":"standup","path":"/p","called":"prompt","section":"routines","sectionTitle":"Routine","noun":"routine","icon":"clock","target":{"action":"show-run","routine":"standup","review":true},"listText":"","problemsTitle":"Can't run","about":"","fileTitle":"Prompt file","readOnlyNote":"","accessTitle":"What it can reach","when":"By hand","dependencies":[],"tools":[],"enabled":true,"timeout":"20m","effort":"default","session":"discard","builtinTools":[],"trusted":true},
             {"name":"homelab:backup","path":"","called":"prompt","section":"routines","sectionTitle":"Routine","noun":"routine","icon":"clock","target":{"action":"show-run","routine":"homelab:backup","review":true},"listText":"","problemsTitle":"Can't run","about":"","fileTitle":"Prompt file","readOnlyNote":"","accessTitle":"What it can reach","when":"By hand","dependencies":[],"tools":[],"enabled":true,"timeout":"20m","effort":"default","session":"discard","builtinTools":[],"trusted":true,
              "remote":"homelab","remoteState":"connected","health":"ok","summary":"Running since 09:30","running":true},
             {"name":"nas:sync","path":"","called":"prompt","section":"routines","sectionTitle":"Routine","noun":"routine","icon":"clock","target":{"action":"show-run","routine":"nas:sync","review":true},"listText":"","problemsTitle":"Can't run","about":"","fileTitle":"Prompt file","readOnlyNote":"","accessTitle":"What it can reach","when":"By hand","dependencies":[],"tools":[],"enabled":true,"timeout":"20m","effort":"default","session":"discard","builtinTools":[],"trusted":true,
              "remote":"nas","remoteState":"unreachable","health":"error"}]
            """#.utf8))
    let status = try RunStatus.decode(
        Data(
            #"""
            {"schemaVersion":3,"updatedAt":"2026-12-05T09:30:00Z","health":"ok","busy":true,
             "routines":[{"name":"standup","section":"routines","sectionTitle":"Routine","noun":"routine","icon":"clock","target":{"action":"show-run","routine":"standup","review":true},"enabled":true,"health":"ok","summary":"Next: 09:20"}]}
            """#.utf8))
    let row = { (name: String, summary: String?, health: String?, running: Bool) in
        MenuRow(
            name: name, summary: summary, health: health, running: running,
            target: .show(.automation(name), review: true))
    }
    #expect(
        MenuRow.list(mine: status.routines, theirs: rows).rows == [
            row("standup", "Next: 09:20", "ok", false), nil,
            row("homelab:backup", "Running since 09:30", "ok", true), row("nas:sync", nil, "error", false),
        ])
    #expect(MenuRow.list(mine: [], theirs: rows).rows.first == row("homelab:backup", "Running since 09:30", "ok", true))
    #expect(MenuRow.list(mine: status.routines, theirs: [HookView]()).rows.count == 1)
    let many = (1...11).map {
        Components.Schemas.RunStatusEntry(
            enabled: true, health: .ok, icon: .clock, name: "r\($0)", noun: "routine", section: .routines,
            sectionTitle: "Routine",
            target: .init(action: .show_hyphen_run))
    }
    let bounded = MenuRow.list(mine: many, theirs: rows)
    #expect(bounded.more == 3)
    let shown: [String] = bounded.rows.compactMap { $0?.name }
    #expect(shown == (1...8).map { "r\($0)" } + ["homelab:backup", "nas:sync"])
}

@Test func remoteReasonsOpenWhatTheyreAboutThere() throws {
    let json = """
        {"schemaVersion":3,"updatedAt":"2026-12-05T09:30:00Z","health":"error","busy":false,"routines":[],
         "reasons":[{"action":"show-run","routine":"standup","text":"standup failed","run":"standup/r1","failed":true,"health":"error"},
                    {"action":"show-remotes","remote":"homelab","text":"homelab can't be reached (since 2 minutes)","health":"error"},
                    {"action":"show-run","remote":"homelab","routine":"homelab:digest","text":"homelab: digest failed","run":"homelab:digest/r2","health":"error"},
                    {"action":"show-run","remote":"nas","routine":"nas:backup","text":"nas: backup can't be scheduled","health":"error"}],
         "remotes":[{"name":"homelab","state":"unreachable","since":"2026-12-05T09:28:00Z","schedulerAlive":false,
                     "health":"error","rowsRevision":3,"notificationsRevision":1,"lastSeen":"2026-12-05T09:28:00Z"},
                    {"name":"nas","state":"connected","since":"2026-12-05T08:00:00Z","schedulerAlive":true,
                     "health":"error","rowsRevision":7,"notificationsRevision":2}]}
        """
    let status = try RunStatus.decode(Data(json.utf8))
    let reasons = status.reasons ?? []
    #expect(
        reasons.map(\.target) == [
            .show(.automation("standup"), run: "standup/r1"), .show(.settings),
            .show(.automation("homelab:digest"), run: "homelab:digest/r2"), .show(.automation("nas:backup")),
        ])
    #expect(status.rowsRevisions == ["homelab": 3, "nas": 7])
    #expect(
        RemoteSection<HookView>(remote: "homelab", rows: []).stateText(status)
            == "homelab can't be reached (since 2 minutes)")
    #expect(RemoteSection<HookView>(remote: "nas", rows: []).stateText(status) == "")
}

@Test func aRowOffersExactlyItsActions() throws {
    let hook = { (name: String, extra: String) in
        #"{"name":"\#(name)","called":"prompt","section":"hooks","sectionTitle":"Hook","noun":"hook","icon":"bolt","target":{"action":"show-run"},"listText":"","problemsTitle":"Can't run","about":"","fileTitle":"Prompt file","readOnlyNote":"","accessTitle":"What it can reach","when":"When any event (from cal)","dependencies":[],"path":"/p","on":{"stream":"cal"},"enabled":false,"staleness":"10m","timeout":"5m","rate":10,"tools":[],"builtinTools":[],"effort":"","session":"","trusted":false,"source":""\#(extra)}"#
    }
    let decode = { (json: String) in
        try CoreJSON.decoder().decode(HookView.self, from: Data(json.utf8))
    }
    let mine = try decode(
        hook(
            "tell",
            ","
                + actions(
                    ("fire", "routines fire tell"), ("turn-on", "routines trust tell --yes --resume"),
                    ("edit", "routines update tell"), ("delete", "routines delete tell"))))
    let remote = try decode(
        hook(
            "homelab:tell",
            #","remote":"homelab","remoteState":"connected","health":"error","summary":"tell failed","#
                + actions(("fire", "routines fire homelab:tell"), ("logs", "routines logs homelab:tell"))
        ))
    let unreachable = try decode(hook("homelab:tell", #","remote":"homelab","remoteState":"unreachable""#))
    #expect(mine.can("turn-on") && mine.can("edit") && !mine.can("pause"))
    #expect(remote.can("fire") && remote.can("logs") && !remote.can("turn-on") && !remote.can("edit"))
    #expect(remote.doneOnRemote == "Done on homelab")
    #expect(unreachable.actions == nil && !unreachable.can("run"))
}
