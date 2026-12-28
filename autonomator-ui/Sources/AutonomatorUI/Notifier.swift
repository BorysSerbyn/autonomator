import AppKit
import AutonomatorUICore
import UserNotifications

@MainActor
final class Notifier: NSObject, UNUserNotificationCenterDelegate {
    private var delivery: Delivery?
    private var following: Following?
    private var show: (Components.Schemas.ClickOutput) -> Void = { _ in }

    nonisolated static let acknowledgeCategory = "acknowledge"
    nonisolated static let acknowledgeAction = "acknowledge"

    private var canNotify: Bool { Bundle.main.bundleIdentifier != nil }

    func setUp(cli: CLI?, show: @escaping (Components.Schemas.ClickOutput) -> Void) {
        self.show = show
        guard canNotify, let cli else { return }
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        let acknowledge = UNNotificationAction(identifier: Self.acknowledgeAction, title: "Acknowledge", options: [])
        center.setNotificationCategories([
            UNNotificationCategory(identifier: Self.acknowledgeCategory, actions: [acknowledge], intentIdentifiers: [])
        ])
        let delivery = Delivery(cli: cli, allowed: Self.allowed, post: Self.post)
        self.delivery = delivery
        center.requestAuthorization(options: [.alert, .sound]) { _, _ in
            Task { await delivery.tryAgain() }
        }
        following = Following.list(cli: cli, arguments: ["notifications", "list", "--pending"]) { (pending: Result<[CoreNotification], CLI.Failure>) in
            guard case .success(let pending) = pending else { return }
            Task { await delivery.deliver(pending) }
        }
        following?.start()
    }

    func tryAgain() {
        guard let delivery else { return }
        Task { await delivery.tryAgain() }
    }

    private static func allowed() async -> Bool {
        let status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
        return status == .authorized || status == .provisional
    }

    private static func post(_ note: CoreNotification) async -> Bool {
        let content = UNMutableNotificationContent()
        content.title = note.displayTitle
        content.body = note.body ?? ""
        content.sound = .default
        content.userInfo = ["id": note.id]
        if note.waiting { content.categoryIdentifier = acknowledgeCategory }
        if note.urgent == true { content.interruptionLevel = .timeSensitive }
        let request = UNNotificationRequest(identifier: note.id, content: content, trigger: nil)
        return (try? await UNUserNotificationCenter.current().add(request)) != nil
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse
    ) async {
        guard let id = response.notification.request.content.userInfo["id"] as? String, let cli = CLI.bundled
        else { return }
        if response.actionIdentifier == Self.acknowledgeAction {
            if case .failure(let failure) = await cli.background({ $0.notificationsAck([id]) }) {
                await MainActor.run { showAlert("Couldn't acknowledge it", failure.message) }
            }
            return
        }
        guard response.actionIdentifier == UNNotificationDefaultActionIdentifier else { return }
        let result = await cli.background { $0.notificationsOpen(id) }
        await MainActor.run {
            switch result {
            case .success(let click): show(click)
            case .failure(let failure): showAlert("Couldn't open the notification", failure.message)
            }
        }
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        [.banner, .sound, .list]
    }
}
