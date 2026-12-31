import AutonomatorUICore
import SwiftUI

protocol ReviewShown: Reviewable {
    associatedtype Details: View
    var review: Components.Schemas.ReviewView? { get }
    var reviewWarnings: [String] { get }
    @MainActor @ViewBuilder var reviewDetails: Details { get }
}

extension HookView: ReviewShown {
    var reviewWarnings: [String] {
        (warnings ?? []) + [toolsError.map { "Couldn't check which of its tools write: \($0)" }].compactMap { $0 }
    }

    @MainActor var reviewDetails: some View { TrustReviewView(routine: self) }
}

extension StreamView: ReviewShown {
    var reviewWarnings: [String] { [] }

    @MainActor var reviewDetails: some View { StreamReviewRows(stream: self) }
}

extension PageReview: ReviewShown {
    var reviewWarnings: [String] { warnings ?? [] }

    @MainActor var reviewDetails: some View { EmptyView() }
}

struct StreamReviewRows: View {
    let stream: StreamView

    var body: some View {
        if let description = stream.description, !description.isEmpty {
            InfoRow(label: "Watches") { Text(description) }
        }
        if let program = stream.program {
            ProgramRows(program: program, showsWrites: false)
        }
        if let events = stream.events, !events.isEmpty {
            InfoRow(label: "Prints") {
                ForEach(events, id: \._type) { Text($0.label).font(.subheadline) }
            }
        }
        ChangedRow(changes: stream.changes ?? [])
    }
}

struct TurnOnReview<Row: ReviewShown>: View {
    let summary: String?
    @ObservedObject var turnOn: TurnOn<Row>
    @State private var detailsOpen = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let summary, !summary.isEmpty {
                Text(summary).fixedSize(horizontal: false, vertical: true)
            }
            if let review = turnOn.review {
                reviewed(review)
            } else if let loadError = turnOn.loadError {
                RowError(message: loadError)
                Button("Try Again") { Task { await turnOn.load() } }
            } else {
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text("Reading what it can reach…").font(.subheadline).foregroundStyle(.secondary)
                }
            }
        }
    }

    @ViewBuilder private func reviewed(_ review: Row) -> some View {
        ForEach(review.reviewWarnings, id: \.self) { warning in
            Banner(title: "Before you turn it on", message: warning, systemImage: "exclamationmark.triangle.fill")
        }
        if !review.rows.blocking.isEmpty {
            PermissionRows(permissions: review.rows.blocking, granter: turnOn.granter)
        }
        let signIns = review.rows.notSignedIn
        if !signIns.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                ForEach(signIns, id: \.name) { need in
                    HStack(spacing: 8) {
                        Image(systemName: "key.fill").foregroundStyle(.orange)
                        Text("\(need.name) needs signing in").frame(maxWidth: .infinity, alignment: .leading)
                        SignInNeedButton(signIns: turnOn.signIns, need: need)
                    }
                }
                if let signInError = turnOn.signIns.error { RowError(message: signInError) }
                Text("It can be turned on now; it works once signed in.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
        }
        let trusts = review.review?.trusts ?? []
        if !trusts.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                Text(review.review?.trustsTitle ?? "").font(.headline)
                ForEach(trusts, id: \.identity) { row in
                    Label {
                        VStack(alignment: .leading, spacing: 1) {
                            Text(row.title)
                            Text(row.trustedTooText ?? "")
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    } icon: {
                        Image(systemName: row.symbol)
                    }
                }
            }
        }
        DisclosureGroup("Details", isExpanded: $detailsOpen) {
            SettingsCard(nested: true) {
                review.reviewDetails
                ForEach(trusts, id: \.identity) { row in
                    Divider().padding(.leading, SettingsMetrics.rowInset)
                    CardTitle(row.title, systemImage: row.symbol)
                    TrustedTooRows(row: row)
                }
            }
            .padding(.top, 6)
        }
    }
}

struct TrustedTooRows: View {
    let row: DependencyRow

    var body: some View {
        if let app = row.app {
            AppScriptRows(app: app)
        }
        if let stream = row.stream {
            StreamReviewRows(stream: stream)
        }
        if let plugin = row.plugin {
            PluginReviewRows(plugin: plugin)
        }
        if let automation = row.automation {
            TrustReviewView(
                routine: automation,
                error: automation.toolsError.map { "Couldn't check which of its tools write: \($0)" })
        }
        if let dataset = row.dataset {
            DatasetReviewRows(dataset: dataset)
        }
    }
}

struct PluginReviewRows: View {
    let plugin: Components.Schemas.PluginView

    var body: some View {
        ForEach(Array((plugin.reach ?? []).enumerated()), id: \.offset) { _, fact in
            InfoRow(label: fact.label) { PathText(path: fact.text) }
        }
        ChangedRow(changes: plugin.changes ?? [])
    }
}

struct DatasetReviewRows: View {
    let dataset: Components.Schemas.DatasetView

    var body: some View {
        ForEach(Array((dataset.keeps ?? []).enumerated()), id: \.offset) { _, fact in
            InfoRow(label: fact.label) { Text(fact.text) }
        }
        if let script = dataset.migrate {
            InfoRow(label: "Migrate") {
                PathText(path: script.path)
                ChecksumLine(checksum: script.checksum ?? "")
            }
        }
        ChangedRow(changes: dataset.changes ?? [])
    }
}

struct AppScriptRows: View {
    let app: Components.Schemas.AppView

    var body: some View {
        ForEach(
            [("Running", app.runningScript), ("Start", app.start), ("Stop", app.stop)], id: \.0
        ) { label, script in
            InfoRow(label: label) {
                PathText(path: script?.path ?? "")
                ChecksumLine(checksum: script?.checksum ?? "")
            }
        }
        ChangedRow(changes: app.changes ?? [])
    }
}

struct ChangedRow: View {
    let changes: [String]

    var body: some View {
        if !changes.isEmpty {
            InfoRow(label: "Changed") {
                ForEach(changes, id: \.self) { change in
                    Label(change, systemImage: "arrow.triangle.2.circlepath")
                        .font(.subheadline)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }
}

struct TurnOnSheet<Row: ReviewShown>: View {
    @ObservedObject var turnOn: TurnOn<Row>
    let summary: String?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(turnOn.title).font(.title3.weight(.semibold))
            FittingScrollView(maxHeight: 520) {
                TurnOnReview(summary: summary, turnOn: turnOn)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            if let error = turnOn.error { RowError(message: error) }
            if let review = turnOn.review?.review, let unmet = review.unmet, !unmet.isEmpty {
                UnmetRows(title: review.unmetTitle ?? "", unmet: unmet)
            }
            if let text = turnOn.allBelow?.confirm?.text {
                Text(text)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack {
                if turnOn.working { ProgressView().controlSize(.small) }
                Spacer()
                Button("Cancel") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                if let all = turnOn.allBelow {
                    Button(turnOn.confirmTitle(all)) { Task { await turnOn.confirm(allBelowToo: true) } }
                        .disabled(turnOn.review == nil || turnOn.working)
                }
                Button(turnOn.confirmTitle(turnOn.action)) { Task { await turnOn.confirm() } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(turnOn.review == nil || turnOn.action == nil || turnOn.working)
            }
        }
        .padding(20)
        .frame(width: 540)
    }
}

struct UnmetRows: View {
    let title: String
    let unmet: [Components.Schemas.RunStatusReason]

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label(title, systemImage: "hand.raised.fill").foregroundStyle(.orange)
            ForEach(Array(unmet.enumerated()), id: \.offset) { _, need in
                VStack(alignment: .leading, spacing: 1) {
                    Text(need.text)
                    if let fix = need.fix, !fix.isEmpty {
                        Text(fix).foregroundStyle(.secondary)
                    }
                }
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
            }
        }
        .font(.subheadline)
    }
}

struct TurnOnPresenter<Row: ReviewShown>: ViewModifier {
    @ObservedObject var turnOn: TurnOn<Row>
    let summary: String?

    func body(content: Content) -> some View {
        content.sheet(isPresented: $turnOn.showing) { TurnOnSheet(turnOn: turnOn, summary: summary) }
    }
}

struct PermissionRows: View {
    let permissions: [PermissionView]
    @ObservedObject var granter: PermissionGranter

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(permissions, id: \.permission) { need in
                PermissionRow(need: need, granter: granter)
            }
        }
    }
}

struct PermissionRow: View {
    let need: PermissionView
    @ObservedObject var granter: PermissionGranter

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: need.blocks ? "hand.raised.fill" : "checkmark.circle.fill")
                    .foregroundStyle(need.blocks ? Color.orange : Color.green)
                VStack(alignment: .leading, spacing: 1) {
                    Text(need.label).font(.body.weight(need.blocks ? .medium : .regular))
                    Text(need.stateText).font(.subheadline).foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if need.blocks {
                    if granter.granting == need.permission {
                        ProgressView().controlSize(.small)
                    } else {
                        Button("Grant…") { Task { await granter.grant(need.permission) } }
                            .disabled(granter.granting != nil)
                            .help("Ask macOS to allow \(AppInfo.name) \(need.label)")
                    }
                }
            }
            if need.blocks, let note = granter.notes[need.permission] {
                Text(note).font(.subheadline).fixedSize(horizontal: false, vertical: true)
            }
            if let error = granter.errors[need.permission] { RowError(message: error) }
        }
    }
}

struct WontRunBanner: View {
    let wontRun: String?
    let permissions: [PermissionView]
    let granter: PermissionGranter

    var body: some View {
        if let wontRun, !wontRun.isEmpty {
            VStack(alignment: .leading, spacing: 10) {
                Label(wontRun, systemImage: "hand.raised.fill")
                    .font(.headline)
                    .fixedSize(horizontal: false, vertical: true)
                PermissionRows(permissions: permissions.filter(\.blocks), granter: granter)
            }
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(
                Color.orange.opacity(0.1),
                in: RoundedRectangle(cornerRadius: SettingsMetrics.cornerRadius, style: .continuous)
            )
            .overlay(
                RoundedRectangle(cornerRadius: SettingsMetrics.cornerRadius, style: .continuous)
                    .strokeBorder(Color.orange.opacity(0.3)))
        }
    }
}

struct SignInNeedButton: View {
    @ObservedObject var signIns: SignIns
    let need: Components.Schemas.SignInView

    var body: some View {
        if signIns.signingIn == need.name {
            ProgressView().controlSize(.small)
            Text("In your browser…").font(.subheadline).foregroundStyle(.secondary)
        } else if need.signInAction != nil {
            Button("Sign In…") { Task { await signIns.signIn(need) } }
                .disabled(signIns.signingIn != nil)
                .help("Enter what it needs on a page in your browser; it's stored in the Keychain")
        }
    }
}

struct DependenciesCard: View {
    let rows: [DependencyRow]
    @ObservedObject var granter: PermissionGranter
    @ObservedObject var signIns: SignIns
    let openStream: (String) -> Void

    private var shown: [DependencyRow] { rows.filter { $0.permission?.shown ?? true } }

    var body: some View {
        if !shown.isEmpty {
            SettingsCard {
                CardTitle("What it needs", systemImage: "square.stack.3d.up")
                ForEach(shown, id: \.identity) { row in
                    Divider().padding(.leading, SettingsMetrics.rowInset)
                    DependencyRowView(row: row, granter: granter, signIns: signIns, openStream: openStream)
                        .padding(.horizontal, SettingsMetrics.rowInset)
                        .padding(.vertical, 8)
                }
                if let error = signIns.error {
                    RowError(message: error).padding(.horizontal, SettingsMetrics.rowInset).padding(.bottom, 8)
                }
            }
        }
    }
}

struct DependencyRowView: View {
    let row: DependencyRow
    @ObservedObject var granter: PermissionGranter
    let signIns: SignIns
    let openStream: (String) -> Void

    var body: some View {
        if let permission = row.permission {
            PermissionRow(need: permission, granter: granter)
        } else {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                VStack(alignment: .leading, spacing: 1) {
                    HStack(spacing: 6) {
                        if let stream = row.stream {
                            Button(row.name) { openStream(stream.name) }
                                .buttonStyle(.link)
                                .help("Open \(row.name)")
                        } else {
                            Text(row.name)
                        }
                        Tag(text: row.called)
                        if row.off == true { Tag(text: "held closed") }
                    }
                    if let state, !state.isEmpty {
                        Text(state).font(.subheadline).foregroundStyle(.secondary)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if let need = row.signIn, !need.signedIn {
                    SignInNeedButton(signIns: signIns, need: need)
                }
            }
        }
    }

    private var state: String? {
        row.app?.runningText ?? row.stream?.summary ?? row.automation?.summary ?? row.signIn.map {
            $0.unreadable ?? ($0.signedIn ? "Signed in" : "Not signed in")
        }
            ?? row.plugin?.description ?? row.dataset?.description
    }
}

extension DependencyRow {
    var symbol: String {
        if stream != nil { return "antenna.radiowaves.left.and.right" }
        if app != nil { return "app.badge" }
        if plugin != nil { return "puzzlepiece.extension" }
        if automation != nil { return "clock" }
        if dataset != nil { return iconSymbol("database") }
        return "checkmark.shield"
    }
}
