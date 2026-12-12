import Combine
import Foundation

public typealias PermissionView = Components.Schemas.PermissionView

extension CLI {
    public func requestPermission(_ permission: String) -> Result<Components.Schemas.PermissionRequest, Failure> {
        call(Components.Schemas.PermissionRequest.self, ["permissions", "request", permission])
    }
}

@MainActor
public final class PermissionGranter: ObservableObject {
    let cli: CLI
    @Published public private(set) var granting: String?
    @Published public private(set) var notes: [String: String] = [:]
    @Published public private(set) var errors: [String: String] = [:]
    public var openURL: (URL) -> Void = { _ in }
    public var asked: () -> Void = {}
    public var granted: (String) -> Void = { _ in }
    private var waiting: Set<String> = []
    private var watching = false

    public init(cli: CLI) {
        self.cli = cli
    }

    public func grant(_ permission: String) async {
        granting = permission
        errors[permission] = nil
        let result = await cli.background { $0.requestPermission(permission) }
        granting = nil
        switch result {
        case .success(let request):
            notes[permission] = request.instructions
            if request.blocks {
                waiting.insert(permission)
            } else {
                waiting.remove(permission)
                granted(permission)
            }
            if request.blocks, !request.asked, let address = request.settingsUrl, let url = URL(string: address) {
                openURL(url)
            }
        case .failure(let failure):
            errors[permission] = failure.message
        }
        asked()
    }

    public func saw(_ permissions: [PermissionView]) {
        for need in permissions where !need.blocks && waiting.contains(need.permission) {
            waiting.remove(need.permission)
            notes[need.permission] = nil
            granted(need.permission)
        }
    }

    public func watch(
        every: Duration, while blocked: @escaping @MainActor () -> Bool,
        read: @escaping @MainActor () async -> Void
    ) {
        guard !watching else { return }
        watching = true
        Task { [weak self] in
            while blocked() {
                try? await Task.sleep(for: every)
                guard blocked() else { break }
                await read()
            }
            self?.watching = false
        }
    }
}
