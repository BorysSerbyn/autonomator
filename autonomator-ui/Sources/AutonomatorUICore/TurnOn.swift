import Combine
import Foundation

@MainActor
public final class TurnOn: ObservableObject {
    public let name: String
    let cli: CLI
    @Published public var showing = false
    @Published public private(set) var review: HookView?
    @Published public private(set) var loadError: String?
    public let pending: PendingAction
    public var working: Bool { pending.isPending("turn-on") }
    @Published public private(set) var error: String?
    @Published public private(set) var signingIn: String?
    @Published public private(set) var signInError: String?
    public var view: () -> HookView? = { nil }
    public var turnedOn: () -> Void = {}
    private var pendingChanges: AnyCancellable?
    public let granter: PermissionGranter
    public var pollEvery: Duration? = .seconds(2)

    public init(name: String, cli: CLI, pending: PendingAction = PendingAction(), app: String = AppInfo.name) {
        self.name = name
        self.cli = cli
        self.pending = pending
        granter = PermissionGranter(cli: cli, app: app)
        granter.asked = { [weak self] in Task { await self?.load() } }
        pendingChanges = pending.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
    }

    public static func title(trusted: Bool) -> String { trusted ? "Turn On" : "Turn On…" }

    private var trusted: Bool { view()?.trusted == true }

    public func start() {
        guard trusted else { return startReview() }
        guard !working else { return }
        Task {
            await confirm()
            if error != nil { show() }
        }
    }

    public func startReview() {
        guard !trusted else { return }
        error = nil
        show()
    }

    private func show() {
        showing = true
        Task {
            await load()
            watchPermissions()
        }
    }

    private func watchPermissions() {
        guard let every = pollEvery else { return }
        granter.watch(
            every: every, while: { [weak self] in self?.showing == true && self?.waitingForPermission == true },
            read: { [weak self] in await self?.load() })
    }

    public func statusChanged() async {
        if showing { await load() }
    }

    public var waitingForPermission: Bool { !(review?.permissions ?? []).blocking.isEmpty }

    public func load() async {
        loadError = nil
        let view = view()
        let result = await cli.background { [name] cli in
            (view.map { .success($0) } ?? cli.routine(name)).flatMap { cli.take(HookView.self, $0.action("review")) }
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
        let turnOn = (review ?? view())?.action("turn-on")
        let on: @MainActor () -> Bool = { [weak self] in self?.view()?.can("turn-on") != true }
        error = await pending.run("turn-on", label: "Turning On…", until: on) { [cli] in
            await cli.background { $0.take(HookView.self, turnOn).failureMessage }
        }
        if error == nil {
            showing = false
            turnedOn()
        }
    }

    public func signIn(_ signInName: String) async {
        signingIn = signInName
        let failure = await cli.background { $0.signIn(signInName) }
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
    let cli: CLI
    public var done: () -> Void = {}

    public init(cli: CLI) { self.cli = cli }

    public func start(_ row: HookView) async {
        guard working == nil else { return }
        working = row.name
        turned = false
        error = nil
        let turnOn = row.action("turn-on")
        let result = await cli.background { $0.take(HookView.self, turnOn) }
        turned = true
        if case .failure(let failure) = result {
            error = "Couldn't turn on \(row.name): \(failure.message)"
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
