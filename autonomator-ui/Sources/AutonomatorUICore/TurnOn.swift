import Combine
import Foundation

public protocol Reviewable: Actionable, Decodable, Sendable {
    var name: String { get }
    var rows: [DependencyRow] { get }
}

extension HookView: Reviewable {
    public var rows: [DependencyRow] { dependencies }
}

extension StreamView: Reviewable {
    public var rows: [DependencyRow] { dependencies ?? [] }
}

extension PageReview: Reviewable {
    public var name: String { title }
    public var remote: String? { nil }
    public var rows: [DependencyRow] { dependencies }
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
    let verb: String
    let read: @Sendable (CLI) -> Result<Row, CLI.Failure>
    @Published public var showing = false
    @Published public private(set) var review: Row?
    @Published public private(set) var loadError: String?
    public let pending: PendingAction
    public var working: Bool { pending.isPending(verb) || pending.isPending("turn-on-all") }
    @Published public private(set) var error: String?
    public let signIns: SignIns
    public var afterSignIn: () -> Void = {}
    public var view: () -> Row? = { nil }
    public var turnedOn: () async -> Void = {}
    public var reviewElsewhere: (() -> Void)?
    private var pendingChanges: AnyCancellable?
    private var signInChanges: AnyCancellable?
    public let granter: PermissionGranter

    public init(
        name: String, cli: CLI, pending: PendingAction = PendingAction(), verb: String = "turn-on",
        read: @escaping @Sendable (CLI) -> Result<Row, CLI.Failure>
    ) {
        self.name = name
        self.cli = cli
        self.verb = verb
        self.read = read
        self.pending = pending
        granter = PermissionGranter(cli: cli)
        signIns = SignIns(cli: cli)
        granter.asked = { [weak self] in Task { await self?.load() } }
        pendingChanges = pending.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        signInChanges = signIns.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        signIns.signedIn = { [weak self] in await self?.signedIn() }
    }

    private var installs: Bool { verb == "install" }

    public var title: String { installs ? "Install \(name)" : "Turn on \(name)" }

    public var action: Action? { (review ?? view())?.action(verb) }

    public var allBelow: Action? { (review ?? view())?.action("turn-on-all") }

    public func confirmTitle(_ action: Action?) -> String {
        action.map { $0.confirm?.title ?? $0.label } ?? (installs ? "Install" : "")
    }

    public func start() {
        guard let view = view(), let turnOn = view.action(verb) else { return }
        guard turnOn.review != true else { return open() }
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
        if installs { review = nil }
        showing = true
        Task { await load() }
    }

    public func statusChanged() async {
        if showing { await load() }
    }

    public func load() async {
        loadError = nil
        let (view, read, readsReview) = (view(), read, installs)
        let result = await cli.background { cli in
            if readsReview { return read(cli) }
            return (view.map { .success($0) } ?? read(cli)).flatMap { cli.take(Row.self, $0.action("review")) }
        }
        switch result {
        case .success(let review):
            self.review = review
            granter.saw(review.rows.permissions)
        case .failure(let failure): loadError = failure.message
        }
    }

    public func confirm(allBelowToo: Bool = false) async {
        error = nil
        let turnOn = allBelowToo ? allBelow : action
        let label = installs ? "Installing…" : "Turning On…"
        error = await pending.run(allBelowToo ? "turn-on-all" : verb, label: label, then: turnedOn) { [cli] in
            await cli.background { $0.take(turnOn)?.message }
        }
        if error == nil {
            showing = false
        } else if installs {
            review = nil
            await load()
        }
    }

    private func signedIn() async {
        afterSignIn()
        if review != nil { await load() }
    }
}
