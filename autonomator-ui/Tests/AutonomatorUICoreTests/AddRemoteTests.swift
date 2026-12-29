import Testing

@testable import AutonomatorUICore

@MainActor
@Test func addingARemoteKeepsWhatWasTypedUntilItAnswers() async throws {
    let (cli, _) = try scriptedCLI([
        "remotes add --json -- attic me@attic": "!attic: connection timed out",
        "remotes add --command /opt/autono --json -- attic me@attic":
            #"{"name":"attic","destination":"me@attic","state":"connected","authorizedKeys":"restrict"}"#,
    ])
    let adding = AddRemote(cli: cli)
    adding.name = " attic"
    #expect(!adding.ready)
    adding.destination = "me@attic "
    await adding.add()
    #expect(adding.error == "attic: connection timed out" && adding.added == nil && adding.destination == "me@attic ")
    adding.command = "/opt/autono"
    await adding.add()
    #expect(adding.error == nil && adding.added?.authorizedKeys == "restrict")
}
