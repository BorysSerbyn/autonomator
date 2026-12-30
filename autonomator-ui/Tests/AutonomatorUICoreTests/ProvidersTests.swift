import Foundation
import Testing

@testable import AutonomatorUICore

private func setting(_ key: String, _ label: String, _ value: String, askedAs flag: String? = nil) -> String {
    let asked = flag.map { #","askedAs":"\#($0)""# } ?? ""
    return """
        {"key":"\(key)","type":"string","default":"","description":"","value":"\(value)","isDefault":true,
         "valueText":"\(value)","defaultText":"","label":"\(label)","help":""\(asked)}
        """
}

private func added(_ name: String) -> String {
    """
    {"name":"\(name)","title":"\(name)","subtitle":"","path":"/p","kind":"api","enabled":true,"health":"attention",
     "healthText":"","usedBy":[],"usedByText":"","settings":[],"actions":[],"efforts":[],
     "signIn":{"title":"Key","state":"None","note":"","keyStored":false,
       "actions":[{"name":"sign-in","label":"Add Key…","command":["auth","login","\(name)"]}]}}
    """
}

private func tried(_ url: String, _ name: String, needsKey: Bool, model: String = "") -> String {
    """
    {"url":"\(url)","name":"\(name)","answers":true,"needsKey":\(needsKey),"models":[],"added":[],"text":"It answers",
     "settings":[\(setting("providers.\(name).model", "Default model", model, askedAs: "--model")),
       \(setting("providers.\(name).context", "Context", "0"))]}
    """
}

private let offers = """
    [{"kind":"anthropic","title":"Anthropic's API","about":"","added":[],"canAdd":true,"needsKey":true,
      "name":"anthropic","url":"https://api.anthropic.com","add":["providers","add","anthropic"],
      "settings":[\(setting("providers.anthropic.budget", "Budget", "", askedAs: "--budget-window-usd"))]},
     {"kind":"api","title":"Another server","about":"","added":[],"canAdd":true,"asksURL":true,"settings":[]}]
    """

@MainActor
@Test func aProviderIsAddedWithWhatWasAnsweredAndThenItsKeyIsAskedFor() async throws {
    let (cli, log) = try scriptedCLI([
        "providers offers --json": offers,
        "providers add --budget-window-usd 5 --json -- anthropic https://api.anthropic.com": added("anthropic"),
    ])
    var signsIn: [String: Action?] = [:]
    let adding = AddProvider(cli: cli) { signsIn[$0] = $1 }
    await adding.look()
    await adding.ask(try #require(adding.offers?.first))
    adding.answers["--budget-window-usd"] = "5"
    await adding.add()
    #expect(adding.error == nil && signsIn["anthropic"]??.label == "Add Key…")
    #expect(try !String(contentsOf: log, encoding: .utf8).contains("try"))
}

@MainActor
@Test func aServerIsAskedBeforeItsAddedAndKeepsTheNameItWasGiven() async throws {
    let (cli, _) = try scriptedCLI([
        "providers offers --json": offers,
        "providers try --json -- http://desk:1/v1": tried("http://desk:1/v1", "desk", needsKey: false, model: "qwen3"),
        "providers try --name mine --json -- http://desk:2/v1": tried("http://desk:2/v1", "mine", needsKey: true),
        "providers add --json -- mine http://desk:2/v1": "!mine is taken",
    ])
    let adding = AddProvider(cli: cli) { _, _ in }
    await adding.look()
    await adding.ask(try #require(adding.offers?.last))
    #expect(!adding.ready)
    adding.url = "http://desk:1/v1"
    await adding.tryServer()
    #expect(adding.ready && adding.name == "desk" && adding.asked.map(adding.answer) == ["qwen3"])
    adding.name = "mine"
    adding.url = "http://desk:2/v1"
    #expect(!adding.ready)
    await adding.tryServer()
    #expect(adding.name == "mine" && adding.needsKey)
    await adding.add()
    #expect(adding.error == "mine is taken" && adding.ready)
}

@MainActor
@Test func anInstallShowsItsStepsUntilOneFailsOrAllAreDone() async throws {
    let offer = """
        [{"kind":"api","title":"Apple Intelligence","about":"","name":"apple","added":[],"canAdd":true,"settings":[],
          "steps":[{"title":"Install it","state":"waiting"}]}]
        """
    let line = { (state: String, done: Bool, failed: Bool) in
        #"{"name":"apple","done":\#(done),"failed":\#(failed),"text":"","steps":[{"title":"Install it","state":"\#(state)"}]}"#
    }
    for (state, done) in [("failed", false), ("done", true)] {
        let (cli, _) = try scriptedCLI([
            "providers offers --json": offer,
            "providers install apple --yes --watch": [line("running", false, false), line(state, done, !done)]
                .joined(separator: "\n"),
        ])
        var installed: [String] = []
        let adding = AddProvider(cli: cli) { name, _ in installed.append(name) }
        await adding.look()
        await adding.ask(try #require(adding.offers?.first))
        adding.installAndAdd()
        for _ in 0..<300 where adding.doing != nil { try await Task.sleep(for: .milliseconds(10)) }
        #expect(adding.install?.steps.first?.state.rawValue == state && adding.error == nil)
        #expect(installed == (done ? ["apple"] : []))
    }
}

@Test func aChangeToAnAutomationsProvidersIsTheWholeListWithIt() throws {
    let row = { (name: String, text: String) in
        #"{"name":"\#(name)","title":"","text":"\#(text)","uses":"","efforts":[],"runsOn":false,"health":"ok"}"#
    }
    let list = try CoreJSON.decoder().decode(
        LLMProviders.self,
        from: Data(
            """
            {"about":"","setting":"s","own":true,"inFile":false,"canReset":true,"others":[],
             "list":[\(row("claude-code", "claude-code model=opus effort=high")),\(row("codex", "codex"))]}
            """.utf8))
    #expect(list.adding("ollama") == "claude-code model=opus effort=high, codex, ollama")
    #expect(list.swapping(0, 1) == "codex, claude-code model=opus effort=high")
    #expect(list.removing(1) == "claude-code model=opus effort=high")
    #expect(list.changing(0, model: "", effort: "low") == "claude-code effort=low, codex")
}
