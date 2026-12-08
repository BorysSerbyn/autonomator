import AutonomatorUICore
import SwiftUI

@MainActor
final class RemotesModel: ObservableObject {
    @Published var remotes: [RemoteInfo] = []
    @Published var error: String?
    @Published var agentProblem: String?
    @Published var added: RemoteAdded?
    @Published var working = false
    @Published var name = ""
    @Published var destination = ""
    @Published var command = ""
    let cli: CLI

    init(cli: CLI) { self.cli = cli }

    func load() {
        Task { if let list = await perform({ $0.remotes() }) { remotes = list } }
    }

    func check() {
        Task {
            guard let check = await perform({ $0.checkRemotes() }) else { return }
            remotes = check.remotes
            agentProblem = check.agentProblem
        }
    }

    func add() {
        let (name, destination, command) = (trimmed(name), trimmed(destination), trimmed(command))
        Task {
            guard let added = await perform({ $0.addRemote(name, destination: destination, command: command) })
            else { return }
            self.added = added
            self.name = ""
            self.destination = ""
            self.command = ""
            load()
        }
    }

    func remove(_ name: String) {
        Task {
            let removed = await perform { cli -> Result<Void, CLI.Failure> in
                cli.removeRemote(name).map { .failure($0) } ?? .success(())
            }
            if removed != nil { load() }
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
    @StateObject private var model: RemotesModel
    @State private var removing: String?

    init(cli: CLI) { _model = StateObject(wrappedValue: RemotesModel(cli: cli)) }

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
            Divider().padding(.leading, SettingsMetrics.rowInset)
            addForm
        }
        .task { model.load() }
        .alert(
            "Remove \(removing ?? "")?",
            isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } })
        ) {
            Button("Remove", role: .destructive) { removing.map(model.remove) }
            Button("Cancel", role: .cancel) {}
        }
    }

    private func row(_ remote: RemoteInfo) -> some View {
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text(remote.name).font(.body.weight(.semibold))
                Text(remote.destination).font(.subheadline).foregroundStyle(.secondary)
                Text(stateText(remote)).font(.subheadline).foregroundStyle(.secondary)
                if let problem = remote.problem, !problem.isEmpty { RowError(message: problem) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button("Remove…") { removing = remote.name }
                .disabled(model.working)
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 10)
    }

    private func stateText(_ remote: RemoteInfo) -> String {
        [remote.state.rawValue, remote.version, remote.since.map { "since \(Formats.when($0))" }]
            .compactMap { $0 }
            .joined(separator: " · ")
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
            if let problem = model.agentProblem, !problem.isEmpty { RowError(message: problem) }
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
