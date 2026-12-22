import AppKit

setvbuf(stdout, nil, _IONBF, 0)

@MainActor final class Probe: NSObject {
    static var fired: [String] = []
    @objc func parent() { Self.fired.append("parent") }
    @objc func child() { Self.fired.append("child") }
    @objc func plain() { Self.fired.append("plain") }
}

func windows() -> [CGRect] {
    let all = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]] ?? []
    return all.filter { ($0[kCGWindowOwnerPID as String] as? Int32) == getpid() }
        .compactMap { ($0[kCGWindowBounds as String] as? NSDictionary).flatMap { CGRect(dictionaryRepresentation: $0) } }
        .filter { $0.width > 50 && $0.height > 30 }
}

func mouse(_ type: CGEventType, _ p: CGPoint) {
    CGEvent(mouseEventSource: nil, mouseType: type, mouseCursorPosition: p, mouseButton: .left)?.post(tap: .cghidEventTap)
}

@MainActor func trial(_ name: String, row: Int, hover: TimeInterval, click: Bool, order: String) {
    Probe.fired = []
    let probe = Probe()
    let menu = NSMenu()
    menu.autoenablesItems = true
    menu.minimumWidth = 240
    let sub = NSMenu()
    let child = NSMenuItem(title: "ZZFirst", action: #selector(Probe.child), keyEquivalent: "")
    child.target = probe
    sub.addItem(child)
    let parent = NSMenuItem(title: "ZZParent", action: nil, keyEquivalent: "")
    if order == "action-then-submenu" {
        parent.action = #selector(Probe.parent)
        parent.target = probe
        parent.submenu = sub
    } else if order == "submenu-then-action" {
        parent.submenu = sub
        parent.action = #selector(Probe.parent)
        parent.target = probe
    } else {
        parent.submenu = sub
    }
    let plain = NSMenuItem(title: "ZZPlain", action: #selector(Probe.plain), keyEquivalent: "")
    plain.target = probe
    menu.addItem(parent)
    menu.addItem(plain)
    print("== \(name) [\(order)] action=\(parent.action.map(NSStringFromSelector) ?? "nil") enabled=\(parent.isEnabled)")
    let started = Date()
    Thread.detachNewThread {
        Thread.sleep(forTimeInterval: 1.0)
        guard let frame = windows().first(where: { $0.width == 240 }) else {
            print("   no menu window")
            DispatchQueue.main.async { menu.cancelTrackingWithoutAnimation() }
            return
        }
        let h = (frame.height - 10) / 2
        let p = CGPoint(x: frame.minX + 60, y: frame.minY + 5 + h * (CGFloat(row) + 0.5))
        print("   menu \(frame) pointer \(p)")
        mouse(.mouseMoved, CGPoint(x: p.x - 5, y: p.y)); Thread.sleep(forTimeInterval: 0.05)
        mouse(.mouseMoved, p); Thread.sleep(forTimeInterval: hover)
        print("   windows before the click: \(windows().count)")
        if click { mouse(.leftMouseDown, p); Thread.sleep(forTimeInterval: 0.06); mouse(.leftMouseUp, p) }
        Thread.sleep(forTimeInterval: 1.0)
        print("   windows after: \(windows().count)")
        let shot = Process()
        shot.executableURL = URL(fileURLWithPath: "/usr/sbin/screencapture")
        shot.arguments = ["-x", "shots/\(name).png"]
        try? shot.run(); shot.waitUntilExit()
        RunLoop.main.perform(inModes: [.common, .eventTracking]) { MainActor.assumeIsolated { menu.cancelTrackingWithoutAnimation() } }
        CFRunLoopWakeUp(CFRunLoopGetMain())
    }
    let screen = NSScreen.main!.frame
    _ = menu.popUp(positioning: nil, at: NSPoint(x: 300, y: screen.height - 300), in: nil)
    RunLoop.main.run(until: Date().addingTimeInterval(0.5))
    print("   fired=\(Probe.fired) tracked for \(String(format: "%.1f", Date().timeIntervalSince(started)))s")
}

let app = NSApplication.shared
app.setActivationPolicy(.accessory)
app.finishLaunching()
print("macOS \(ProcessInfo.processInfo.operatingSystemVersionString), trusted for events: \(AXIsProcessTrusted()), screens: \(NSScreen.screens.count)")
MainActor.assumeIsolated {
    trial("plain", row: 1, hover: 0.1, click: true, order: "submenu-then-action")
    trial("parent-hover-only", row: 0, hover: 1.0, click: false, order: "submenu-then-action")
    trial("parent-quick", row: 0, hover: 0.05, click: true, order: "submenu-then-action")
    trial("parent-after-open", row: 0, hover: 1.0, click: true, order: "submenu-then-action")
    trial("parent-other-order", row: 0, hover: 1.0, click: true, order: "action-then-submenu")
    trial("parent-no-action", row: 0, hover: 1.0, click: true, order: "submenu-only")
}
