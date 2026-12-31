import Foundation
import Testing

@testable import AutonomatorUICore

@Test func openingFromOutsideShowsItInItsSection() {
    var nav = NavigationState(section: .settings)
    nav.show(.automation("standup"))
    #expect(nav.section == .automations && nav.path == [.automation("standup")])
    #expect(nav.shown == .automation("standup") && nav.canGoBack)

    nav.show(.stream("cal"))
    #expect(nav.section == .automations && nav.path == [.stream("cal")])

    nav.show(.automation("open-meet"))
    #expect(nav.section == .automations && nav.path == [.automation("open-meet")])

    for section in SidebarSection.groups.joined() {
        nav.show(section.root)
        #expect(nav.section == section && nav.path.isEmpty)
    }
}

@Test func aWindowOpenedOnSomethingGoesBackToItsSection() {
    var nav = NavigationState(showing: .stream("cal"))
    #expect(nav.section == .automations && nav.shown == .stream("cal") && nav.previous?.title() == "Automations")
    nav.back()
    #expect(nav.shown == .automations && !nav.canGoBack && nav.next?.title() == "cal")
    #expect(!NavigationState(showing: .settings).canGoBack)
}

@Test func backAndForwardGoThroughWhereItsBeen() {
    var nav = NavigationState()
    nav.push(.automation("standup"))
    nav.select(.notifications)
    nav.push(.automation("open-meet"))
    nav.push(.stream("cal"))
    #expect(nav.previous?.title() == "open-meet" && nav.next?.title() == nil)

    var titles: [String] = []
    while let back = nav.previous?.title() {
        titles.append(back)
        nav.back()
    }
    #expect(titles == ["open-meet", "Notifications", "standup", "Automations"])
    #expect(nav.shown == .automations && !nav.canGoBack)

    nav.forward()
    nav.forward()
    #expect(nav.section == .notifications && nav.shown == .notifications && nav.next?.title() == "open-meet")
    nav.select(.settings)
    #expect(!nav.canGoForward && nav.previous?.title() == "Notifications")
    nav.forward()
    #expect(nav.shown == .settings)
}

@Test func openingFromInsideStaysInTheSection() {
    var nav = NavigationState(section: .setup)
    nav.push(.automation("standup"))
    #expect(nav.section == .setup && nav.path == [.automation("standup")])

    nav.show(.automation("open-meet"))
    nav.push(.stream("cal"))
    nav.push(.automation("other"))
    #expect(nav.path == [.automation("open-meet"), .stream("cal"), .automation("other")])
    nav.push(.stream("cal"))
    #expect(nav.path == [.automation("open-meet"), .stream("cal")])
    nav.push(.automation("open-meet"))
    #expect(nav.path == [.automation("open-meet")])

    nav.push(.settings)
    #expect(nav.section == .settings && nav.path.isEmpty)
}

@Test func whatsDeletedCloses() {
    var nav = NavigationState()
    nav.show(.automation("open-meet"))
    nav.push(.stream("cal"))
    nav.removed(.automation("open-meet"))
    #expect(nav.section == .automations && nav.path.isEmpty)
    nav.removed(.automation("gone"))
    #expect(nav.shown == .automations)
}

@Test func theSectionsOfRemotesKeepTheStatussOrderAsRowsMove() throws {
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion":5,
             "nodes":[{"key":"core","name":"","status":{"health":"ok","idling":true},"target":{"action":"show-app"},
                       "below":["automation:brief","remote:attic","remote:homelab","remote:nas"]}]}
            """.utf8))
    struct Row: RemoteRow { let remote: String? }
    for remotes in [["homelab", nil, "attic"], ["attic", "homelab", nil]] {
        let sections = RemoteSection.grouped(remotes.map { Row(remote: $0) }, in: status)
        #expect(sections.map(\.remote) == [nil, "attic", "homelab"])
    }
}

@Test func anAppsOwnPageIsASectionOfItsOwn() {
    var nav = NavigationState(showing: .page("today"))
    #expect(nav.section == .page("today") && nav.shown == .page("today") && !nav.canGoBack)
    nav.select(.automations)
    nav.back()
    #expect(nav.shown == .page("today") && nav.next == .automations)
}

@Test func openingTheAppShowsTheLandingPageTheCoreNames() throws {
    let setup = try CoreJSON.decoder().decode(
        Components.Schemas.SetupOutput.self,
        from: Data(#"{"problems":[],"open":{"action":"show-page","page":"today"}}"#.utf8))
    #expect(setup.open.opens == .show(.page("today")))
}

@Test func anUninstalledPageLeavesTheHistory() {
    var nav = NavigationState(showing: .settings)
    nav.select(.page("today"))
    #expect(nav.listed(["today"]) == false && nav.shown == .page("today"))
    #expect(nav.listed([]) && nav.shown == .automations && nav.previous == .settings)
}
