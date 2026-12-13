import AutonomatorUICore
import Combine
import SwiftUI

@MainActor
final class StreamModel: ObservableObject {
    let name: String
    let cli: CLI
    @Published var detail: StreamView?
    @Published var loadError: String?
    @Published var status: RunStatus?
    @Published var signingIn = false
    @Published var signInError: String?
    @Published var actionError: String?
    let pending = PendingAction()
    let turnOn: TurnOn<StreamView>
    private var pendingChanges: AnyCancellable?
    var working: Bool { pending.busy }
    var onDeleted: () -> Void = {}

    init(name: String, cli: CLI, status: RunStatus?) {
        self.name = name
        self.cli = cli
        self.status = status
        turnOn = TurnOn(name: name, cli: cli, pending: pending) { $0.stream(name) }
        turnOn.view = { [weak self] in self?.detail }
        turnOn.turnedOn = { [weak self] in self?.load() }
        turnOn.afterSignIn = { [weak self] in self?.load() }
        turnOn.granter.openURL = { NSWorkspace.shared.open($0) }
        pendingChanges = pending.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
    }

    var granter: PermissionGranter { turnOn.granter }

    private var blocked: Bool { !(detail?.rows ?? []).blocking.isEmpty }

    func load() {
        Task { await read() }
    }

    private func read() async {
        switch await cli.background({ [name] in $0.stream(name) }) {
        case .success(let detail):
            defer { pending.settle() }
            granter.saw(detail.rows.permissions)
            self.detail = detail
            if blocked {
                granter.watch(
                    every: .seconds(3), while: { [weak self] in self?.blocked == true },
                    read: { [weak self] in await self?.read() })
            }
            loadError = nil
        case .failure(let failure):
            loadError = failure.message
        }
    }

    func update(_ status: RunStatus?) {
        let listening = { [name] (s: RunStatus?) in s?.routines.filter { $0.stream == name } }
        let changed = listening(self.status) != listening(status)
        self.status = status
        if changed {
            load()
            Task { await turnOn.statusChanged() }
        }
    }

    func signIn() {
        signingIn = true
        let signIn = detail?.action("sign-in")
        Task {
            let failure = await cli.background { $0.signIn(signIn) }
            signingIn = false
            signInError = failure?.message
            load()
            if turnOn.review != nil { await turnOn.load() }
        }
    }

    func setPaused(_ paused: Bool) {
        control(
            paused ? "pause" : "resume", paused ? "Pausing…" : "Resuming…",
            until: { [weak self] in self?.detail?.enabled != paused }, then: load)
    }

    func delete() {
        control("delete", "Deleting…", then: { self.onDeleted() })
    }

    private func control(
        _ action: String, _ label: String, until: (@MainActor () -> Bool)? = nil, then: @escaping () -> Void = {}
    ) {
        let (cli, taken) = (cli, detail?.action(action))
        Task {
            let failure = await pending.run(action, label: label, until: until) {
                await cli.background { $0.take(taken) }?.message
            }
            actionError = failure
            if failure == nil { then() }
        }
    }
}

struct StreamDetailView: View {
    @ObservedObject var model: StreamModel
    let openHook: (String) -> Void
    @State private var confirmingDelete = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                if let error = model.actionError { RowError(message: error) }
                if let error = model.loadError, model.detail == nil {
                    Banner(
                        title: "Couldn't read \(model.name)", message: error, systemImage: "xmark.octagon.fill",
                        tint: .red)
                }
                if let detail = model.detail {
                    if let problem = detail.problem, !problem.isEmpty {
                        Banner(
                            title: problem, message: detail.fix, systemImage: "xmark.octagon.fill", tint: .red)
                    }
                    PermissionsBanner(
                        name: model.name, permissions: detail.rows.permissions, wontRun: detail.wontRun,
                        granter: model.granter)
                    SettingsCard { state(detail) }
                    DependenciesCard(
                        rows: detail.rows, granter: model.granter, signIns: model.turnOn.signIns, openStream: { _ in })
                    SettingsCard { events(detail) }
                    SettingsCard { listening(detail) }
                    SettingsCard { access(detail) }
                    SettingsCard {
                        ProgramFile(
                            description: detail.description, path: detail.path ?? "", source: detail.source ?? "",
                            edit: detail.action("edit"))
                    }
                }
            }
            .padding(20)
            .frame(maxWidth: 760)
            .frame(maxWidth: .infinity)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .frame(minWidth: 560, idealWidth: 640, minHeight: 420, idealHeight: 680)
        .modifier(TurnOnPresenter(turnOn: model.turnOn, summary: model.detail?.description))
        .alert(deleteConfirm?.title ?? "", isPresented: $confirmingDelete) {
            Button("Delete", role: .destructive) { model.delete() }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(deleteConfirm?.text ?? "")
        }
    }

    private var deleteConfirm: Components.Schemas.Confirm? { model.detail?.action("delete")?.confirm }

    private var header: some View {
        HStack(alignment: .center, spacing: 12) {
            Image(systemName: "antenna.radiowaves.left.and.right")
                .font(.title2)
                .foregroundStyle(.secondary)
            VStack(alignment: .leading, spacing: 2) {
                Text(model.name).font(.title2.weight(.semibold))
                if let detail = model.detail {
                    HStack(spacing: 6) {
                        Text(detail.modeText ?? "").font(.subheadline).foregroundStyle(.secondary)
                        StreamState(stream: detail)
                    }
                }
            }
            Spacer(minLength: 12)
            Group {
                if let detail = model.detail {
                    StateToggle(
                        row: detail, pending: model.pending,
                        turnOnHelp:
                            "Trust it: turning on a hook that listens to it trusts it too; this trusts it alone",
                        pauseHelp: "Stop it: the hooks listening hear nothing until it's resumed",
                        resumeHelp: "Run it again", turnOn: model.turnOn.start, setPaused: model.setPaused
                    )
                }
                Menu {
                    Button(model.detail?.action("delete")?.label ?? "Delete…", role: .destructive) {
                        confirmingDelete = true
                    }
                    .offered(model.detail?.can("delete") == true, on: model.detail)
                } label: {
                    Image(systemName: "ellipsis.circle")
                }
                .menuStyle(.borderlessButton)
                .menuIndicator(.hidden)
                .fixedSize()
                .help("More")
            }
            .disabled(model.working || model.detail == nil)
        }
    }

    @ViewBuilder private func state(_ detail: StreamView) -> some View {
        CardTitle("How it runs", systemImage: "waveform.path.ecg")
        Divider().padding(.leading, SettingsMetrics.rowInset)
        InfoRow(label: "Mode") {
            Text(detail.modeText ?? "")
            if let timeout = detail.timeout {
                Text("A poll may take \(timeout) before it's stopped.").font(.subheadline).foregroundStyle(.secondary)
            }
        }
        if let polled = detail.lastPollAt {
            InfoRow(label: "Last poll") { Text(Formats.when(polled)) }
        }
        if let started = detail.startedAt {
            InfoRow(label: "Started") { Text(Formats.when(started)) }
        }
        InfoRow(label: "Last event") { when(detail.lastEventAt) }
        if let error = detail.error, !error.isEmpty {
            InfoRow(label: "Failing") {
                RowError(message: error)
                if let at = detail.errorAt {
                    Text("Since \(Formats.when(at))").font(.subheadline).foregroundStyle(.secondary)
                }
            }
        }
        Spacer().frame(height: 4)
    }

    @ViewBuilder private func when(_ date: Date?) -> some View {
        if let date {
            Text(Formats.when(date))
        } else {
            Text("Never").foregroundStyle(.secondary)
        }
    }

    @ViewBuilder private func events(_ detail: StreamView) -> some View {
        CardTitle("Events it prints", systemImage: "bolt.horizontal")
        Divider().padding(.leading, SettingsMetrics.rowInset)
        if let hint = detail.hint, !hint.isEmpty {
            Label(hint, systemImage: "lightbulb")
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(12)
        }
        ForEach(Array((detail.events ?? []).enumerated()), id: \.element._type) { index, event in
            if index > 0 { Divider().padding(.leading, SettingsMetrics.rowInset) }
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(event.label).font(.body.weight(.medium))
                    Text(event._type).font(.subheadline.monospaced()).foregroundStyle(.secondary)
                }
                Text(event.hooks.isEmpty ? "No hook acts on it" : "Heard by \(event.hooks.joined(separator: ", "))")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
        }
    }

    @ViewBuilder private func listening(_ detail: StreamView) -> some View {
        let names = (detail.dependents ?? []).map(\.name)
        CardTitle(title: "Hooks listening", systemImage: "bolt") {
            Text(names.count == 1 ? "1 hook" : "\(names.count) hooks")
                .font(.subheadline)
                .foregroundStyle(.tertiary)
        }
        Divider().padding(.leading, SettingsMetrics.rowInset)
        if names.isEmpty {
            Text("No hook listens to it, so it doesn't run.")
                .foregroundStyle(.secondary)
                .frame(maxWidth: .infinity)
                .padding(16)
        }
        ForEach(Array(names.enumerated()), id: \.element) { index, name in
            if index > 0 { Divider().padding(.leading, 38) }
            let entry = model.status?.routine(name)
            ListRow(help: "Show \(name)", open: { openHook(name) }) {
                HealthDot(health: entry?.health?.rawValue, running: entry?.running == true, size: 10)
                Text(name).font(.body.weight(.medium)).frame(maxWidth: .infinity, alignment: .leading)
                if let summary = entry?.summary {
                    Text(summary)
                        .font(.subheadline)
                        .foregroundStyle(entry?.health == .error ? Color.red : Color.secondary)
                        .lineLimit(1)
                }
            }
            .copyMenu(CopyItem(title: "Copy Status", text: entry?.summary))
        }
    }

    @ViewBuilder private func access(_ detail: StreamView) -> some View {
        CardTitle(title: "What it runs", systemImage: "lock.shield") {
            TrustTag(trusted: detail.trusted)
        }
        Divider().padding(.leading, SettingsMetrics.rowInset)
        if let program = detail.program {
            ProgramRows(
                program: program,
                signIn: !detail.can("sign-in")
                    ? nil
                    : SignInAction(working: model.signingIn, error: model.signInError) { [model] in model.signIn() },
                showsWrites: false)
        }
        ChangedRow(changes: detail.changes ?? [])
        if let untrusted = detail.untrusted, !untrusted.isEmpty {
            Text(untrusted)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .padding(.horizontal, SettingsMetrics.rowInset)
        }
        Spacer().frame(height: 4)
    }
}

struct ListRow<Content: View>: View {
    let help: String
    let open: () -> Void
    @ViewBuilder var content: Content
    @State private var hovering = false

    var body: some View {
        Button(action: open) {
            HStack(alignment: .center, spacing: 12) {
                content
                Image(systemName: "chevron.right")
                    .font(.system(size: 11, weight: .bold))
                    .foregroundStyle(.tertiary)
            }
            .padding(.horizontal, SettingsMetrics.rowInset)
            .padding(.vertical, 12)
            .background(hovering ? Color.primary.opacity(0.05) : .clear)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(help)
    }
}

struct StreamState: View {
    let stream: StreamView

    var body: some View {
        if let summary = stream.summary, !summary.isEmpty {
            Tag(
                text: summary,
                tint: [nil, "none"].contains(stream.health?.rawValue)
                    ? .secondary : Color(nsColor: RunStatus.Light(health: stream.health?.rawValue).colour))
        }
    }
}

struct StreamListRow: View {
    let stream: StreamView
    let open: () -> Void

    var body: some View {
        ListRow(help: "Show \(stream.name)", open: open) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(stream.name).font(.body.weight(.semibold))
                    StreamState(stream: stream)
                }
                Text(stream.modeText ?? "").font(.subheadline).foregroundStyle(.secondary)
                let listening = (stream.dependents ?? []).map(\.name)
                Text(listening.isEmpty ? "No hook listens" : "Heard by \(listening.joined(separator: ", "))")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                if let error = stream.error, !error.isEmpty {
                    Group {
                        if let at = stream.errorAt {
                            Text(verbatim: "\(error) (since \(Formats.when(at)))")
                        } else {
                            Text(verbatim: error)
                        }
                    }
                    .font(.subheadline)
                    .foregroundStyle(.red)
                    .lineLimit(2)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .copyMenu(CopyItem(title: "Copy Error", text: stream.error))
    }
}
