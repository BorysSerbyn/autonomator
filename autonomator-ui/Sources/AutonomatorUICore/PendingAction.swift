import Combine
import Foundation

@MainActor
public final class PendingAction: ObservableObject {
    public struct Pending: Equatable, Sendable {
        public let action: String
        public let label: String
    }

    @Published public private(set) var pending: Pending?
    public var timeout: Duration = .seconds(30)
    private var until: (@MainActor () -> Bool)?
    private var token = 0

    public init() {}

    public func isPending(_ action: String) -> Bool { pending?.action == action }

    public var busy: Bool { pending != nil }

    @discardableResult
    public func run(
        _ action: String, label: String, until: (@MainActor () -> Bool)? = nil,
        _ work: @escaping @Sendable () async -> String?
    ) async -> String? {
        token += 1
        let mine = token
        pending = Pending(action: action, label: label)
        self.until = nil
        let failure = await work()
        guard mine == token else { return failure }
        if failure != nil || until == nil {
            end()
            return failure
        }
        self.until = until
        settle()
        if pending != nil {
            let timeout = timeout
            Task { [weak self] in
                try? await Task.sleep(for: timeout)
                guard let self, self.token == mine else { return }
                self.end()
            }
        }
        return nil
    }

    public func settle() {
        if let until, until() { end() }
    }

    private func end() {
        pending = nil
        until = nil
        token += 1
    }
}

extension Result where Failure == CLI.Failure {
    public var failureMessage: String? {
        if case .failure(let failure) = self { return failure.message }
        return nil
    }
}
