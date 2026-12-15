import Foundation

public enum Lifecycle {
    public enum Window: Equatable, Sendable { case setup, settings }

    public static func reopenWindow(for status: RunStatus?) -> Window {
        status?.setupLeft?.isEmpty == false ? .setup : .settings
    }

    public static func opened(_ cli: CLI) async -> CLI.Failure? {
        if case .failure(let failure) = await cli.background({ $0.loginItemsStart() }) { return failure }
        return nil
    }

    @MainActor
    public static func quit(
        _ cli: CLI?, failed: @MainActor (CLI.Failure) -> Void, terminate: @MainActor () -> Void
    ) async {
        if let cli, case .failure(let failure) = await cli.background({ $0.loginItemsStop() }) {
            failed(failure)
        }
        terminate()
    }
}
