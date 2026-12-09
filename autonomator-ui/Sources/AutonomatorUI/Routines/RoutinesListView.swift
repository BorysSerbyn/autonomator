import AutonomatorUICore
import Combine
import SwiftUI

/// Every routine (`routines list`) with its state from run status: what the
/// Routines window shows.
@MainActor
final class RoutinesModel: ObservableObject {
    @Published var routines: [RoutineInfo] = []
    @Published var status: RunStatus?
    @Published var loadError: String?
    @Published var loaded = false
    let cli: CLI
    /// Turn On on a row with nothing to trust.
    let turning: ListTurnOn
    private var turningChanges: AnyCancellable?
    private var generation = 0

    init(cli: CLI, status: RunStatus?) {
        self.cli = cli
        self.status = status
        turning = ListTurnOn(kind: .routine, cli: cli)
        turning.done = { [weak self] in self?.load() }
        turningChanges = turning.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
    }

    func load() {
        generation += 1
        let mine = generation
        Task {
            let result = await cli.background { $0.routines() }
            guard mine == generation else { return }
            switch result {
            case .success(let list):
                routines = list
                loadError = nil
            case .failure(let failure):
                loadError = failure.message
            }
            loaded = true
            turning.loaded()
        }
    }

    /// A new run status. The list itself changes only with what the routines
    /// are (a run finishing, a routine paused or deleted), so it's re-read then.
    func update(_ status: RunStatus?) {
        let shape = { (s: RunStatus?) in
            s?.routines.map { [$0.name, $0.lastRun?.outcome.rawValue, String($0.enabled)] }
        }
        let changed = shape(self.status) != shape(status) || self.status?.rowsRevisions != status?.rowsRevisions
        self.status = status
        if changed { load() }
    }
}

struct RoutinesListView: View {
    @ObservedObject var model: RoutinesModel
    let openRoutine: (String) -> Void
    /// Opens a routine's window on its Turn On… review.
    let turnOn: (String) -> Void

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
            .padding(20)
            .frame(maxWidth: 760)
            .frame(maxWidth: .infinity)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .frame(minWidth: 520, idealWidth: 600, minHeight: 320, idealHeight: 460)
    }

    private func row(_ routine: RoutineInfo) -> some View {
        HStack(spacing: 0) {
            RoutineListRow(routine: routine, status: model.status?.routine(routine.name)) {
                openRoutine(routine.name)
            }
            if routine.can("turn-on") {
                TurnOnButton(trusted: routine.trusted, turning: model.turning, name: routine.name) {
                    turnOn(routine.name)
                }
            }
        }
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

/// One routine in the list: its health and name, its schedule, its last run;
/// the whole row opens it, and its context menu copies its status and reason.
struct RoutineListRow: View {
    let routine: RoutineInfo
    let status: RoutineStatus?
    let open: () -> Void
    @State private var hovering = false

    var body: some View {
        let health = routine.shownHealth(status)
        let summary = routine.shownSummary(status)
        Button(action: open) {
            HStack(alignment: .center, spacing: 12) {
                HealthDot(health: health, running: routine.shownRunning(status), size: 10)
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 6) {
                        Text(routine.name).font(.title3.weight(.semibold))
                    }
                    Text(routine.scheduleText ?? "No schedule")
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
        .help("Show \(routine.name)")
        .copyMenu(
            CopyItem(title: "Copy Status", text: summary),
            CopyItem(title: "Copy Reason", text: (status?.lastRun ?? routine.lastRun)?.reason))
    }
}

/// Turn On on a list's row: one with nothing to trust turns on in place;
/// Turn On… opens the window on its review.
struct TurnOnButton: View {
    let trusted: Bool
    let turning: ListTurnOn
    let name: String
    let review: () -> Void

    var body: some View {
        Button(turning.working == name ? "Turning On…" : TurnOn.title(trusted: trusted)) {
            if trusted { Task { await turning.start(name) } } else { review() }
        }
        .buttonStyle(.borderedProminent)
        .controlSize(.small)
        .disabled(turning.working == name)
        .padding(.trailing, SettingsMetrics.rowInset)
        .help(trusted ? "Turn it on: it has nothing new to trust" : "Review it, then turn it on")
    }
}

/// Why a list's Turn On couldn't.
struct TurnOnError: View {
    let turning: ListTurnOn

    var body: some View {
        if let error = turning.error {
            Banner(title: error, message: nil, systemImage: "xmark.octagon.fill", tint: .red)
        }
    }
}
