import Foundation
import Testing

@testable import AutonomatorUICore

@Test func openingFromOutsideShowsItInItsSection() {
    var nav = NavigationState(section: .settings)
    nav.show(.routine("standup"))
    #expect(nav.section == .routines && nav.path == [.routine("standup")])
    #expect(nav.shown == .routine("standup") && nav.canGoBack)

    nav.show(.stream("cal"))
    #expect(nav.section == .hooks && nav.path == [.stream("cal")])

    nav.show(.hook("open-meet"))
    #expect(nav.section == .hooks && nav.path == [.hook("open-meet")])

    for section in SidebarSection.allCases {
        nav.show(section.root)
        #expect(nav.section == section && nav.path.isEmpty)
    }
}

@Test func aWindowOpenedOnSomethingGoesBackToItsSection() {
    var nav = NavigationState(showing: .stream("cal"))
    #expect(nav.section == .hooks && nav.shown == .stream("cal") && nav.backTitle == "Hooks")
    nav.back()
    #expect(nav.shown == .hooks && !nav.canGoBack && nav.forwardTitle == "cal")
    #expect(!NavigationState(showing: .settings).canGoBack)
}

@Test func backAndForwardGoThroughWhereItsBeen() {
    var nav = NavigationState()
    nav.push(.routine("standup"))
    nav.select(.notifications)
    nav.push(.routine("open-meet"))
    nav.push(.stream("cal"))
    #expect(nav.backTitle == "open-meet" && nav.forwardTitle == nil)

    var titles: [String] = []
    while let back = nav.backTitle {
        titles.append(back)
        nav.back()
    }
    #expect(titles == ["open-meet", "Notifications", "standup", "Routines"])
    #expect(nav.shown == .routines && !nav.canGoBack)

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
    nav.push(.routine("standup"))
    #expect(nav.section == .setup && nav.path == [.routine("standup")])

    nav.show(.routine("open-meet"))
    nav.push(.stream("cal"))
    nav.push(.routine("other"))
    #expect(nav.path == [.routine("open-meet"), .stream("cal"), .routine("other")])
    nav.push(.stream("cal"))
    #expect(nav.path == [.routine("open-meet"), .stream("cal")])
    nav.push(.routine("open-meet"))
    #expect(nav.path == [.routine("open-meet")])

    nav.push(.settings)
    #expect(nav.section == .settings && nav.path.isEmpty)
}

@Test func whatsDeletedCloses() {
    var nav = NavigationState()
    nav.show(.routine("open-meet"))
    nav.push(.stream("cal"))
    nav.removed(.routine("open-meet"))
    #expect(nav.section == .routines && nav.path.isEmpty)
    nav.removed(.routine("gone"))
    #expect(nav.shown == .routines)
}

@Test func theSidebarCountsWhatWaits() throws {
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion":3,"updatedAt":"2026-11-18T09:30:00Z","health":"error","busy":false,"routines":[],
             "setupLeft":["backend","turn-on"],"pendingAcknowledgements":60,
             "waiting":[{"id":"a","title":"Hi"}]}
            """.utf8))
    #expect(SidebarSection.notifications.badge(for: status) == "60")
    #expect(SidebarSection.notifications.menuTitle(for: status) == "Notifications (60)")
    #expect(SidebarSection.notifications.menuTitle(for: nil) == "Notifications")
    #expect(SidebarSection.settings.menuTitle(for: status) == "Settings")
    #expect(SidebarSection.setup.badge(for: status) == "2 to do")
    #expect(SidebarSection.routines.badge(for: status) == nil)
    #expect(SidebarSection.setup.badge(for: nil) == nil)
}
