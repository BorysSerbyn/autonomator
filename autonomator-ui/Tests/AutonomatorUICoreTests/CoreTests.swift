import Foundation
import Testing

@testable import AutonomatorUICore

@Test func decodesSharedContractExample() throws {
    let url = URL(filePath: #filePath)
        .deletingLastPathComponent()
        .appending(path: "../../../contracts/examples/run-status.json")
    let status = try RunStatus.decode(Data(contentsOf: url))
    #expect(status.schemaVersion == RunStatus.supportedSchemaVersion)
    #expect(status.head?.status.health == .error)
    #expect(status.validUntil != nil)
}

@Test func decodesWhatTheCoreWrites() throws {
    let json = """
        {"schemaVersion":5,
         "validUntil":"2026-11-18T11:29:03.713458-05:00",
         "nodes":[{"key":"core","name":"","status":{"health":"ok","idling":true},"summary":"All good","below":["automation:standup"],"target":{"action":"show-app"}},
                  {"key":"automation:standup","name":"standup","status":{"health":"ok","idling":true},"summary":"Next: tomorrow 09:20","target":{"action":"show-run","routine":"standup"}}]}
        """
    let status = try RunStatus.decode(Data(json.utf8))
    #expect(status.head?.status.health == .ok)
    #expect(status.validUntil == CoreJSON.parseDate("2026-11-18T16:29:03.713458Z"))
    #expect(status.summary(of: "automation:standup") == "Next: tomorrow 09:20")
}

@Test func lightShowsTheCoresVerdictWhileItResponds() throws {
    func status(_ health: String, validUntil: String? = "2026-11-18T09:31:00Z") throws -> RunStatus {
        let valid = validUntil.map { #""validUntil":"\#($0)","# } ?? ""
        return try RunStatus.decode(
            Data(
                """
                {"schemaVersion":5,\(valid)
                 "nodes":[{"key":"core","name":"","status":{"health":"\(health)","idling":true},"target":{"action":"show-app"}}]}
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
    let node = #"{"key":"core","name":"","status":{"health":"ok","idling":true},"target":{"action":"show-app"}}"#
    #expect(RunStatus.read(Data(#"{"schemaVersion":99,"nodes":[\#(node)]}"#.utf8)) == nil)
    #expect(RunStatus.read(Data(#"{"schemaVersion":5,"nodes":[]}"#.utf8)) == nil)
    #expect(RunStatus.read(Data("not json".utf8)) == nil)
    #expect(RunStatus.read(Data(#"{"schemaVersion":5,"nodes":[\#(node)]}"#.utf8)) != nil)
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
    let multiline = "ui: launchctl failed\ndaemon: launchctl failed"
    let json = output(#"{"error":"ui: launchctl failed\ndaemon: launchctl failed"}"#, "Error: ui: …")
    #expect(json.failure.message == multiline)
    #expect(output("", "Error: \(multiline)\n").failure.message == multiline)
    #expect(output("", "panic: boom").failure.message == "panic: boom")
    #expect(output("", "").failure.message == "autono failed")
}

@Test func eachReasonOpensWhatItsAbout() throws {
    let json = """
        {"schemaVersion":5,
         "nodes":[{"key":"core","name":"","status":{"health":"error","idling":true},"target":{"action":"show-app"},
          "problems":[{"action":"show-stream","stream":"home-key","health":"error",
                       "text":"home-key is failing: can't listen to the keyboard (home-joke and say-hi listen to it)"},
                      {"action":"show-run","routine":"say-hi","section":"hooks","text":"say-hi failed","run":"say-hi/r1","health":"error"},
                      {"action":"show-run","routine":"timesheet","text":"timesheet: 2 runs to catch up","gaps":true,"health":"attention"}],
          "problemsBelow":[{"action":"show-app","text":"The daemon can't work","health":"error"},
                      {"action":"show-setup","text":"Finish Setup (1 to do)…","health":"error"},
                      {"action":"show-notifications","text":"Needs acknowledgement","health":"attention"},
                      {"action":"open-url","url":"https://example.com/r","text":"See it","health":"attention"}]}]}
        """
    let status = try RunStatus.decode(Data(json.utf8))
    #expect(
        status.reaching.map(\.target) == [
            .show(.stream("home-key")), .show(.automation("say-hi"), run: "say-hi/r1"),
            .show(.automation("timesheet"), gaps: true), .show(.automations), .show(.setup), .show(.notifications),
            .url(URL(string: "https://example.com/r")!),
        ])
    #expect(status.reaching.map(\.dot) == [.red, .red, .yellow, .red, .red, .yellow, .yellow])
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

@Test func pulsesOnlyWhileTheAppIsntIdlingAndResponds() throws {
    func status(busy: Bool, validUntil: String) throws -> RunStatus {
        try RunStatus.decode(
            Data(
                """
                {"schemaVersion":5,"validUntil":"\(validUntil)",
                 "nodes":[{"key":"core","name":"","status":{"health":"ok","idling":\(!busy)},"target":{"action":"show-app"}}]}
                """.utf8))
    }
    let now = try #require(CoreJSON.parseDate("2026-11-18T09:30:30Z"))
    #expect(RunStatus.pulsing(for: try status(busy: true, validUntil: "2026-11-18T09:31:00Z"), now: now))
    #expect(!RunStatus.pulsing(for: try status(busy: false, validUntil: "2026-11-18T09:31:00Z"), now: now))
    #expect(!RunStatus.pulsing(for: try status(busy: true, validUntil: "2026-11-18T09:30:00Z"), now: now))
    #expect(!RunStatus.pulsing(for: nil, now: now))
}

@Test func followingSplitsLines() {
    let one = #"{"schemaVersion":5,"nodes":[{"key":"core","name":"","status":{"health":"ok","idling":true},"target":{"action":"show-app"}}]}"#
    var buffer = Data((one + "\n" + one.prefix(20)).utf8)
    let lines = Following.lines(from: &buffer)
    #expect(lines.count == 1)
    #expect(RunStatus.read(lines[0])?.head?.status.health == .ok)
    buffer.append(Data((one.dropFirst(20) + "\n").utf8))
    #expect(Following.lines(from: &buffer).count == 1)
    #expect(buffer.isEmpty)
}

@Test func followingHearsWhatACommandPrintsAsItExits() async throws {
    let script = FileManager.default.temporaryDirectory.appending(path: "autonomator-ui-test-\(UUID().uuidString)")
    try "#!/bin/sh\n(sleep 0.5; echo last) &\n".write(to: script, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)
    let (lines, heard) = AsyncStream.makeStream(of: Data?.self)
    let following = Following(cli: CLI(executable: script), arguments: []) { heard.yield($0) }
    following.start()
    let givenUp = Task {
        try await Task.sleep(for: .seconds(4))
        heard.finish()
    }
    var first = lines.makeAsyncIterator()
    #expect(await first.next() == Data("last".utf8))
    givenUp.cancel()
    following.stop()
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
    echo '{"daemon":"running","changed":true}'
    """.write(to: script, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)
    return (CLI(executable: script), log)
}

private func ran(_ log: URL) -> [String] {
    ((try? String(contentsOf: log, encoding: .utf8)) ?? "").split(separator: "\n").map(String.init)
}

@Test func openingTheAppStartsTheDaemon() async throws {
    let (cli, log) = try fakeCLI()
    #expect(await Lifecycle.opened(cli) == nil)
    #expect(ran(log) == ["login-items start --json"])
}

@MainActor
@Test func quitStopsTheDaemonThenTerminates() async throws {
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
        try (body + "\n").write(to: file, atomically: true, encoding: .utf8)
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
    {"name":"open-meet","called":"program","section":"hooks","sectionTitle":"Hook","noun":"hook","icon":"bolt","target":{"action":"show-run"},"listText":"","about":"","fileTitle":"Prompt file","readOnlyNote":"","accessTitle":"What it can reach","path":"/h","tools":[],"builtinTools":[],"session":"",
     "when":"When a meeting.started event (from cal)","enabled":false,"timeout":"5m","trusted":false,
     "actions":[{"name":"turn-on","label":"Trust and Turn On…","review":true,"command":["routines","trust","open-meet","--yes","--resume"]}],
     "program":{"executable":"/h/act","checksum":"be2b","args":[],"writes":false,"writesText":"It doesn't write","secrets":[]},
     "on":{"stream":"cal","type":"meeting.started"},
     "dependencies":[
       {"name":"cal","called":"stream","title":"Its stream, cal","by":["it"],"trustedToo":true,
        "stream":{"name":"cal","enabled":true,"trusted":false,"fileTitle":"Stream file","readOnlyNote":"","listText":"No hook listens","hooksTitle":"Hooks listening","hooksText":"No hook listens to it, so it doesn't run.","trustNote":"","problems":[{"action":"show-stream","stream":"cal","text":"the stream cal isn't trusted (not trusted yet)","fix":"autono streams trust cal","health":"error","setup":true}],"mode":"poll"}},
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
    let turnOn = TurnOn<HookView>(name: "open-meet", cli: cli) { $0.automationsShow("open-meet") }
    turnOn.view = { view }
    var reloaded = 0
    turnOn.turnedOn = { reloaded += 1 }
    turnOn.showing = true
    await turnOn.load()
    let review = try #require(turnOn.review)
    #expect(turnOn.action?.label == "Trust and Turn On…" && turnOn.action?.review == true)
    #expect(review.rows.notSignedIn.map(\.name) == ["cal"])
    await turnOn.confirm()
    #expect(!turnOn.showing && turnOn.error == nil && reloaded == 1)
    #expect(ran(log) == ["routines trust open-meet --check --json", "routines trust open-meet --yes --resume --json"])
}

private func digest(_ actions: String) -> String {
    #"{"name":"digest","called":"prompt","section":"routines","sectionTitle":"Routine","noun":"routine","icon":"clock","target":{"action":"show-run"},"listText":"","about":"","fileTitle":"Prompt file","readOnlyNote":"","accessTitle":"What it can reach","path":"/p","tools":[],"builtinTools":[],"dependencies":[],"when":"By hand","session":"discard","enabled":false,"timeout":"20m","trusted":true,\#(actions)}"#
}

@MainActor
@Test func installingAPageReviewsItAndInstallsJustWhatWasShown() async throws {
    let review = """
        {"id":"days","title":"Days","icon":"clock","installed":false,"dependencies":[],"review":{"trusts":[],"trustsTitle":"Trusted with it"},
         "actions":[{"name":"install","label":"Install…","review":true,"command":["pages","install","days","--yes","--shown","abc"],
                     "confirm":{"title":"Install, Trust and Turn On","text":""}}]}
        """
    let (cli, log) = try scriptedCLI([
        "pages review --json -- days": review,
        "pages install days --yes --shown abc --json": #"{"id":"days"}"#,
    ])
    let install = TurnOn<PageReview>(name: "Days", cli: cli, verb: "install") { $0.pagesReview("days") }
    install.open()
    try await until { install.review != nil }
    #expect(install.showing && install.title == "Install Days")
    #expect(install.confirmTitle(install.action) == "Install, Trust and Turn On")
    await install.confirm()
    #expect(!install.showing && install.error == nil)
    #expect(ran(log) == ["pages review --json -- days", "pages install days --yes --shown abc --json"])
}

@MainActor
@Test func aRefusedInstallIsReviewedAnew() async throws {
    let (cli, log) = try scriptedCLI([
        "pages review --json -- days":
            #"{"id":"days","title":"Days","icon":"clock","installed":false,"dependencies":[],"actions":[{"name":"install","label":"Install…","command":["pages","install","days"]}]}"#,
        "pages install days --json": "!review it again",
    ])
    let install = TurnOn<PageReview>(name: "Days", cli: cli, verb: "install") { $0.pagesReview("days") }
    install.showing = true
    await install.load()
    await install.confirm()
    #expect(install.showing && install.error == "review it again" && install.action != nil)
    #expect(ran(log) == ["pages review --json -- days", "pages install days --json", "pages review --json -- days"])
}

@MainActor
@Test func turningOnWithNoScreenReadsItFirstAndSaysWhyItCouldnt() async throws {
    let (cli, log) = try scriptedCLI([
        "automations show --json -- digest": digest(actions(("review", "routines trust digest --check"))),
        "routines trust digest --check --json": digest(
            actions(
                ("turn-on", "routines trust digest --yes --resume"),
                ("turn-on-all", "routines trust digest --yes --resume-all"))),
        "routines trust digest --yes --resume --json": "!the config file is locked",
        "routines trust digest --yes --resume-all --json": "!analysis has another file now",
        "automations show --json -- gone": "!no routine named gone",
    ])
    let turnOn = TurnOn<HookView>(name: "digest", cli: cli) { $0.automationsShow("digest") }
    turnOn.showing = true
    await turnOn.load()
    #expect(turnOn.action?.name == .turn_hyphen_on)
    await turnOn.confirm()
    #expect(turnOn.showing && turnOn.error == "the config file is locked" && !turnOn.working)
    #expect(
        ran(log) == [
            "automations show --json -- digest", "routines trust digest --check --json",
            "routines trust digest --yes --resume --json",
        ])
    await turnOn.confirm(allBelowToo: true)
    #expect(turnOn.error == "analysis has another file now" && ran(log).last == "routines trust digest --yes --resume-all --json")
    let gone = TurnOn<HookView>(name: "gone", cli: cli) { $0.automationsShow("gone") }
    await gone.load()
    #expect(gone.review == nil && gone.loadError == "no routine named gone")
}

@MainActor
@Test func turningOnTakesItAtOnceUnlessItsActionAsksForAReview() async throws {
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
    let turnOn = TurnOn<HookView>(name: "digest", cli: cli) { $0.automationsShow("digest") }
    turnOn.view = { digestView }
    var reloaded = 0
    turnOn.turnedOn = { reloaded += 1 }
    turnOn.start()
    try await until { reloaded == 1 }
    #expect(!turnOn.showing && turnOn.error == nil)
    #expect(ran(log) == ["routines trust digest --yes --resume --json"])
    let lockedView = try view("locked")
    let locked = TurnOn<HookView>(name: "locked", cli: cli) { $0.automationsShow("locked") }
    locked.view = { lockedView }
    locked.start()
    try await until { locked.review != nil }
    #expect(locked.showing && locked.error == "the config file is locked")
    let untrusted = try CoreJSON.decoder().decode(HookView.self, from: Data(eventReview.utf8))
    let listed = TurnOn<HookView>(name: "open-meet", cli: cli) { $0.automationsShow("open-meet") }
    listed.view = { untrusted }
    var reviewed = 0
    listed.reviewElsewhere = { reviewed += 1 }
    let before = ran(log)
    listed.start()
    #expect(reviewed == 1 && !listed.showing && ran(log) == before)
    let unreviewed = try view("quiet").json(replacing: #""name":"turn-on""#, with: #""name":"turn-on","review":true"#)
    let quiet = TurnOn<HookView>(name: "quiet", cli: cli) { $0.automationsShow("quiet") }
    quiet.view = { unreviewed }
    var opened = 0
    quiet.reviewElsewhere = { opened += 1 }
    quiet.start()
    #expect(opened == 1 && ran(log) == before)
}

extension HookView {
    fileprivate func json(replacing old: String, with new: String) throws -> HookView {
        let text = String(decoding: try JSONEncoder().encode(self), as: UTF8.self)
        return try CoreJSON.decoder().decode(
            HookView.self, from: Data(text.replacingOccurrences(of: old, with: new).utf8))
    }
}

@MainActor
@Test func turningOnStaysWorkingUntilItsScreenIsReadAgain() async throws {
    let (cli, _) = try scriptedCLI(["routines trust digest --yes --resume --json": digest("")])
    let view = try reviewable("digest", actions(("turn-on", "routines trust digest --yes --resume")))
    let pending = PendingAction()
    let turnOn = TurnOn<HookView>(name: "digest", cli: cli, pending: pending) { $0.automationsShow("digest") }
    var reloaded = 0
    var workingWhileRead = false
    turnOn.view = { view }
    turnOn.turnedOn = {
        reloaded += 1
        workingWhileRead = turnOn.working && pending.pending?.label == "Turning On…"
    }
    await turnOn.confirm()
    #expect(reloaded == 1 && workingWhileRead)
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
        "permissions request --json -- input-monitoring": request(
            "input-monitoring", state: "missing", asked: true, instructions: "Answer the prompt."),
        "permissions request --json -- camera": request("camera", state: "missing", asked: false),
        "permissions request --json -- notifications": request("notifications", state: "granted", asked: true),
        "permissions request --json -- accessibility": "!the daemon isn't running",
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
    #expect(granter.errors["accessibility"] == "the daemon isn't running" && granter.granting == nil)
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

@Test func attentionIsYellow() throws {
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion":5,"validUntil":"2026-11-23T09:01:00Z",
             "nodes":[{"key":"core","name":"","status":{"health":"attention","idling":true},"target":{"action":"show-app"},
              "problemsBelow":[{"action":"show-notifications","text":"Needs acknowledgement","fix":"a","health":"attention"},
                               {"action":"show-run","routine":"standup","text":"standup failed","run":"standup/r1","health":"error"}]}]}
            """.utf8))
    let now = try #require(CoreJSON.parseDate("2026-11-23T09:00:30Z"))
    #expect(RunStatus.light(for: status, now: now) == .yellow)
    #expect(status.reaching.map(\.dot) == [.yellow, .red])
    let later = try #require(CoreJSON.parseDate("2026-11-23T09:02:00Z"))
    #expect(RunStatus.light(for: status, now: later) == .red)
}

private func notificationWords() throws -> Components.Schemas.Section {
    let words = """
        {"name":"notifications","noun":"notification","title":"Notifications","empty":"Nothing yet.","emptyTitle":"No notifications",
                  "errorTitle":"Couldn't read the notifications","staleTitle":"","staleText":"",
                  "filters":[{"filter":"waiting","waiting":true,"title":"Needs acknowledgement","emptyTitle":"All caught up","empty":"Nothing waits."},
                             {"filter":"system","source":"system","title":"System","emptyTitle":"","empty":""},
                             {"filter":"run","source":"run","title":"From runs","emptyTitle":"None from runs","empty":""}]}
        """
    return try JSONDecoder().decode(Components.Schemas.Section.self, from: Data(words.utf8))
}

@MainActor
private func opened(_ list: String) async throws -> NotificationsModel {
    let (cli, log) = try scriptedCLI(["notifications list --watch": list])
    let model = NotificationsModel(cli: cli, words: try notificationWords())
    model.load()
    let given = ContinuousClock.now + .seconds(20)
    while !model.loaded, ContinuousClock.now < given { try await Task.sleep(for: .milliseconds(10)) }
    model.left()
    #expect(model.loaded && ran(log) == ["notifications list --watch"])
    return model
}

@MainActor
@Test func notificationsShowAPageAndThenMore() async throws {
    let model = try await opened(notesJSON(60))
    #expect(model.notes.count == 50 && model.more && model.notes.first?.id == "n1")
    model.showMore()
    #expect(model.notes.count == 60 && !model.more)
}

@MainActor
@Test func aNotificationTheAppCantReadIsLeftOutNotTheList() async throws {
    let unreadable =
        #"{"id":"bad","at":"2026-11-23T09:00:00Z","action":"","title":"Autonomator updated to 7.0.0","source":"","icon":"gear","waiting":false}"#
    let model = try await opened(notesJSON(2).replacingOccurrences(of: "},{", with: "},\(unreadable),{"))
    #expect(model.notes.map(\.id) == ["n1", "n2"])
}

@MainActor
@Test func aPillFiltersAndChosenAgainShowsEveryOne() async throws {
    let model = try await opened(
        String(waitingNote.dropLast()).replacingOccurrences(of: "\n", with: "") + "," + String(notesJSON(3).dropFirst()))
    #expect(model.waitingCount == 1)
    model.choose(.waiting)
    #expect(model.filter == .waiting && model.notes.map(\.id) == ["n7"])
    #expect(model.title(.run) == "From runs" && model.words(.run).title == "None from runs")
    #expect(model.words(nil).title == "No notifications" && model.words(.waiting).text == "Nothing waits.")
    model.choose(.waiting)
    #expect(model.filter == nil && model.notes.count == 4)
}

@MainActor
@Test func theNotificationsSayWhyTheyCantBeRead() async throws {
    let model = try await opened(#"{"error":"the daemon isn't running"}"#)
    #expect(model.loadError == "the daemon isn't running")
}

@MainActor
@Test func onlyNotificationsThisAppMarkedAreShownAndWhatCouldntBeIsPutBack() async throws {
    let (cli, log) = try scriptedCLI([
        "notifications delivered --json -- n1 n2 n3": #"{"delivered":["n1","n3"]}"#,
        "notifications delivered --undo --json -- n3": #"{"delivered":["n3"]}"#,
        "notifications delivered --json -- n3": #"{"delivered":["n3"]}"#,
    ])
    var (shown, broken) = ([String](), true)
    let delivery = Delivery(cli: cli, allowed: { true }) { note in
        guard !(broken && note.id == "n3") else { return false }
        shown.append(note.id)
        return true
    }
    let pending = try CoreJSON.decoder().decode([CoreNotification].self, from: Data(notesJSON(3).utf8))
    await delivery.deliver(pending)
    #expect(shown == ["n1"])
    await delivery.deliver([pending[2]])
    #expect(shown == ["n1"])
    broken = false
    await delivery.tryAgain()
    #expect(shown == ["n1", "n3"])
    #expect(
        ran(log) == [
            "notifications delivered --json -- n1 n2 n3", "notifications delivered --undo --json -- n3",
            "notifications delivered --json -- n3",
        ])
}

@MainActor
@Test func notificationsWaitUntilTheAppMayShowThem() async throws {
    let (cli, log) = try scriptedCLI([
        "notifications delivered --json -- n1": #"{"delivered":["n1"]}"#
    ])
    var (shown, may) = ([String](), false)
    let delivery = Delivery(cli: cli, allowed: { may }) { note in
        shown.append(note.id)
        return true
    }
    await delivery.deliver(try CoreJSON.decoder().decode([CoreNotification].self, from: Data(notesJSON(1).utf8)))
    #expect(shown.isEmpty && ran(log).isEmpty)
    may = true
    await delivery.tryAgain()
    #expect(shown == ["n1"])
}

@MainActor
@Test func acknowledgingAndClickingRunTheCoresCommands() async throws {
    let (cli, log) = try scriptedCLI([
        "notifications ack --json -- n7": "!the notifications file is locked",
        "notifications ack --all --json": "!the notifications file is locked",
        "notifications open --json -- n7":
            #"{"notification":"n7","action":"show-run","routine":"marco-scout","run":"marco-scout/2026-11-23T090000"}"#,
    ])
    let model = NotificationsModel(cli: cli, words: try notificationWords())
    await model.acknowledge("n7")
    #expect(model.error == "the notifications file is locked" && model.acknowledging.isEmpty)
    await model.acknowledgeAll()
    #expect(model.error == "the notifications file is locked" && model.acknowledging.isEmpty)
    let click = await model.click("n7")
    #expect(click?.action == .show_hyphen_run && click?.routine == "marco-scout" && model.error == nil)
    #expect(
        ran(log) == [
            "notifications ack --json -- n7", "notifications ack --all --json", "notifications open --json -- n7",
        ])
}

@MainActor
@Test func aPendingActionLastsUntilItsScreenIsReadAgain() async throws {
    let pending = PendingAction()
    var pendingWhileRead = false
    let failure = await pending.run(
        "run", label: "Starting…", then: { pendingWhileRead = pending.pending?.label == "Starting…" }
    ) { nil }
    #expect(failure == nil && pendingWhileRead && !pending.busy)
    var read = false
    let refused = await pending.run("stop", label: "Stopping…", then: { read = true }) { "standup isn't running" }
    #expect(refused == "standup isn't running" && !read && !pending.busy)
}

private func row(_ name: String, _ extra: String = "") throws -> HookView {
    try CoreJSON.decoder().decode(
        HookView.self,
        from: Data(
            #"{"name":"\#(name)","called":"prompt","section":"routines","sectionTitle":"Routine","noun":"routine","icon":"clock","target":{"action":"show-run","routine":"\#(name)","review":true},"listText":"","about":"","fileTitle":"","readOnlyNote":"","accessTitle":"","when":"","dependencies":[],"path":"/p","enabled":true,"timeout":"5m","tools":[],"builtinTools":[],"session":"","trusted":true\#(extra)}"#
                .utf8))
}

@Test func theMenuListsTheFirstTenRowsInTheListsOrderAndCountsTheRest() throws {
    let rows = [
        try row("homelab:backup", #","remote":"homelab","health":"ok","summary":"Running since 09:30","running":true"#),
        try row("standup", #","health":"ok","summary":"Next: 09:20""#),
    ]
    let menuRow = { (name: String, summary: String?, health: String?, running: Bool) in
        MenuRow(
            name: name, summary: summary, health: health, running: running,
            target: .show(.automation(name), review: true))
    }
    #expect(
        MenuRow.list(rows).rows == [
            menuRow("homelab:backup", "Running since 09:30", "ok", true), menuRow("standup", "Next: 09:20", "ok", false),
        ])
    let many = try (1...11).map { try row("r\($0)") }
    let bounded = MenuRow.list(many + rows)
    #expect(bounded.more == 3)
    #expect(bounded.rows.map(\.name) == (1...10).map { "r\($0)" })
}

@Test func remoteReasonsOpenWhatTheyreAboutThere() throws {
    let json = """
        {"schemaVersion":5,
         "nodes":[{"key":"core","name":"","status":{"health":"error","idling":true},"below":["remote:homelab","remote:nas"],"target":{"action":"show-app"},
                   "problemsBelow":[{"action":"show-run","routine":"standup","text":"standup failed","run":"standup/r1","health":"error"},
                    {"action":"show-remotes","remote":"homelab","text":"can't reach homelab (since 09:28): timed out","health":"error"},
                    {"action":"show-run","remote":"homelab","routine":"homelab:digest","text":"homelab: digest failed","run":"homelab:digest/r2","health":"error"},
                    {"action":"show-run","remote":"nas","routine":"nas:backup","text":"nas: backup can't be scheduled","health":"error"}]},
                  {"key":"remote:homelab","name":"homelab","status":{"health":"error","idling":true},
                   "summary":"can't reach homelab (since 09:28): timed out","target":{"action":"show-remotes","remote":"homelab"}},
                  {"key":"remote:nas","name":"nas","status":{"health":"error","idling":true},"target":{"action":"show-remotes","remote":"nas"}}]}
        """
    let status = try RunStatus.decode(Data(json.utf8))
    #expect(
        status.reaching.map(\.target) == [
            .show(.automation("standup"), run: "standup/r1"), .show(.settings, remotes: true),
            .show(.automation("homelab:digest"), run: "homelab:digest/r2"), .show(.automation("nas:backup")),
        ])
    #expect(
        RemoteSection<HookView>(remote: "homelab", rows: []).text(status)
            == "can't reach homelab (since 09:28): timed out")
    #expect(RemoteSection<HookView>(remote: "nas", rows: []).text(status) == "")
}

@Test func aRowOffersExactlyItsActions() throws {
    let hook = { (name: String, extra: String) in
        #"{"name":"\#(name)","called":"prompt","section":"hooks","sectionTitle":"Hook","noun":"hook","icon":"bolt","target":{"action":"show-run"},"listText":"","about":"","fileTitle":"Prompt file","readOnlyNote":"","accessTitle":"What it can reach","when":"When any event (from cal)","dependencies":[],"path":"/p","on":{"stream":"cal"},"enabled":false,"staleness":"10m","timeout":"5m","rate":10,"tools":[],"builtinTools":[],"session":"","trusted":false,"source":""\#(extra)}"#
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
