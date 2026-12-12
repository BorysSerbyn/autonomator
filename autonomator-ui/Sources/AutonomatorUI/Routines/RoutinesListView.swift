import AutonomatorUICore
import Combine
import SwiftUI

@MainActor
final class RoutinesModel: ObservableObject {
    @Published var routines: [HookView] = []
    @Published var streams: [StreamView] = []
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
        turning = ListTurnOn(cli: cli)
        turning.done = { [weak self] in self?.load() }
        turningChanges = turning.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
    }

    func load() {
        generation += 1
        let mine = generation
        Task {
            async let routines = cli.background { $0.routines() }
            async let streams = cli.background { $0.streams() }
            let (r, s) = await (routines, streams)
            guard mine == generation else { return }
            switch r {
            case .success(let list):
                self.routines = list
                loadError = nil
            case .failure(let failure):
                loadError = failure.message
            }
            switch s {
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
            s?.routines.map { [$0.name, $0.lastRun?.outcome.rawValue, String($0.enabled), $0.problem] }
        }
        let changed = shape(self.status) != shape(status) || self.status?.rowsRevisions != status?.rowsRevisions
        self.status = status
        if changed { load() }
    }
}

struct RoutinesListView: View {
    @ObservedObject var model: RoutinesModel
    let openRoutine: (String) -> Void
    let turnOn: (String) -> Void
    let openStream: (String) -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                if !RunStatus.responding(model.status) {
                    Banner(
                        title: "Not responding",
                        message: "The scheduler isn't updating its status, so what's shown may be out of date.",
                        systemImage: "exclamationmark.triangle.fill", tint: .red)
                }
                TurnOnError(turning: model.turning)
                routines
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
        .frame(minWidth: 520, idealWidth: 600, minHeight: 320, idealHeight: 460)
    }

    @ViewBuilder private var routines: some View {
        if let error = model.loadError {
            Banner(
                title: "Couldn't read the routines", message: error, systemImage: "xmark.octagon.fill",
                tint: .red)
        } else {
            let sections = RemoteSection.grouped(model.routines)
            if model.loaded && sections[0].rows.isEmpty {
                SettingsCard {
                    Text("No routines installed.")
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity)
                        .padding(24)
                }
            } else if !sections[0].rows.isEmpty {
                RowsCard(rows: sections[0].rows, row: row)
            }
            RemoteSectionsView(sections: Array(sections.dropFirst()), status: model.status, row: row)
        }
    }

    private func row(_ routine: HookView) -> some View {
        HStack(spacing: 0) {
            RoutineListRow(routine: routine, status: model.status?.routine(routine.name)) {
                openRoutine(routine.name)
            }
            if routine.can("turn-on") {
                TurnOnButton(row: routine, turning: model.turning) { turnOn(routine.name) }
            }
        }
    }

    @ViewBuilder private var streams: some View {
        if let error = model.streamsError {
            Banner(title: "Couldn't read the streams", message: error, systemImage: "xmark.octagon.fill", tint: .red)
        } else if !model.streams.isEmpty {
            let sections = RemoteSection.grouped(model.streams)
            Text("Streams").font(.headline).padding(.top, 6)
            if !sections[0].rows.isEmpty {
                RowsCard(rows: sections[0].rows, dividerInset: SettingsMetrics.rowInset, row: streamRow)
            }
            RemoteSectionsView(
                sections: Array(sections.dropFirst()), status: model.status, dividerInset: SettingsMetrics.rowInset,
                row: streamRow)
        }
    }

    private func streamRow(_ stream: StreamView) -> some View {
        StreamListRow(stream: stream) { openStream(stream.name) }
    }

    private var header: some View {
        HStack(alignment: .center, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text("Routines").font(.title2.weight(.semibold))
                if let summary = model.status?.summary, RunStatus.responding(model.status) {
                    Text(summary).font(.subheadline).foregroundStyle(.secondary)
                }
            }
            Spacer()
        }
    }
}

struct RoutineListRow: View {
    let routine: HookView
    let status: RoutineStatus?
    let open: () -> Void

    var body: some View {
        let health = routine.shownHealth(status)
        let summary = routine.shownSummary(status)
        ListRow(help: "Show \(routine.name)", open: open) {
            HealthDot(health: health, running: routine.shownRunning(status), size: 10)
            VStack(alignment: .leading, spacing: 3) {
                Text(routine.name).font(.title3.weight(.semibold))
                Text(routine.on?.text ?? routine.scheduleText ?? "No schedule")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                if let last = status?.lastRun ?? routine.lastRun {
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
            CopyItem(title: "Copy Reason", text: (status?.lastRun ?? routine.lastRun)?.reason))
    }
}

struct TurnOnButton: View {
    let row: HookView
    let turning: ListTurnOn
    let review: () -> Void

    var body: some View {
        Button(turning.working == row.name ? "Turning On…" : TurnOn.title(trusted: row.trusted)) {
            if row.trusted { Task { await turning.start(row) } } else { review() }
        }
        .buttonStyle(.borderedProminent)
        .controlSize(.small)
        .disabled(turning.working == row.name)
        .padding(.trailing, SettingsMetrics.rowInset)
        .help(row.trusted ? "Turn it on: it has nothing new to trust" : "Review it, then turn it on")
    }
}

struct TurnOnError: View {
    let turning: ListTurnOn

    var body: some View {
        if let error = turning.error {
            Banner(title: error, message: nil, systemImage: "xmark.octagon.fill", tint: .red)
        }
    }
}
