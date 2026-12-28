import AutonomatorUICore
import Combine
import SwiftUI

@MainActor
final class RoutinesModel: ObservableObject, RowsFollower {
    @Published var routines: [HookView]?
    @Published var streams: [StreamView]?
    @Published var status: RunStatus?
    @Published var streamsError: String?
    @Published private(set) var turnOns: [String: TurnOn<HookView>] = [:]
    var review: (Destination) -> Void = { _ in }
    let cli: CLI
    let reveal = Reveal()
    private var following: Following?
    private var turnOnChanges: [String: AnyCancellable] = [:]

    init(cli: CLI, status: RunStatus?, rows: [HookView]?) {
        self.cli = cli
        self.status = status
        if let rows { listed(rows) }
    }

    private func makeTurnOn(_ name: String) {
        let made = TurnOn(name: name, cli: cli) { $0.automationsShow(name) }
        made.view = { [weak self] in self?.routines?.first { $0.name == name } }
        made.reviewElsewhere = { [weak self] in
            guard let self, let view = self.routines?.first(where: { $0.name == name }) else { return }
            self.review(view.destination)
        }
        turnOnChanges[name] = made.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        turnOns[name] = made
    }

    func load() {
        guard following == nil else { return }
        let come = reveal.expect()
        following = Following.list(cli: cli, arguments: ["streams", "list"]) { [weak self] (list: Result<[StreamView], CLI.Failure>) in
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    self?.reveal.hold {
                        self?.followed(list)
                        come()
                    }
                }
            }
        }
        following?.start()
    }

    func left() {
        following?.stop()
        following = nil
    }

    deinit { following?.stop() }

    private func followed(_ list: Result<[StreamView], CLI.Failure>) {
        switch list {
        case .success(let list): (streams, streamsError) = (list, nil)
        case .failure(let failure): streamsError = failure.message
        }
    }

    private func listed(_ list: [HookView]) {
        routines = list
        for routine in list where routine.can("turn-on") && turnOns[routine.name] == nil {
            makeTurnOn(routine.name)
        }
    }

    func update(_ status: RunStatus?, _ rows: [HookView]?) {
        self.status = status
        if let rows, rows != routines { listed(rows) }
    }
}

struct RoutinesListView: View {
    @ObservedObject var model: RoutinesModel
    let allWords: [Components.Schemas.Section]
    let open: (Destination) -> Void
    let openStream: (String) -> Void

    private var words: Components.Schemas.Section? { allWords.named(.automations) }
    private var streamWords: Components.Schemas.Section? { allWords.named(.streams) }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                if let status = model.status, !RunStatus.responding(status), let words {
                    Banner(
                        title: words.staleTitle, message: words.staleText,
                        systemImage: "exclamationmark.triangle.fill", tint: .red)
                }
                ForEach(model.turnOns.values.filter { $0.error != nil }, id: \.name) { turnOn in
                    Banner(
                        title: "Couldn't turn on \(turnOn.name): \(turnOn.error ?? "")", message: nil,
                        systemImage: "xmark.octagon.fill", tint: .red)
                }
                routines
                if model.streams?.isEmpty != true || model.streamsError != nil {
                    Text(streamWords?.title ?? "").font(.headline).padding(.top, 6)
                    streams
                }
                if let footer = words?.footer {
                    Text(.init(footer)).font(.subheadline).foregroundStyle(.secondary)
                }
            }
            .padding(20)
            .frame(maxWidth: 760)
            .frame(maxWidth: .infinity)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .frame(
            minWidth: 520, idealWidth: 620, minHeight: 320, idealHeight: 520)
    }

    @ViewBuilder private var routines: some View {
        if let routines = model.routines {
            let sections = RemoteSection.grouped(routines, in: model.status)
            if sections[0].rows.isEmpty {
                SettingsCard {
                    Text(words?.empty ?? "")
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity)
                        .padding(24)
                }
            } else {
                RowsCard(rows: sections[0].rows, row: row)
            }
            RemoteSectionsView(sections: Array(sections.dropFirst()), status: model.status, row: row)
        } else {
            Loading()
        }
    }

    private func row(_ routine: HookView) -> some View {
        HStack(spacing: 0) {
            RoutineListRow(routine: routine) { open(routine.destination) }
            if let action = routine.action("turn-on"), let turnOn = model.turnOns[routine.name] {
                TurnOnButton(action: action, turnOn: turnOn, words: words)
            }
        }
    }

    @ViewBuilder private var streams: some View {
        if let error = model.streamsError {
            Banner(
                title: streamWords?.errorTitle ?? "", message: error,
                systemImage: "xmark.octagon.fill", tint: .red)
        } else if let streams = model.streams {
            let sections = RemoteSection.grouped(streams, in: model.status)
            if sections[0].rows.isEmpty {
                SettingsCard {
                    Text(streamWords?.empty ?? "").foregroundStyle(.secondary).frame(maxWidth: .infinity).padding(24)
                }
            } else {
                RowsCard(rows: sections[0].rows, dividerInset: SettingsMetrics.rowInset, row: streamRow)
            }
            RemoteSectionsView(
                sections: Array(sections.dropFirst()), status: model.status, dividerInset: SettingsMetrics.rowInset,
                row: streamRow)
        } else {
            Loading()
        }
    }

    private func streamRow(_ stream: StreamView) -> some View {
        StreamListRow(stream: stream) { openStream(stream.name) }
    }

    private var header: some View {
        HStack(alignment: .center, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(words?.title ?? SidebarSection.automations.title).font(.title2.weight(.semibold))
                if let subtitle = words?.subtitle {
                    Text(subtitle)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                } else if let summary = model.status?.head?.summary, RunStatus.responding(model.status) {
                    Text(summary).font(.subheadline).foregroundStyle(.secondary)
                }
            }
            Spacer()
        }
    }
}

struct RoutineListRow: View {
    let routine: HookView
    let open: () -> Void

    var body: some View {
        ListRow(help: "Show \(routine.name)", open: open) {
            HealthDot(health: routine.health?.rawValue, running: routine.running == true, size: 10)
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(routine.name).font(.title3.weight(.semibold))
                    Image(systemName: iconSymbol(routine.icon.rawValue))
                        .foregroundStyle(.secondary)
                        .help(routine.sectionTitle)
                    if let tag = routine.tag, !tag.isEmpty { Tag(text: tag) }
                }
                Text(routine.listText)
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
    @ObservedObject var turnOn: TurnOn<HookView>
    let words: Components.Schemas.Section?

    var body: some View {
        Button(turnOn.working ? "Turning On…" : action.label, action: turnOn.start)
            .buttonStyle(.borderedProminent)
            .controlSize(.small)
            .disabled(turnOn.working)
            .padding(.trailing, SettingsMetrics.rowInset)
            .help((action.review == true ? words?.reviewHelp : words?.turnOnHelp) ?? "")
    }
}
