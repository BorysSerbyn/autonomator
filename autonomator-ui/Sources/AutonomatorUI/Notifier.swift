import AppKit
import AutonomatorUICore
import UserNotifications

@MainActor
final class Notifier: NSObject, UNUserNotificationCenterDelegate {
    private var cli: CLI?
    private var show: (Components.Schemas.ClickOutput) -> Void = { _ in }
    private var posted: Set<String> = []
    private var asking = false

    nonisolated static let acknowledgeCategory = "acknowledge"
    nonisolated static let acknowledgeAction = "acknowledge"

    private var canNotify: Bool { Bundle.main.bundleIdentifier != nil }

    func setUp(cli: CLI?, show: @escaping (Components.Schemas.ClickOutput) -> Void) {
        self.cli = cli
        self.show = show
        guard canNotify else { return }
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        let acknowledge = UNNotificationAction(identifier: Self.acknowledgeAction, title: "Acknowledge", options: [])
        center.setNotificationCategories([
            UNNotificationCategory(identifier: Self.acknowledgeCategory, actions: [acknowledge], intentIdentifiers: [])
        ])
        center.requestAuthorization(options: [.alert, .sound]) { _, _ in }
    }

    func deliver() {
        guard canNotify, let cli, !asking else { return }
        asking = true
        Task {
            let result = await cli.background { $0.notificationsList(pending: true) }
            asking = false
            guard case .success(let pending) = result else { return }
            posted.formIntersection(pending.map(\.id))
            post(pending.filter { !posted.contains($0.id) }, cli: cli)
        }
    }

    private func post(_ fresh: [CoreNotification], cli: CLI) {
        guard !fresh.isEmpty else { return }
        posted.formUnion(fresh.map(\.id))
        Task {
            let center = UNUserNotificationCenter.current()
            let allowed = await center.notificationSettings().authorizationStatus
            guard allowed == .authorized || allowed == .provisional else {
                posted.subtract(fresh.map(\.id))
                return
            }
            var delivered: [String] = []
            for note in fresh {
                let content = UNMutableNotificationContent()
                content.title = note.displayTitle
                content.body = note.body ?? ""
                content.sound = .default
                content.userInfo = ["id": note.id]
                if note.waiting { content.categoryIdentifier = Self.acknowledgeCategory }
                if note.urgent == true { content.interruptionLevel = .timeSensitive }
                do {
                    try await center.add(UNNotificationRequest(identifier: note.id, content: content, trigger: nil))
                    delivered.append(note.id)
                } catch {
                    posted.remove(note.id)
                }
            }
            guard !delivered.isEmpty else { return }
            let ids = delivered
            await cli.background { _ = $0.notificationsDelivered(ids) }
        }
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
