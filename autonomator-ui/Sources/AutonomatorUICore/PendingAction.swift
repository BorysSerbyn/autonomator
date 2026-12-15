import Combine
import Foundation

@MainActor
public final class PendingAction: ObservableObject {
    public struct Pending: Equatable, Sendable {
        public let action: String
        public let label: String
    }

    @Published public private(set) var pending: Pending?

    public init() {}

    public func isPending(_ action: String) -> Bool { pending?.action == action }

    public var busy: Bool { pending != nil }

    @discardableResult
    public func run(
        _ action: String, label: String, then reload: () async -> Void = {},
        _ work: @escaping @Sendable () async -> String?
    ) async -> String? {
        pending = Pending(action: action, label: label)
        defer { pending = nil }
        let failure = await work()
        if failure == nil { await reload() }
        return failure
    }
}

extension Result where Failure == CLI.Failure {
    public var failureMessage: String? {
        if case .failure(let failure) = self { return failure.message }
        return nil
    }
}
