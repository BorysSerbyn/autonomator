import AutonomatorUICore

@MainActor
protocol Page: AnyObject {
    var reveal: Reveal { get }
    func load() async
    func left()
}

extension Page {
    func left() {}
}

@MainActor
protocol RowsFollower: Page {
    func update(_ status: RunStatus?, _ rows: [HookView]?)
}

extension NotificationsModel: Page {}
extension TemplateUpdates: Page {}
