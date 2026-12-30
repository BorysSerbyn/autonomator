import AutonomatorUICore
import SwiftUI

@MainActor
final class RemotesModel: ObservableObject {
    @Published var list: RemotesView?
    @Published var unlisted: String?
    @Published var error: String?
    @Published var checking = false
    @Published var adding: AddRemote?
    let cli: CLI
    private var following: Following?

    init(cli: CLI) { self.cli = cli }

    var remotes: [Remote] { list?.remotes ?? [] }

    func follow(from reveal: Reveal) {
        guard following == nil else { return }
        let heard = reveal.need()
        following = Following.started(cli: cli, arguments: ["remotes", "list"]) {
            [weak self] (pushed: Result<RemotesView, CLI.Failure>) in
            self?.listed(pushed)
            heard()
        }
    }

    private func listed(_ pushed: Result<RemotesView, CLI.Failure>) {
        switch pushed {
        case .success(let list): (self.list, unlisted) = (list, nil)
        case .failure(let failure): (list, unlisted) = (nil, failure.message)
        }
    }

    func left() {
        following?.stop()
        following = nil
    }

    deinit { following?.stop() }

    func add() { adding = AddRemote(cli: cli) }

    func check() {
        checking = true
        Task {
            let checked = await cli.background { $0.remotesCheck() }
            checking = false
            error = checked.failureMessage
            if case .success = checked { listed(checked) }
        }
    }

    func remove(_ name: String) {
        Task { error = await cli.background { $0.remotesRemove(name)?.message } }
    }
}

struct RemotesCard: View {
    @ObservedObject var model: RemotesModel
    let open: Bool
    let toggle: () -> Void
    @State private var removing: String?

    var body: some View {
        SettingsCard {
            HStack(spacing: 8) {
                line
                if open {
                    Button(model.checking ? "Checking…" : "Check", action: model.check)
                        .disabled(model.checking || model.remotes.isEmpty)
                        .help("Connect to each remote now")
                }
                Button("Add…", action: model.add)
            }
            .padding(.trailing, SettingsMetrics.rowInset)
            if open { rows }
        }
        .sheet(item: $model.adding) { AddRemoteSheet(adding: $0) }
        .alert(
            "Remove \(removing ?? "")?",
            isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } })
        ) {
            Button("Remove", role: .destructive) { removing.map(model.remove) }
            Button("Cancel", role: .cancel) {}
        }
    }

    private var line: some View {
        let summary = model.unlisted ?? model.list?.summary
        let health = model.unlisted == nil ? model.list?.health?.rawValue : "error"
        return DisclosureRow(open: open, help: "the remotes", toggle: toggle) {
            Image(systemName: "network").foregroundStyle(.secondary).frame(width: 16)
            Text("Remotes").font(.headline).fixedSize()
            Spacer(minLength: 8)
            if let summary {
                HealthDot(health: health, size: 8)
                Text(summary).lineLimit(1).truncationMode(.tail).help(summary)
            }
            Text(model.list?.count ?? "").font(.subheadline).foregroundStyle(.tertiary).fixedSize()
        }
        .copyMenu(CopyItem(title: "Copy Problem", text: summary))
    }

    @ViewBuilder private var rows: some View {
        ForEach([model.unlisted, model.error].compactMap { $0 }, id: \.self) { message in
            RowError(message: message).padding(.horizontal, SettingsMetrics.rowInset).padding(.bottom, 10)
        }
        if model.list != nil, model.remotes.isEmpty {
            Divider().padding(.leading, SettingsMetrics.rowInset)
            Text("No remotes.")
                .foregroundStyle(.secondary)
                .padding(.horizontal, SettingsMetrics.rowInset)
                .padding(.vertical, 10)
        }
        ForEach(model.remotes, id: \.name) { remote in
            Divider().padding(.leading, SettingsMetrics.rowInset)
            row(remote)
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
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 10)
    }
}
