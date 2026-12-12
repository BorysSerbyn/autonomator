import AutonomatorUICore
import Combine
import SwiftUI

@MainActor
final class RoutinesModel: ObservableObject {
    @Published var routines: [RoutineView] = []
    @Published var streams: [StreamView] = []
    @Published var status: RunStatus?
    @Published var loadError: String?
    @Published var streamsError: String?
    @Published var loaded = false
    @Published private(set) var turnOns: [String: TurnOn<RoutineView>] = [:]
    var review: (String) -> Void = { _ in }
    let cli: CLI
    private var generation = 0
    private var turnOnChanges: [String: AnyCancellable] = [:]

    init(cli: CLI, status: RunStatus?) {
        self.cli = cli
        self.status = status
    }

    private func makeTurnOn(_ name: String) {
        let made = TurnOn(name: name, cli: cli) { $0.routine(name) }
        made.view = { [weak self] in self?.routines.first { $0.name == name } }
        made.reviewElsewhere = { [weak self] in self?.review(name) }
        made.turnedOn = { [weak self] in self?.load() }
        turnOnChanges[name] = made.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        turnOns[name] = made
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
                for routine in list where routine.can("turn-on") && turnOns[routine.name] == nil {
                    makeTurnOn(routine.name)
                }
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
            for turnOn in turnOns.values { turnOn.pending.settle() }
        }
    }

    func update(_ status: RunStatus?) {
        let changed = self.status?.routines != status?.routines || self.status?.rowsRevisions != status?.rowsRevisions
        self.status = status
        if changed { load() }
    }
}

struct RoutinesListView: View {
    @ObservedObject var model: RoutinesModel
    let openRoutine: (String) -> Void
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
                ForEach(model.turnOns.values.filter { $0.error != nil }, id: \.name) { turnOn in
                    Banner(
                        title: "Couldn't turn on \(turnOn.name)", message: turnOn.error,
                        systemImage: "xmark.octagon.fill",
                        tint: .red)
                }
                routines
                streams
                Text(
                    "Add a routine on events or a stream from a terminal: `\(AppInfo.command) guide streams` says how."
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

    private func row(_ routine: RoutineView) -> some View {
        HStack(spacing: 0) {
            RoutineListRow(routine: routine) { openRoutine(routine.name) }
            if let action = routine.action("turn-on"), let turnOn = model.turnOns[routine.name] {
                TurnOnButton(action: action, turnOn: turnOn)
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
    let routine: RoutineView
    let open: () -> Void

    var body: some View {
        ListRow(help: "Show \(routine.name)", open: open) {
            HealthDot(health: routine.health?.rawValue, running: routine.running == true, size: 10)
            VStack(alignment: .leading, spacing: 3) {
                Text(routine.name).font(.title3.weight(.semibold))
                Text(routine.when)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                if let last = routine.lastRun {
                    HStack(spacing: 6) {
                        Text("Last run \(Formats.when(last.startedAt))")
                        OutcomeTag(outcome: last.outcome.rawValue, health: last.health?.rawValue)
                        if let reason = last.reason, !reason.isEmpty {
                            Text(reason).lineLimit(1).truncationMode(.tail)
                        }
                    }
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let summary = routine.summary {
                Text(summary)
                    .font(.subheadline)
                    .foregroundStyle(routine.health == .error ? Color.red : Color.secondary)
                    .lineLimit(1)
            }
        }
        .copyMenu(
            CopyItem(title: "Copy Status", text: routine.summary),
            CopyItem(title: "Copy Reason", text: routine.lastRun?.reason))
    }
}

struct TurnOnButton: View {
    let action: Action
    @ObservedObject var turnOn: TurnOn<RoutineView>

    var body: some View {
        Button(turnOn.working ? "Turning On…" : action.label, action: turnOn.start)
            .buttonStyle(.borderedProminent)
            .controlSize(.small)
            .disabled(turnOn.working)
            .padding(.trailing, SettingsMetrics.rowInset)
            .help(action.review == true ? "Review it, then turn it on" : "Turn it on: it has nothing new to trust")
    }
}
