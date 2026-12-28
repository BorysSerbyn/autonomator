import Foundation

@MainActor
public final class Delivery {
    private let cli: CLI
    private let allowed: @MainActor () async -> Bool
    private let post: @MainActor (CoreNotification) async -> Bool
    private var pending: [CoreNotification] = []
    private var unshown: Set<String> = []
    private var delivering: Task<Void, Never>?

    public init(
        cli: CLI, allowed: @escaping @MainActor () async -> Bool, post: @escaping @MainActor (CoreNotification) async -> Bool
    ) {
        self.cli = cli
        self.allowed = allowed
        self.post = post
    }

    public func deliver(_ pending: [CoreNotification]) async {
        await inTurn { [self] in
            self.pending = pending
            await deliver { !self.unshown.contains($0) }
        }
    }

    public func tryAgain() async {
        await inTurn { [self] in
            let again = unshown
            unshown = []
            await deliver { again.contains($0) }
        }
    }

    private func inTurn(_ work: @escaping @MainActor () async -> Void) async {
        let before = delivering
        let mine = Task {
            await before?.value
            await work()
        }
        delivering = mine
        await mine.value
    }

    private func deliver(_ wanted: (String) -> Bool) async {
        let notes = pending.filter { wanted($0.id) }
        let ids = notes.map(\.id)
        guard !ids.isEmpty else { return }
        guard await allowed(), case .success(let mine) = await cli.background({ $0.notificationsDelivered(ids) }) else {
            unshown.formUnion(ids)
            return
        }
        var failed: [String] = []
        for note in notes where mine.delivered.contains(note.id) {
            if !(await post(note)) { failed.append(note.id) }
        }
        guard !failed.isEmpty else { return }
        unshown.formUnion(failed)
        let back = failed
        if case .failure(let failure) = await cli.background({ $0.notificationsDelivered(back, undo: true) }) {
            NSLog("%d notifications weren't shown, and won't be: %@", back.count, failure.message)
        }
    }
}
