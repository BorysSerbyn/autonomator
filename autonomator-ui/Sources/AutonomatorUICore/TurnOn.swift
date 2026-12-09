import Combine
import Foundation

@MainActor
public final class TurnOn: ObservableObject {
    public enum Kind: Sendable { case routine, hook }

    public let name: String
    public let kind: Kind
    let cli: CLI
    @Published public var showing = false
    @Published public private(set) var review: Components.Schemas.TrustOutput?
    @Published public private(set) var loadError: String?
    public let pending: PendingAction
    public var working: Bool { pending.isPending("turn-on") }
    @Published public private(set) var error: String?
    @Published public private(set) var signingIn: String?
    @Published public private(set) var signInError: String?
    public var turnedOn: () -> Void = {}
    public var needed: () -> Bool = { false }
    private var pendingChanges: AnyCancellable?
    public let granter: PermissionGranter
    public var pollEvery: Duration? = .seconds(2)

    public init(
        name: String, kind: Kind, cli: CLI, pending: PendingAction = PendingAction(), app: String = AppInfo.name
    ) {
        self.name = name
        self.kind = kind
        self.cli = cli
        self.pending = pending
        granter = PermissionGranter(cli: cli, app: app)
        granter.asked = { [weak self] in Task { await self?.load() } }
        pendingChanges = pending.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
    }

    public var trusted: () -> Bool = { false }

    public static func title(trusted: Bool) -> String { trusted ? "Turn On" : "Turn On…" }

    public func start() {
        guard trusted() else { return startReview() }
        guard !working else { return }
        Task {
            await confirm()
            if error != nil { show() }
        }
    }

    public func startReview() {
        guard !trusted() else { return }
        error = nil
        show()
    }

    private func show() {
        showing = true
        Task {
            await load()
            await poll()
        }
    }

    public func statusChanged() async {
        if showing { await load() }
    }

    public var waitingForPermission: Bool { !(review?.permissions ?? []).blocking.isEmpty }

    private func poll() async {
        guard let every = pollEvery else { return }
        while showing, waitingForPermission {
            try? await Task.sleep(for: every)
            guard showing else { return }
            await load()
        }
    }

    public func load() async {
        loadError = nil
        let result = await cli.background { [name, kind] cli in
            kind == .hook ? cli.hookTrustCheck(name) : cli.trustCheck(name)
        }
        switch result {
        case .success(let review):
            self.review = review
            granter.saw(review.permissions ?? [])
        case .failure(let failure): loadError = failure.message
        }
    }

    public func confirm() async {
        error = nil
        let (cli, name, kind) = (cli, name, kind)
        let on: @MainActor () -> Bool = { [weak self] in !(self?.needed() ?? false) }
        error = await pending.run("turn-on", label: "Turning On…", until: on) {
            await cli.background { cli in
                (kind == .hook ? cli.trustHook(name, turnOn: true) : cli.turnOn(name)).map { _ in () }
            }.failureMessage
        }
        if error == nil {
            showing = false
            turnedOn()
        }
    }

    public func signIn(_ signInName: String, kind: String? = nil) async {
        signingIn = signInName
        let failure = await cli.background { $0.signIn(signInName, kind: kind) }
        signingIn = nil
        signInError = failure?.message
        await load()
    }
}

@MainActor
public final class ListTurnOn: ObservableObject {
    @Published public private(set) var working: String?
    private var turned = false
    @Published public private(set) var error: String?
    let kind: TurnOn.Kind
    let cli: CLI
    public var done: () -> Void = {}

    public init(kind: TurnOn.Kind, cli: CLI) {
        self.kind = kind
        self.cli = cli
    }

    public func start(_ name: String) async {
        guard working == nil else { return }
        working = name
        turned = false
        error = nil
        let result = await cli.background { [kind] cli in
            kind == .hook ? cli.trustHook(name, turnOn: true) : cli.turnOn(name)
        }
        turned = true
        if case .failure(let failure) = result {
            error = "Couldn't turn on \(name): \(failure.message)"
            loaded()
        }
        done()
    }

    public func loaded() {
        guard turned else { return }
        working = nil
        turned = false
    }
}
