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

    for section in SidebarSection.allCases {
        nav.show(section.root)
        #expect(nav.section == section && nav.path.isEmpty)
    }
}

@Test func aWindowOpenedOnSomethingGoesBackToItsSection() {
    var nav = NavigationState(showing: .stream("cal"))
    #expect(nav.section == .automations && nav.shown == .stream("cal") && nav.backTitle == "Automations")
    nav.back()
    #expect(nav.shown == .automations && !nav.canGoBack && nav.forwardTitle == "cal")
    #expect(!NavigationState(showing: .settings).canGoBack)
}

@Test func backAndForwardGoThroughWhereItsBeen() {
    var nav = NavigationState()
    nav.push(.automation("standup"))
    nav.select(.notifications)
    nav.push(.automation("open-meet"))
    nav.push(.stream("cal"))
    #expect(nav.backTitle == "open-meet" && nav.forwardTitle == nil)

    var titles: [String] = []
    while let back = nav.backTitle {
        titles.append(back)
        nav.back()
    }
    #expect(titles == ["open-meet", "Notifications", "standup", "Automations"])
    #expect(nav.shown == .automations && !nav.canGoBack)

    nav.forward()
    nav.forward()
    #expect(nav.section == .notifications && nav.shown == .notifications && nav.forwardTitle == "open-meet")
    nav.select(.settings)
    #expect(!nav.canGoForward && nav.backTitle == "Notifications")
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

@Test func theSidebarCountsTheSetupStepsThatReachTheApp() throws {
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion":5,"updatedAt":"2026-11-18T09:30:00Z",
             "nodes":[{"key":"core","name":"","status":{"health":"error","idling":true},"target":{"action":"show-app"},
                       "problemsBelow":[{"action":"show-setup","text":"sign in to google","health":"error","setup":true},
                                        {"action":"show-run","routine":"standup","text":"standup isn't trusted","health":"error","setup":true},
                                        {"action":"show-run","routine":"standup","text":"standup failed","health":"error"}]}]}
            """.utf8))
    #expect(SidebarSection.setup.badge(for: status) == "2 to do")
    #expect(SidebarSection.notifications.badge(for: status) == nil)
    #expect(SidebarSection.automations.badge(for: status) == nil)
    #expect(SidebarSection.setup.badge(for: nil) == nil)
}
