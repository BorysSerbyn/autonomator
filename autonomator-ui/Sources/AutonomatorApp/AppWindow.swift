import AppKit
import AutonomatorUICore
import SwiftUI

public enum AppWindow {
    @MainActor public static func main(_ pages: [String: AppPage] = [:]) {
        let app = NSApplication.shared
        let delegate = AppDelegate(drawnPages: pages)
        app.delegate = delegate
        app.setActivationPolicy(.accessory)
        withExtendedLifetime(delegate) { app.run() }
    }
}

public struct AppPage {
    let draw: @MainActor (Core) -> AnyView

    public init(@ViewBuilder _ draw: @escaping @MainActor (Core) -> some View) {
        self.draw = { AnyView(draw($0)) }
    }
}

public struct Core: Sendable {
    let cli: CLI

    public struct Failure: LocalizedError {
        public let errorDescription: String?
    }

    public func ask(_ arguments: String...) async throws -> Data {
        let output = await cli.background { $0.exec(arguments) }
        guard output.ok else { throw Failure(errorDescription: output.failure.message) }
        return output.stdout
    }

    public func follow(_ arguments: String...) -> AsyncStream<Result<Data, Failure>> {
        AsyncStream { lines in
            let following = Following(cli: cli, arguments: arguments) { line in
                guard let line else {
                    lines.yield(.failure(Failure(errorDescription: "couldn't start \(AppInfo.command)")))
                    return
                }
                let said = try? JSONDecoder().decode(Components.Schemas.ErrorOutput.self, from: line)
                lines.yield(said.map { .failure(Failure(errorDescription: $0.error)) } ?? .success(line))
            }
            lines.onTermination = { _ in following.stop() }
            following.start()
        }
    }
}

@MainActor
final class DrawnPage: Page {
    let reveal = Reveal()
    let view: AnyView

    init(_ id: String, of pages: [String: AppPage], cli: CLI) {
        if let page = pages[id] {
            view = page.draw(Core(cli: cli))
        } else {
            NSLog("nothing draws the page %@ in this window", id)
            view = AnyView(Text("This version of the window can't show this page.").foregroundStyle(.secondary))
        }
    }

    func load() async {}
}
