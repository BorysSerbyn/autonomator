import AutonomatorUICore
import SwiftUI

struct RoutineDetailView: View {
    @ObservedObject var model: RoutineModel
    let openStream: (String) -> Void
    let openSettings: () -> Void
    @State private var confirmingDelete = false
    @State private var firing = false
    @State private var runningWithExtra = false

    var body: some View {
        ScrollViewReader { scroller in
            content
                .onChange(of: model.shownRun) { scrollToShownRun(scroller) }
                .onChange(of: model.runs?.count) { scrollToShownRun(scroller) }
                .task { scrollToShownRun(scroller) }
        }
    }

    private func scrollToShownRun(_ scroller: ScrollViewProxy) {
        guard let id = model.shownRun, model.tab == .runs, model.runs?.contains(where: { $0.id == id }) == true
        else { return }
        model.shownRun = nil
        DispatchQueue.main.async {
            withAnimation { scroller.scrollTo(id, anchor: .top) }
        }
    }

    private var content: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                if let progress = model.detail?.catchingUp {
                    CatchingUpCard(progress: progress)
                }
                if let error = model.actionError { RowError(message: error) }
                ExportLogsStatus(report: model.bugReport)
                if let error = model.loadError, model.detail == nil {
                    Banner(
                        title: "Couldn't read \(model.name)", message: error, systemImage: "xmark.octagon.fill",
                        tint: .red)
                }
                if let detail = model.detail { wontRun(detail) }
                Picker("Show", selection: $model.tab) {
                    ForEach(model.tabs) { tab in
                        Text(tab.rawValue).tag(tab).disabled(tab == .settings && !model.can("edit"))
                    }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .modifier(ResolvePresenter(resolve: model.resolve, gapsText: model.detail?.gapsText, can: model.can))
                .frame(maxWidth: 420)
                .frame(maxWidth: .infinity)
                switch model.tab {
                case .overview: RoutineOverview(model: model, openStream: openStream)
                case .runs: RoutineRunsView(model: model)
                case .memories: RoutineMemoriesView(model: model)
                case .settings: RoutineSettingsView(model: model, openSettings: openSettings)
                }
            }
            .padding(20)
            .frame(maxWidth: 760)
            .frame(maxWidth: .infinity)
            .modifier(BugReportPresenter(report: model.bugReport))
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .frame(minWidth: 600, idealWidth: 680, minHeight: 480, idealHeight: 760)
        .modifier(TurnOnPresenter(turnOn: model.turnOn, summary: turnOnSummary))
        .alert(model.deleteConfirm?.title ?? "", isPresented: $confirmingDelete) {
            Button("Delete", role: .destructive) { model.delete() }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(model.deleteConfirm?.text ?? "")
        }
        .sheet(isPresented: $firing) { FireSheet(model: model) }
        .sheet(isPresented: $runningWithExtra) {
            if let extra = model.detail?.extra { RunWithExtraSheet(model: model, extra: extra) }
        }
    }

    @ViewBuilder private func wontRun(_ detail: HookView) -> some View {
        let permissions = detail.dependencies.permissions
        if let why = detail.wontRun, let problems = detail.llmProviders?.blocks, !problems.isEmpty,
            !permissions.contains(where: \.blocks)
        {
            LLMProvidersBanner(model: model, wontRun: why, problems: problems, openSettings: openSettings)
        } else {
            WontRunBanner(wontRun: detail.wontRun, permissions: permissions, granter: model.granter)
        }
    }

    private var header: some View {
        DetailHeader(
            name: model.name, health: model.detail?.health?.rawValue, running: model.detail?.running == true,
            summary: model.detail?.summary, gapsText: model.resolvable ? model.detail?.gapsText : nil
        ) {
            controls.disabled(model.working || model.detail == nil)
        }
    }

    @ViewBuilder private var controls: some View {
        if let stop = model.detail?.action("stop") {
            Button(role: .destructive, action: model.stop) {
                PendingLabel(pending: model.pending, actions: ["stop"], title: stop.label, systemImage: "stop.fill")
            }
            .help("Stop the run in progress, or the next one waiting for its turn; it's recorded as stopped")
        } else if model.can("fire") || model.can("fire-dry-run") {
            Button {
                firing = true
            } label: {
                Label(model.detail?.action("fire")?.label ?? "Fire…", systemImage: "bolt.fill")
            }
            .help("Fire with a sample event: run it now, as a dry run or for real, as its stream's event would")
        } else {
            Menu {
                Button(model.detail?.action("dry-run")?.label ?? "Dry Run", action: model.dryRun)
                    .offered(
                        model.can("dry-run"), on: model.detail,
                        help: model.detail?.program?.writesText
                            ?? "Run it with every write intercepted: nothing is posted or changed")
                if let extra = model.detail?.extra {
                    Button(extra.label) { runningWithExtra = true }
                        .offered(model.can("run") || model.can("dry-run"), on: model.detail, help: extra.note)
                }
                if let program = model.detail?.program {
                    Divider()
                    Text(program.writesText)
                }
            } label: {
                PendingLabel(
                    pending: model.pending, actions: ["run", "dry-run"],
                    title: model.detail?.action("run")?.label ?? "Run Now", systemImage: "play.fill")
            } primaryAction: {
                if model.can("run") { model.runNow() }
            }
            .fixedSize()
            .offered(model.can("run") || model.can("dry-run"), on: model.detail, help: runHelp)
        }
        if model.resolvable {
            ResolveButton(resolve: model.resolve)
        }
        if let detail = model.detail, !(model.can("stop") && model.can("pause")) {
            StateToggle(
                row: detail, pending: model.pending, turnOn: model.startTurnOn, setPaused: model.setPaused)
        }
        Menu {
            Button("Export Logs…") { Task { await model.bugReport.exportLogs() } }
                .offered(
                    model.can("logs"), on: model.detail,
                    help: "Save its latest runs' logs as a zip, secrets redacted, and show it in Finder")
            Button("Report a Bug…", action: model.bugReport.start)
                .offered(
                    model.can("report"), on: model.detail,
                    help: "Open a new issue on GitHub about it, filled in, to submit from your own account")
            Divider()
            Button("Delete…", role: .destructive) { confirmingDelete = true }
                .offered(model.can("delete"), on: model.detail)
        } label: {
            Image(systemName: "ellipsis.circle")
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .help("More")
    }

    private var turnOnSummary: String? {
        guard let detail = model.detail else { return nil }
        return detail.about
    }

    private var runHelp: String {
        [
            "Run it now, in the background. The arrow offers a dry run, and a run with something extra.",
            model.detail?.program?.writesText,
        ]
            .compactMap { $0 }.joined(separator: " ")
    }
}

struct RoutineOverview: View {
    @ObservedObject var model: RoutineModel
    let openStream: (String) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            SettingsCard { status }
            if let setting = model.scheduleSetting {
                SettingsCard {
                    ScheduleEditor(
                        setting: setting, current: model.schedule, cli: model.cli, error: model.errors[setting.key],
                        save: { model.set(setting.key, $0) }, reset: { model.reset(setting.key) })
                }
            }
            if let detail = model.detail {
                if let title = detail.triggerTitle, !title.isEmpty, let on = detail.on {
                    SettingsCard { RoutineTrigger(detail: detail, on: on, openStream: openStream) }
                }
                SettingsCard { RoutineAccess(model: model, detail: detail) }
                DependenciesCard(
                    rows: detail.dependencies, granter: model.granter, signIns: model.turnOn.signIns,
                    openStream: openStream)
            }
        }
    }

    @ViewBuilder private var status: some View {
        CardTitle("Status", systemImage: "waveform.path.ecg")
        Divider().padding(.leading, SettingsMetrics.rowInset)
        ProblemsRow(problems: model.detail?.problems ?? [])
        InfoRow(label: "Last run") {
            if let last = model.detail?.lastRun {
                HStack(spacing: 6) {
                    Text(Formats.when(last.startedAt))
                    OutcomeTag(outcome: last.outcome.rawValue, health: last.health?.rawValue)
                    if let origin = last.origin, !origin.isEmpty { Tag(text: origin) }
                    Spacer(minLength: 0)
                    if let id = last.id {
                        Button("Show Run") { model.showRun(id) }
                            .buttonStyle(.link)
                            .font(.subheadline)
                    }
                }
                if let reason = last.reason, !reason.isEmpty {
                    Text(reason)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                        .withCopyButton(reason)
                }
            } else {
                Text("Never").foregroundStyle(.secondary)
            }
        }
        if let next = model.detail?.nextRunText {
            InfoRow(label: "Next run") { Text(next) }
        }
        if let eachRun = model.detail?.eachRunText {
            InfoRow(label: "Each run") { Text(eachRun) }
        }
        Spacer().frame(height: 4)
    }
}

struct RoutineAccess: View {
    @ObservedObject var model: RoutineModel
    let detail: HookView

    var body: some View {
        DisclosureRow(open: model.accessOpen, help: detail.accessTitle.lowercased(), toggle: model.toggleAccess) {
            Image(systemName: "lock.shield").foregroundStyle(.secondary).frame(width: 16)
            Text(detail.accessTitle).font(.headline)
            Spacer(minLength: 8)
            TrustTag(trusted: detail.trusted)
        }
        if model.accessOpen, model.slowAccess || !model.accessUnread {
            Divider().padding(.leading, SettingsMetrics.rowInset)
            if model.slowAccess {
                ProgressView().controlSize(.small).frame(maxWidth: .infinity).padding(16)
            } else {
                TrustReviewView(
                    routine: model.turnOn.review ?? detail, reviewed: model.turnOn.review != nil,
                    error: model.turnOn.loadError,
                    signIn: model.can("sign-in")
                        ? SignInAction(working: model.signingIn, error: model.signInError, start: model.signIn) : nil)
            }
        }
    }
}

struct TrustTag: View {
    let trusted: Bool

    var body: some View {
        if trusted {
            Tag(text: "Trusted", tint: .green)
        } else {
            Tag(text: "Not trusted", tint: .orange)
        }
    }
}

struct TrustReviewView: View {
    let routine: HookView
    var reviewed = true
    var error: String?
    var signIn: SignInAction?

    var body: some View {
        if let program = routine.program {
            ProgramRows(program: program, signIn: signIn)
        } else {
            InfoRow(label: "Servers") { names(routine.dependencies.compactMap(\.plugin).map(\.name)) }
            InfoRow(label: "Tools") {
                names(routine.tools, marked: writes)
                if !writes.isEmpty {
                    Text("Tinted tools write (they're intercepted in dry runs).")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
            }
            if !routine.builtinTools.isEmpty {
                InfoRow(label: "Built-in tools") { names(routine.builtinTools) }
            }
            if let fixed = routine.fixed, !fixed.isEmpty {
                InfoRow(label: "Fixed") {
                    ForEach(fixed, id: \.label) { value in
                        Text(verbatim: "\(value.label): \(value.text)").textSelection(.enabled)
                    }
                    Text("The model can't change these.")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
            }
            if let folder = routine.folder, !folder.isEmpty {
                InfoRow(label: "Folder") {
                    Text(folder).font(.callout.monospaced()).textSelection(.enabled)
                }
            }
        }
        if reviewed { ChangedRow(changes: routine.changes ?? []) }
        if let error {
            RowError(message: error)
                .padding(.horizontal, SettingsMetrics.rowInset)
                .padding(.bottom, 8)
        }
    }

    private var writes: Set<String> {
        Set((routine.checkedTools ?? []).filter { $0.readOnly != true }.map(\.name))
    }

    @ViewBuilder private func names(_ list: [String], marked: Set<String> = []) -> some View {
        if list.isEmpty {
            Text("None").foregroundStyle(.secondary)
        } else {
            Chips(names: list, marked: marked)
        }
    }
}

struct RoutineSettingsView: View {
    @ObservedObject var model: RoutineModel
    let openSettings: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let providers = model.detail?.llmProviders {
                LLMProvidersCard(model: model, providers: providers, openSettings: openSettings)
            }
            SettingsCard {
                CardTitle("Settings", systemImage: "slider.horizontal.3")
                SettingRows(entries: entries, errors: model.errors, set: model.set, reset: model.reset)
            }
            if let detail = model.detail {
                SettingsCard {
                    ProgramFile(
                        title: detail.fileTitle, description: detail.description,
                        model: detail.modelText, modelDefault: detail.modelDefault == true, path: detail.path,
                        folder: detail.folder, source: detail.source ?? "", note: detail.readOnlyNote)
                }
            }
        }
    }

    private var entries: [KeyTree.Entry<SettingState>] {
        KeyTree.build(model.otherSettings) { $0.key }
            .flatMap { group in group.entries + group.groups.flatMap(\.entries) }
    }
}

struct PathText: View {
    let path: String

    var body: some View {
        Text(path)
            .font(.callout.monospaced())
            .textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
    }
}

struct ProgramFile: View {
    let title: String
    let description: String?
    var model: String?
    var modelDefault = false
    let path: String
    var folder: String?
    let source: String
    let note: String

    var body: some View {
        CardTitle(title, systemImage: "doc.text")
        Divider().padding(.leading, SettingsMetrics.rowInset)
        if let description, !description.isEmpty {
            InfoRow(label: "Description") {
                Text(description).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            }
        }
        if let model {
            InfoRow(label: "Model") { Text(model).foregroundStyle(modelDefault ? .secondary : .primary) }
        }
        InfoRow(label: "File") { PathText(path: path) }
        if let folder, !folder.isEmpty {
            InfoRow(label: "Data folder") {
                PathText(path: folder)
                Text("Where it works: kept between runs, and when it's deleted.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
        }
        VStack(alignment: .leading, spacing: 6) {
            Text(verbatim: source.isEmpty ? " " : source)
                .font(.callout.monospaced())
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(
                    Color.primary.opacity(0.035), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
            Text(.init(note))
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.top, 4)
        .padding(.bottom, 12)
    }
}

struct SignInAction {
    var working: Bool
    var error: String?
    var start: () -> Void
}

struct ChecksumLine: View {
    let checksum: String

    var body: some View {
        HStack(spacing: 4) {
            Text("SHA-256 \(checksum.count > 12 ? "\(checksum.prefix(12))…" : checksum)")
                .font(.caption.monospaced())
                .foregroundStyle(.secondary)
                .help(checksum)
            Button {
                Clipboard.copy(checksum)
            } label: {
                Image(systemName: "doc.on.doc")
            }
            .buttonStyle(.borderless)
            .controlSize(.small)
            .help("Copy the whole SHA-256")
        }
    }
}

struct ProgramRows: View {
    let program: ProgramView
    var signIn: SignInAction?
    var showsWrites = true

    var body: some View {
        InfoRow(label: "Executable") {
            PathText(path: program.executable)
            if let checksum = program.checksum, !checksum.isEmpty {
                ChecksumLine(checksum: checksum)
            }
        }
        if showsWrites {
            InfoRow(label: "Writes") { Text(program.writesText) }
        }
        if !program.args.isEmpty {
            InfoRow(label: "Arguments") {
                Text(program.args.joined(separator: " ")).font(.callout.monospaced()).textSelection(.enabled)
            }
        }
        if !program.secrets.isEmpty {
            InfoRow(label: "Secrets") {
                ForEach(program.secrets, id: \.name) { secret in
                    HStack(spacing: 6) {
                        Text(secret.name).font(.callout.monospaced())
                        Text("as $\(secret.env)").foregroundStyle(.secondary)
                        if secret.stored {
                            Tag(text: "Stored", tint: .green)
                        } else {
                            Tag(text: "Not stored", tint: .orange)
                        }
                    }
                }
                if let signIn {
                    signInRow(signIn)
                }
            }
        }
    }

    @ViewBuilder private func signInRow(_ signIn: SignInAction) -> some View {
        HStack(spacing: 8) {
            if signIn.working {
                ProgressView().controlSize(.small)
                Text("Enter them on the page in your browser…").font(.subheadline).foregroundStyle(.secondary)
            } else {
                Button("Sign In…", action: signIn.start)
                    .help("Enter its secrets on a page in your browser; they're stored in the Keychain")
                Text("Opens your browser to enter them.").font(.subheadline).foregroundStyle(.secondary)
            }
        }
        .padding(.top, 2)
        if let error = signIn.error { RowError(message: error) }
    }
}
