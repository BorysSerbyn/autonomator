import AppKit
import AutonomatorUICore
import SwiftUI

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    private let cli = CLI.bundled
    private var indicator: Indicator!
    private var updates: Updates!
    private let notifier = Notifier()

    private var statusStream: StatusStream?
    private var status: RunStatus?
    private var refreshTimer: Timer?
    private var ticks = 0

    private var window: MainWindow?

    func applicationDidFinishLaunching(_ notification: Notification) {
        if anotherCopyIsRunning() {
            NSApp.terminate(nil)
            return
        }
        updates = Updates(cli: cli)
        if let cli {
            window = MainWindow(cli: cli, updates: updates, changed: { [weak self] in self?.reload() })
        }
        updates.open = { [weak self] in self?.window?.show(.updates) }
        indicator = Indicator(
            updates: updates, quit: { [weak self] in self?.quit() },
            openSettings: { [weak self] in self?.window?.show(.settings) },
            openRoutines: { [weak self] in self?.window?.show(.routines) },
            openRoutine: { [weak self] name, run in self?.window?.show(.routine(name), run: run, review: run == nil) },
            openHooks: { [weak self] in self?.window?.show(.hooks) },
            openHook: { [weak self] name, run in self?.window?.show(.hook(name), run: run, review: run == nil) },
            openNotifications: { [weak self] in self?.window?.show(.notifications) },
            openWatcher: { [weak self] name in self?.window?.show(.watcher(name)) },
            openGaps: { [weak self] name, hook in self?.window?.show(hook ? .hook(name) : .routine(name), gaps: true) },
            openSetup: { [weak self] in self?.window?.show(.setup) })
        notifier.setUp(cli: cli) { [weak self] click in self?.show(click) }
        followStatus()
        updates.start()
        startScheduler()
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

    private func startScheduler() {
        guard let cli else { return }
        Task {
            if let failure = await Lifecycle.opened(cli) {
                NSLog("Couldn't start the scheduler: %@", failure.message)
            }
        }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        startScheduler()
        if reopenedByNotificationClick() { return false }
        switch Lifecycle.reopenWindow(for: status) {
        case .setup: window?.show(.setup)
        case .settings: window?.show(.settings)
        }
        return false
    }

    private func quit() {
        indicator.hide()
        Task {
            await Lifecycle.quit(
                cli, failed: { showAlert("Couldn't stop the scheduler", $0.message) },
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

    private func show(_ click: Components.Schemas.ClickOutput) {
        if click.action == .open_hyphen_url, let link = click.url, let url = URL(string: link) {
            NSWorkspace.shared.open(url)
        } else if click.action == .show_hyphen_run, let routine = click.routine {
            window?.show(
                click.hook == true ? .hook(routine) : .routine(routine), run: click.run, gaps: click.gaps == true)
        } else if click.action == .show_hyphen_watcher, let watcher = click.watcher {
            window?.show(.watcher(watcher))
        } else if click.action == .show_hyphen_updates {
            window?.show(.updates)
        } else if click.action == .show_hyphen_setup {
            window?.show(.setup)
        } else {
            window?.show(.routines)
        }
    }

    private func reload() {
        indicator.show(status)
        window?.update(status)
        notifier.deliver()
    }

    private func readRemoteRows() {
        guard let cli, status?.remotes?.isEmpty == false else {
            indicator.remote = ([], [])
            return
        }
        let revisions = status?.rowsRevisions
        Task {
            let (routines, hooks) = await cli.background {
                ((try? $0.routines().get()) ?? [], (try? $0.hooks().get()) ?? [])
            }
            guard revisions == status?.rowsRevisions else { return }
            indicator.remote = (routines.filter(\.isRemote), hooks.filter(\.isRemote))
        }
    }

    private func followStatus() {
        refreshTimer = Timer.scheduledTimer(withTimeInterval: 15, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.ticks += 1
                self.indicator.show(self.status)
                self.window?.update(self.status)
                if self.ticks % 4 == 0 { self.notifier.deliver() }
            }
        }
        guard let cli else {
            indicator.show(nil)
            return
        }
        let stream = StatusStream(cli: cli) { [weak self] status in
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    guard let self else { return }
                    let rowsChanged = status?.rowsRevisions != self.status?.rowsRevisions
                    self.status = status
                    if rowsChanged { self.readRemoteRows() }
                    self.reload()
                }
            }
        }
        statusStream = stream
        stream.start()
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
