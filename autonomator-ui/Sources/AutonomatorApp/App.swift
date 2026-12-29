import AppKit
import AutonomatorUICore
import SwiftUI

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    private let cli = CLI.bundled
    private let drawnPages: [String: AppPage]
    private var indicator: Indicator!
    private var updates: Updates!
    private let notifier = Notifier()

    private var following: [Following] = []
    private var status: RunStatus?
    private var rows: [HookView]?
    private var refreshTimer: Timer?
    private var ticks = 0

    private var window: MainWindow?

    init(drawnPages: [String: AppPage]) {
        self.drawnPages = drawnPages
        super.init()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        if anotherCopyIsRunning() {
            NSApp.terminate(nil)
            return
        }
        updates = Updates(cli: cli)
        if let cli {
            window = MainWindow(
                cli: cli, updates: updates, drawnPages: drawnPages, changed: { [weak self] in self?.reload() })
        }
        updates.open = { [weak self] in self?.window?.show(.updates) }
        indicator = Indicator(
            updates: updates, quit: { [weak self] in self?.quit() },
            openSettings: { [weak self] in self?.window?.show(.settings) },
            openAutomations: { [weak self] in self?.window?.show(.automations) },
            openNotifications: { [weak self] in self?.window?.show(.notifications) },
            open: { [weak self] target in self?.window?.open(target) },
            pages: { [weak self] in self?.window?.listedPages ?? [] })
        notifier.setUp(cli: cli) { [weak self] click in self?.window?.open(click.target) }
        followStatus()
        updates.start()
        Task { await startDaemon() }
        window?.offerTemplateUpdates()
    }

    private func anotherCopyIsRunning() -> Bool {
        guard let id = Bundle.main.bundleIdentifier, let me = Bundle.main.executableURL?.resolvingSymlinksInPath()
        else {
            return false
        }
        let pid = ProcessInfo.processInfo.processIdentifier
        return NSRunningApplication.runningApplications(withBundleIdentifier: id).contains {
            $0.processIdentifier != pid && $0.executableURL?.resolvingSymlinksInPath() == me
        }
    }

    private func startDaemon() async {
        guard let cli else { return }
        if let failure = await Lifecycle.opened(cli) {
            NSLog("Couldn't start the daemon: %@", failure.message)
        }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        let clicked = reopenedByNotificationClick()
        Task {
            await startDaemon()
            if clicked { return }
            let setup = await cli?.background { $0.setup() }
            if case .success(let output) = setup {
                window?.open(output.open.opens)
            } else {
                window?.open(.show(.automations))
            }
        }
        return false
    }

    private func quit() {
        indicator.hide()
        Task {
            await Lifecycle.quit(
                cli, failed: { showAlert("Couldn't stop the daemon", $0.message) },
                terminate: { NSApp.terminate(nil) })
        }
    }

    private func reopenedByNotificationClick() -> Bool {
        guard let event = NSAppleEventManager.shared().currentAppleEvent,
            let pid = event.attributeDescriptor(forKeyword: AEKeyword(keySenderPIDAttr))?.int32Value, pid > 0
        else { return false }
        var path = [CChar](repeating: 0, count: 4096)
        guard proc_pidpath(pid, &path, UInt32(path.count)) > 0 else { return false }
        return URL(fileURLWithPath: String(cString: path)).lastPathComponent == "usernoted"
    }

    private func reload() {
        indicator.show(status, rows)
        window?.update(status, rows)
    }

    private func followStatus() {
        refreshTimer = Timer.scheduledTimer(withTimeInterval: 15, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.ticks += 1
                self.status = self.status ?? .missed
                self.indicator.show(self.status, self.rows)
                self.window?.update(self.status, self.rows)
                if self.ticks % 4 == 0 { self.notifier.tryAgain() }
            }
        }
        guard let cli else {
            indicator.show(nil, nil)
            return
        }
        let statusStream = Following.status(cli: cli, arguments: ["--detail", "all"]) { [weak self] status in
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    guard let self else { return }
                    self.status = status ?? .missed
                    self.reload()
                }
            }
        }
        let rowsStream = Following.list(cli: cli, arguments: ["automations", "list"]) { [weak self] (rows: Result<[HookView], CLI.Failure>) in
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    guard let self else { return }
                    self.rows = try? rows.get()
                    self.reload()
                }
            }
        }
        following = [statusStream, rowsStream]
        for stream in following { stream.start() }
        reload()
    }
}

@MainActor
func showAlert(_ title: String, _ text: String) {
    NSApp.activate()
    let alert = NSAlert()
    alert.messageText = title
    alert.informativeText = text
    alert.runModal()
}
