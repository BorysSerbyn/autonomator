import AutonomatorUICore
import SwiftUI

@MainActor
final class RemotesModel: ObservableObject {
    @Published var remotes: [Remote] = []
    @Published var unlisted: String?
    @Published var error: String?
    @Published var added: RemoteAdded?
    @Published var working = false
    @Published var name = ""
    @Published var destination = ""
    @Published var command = ""
    let cli: CLI
    private var following: Following?

    init(cli: CLI) { self.cli = cli }

    func follow(from reveal: Reveal) {
        guard following == nil else { return }
        let heard = reveal.need()
        following = Following.started(cli: cli, arguments: ["remotes", "list"]) {
            [weak self] (pushed: Result<[Remote], CLI.Failure>) in
            self?.listed(pushed)
            heard()
        }
    }

    private func listed(_ pushed: Result<[Remote], CLI.Failure>) {
        switch pushed {
        case .success(let list): (remotes, unlisted) = (list, nil)
        case .failure(let failure): (remotes, unlisted) = ([], failure.message)
        }
    }

    func left() {
        following?.stop()
        following = nil
    }

    deinit { following?.stop() }

    func check() {
        Task {
            guard let check = await perform({ $0.remotesCheck() }) else { return }
            (remotes, unlisted) = (check.remotes, nil)
        }
    }

    func add() {
        let (name, destination, command) = (trimmed(name), trimmed(destination), trimmed(command))
        let given = command.isEmpty ? nil : command
        Task {
            guard let added = await perform({ $0.remotesAdd(name, destination: destination, command: given) })
            else { return }
            self.added = added
            self.name = ""
            self.destination = ""
            self.command = ""
        }
    }

    func remove(_ name: String) {
        Task {
            _ = await perform { cli -> Result<Void, CLI.Failure> in
                cli.remotesRemove(name).map { .failure($0) } ?? .success(())
            }
        }
    }

    private func trimmed(_ text: String) -> String { text.trimmingCharacters(in: .whitespaces) }

    private func perform<T: Sendable>(_ work: @escaping @Sendable (CLI) -> Result<T, CLI.Failure>) async -> T? {
        working = true
        defer { working = false }
        switch await cli.background(work) {
        case .success(let value):
            error = nil
            return value
        case .failure(let failure):
            error = failure.message
            return nil
        }
    }
}

struct RemotesCard: View {
    @ObservedObject var model: RemotesModel
    @State private var removing: String?

    var body: some View {
        SettingsCard {
            CardTitle(title: "Remotes", systemImage: "network") {
                Button("Check", action: model.check)
                    .disabled(model.working || model.remotes.isEmpty)
                    .help("Connect to each remote now")
            }
            ForEach(model.remotes, id: \.name) { remote in
                Divider().padding(.leading, SettingsMetrics.rowInset)
                row(remote)
            }
            if let unlisted = model.unlisted {
                RowError(message: unlisted).padding(.horizontal, SettingsMetrics.rowInset)
            }
            Divider().padding(.leading, SettingsMetrics.rowInset)
            addForm
        }
        .alert(
            "Remove \(removing ?? "")?",
            isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } })
        ) {
            Button("Remove", role: .destructive) { removing.map(model.remove) }
            Button("Cancel", role: .cancel) {}
        }
    }

    private func row(_ remote: Remote) -> some View {
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text(remote.name).font(.body.weight(.semibold))
                Text(remote.destination ?? "").font(.subheadline).foregroundStyle(.secondary)
                if let state = remote.stateText { Text(state).font(.subheadline).foregroundStyle(.secondary) }
                ProblemLines(problems: remote.problems ?? [])
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button("Remove…") { removing = remote.name }
                .disabled(model.working)
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 10)
    }

    private var addForm: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                TextField("Name", text: $model.name).frame(width: 120)
                TextField("user@host", text: $model.destination)
                TextField("Command (optional)", text: $model.command)
                Button("Add", action: model.add)
                    .disabled(model.working || model.name.isEmpty || model.destination.isEmpty)
            }
            .textFieldStyle(.roundedBorder)
            if model.working { ProgressView().controlSize(.small) }
            if let error = model.error { RowError(message: error) }
            if let added = model.added {
                Text("On the remote, put this before your key's line in ~/.ssh/authorized_keys:")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                Text(added.authorizedKeys)
                    .font(.callout.monospaced())
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .withCopyButton(added.authorizedKeys)
            }
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 12)
    }
}
