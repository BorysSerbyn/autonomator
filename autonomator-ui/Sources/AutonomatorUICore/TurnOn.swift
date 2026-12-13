import Combine
import Foundation

public protocol Reviewable: Actionable, Decodable, Sendable {
    var name: String { get }
    var trusted: Bool { get }
    var rows: [DependencyRow] { get }
}

extension Reviewable {
    public func needsReview(_ turnOn: Action) -> Bool {
        turnOn.review == true || !trusted || !rows.trustedToo.isEmpty
    }
}

extension HookView: Reviewable {
    public var rows: [DependencyRow] { dependencies }
}

extension StreamView: Reviewable {
    public var rows: [DependencyRow] { dependencies ?? [] }
}

extension Components.Schemas.SignInView {
    public var signInAction: Action? { actions?.first { $0.name == .sign_hyphen_in } }
}

@MainActor
public final class SignIns: ObservableObject {
    let cli: CLI
    @Published public private(set) var signingIn: String?
    @Published public private(set) var error: String?
    public var signedIn: () async -> Void = {}

    public init(cli: CLI) { self.cli = cli }

    public func signIn(_ view: Components.Schemas.SignInView) async {
        let action = view.signInAction
        signingIn = view.name
        let failure = await cli.background { $0.signIn(action) }
        signingIn = nil
        error = failure?.message
        await signedIn()
    }
}

@MainActor
public final class TurnOn<Row: Reviewable>: ObservableObject {
    public let name: String
    let cli: CLI
    let read: @Sendable (CLI) -> Result<Row, CLI.Failure>
    @Published public var showing = false
    @Published public private(set) var review: Row?
    @Published public private(set) var loadError: String?
    public let pending: PendingAction
    public var working: Bool { pending.isPending("turn-on") }
    @Published public private(set) var error: String?
    public let signIns: SignIns
    public var afterSignIn: () -> Void = {}
    public var view: () -> Row? = { nil }
    public var turnedOn: () -> Void = {}
    public var reviewElsewhere: (() -> Void)?
    private var pendingChanges: AnyCancellable?
    private var signInChanges: AnyCancellable?
    public let granter: PermissionGranter
    public var pollEvery: Duration? = .seconds(2)

    public init(
        name: String, cli: CLI, pending: PendingAction = PendingAction(),
        read: @escaping @Sendable (CLI) -> Result<Row, CLI.Failure>
    ) {
        self.name = name
        self.cli = cli
        self.read = read
        self.pending = pending
        granter = PermissionGranter(cli: cli)
        signIns = SignIns(cli: cli)
        granter.asked = { [weak self] in Task { await self?.load() } }
        pendingChanges = pending.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        signInChanges = signIns.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        signIns.signedIn = { [weak self] in await self?.signedIn() }
    }

    public var action: Action? { (review ?? view())?.action("turn-on") }

    public var confirmTitle: String { action.map { $0.confirm?.title ?? $0.label } ?? "" }

    public func start() {
        guard let view = view(), let turnOn = view.action("turn-on") else { return }
        guard !view.needsReview(turnOn) else { return open() }
        guard !working else { return }
        Task {
            await confirm()
            if error != nil, reviewElsewhere == nil { show() }
        }
    }

    public func open() {
        error = nil
        guard let reviewElsewhere else { return show() }
        reviewElsewhere()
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

    public var waitingForPermission: Bool { !(review?.rows ?? []).blocking.isEmpty }

    public func load() async {
        loadError = nil
        let (view, read) = (view(), read)
        let result = await cli.background { cli in
            (view.map { .success($0) } ?? read(cli)).flatMap { cli.take(Row.self, $0.action("review")) }
        }
        switch result {
        case .success(let review):
            self.review = review
            granter.saw(review.rows.permissions)
        case .failure(let failure): loadError = failure.message
        }
    }

    public func confirm() async {
        error = nil
        let turnOn = action
        let on: @MainActor () -> Bool = { [weak self] in self?.view()?.can("turn-on") != true }
        error = await pending.run("turn-on", label: "Turning On…", until: on) { [cli] in
            await cli.background { $0.take(turnOn)?.message }
        }
        if error == nil {
            showing = false
            turnedOn()
        }
    }

    private func signedIn() async {
        afterSignIn()
        if review != nil { await load() }
    }
}
