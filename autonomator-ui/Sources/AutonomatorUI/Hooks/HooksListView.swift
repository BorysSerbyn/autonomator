import AutonomatorUICore
import Combine
import SwiftUI

@MainActor
final class HooksModel: ObservableObject {
    @Published var hooks: [HookInfo] = []
    @Published var streams: [StreamInfo] = []
    @Published var status: RunStatus?
    @Published var loadError: String?
    @Published var streamsError: String?
    @Published var loaded = false
    let cli: CLI
    let turning: ListTurnOn
    private var turningChanges: AnyCancellable?
    private var generation = 0

    init(cli: CLI, status: RunStatus?) {
        self.cli = cli
        self.status = status
        turning = ListTurnOn(kind: .hook, cli: cli)
        turning.done = { [weak self] in self?.load() }
        turningChanges = turning.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
    }

    func load() {
        generation += 1
        let mine = generation
        Task {
            async let hooks = cli.background { $0.hooks() }
            async let streams = cli.background { $0.streams() }
            let (h, w) = await (hooks, streams)
            guard mine == generation else { return }
            switch h {
            case .success(let list):
                self.hooks = list
                loadError = nil
            case .failure(let failure):
                loadError = failure.message
            }
            switch w {
            case .success(let list):
                self.streams = list
                streamsError = nil
            case .failure(let failure):
                streamsError = failure.message
            }
            loaded = true
            turning.loaded()
        }
    }

    func update(_ status: RunStatus?) {
        let shape = { (s: RunStatus?) in
            s?.hooks?.map { [$0.name, $0.lastRun?.outcome.rawValue, String($0.enabled), $0.problem] }
        }
        let changed = shape(self.status) != shape(status) || self.status?.rowsRevisions != status?.rowsRevisions
        self.status = status
        if changed { load() }
    }
}

struct HooksListView: View {
    @ObservedObject var model: HooksModel
    let openHook: (String) -> Void
    let turnOn: (String) -> Void
    let openStream: (String) -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Hooks").font(.title2.weight(.semibold))
                    Text("Prompts and programs run when something happens, instead of on a schedule.")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
                if !RunStatus.responding(model.status) {
                    Banner(
                        title: "Not responding",
                        message: "The scheduler isn't updating its status, so what's shown may be out of date.",
                        systemImage: "exclamationmark.triangle.fill", tint: .red)
                }
                TurnOnError(turning: model.turning)
                hooks
                Text("Streams").font(.headline).padding(.top, 6)
                streams
                Text(
                    "Add a hook or a stream from a terminal: `\(AppInfo.command) guide hooks` says how."
                )
                .font(.subheadline)
                .foregroundStyle(.secondary)
            }
            .padding(20)
            .frame(maxWidth: 760)
            .frame(maxWidth: .infinity)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .frame(minWidth: 520, idealWidth: 620, minHeight: 320, idealHeight: 520)
    }

    @ViewBuilder private var hooks: some View {
        if let error = model.loadError {
            Banner(title: "Couldn't read the hooks", message: error, systemImage: "xmark.octagon.fill", tint: .red)
        } else {
            let sections = RemoteSection.grouped(model.hooks)
            if model.loaded && sections[0].rows.isEmpty {
                SettingsCard {
                    Text("No hooks.").foregroundStyle(.secondary).frame(maxWidth: .infinity).padding(24)
                }
            } else if !sections[0].rows.isEmpty {
                RowsCard(rows: sections[0].rows, row: hookRow)
            }
            RemoteSectionsView(sections: Array(sections.dropFirst()), status: model.status, row: hookRow)
        }
    }

    private func hookRow(_ hook: HookInfo) -> some View {
        HStack(spacing: 0) {
            HookListRow(hook: hook, status: model.status?.hook(hook.name)) { openHook(hook.name) }
            if hook.can("turn-on") {
                let stream = model.streams.first { $0.name == hook.trigger.stream }
                TurnOnButton(trusted: hook.trusted && stream?.trusted == true, turning: model.turning, name: hook.name)
                {
                    turnOn(hook.name)
                }
            }
        }
    }

    @ViewBuilder private var streams: some View {
        if let error = model.streamsError {
            Banner(title: "Couldn't read the streams", message: error, systemImage: "xmark.octagon.fill", tint: .red)
        } else {
            let sections = RemoteSection.grouped(model.streams)
            if model.loaded && sections[0].rows.isEmpty {
                SettingsCard {
                    Text("No streams.").foregroundStyle(.secondary).frame(maxWidth: .infinity).padding(24)
                }
            } else if !sections[0].rows.isEmpty {
                RowsCard(rows: sections[0].rows, dividerInset: SettingsMetrics.rowInset, row: streamRow)
            }
            RemoteSectionsView(
                sections: Array(sections.dropFirst()), status: model.status, dividerInset: SettingsMetrics.rowInset,
                row: streamRow)
        }
    }

    private func streamRow(_ stream: StreamInfo) -> some View {
        StreamListRow(stream: stream) { openStream(stream.name) }
    }
}

struct HookListRow: View {
    let hook: HookInfo
    let status: RoutineStatus?
    let open: () -> Void

    var body: some View {
        let health = hook.shownHealth(status)
        let summary = hook.shownSummary(status)
        ListRow(help: "Show \(hook.name)", open: open) {
            HealthDot(health: health, running: hook.shownRunning(status), size: 10)
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(hook.name).font(.title3.weight(.semibold))
                    Tag(text: HookWords.kind(program: hook.isProgram))
                }
                Text(hook.trigger.text).font(.subheadline).foregroundStyle(.secondary)
                if let last = status?.lastRun ?? hook.lastRun {
                    HStack(spacing: 6) {
                        Text("Last run \(Formats.when(last.startedAt))")
                        OutcomeTag(outcome: last.outcome.rawValue)
                        if let reason = last.reason, !reason.isEmpty {
                            Text(reason).lineLimit(1).truncationMode(.tail)
                        }
                    }
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let summary {
                Text(summary)
                    .font(.subheadline)
                    .foregroundStyle(health == "error" ? Color.red : Color.secondary)
                    .lineLimit(1)
            }
        }
        .copyMenu(
            CopyItem(title: "Copy Status", text: summary),
            CopyItem(title: "Copy Reason", text: (status?.lastRun ?? hook.lastRun)?.reason))
    }
}

struct StreamListRow: View {
    let stream: StreamInfo
    let open: () -> Void

    var body: some View {
        ListRow(help: "Show \(stream.name)", open: open) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(stream.name).font(.body.weight(.semibold))
                    StreamTags(trusted: stream.trusted, enabled: stream.enabled, error: stream.error)
                }
                Text(stream.modeText).font(.subheadline).foregroundStyle(.secondary)
                Text(stream.hooks.isEmpty ? "No hook listens" : "Heard by \(stream.hooks.joined(separator: ", "))")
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
