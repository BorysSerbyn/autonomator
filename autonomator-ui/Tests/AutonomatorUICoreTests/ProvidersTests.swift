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

private let takenName = """
    [{"title":"Codex","choice":"Codex","suggested":true,"about":"","added":[],"canAdd":false,"nameTaken":true,"state":"There's already a sign-in called codex","settings":[]}]
    """

private func added(_ name: String) -> String {
    """
    {"name":"\(name)","title":"\(name)","subtitle":"","path":"/p","enabled":true,"health":"attention",
     "healthText":"","usedBy":[],"usedByText":"","settings":[],"actions":[],"efforts":[],
     "signIn":{"title":"Key","state":"None","note":"","keyStored":false,
       "actions":[{"name":"sign-in","label":"Add Key…","command":["auth","login","\(name)"]}]}}
    """
}

private func tried(_ url: String, _ name: String, needsKey: Bool, model: String = "") -> String {
    """
    {"url":"\(url)","name":"\(name)","add":["providers","add","\(url)"],"answers":true,"needsKey":\(needsKey),"models":[],"added":[],"text":"It answers",
     "settings":[\(setting("providers.\(name).model", "Default model", model, askedAs: "--model")),
       \(setting("providers.\(name).context", "Context", "0"))]}
    """
}

private let offers = """
    [{"title":"Claude Code","choice":"Claude Code","about":"","added":["claude-code"],"canAdd":false,"settings":[]},
     {"title":"Anthropic's API","choice":"Anthropic's API","suggested":true,"about":"","added":[],"canAdd":true,"needsKey":true,
      "name":"anthropic","url":"https://api.anthropic.com","add":["providers","add","https://api.anthropic.com"],
      "settings":[\(setting("providers.anthropic.budget", "Budget", "", askedAs: "--budget-window-usd"))]},
     {"title":"Another server","choice":"Another server","about":"","added":[],"canAdd":true,"asksURL":true,"settings":[]}]
    """

@MainActor
@Test func aProviderIsAddedWithWhatWasAnsweredAndThenItsKeyIsAskedFor() async throws {
    let (cli, log) = try scriptedCLI([
        "providers offers --json": offers,
        "providers add https://api.anthropic.com --name anthropic --budget-window-usd 5 --json": added("anthropic"),
    ])
    var signsIn: [String: Action?] = [:]
    let adding = AddProvider(cli: cli) { signsIn[$0] = $1 }
    await adding.look()
    #expect(adding.offers?.map(\.title) == ["Anthropic's API", "Another server"])
    #expect(adding.offer?.title == "Anthropic's API" && adding.ready)
    adding.answers["--budget-window-usd"] = "5"
    await adding.add()
    #expect(adding.error == nil && signsIn["anthropic"]??.label == "Add Key…")
    #expect(try !String(contentsOf: log, encoding: .utf8).contains("try"))
}

@MainActor
@Test func oneWhoseNameIsTakenIsShownButCantBeAdded() async throws {
    let adding = AddProvider(cli: try scriptedCLI(["providers offers --json": takenName]).0) { _, _ in }
    await adding.look()
    #expect(adding.offer?.title == "Codex" && !adding.ready)
}

@MainActor
@Test func aServerIsAskedBeforeItsAddedAndKeepsTheNameItWasGiven() async throws {
    let (cli, _) = try scriptedCLI([
        "providers offers --json": offers,
        "providers try --json -- http://desk:1/v1": tried("http://desk:1/v1", "desk", needsKey: false, model: "qwen3"),
        "providers try --name mine --json -- http://desk:2/v1": tried("http://desk:2/v1", "mine", needsKey: true),
        "providers add http://desk:2/v1 --name mine --json": "!mine is taken",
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
        [{"title":"Apple Intelligence","choice":"Apple Intelligence","about":"","name":"apple","added":[],"canAdd":true,"settings":[],
          "asksURL":true,"url":"http://localhost:1/v1","add":["providers","install","apple","--yes"],"steps":[{"title":"Install it","state":"waiting"}]}]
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
        #expect(adding.error == nil)
        adding.installAndAdd()
        for _ in 0..<300 where adding.doing != nil { try await Task.sleep(for: .milliseconds(10)) }
        #expect(adding.install?.steps.first?.state.rawValue == state && adding.error == nil)
        #expect(installed == (done ? ["apple"] : []))
    }
}
