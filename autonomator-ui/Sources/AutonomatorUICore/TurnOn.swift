import Combine
import Foundation

/// Turning something on (an LLM routine, a program, a hook): one review,
/// read from `trust --check`, and one confirm, `trust --yes --resume` (a
/// hook's also trusts its watcher). Sign-ins the review says are still
/// needed are done from it. Every failure is kept where it happened, for
/// the review to show: nothing fails silently.
@MainActor
public final class TurnOn: ObservableObject {
    public enum Kind: Sendable { case routine, hook }

    public let name: String
    public let kind: Kind
    let cli: CLI
    /// Whether the review shows (a sheet, or setup's step).
    @Published public var showing = false
    @Published public private(set) var review: Components.Schemas.TrustOutput?
    /// Why the review couldn't be read.
    @Published public private(set) var loadError: String?
    /// The confirm is a pending action ("turn-on") of the window's, until
    /// the window reads it as on (`needed` no longer holds); why it failed.
    public let pending: PendingAction
    public var working: Bool { pending.isPending("turn-on") }
    @Published public private(set) var error: String?
    /// The sign-in waiting for me in the browser (its name), and why the
    /// last one failed.
    @Published public private(set) var signingIn: String?
    @Published public private(set) var signInError: String?
    /// Called once it's on (the window reads everything again).
    public var turnedOn: () -> Void = {}
    /// Whether it still needs turning on, as the window last read it.
    public var needed: () -> Bool = { false }
    private var pendingChanges: AnyCancellable?
    /// Grant… for the permissions the review says are missing.
    public let granter: PermissionGranter
    /// How often the review is read again while it shows a permission
    /// that isn't allowed yet, so the row turns allowed by itself (nil:
    /// never; then only a status change reads it again).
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

    /// Whether it has nothing to trust (paused on purpose): Turn On turns
    /// it on at once.
    public var trusted: () -> Bool = { false }

    /// Turn On for one with nothing to trust, Turn On… for one to review.
    public static func title(trusted: Bool) -> String { trusted ? "Turn On" : "Turn On…" }

    /// Turn On: one with nothing to trust turns on at once (the review
    /// shows only to say why it couldn't); any other, the review.
    public func start() {
        guard trusted() else { return startReview() }
        guard !working else { return }
        Task {
            await confirm()
            if error != nil { show() }
        }
    }

    /// The review, read afresh, when there's something to trust: opened on
    /// it (from the menu, a reason), one with nothing to trust isn't turned
    /// on by itself.
    public func startReview() {
        guard !trusted() else { return }
        error = nil
        show()
    }

    /// The review shows, read afresh, and read again while it waits for a
    /// permission.
    private func show() {
        showing = true
        Task {
            await load()
            await poll()
        }
    }

    /// Run status changed (the scheduler recorded a permission, say): an
    /// open review is read again.
    public func statusChanged() async {
        if showing { await load() }
    }

    /// Whether the review shows a permission that isn't allowed yet.
    public var waitingForPermission: Bool { !(review?.permissions ?? []).blocking.isEmpty }

    private func poll() async {
        guard let every = pollEvery else { return }
        while showing, waitingForPermission {
            try? await Task.sleep(for: every)
            guard showing else { return }
            await load()
        }
    }

    /// Reads the review (`routines trust --check`, `hooks trust --check`).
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

    /// The one confirm: trusts what the review showed and turns it on,
    /// "Turning On…" until the window reads it as on. The review closes once
    /// it's on; why it couldn't stays in it.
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

    /// Signs in where the review says one is still needed (`auth login
    /// <name> --browser --kind <kind>`, waiting while I do), then reads the review again.
    public func signIn(_ signInName: String, kind: String? = nil) async {
        signingIn = signInName
        let failure = await cli.background { $0.signIn(signInName, kind: kind) }
        signingIn = nil
        signInError = failure?.message
        await load()
    }
}

/// Turn On on a list's row with nothing to trust: on at once, in place
/// (`trust --yes --resume`), and why it couldn't, for the list to say.
@MainActor
public final class ListTurnOn: ObservableObject {
    /// The one turning on, until the list is read again after the core
    /// answered (turned).
    @Published public private(set) var working: String?
    private var turned = false
    @Published public private(set) var error: String?
    let kind: TurnOn.Kind
    let cli: CLI
    /// Called once it's done (the list reads everything again).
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

    /// The list was read: one turned on shows as it is now.
    public func loaded() {
        guard turned else { return }
        working = nil
        turned = false
    }
}
