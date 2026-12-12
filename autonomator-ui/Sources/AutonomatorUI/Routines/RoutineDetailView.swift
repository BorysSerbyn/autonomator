import AutonomatorUICore
import SwiftUI

struct RoutineDetailView: View {
    @ObservedObject var model: RoutineModel
    let openStream: (String) -> Void
    @State private var confirmingDelete = false
    @State private var firing = false

    var body: some View {
        ScrollViewReader { scroller in
            content
                .onChange(of: model.shownRun) { scrollToShownRun(scroller) }
                .onChange(of: model.runs?.count) { scrollToShownRun(scroller) }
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
                if let progress = model.catchingUp {
                    CatchingUpCard(progress: progress)
                }
                if let error = model.actionError { RowError(message: error) }
                ExportLogsStatus(report: model.bugReport)
                if let error = model.loadError, model.detail == nil {
                    Banner(
                        title: "Couldn't read \(model.name)", message: error, systemImage: "xmark.octagon.fill",
                        tint: .red)
                }
                if let detail = model.detail {
                    PermissionsBanner(name: model.name, permissions: detail.permissions ?? [], granter: model.granter)
                }
                Picker("Show", selection: $model.tab) {
                    ForEach(model.tabs) { tab in
                        Text(tab.rawValue).tag(tab).disabled(model.detail?.offers(tab: tab.rawValue) != true)
                    }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .modifier(ResolvePresenter(resolve: model.resolve, gaps: model.gaps, can: model.can))
                .frame(maxWidth: 420)
                .frame(maxWidth: .infinity)
                switch model.tab {
                case .overview: RoutineOverview(model: model, openStream: openStream)
                case .runs: RoutineRunsView(model: model)
                case .memories: RoutineMemoriesView(model: model)
                case .settings: RoutineSettingsView(model: model)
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
        .alert("Delete \(model.name)?", isPresented: $confirmingDelete) {
            Button("Delete", role: .destructive) { model.delete() }
            Button("Cancel", role: .cancel) {}
        } message: {
            if model.isProgram {
                Text("Its copy, settings, trust and secrets are deleted. Its run history and data folder are kept.")
            } else {
                Text("Its file, settings, trust and memories are deleted. Its run history is kept.")
            }
        }
        .sheet(isPresented: $firing) { FireSheet(model: model) }
    }

    private var header: some View {
        DetailHeader(
            name: model.name, health: model.health, running: model.pulsing, summary: model.summary,
            gaps: model.resolvable ? model.gaps : nil
        ) {
            controls.disabled(model.working || model.detail == nil)
        }
    }

    @ViewBuilder private var controls: some View {
        if model.running {
            Button(role: .destructive, action: model.stop) {
                PendingLabel(pending: model.pending, actions: ["stop"], title: "Stop", systemImage: "stop.fill")
            }
            .offered(
                model.can("stop"), on: model.detail,
                help: "Stop the run in progress (or waiting for its turn); it's recorded as stopped")
        } else if model.detail?.on != nil {
            Button {
                firing = true
            } label: {
                Label("Fire…", systemImage: "bolt.fill")
            }
            .offered(
                model.can("fire") || model.can("fire-dry-run"), on: model.detail,
                help: "Fire with a sample event: run it now, as a dry run or for real, as its stream's event would")
        } else {
            Menu {
                Button("Dry Run", action: model.dryRun)
                    .offered(
                        model.can("dry-run"), on: model.detail,
                        help: model.detail?.program?.dryRunText
                            ?? "Run it with every write intercepted: nothing is posted or changed")
                if let program = model.detail?.program {
                    Divider()
                    Text(program.dryRunText)
                    Text(ProgramView.dryRunTrust)
                }
            } label: {
                PendingLabel(
                    pending: model.pending, actions: ["run", "dry-run"], title: "Run Now", systemImage: "play.fill")
            } primaryAction: {
                if model.can("run") { model.runNow() }
            }
            .fixedSize()
            .offered(model.can("run") || model.can("dry-run"), on: model.detail, help: runHelp)
        }
        if model.resolvable {
            ResolveButton(resolve: model.resolve)
        }
        if let detail = model.detail {
            let when = detail.on == nil ? "on its schedule" : "on its events"
            StateToggle(
                row: detail, pending: model.pending, turnOnTitle: TurnOn.title(trusted: detail.trusted),
                turnOnHelp: detail.trusted
                    ? "Turn it on again: it runs \(when)" : "Review what it can reach, then turn it on",
                pauseHelp: "Turn it off: it no longer runs \(when)",
                resumeHelp: "Turn it on again: it runs \(when)", turnOn: model.startTurnOn, setPaused: model.setPaused)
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
        let when = detail.on.map { "It runs when \($0.phrase)." } ?? detail.scheduleText.map { "Runs: \($0)." }
        return [detail.description, when].compactMap { $0 }.joined(separator: " ")
    }

    private var runHelp: String {
        guard let program = model.detail?.program else {
            return "Run it now, in the background. The arrow offers a dry run."
        }
        return "Run it now, in the background. The arrow offers a dry run: \(program.dryRunText)"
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
                if let on = detail.on {
                    SettingsCard { RoutineTrigger(detail: detail, on: on, openStream: openStream) }
                }
                SettingsCard { RoutineAccess(model: model, detail: detail) }
                PermissionsCard(permissions: detail.permissions ?? [], granter: model.granter)
            }
        }
    }

    @ViewBuilder private var status: some View {
        CardTitle("Status", systemImage: "waveform.path.ecg")
        Divider().padding(.leading, SettingsMetrics.rowInset)
        if let problem = model.detail?.problem ?? model.entry?.problem, !problem.isEmpty {
            InfoRow(label: "Can't run") { RowError(message: problem) }
        }
        InfoRow(label: "Last run") {
            if let last = model.entry?.lastRun ?? model.detail?.lastRun {
                HStack(spacing: 6) {
                    Text(Formats.when(last.startedAt))
                    OutcomeTag(outcome: last.outcome.rawValue)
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
        if model.detail?.on == nil {
            InfoRow(label: "Next run") {
                if let next = model.entry?.nextRunAt ?? model.detail?.next {
                    Text(Formats.when(next))
                } else {
                    Text("None").foregroundStyle(.secondary)
                }
            }
        }
        EachRunRow(eachRun: model.detail?.eachRunName, window: model.detail?.catchUpWindow)
        Spacer().frame(height: 4)
    }
}

struct RoutineAccess: View {
    @ObservedObject var model: RoutineModel
    let detail: HookView

    var body: some View {
        DisclosureRow(
            open: model.accessOpen, help: model.isProgram ? "what it runs" : "what it can reach",
            toggle: model.toggleAccess
        ) {
            Image(systemName: "lock.shield").foregroundStyle(.secondary).frame(width: 16)
            Text(model.isProgram ? "What it runs" : "What it can reach").font(.headline)
            Spacer(minLength: 8)
            if detail.trusted {
                Tag(text: "Trusted", tint: .green)
            } else {
                Tag(text: "Not trusted", tint: .orange)
            }
        }
        if model.accessOpen {
            Divider().padding(.leading, SettingsMetrics.rowInset)
            review
        }
    }

    private var review: TrustReviewView {
        let surface = model.trustReview
        var view = TrustReviewView(
            servers: surface?.servers ?? detail.servers, tools: surface?.tools ?? detail.tools,
            builtinTools: surface?.builtinTools ?? detail.builtinTools, folder: surface?.folder ?? detail.folder,
            program: model.trustReview?.program ?? detail.program,
            review: model.trustReview, error: model.trustError, trust: nil, working: model.working)
        guard model.can("sign-in") else { return view }
        view.signIn = SignInAction(working: model.signingIn, error: model.signInError, start: model.signIn)
        return view
    }
}

struct TrustReviewView: View {
    let servers: [String]
    let tools: [String]
    let builtinTools: [String]
    let folder: String?
    let program: ProgramView?
    let review: HookView?
    let error: String?
    let trust: (() -> Void)?
    var working = false
    var actionTitle = "Trust"
    var note: String? = "Trusting it lets it run for real with what's listed above. Dry runs never need it."
    var programNote = "Trusting it lets this executable run, dry runs included."
    var signIn: SignInAction?

    init(
        servers: [String], tools: [String], builtinTools: [String]?, folder: String?, program: ProgramView? = nil,
        review: HookView?, error: String?, trust: (() -> Void)?, working: Bool = false
    ) {
        self.servers = servers
        self.tools = tools
        self.builtinTools = builtinTools ?? []
        self.folder = folder
        self.program = program
        self.review = review
        self.error = error
        self.trust = trust
        self.working = working
    }

    init(
        review: HookView, error: String?, trust: (() -> Void)?, working: Bool = false, actionTitle: String,
        note: String?
    ) {
        self.init(
            servers: review.servers, tools: review.tools, builtinTools: review.builtinTools,
            folder: review.folder, program: review.program, review: review, error: error, trust: trust,
            working: working)
        self.actionTitle = actionTitle
        self.note = note
    }

    var body: some View {
        if let program {
            ProgramRows(program: program, signIn: signIn)
        } else {
            InfoRow(label: "Servers") { names(servers) }
            InfoRow(label: "Tools") {
                names(tools, marked: writes)
                if !writes.isEmpty {
                    Text("Tinted tools write (they're intercepted in dry runs).")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
            }
            if !builtinTools.isEmpty {
                InfoRow(label: "Built-in tools") { names(builtinTools) }
            }
        }
        if program == nil, let folder, !folder.isEmpty {
            InfoRow(label: "Folder") {
                Text(folder).font(.callout.monospaced()).textSelection(.enabled)
            }
        }
        if let changes = review?.changes, !changes.isEmpty {
            InfoRow(label: "Changed") {
                ForEach(changes, id: \.self) { change in
                    Label(change, systemImage: "arrow.triangle.2.circlepath")
                        .font(.subheadline)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        if let error {
            RowError(message: error)
                .padding(.horizontal, SettingsMetrics.rowInset)
                .padding(.bottom, 8)
        }
        if let trust {
            Divider().padding(.leading, SettingsMetrics.rowInset)
            HStack(spacing: 12) {
                if let note = program == nil ? note : programNote {
                    Text(note)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 8)
                Button(actionTitle, action: trust)
                    .keyboardShortcut(.defaultAction)
                    .disabled(working || review == nil)
            }
            .padding(.horizontal, SettingsMetrics.rowInset)
            .padding(.vertical, 12)
        }
    }

    private var writes: Set<String> {
        Set((review?.checkedTools ?? []).filter { !$0.readOnly }.map(\.name))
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

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            SettingsCard {
                CardTitle("Settings", systemImage: "slider.horizontal.3")
                SettingRows(entries: entries, errors: model.errors, set: model.set, reset: model.reset)
            }
            if let detail = model.detail {
                SettingsCard { ProgramFile(detail: detail) }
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
    let path: String
    var folder: String?
    let source: String
    let update: String

    init(detail: HookView) {
        let program = detail.program != nil
        self.init(
            title: program ? "Program file" : "Prompt file", description: detail.description, path: detail.path,
            folder: program ? detail.folder : nil, source: detail.source ?? "",
            update: "\(AppInfo.command) routines update \(detail.name) --from <file>")
        model = program ? nil : detail.agentModel ?? detail.model ?? "The backend's default"
    }

    init(title: String, description: String?, path: String, folder: String? = nil, source: String, update: String) {
        self.title = title
        self.description = description
        self.path = path
        self.folder = folder
        self.source = source
        self.update = update
    }

    var body: some View {
        CardTitle(title, systemImage: "doc.text")
        Divider().padding(.leading, SettingsMetrics.rowInset)
        if let description, !description.isEmpty {
            InfoRow(label: "Description") {
                Text(description).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            }
        }
        if let model {
            InfoRow(label: "Model") { Text(model) }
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
            Text("Read-only here. Update it from a terminal (`\(update)`).")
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
            InfoRow(label: "Writes") {
                Text(program.writes ? "Yes: a dry run passes it --dry-run" : "No: a dry run runs it as it is")
            }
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
