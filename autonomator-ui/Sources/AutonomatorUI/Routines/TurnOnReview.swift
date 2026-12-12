import AutonomatorUICore
import SwiftUI

struct TurnOnReview: View {
    let summary: String?
    let review: HookView?
    let loadError: String?
    let retry: () -> Void
    var signingIn: String?
    var signInError: String?
    let signIn: (_ name: String, _ kind: String) -> Void
    var granter: PermissionGranter?
    @State private var detailsOpen = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let summary, !summary.isEmpty {
                Text(summary).fixedSize(horizontal: false, vertical: true)
            }
            if let review {
                reviewed(review)
            } else if let loadError {
                RowError(message: loadError)
                Button("Try Again", action: retry)
            } else {
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text("Reading what it can reach…").font(.subheadline).foregroundStyle(.secondary)
                }
            }
        }
    }

    @ViewBuilder private func reviewed(_ review: HookView) -> some View {
        ForEach(review.warnings ?? [], id: \.self) { warning in
            Banner(title: "Before you turn it on", message: warning, systemImage: "exclamationmark.triangle.fill")
        }
        if let granter, !(review.permissions ?? []).blocking.isEmpty {
            PermissionRows(permissions: (review.permissions ?? []).blocking, granter: granter)
        }
        if let signIns = review.signIns, !signIns.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                ForEach(signIns, id: \.self) { need in
                    let name = need.name
                    HStack(spacing: 8) {
                        Image(systemName: "key.fill").foregroundStyle(.orange)
                        Text("\(name) needs signing in").frame(maxWidth: .infinity, alignment: .leading)
                        if signingIn == name {
                            ProgressView().controlSize(.small)
                            Text("In your browser…").font(.subheadline).foregroundStyle(.secondary)
                        } else {
                            Button("Sign In…") { signIn(name, need.kind.rawValue) }
                                .disabled(signingIn != nil)
                                .help("Enter what it needs on a page in your browser; it's stored in the Keychain")
                        }
                    }
                }
                if let signInError { RowError(message: signInError) }
                Text("It can be turned on now; it works once signed in.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
        }
        if let stream = review.stream, stream.trustedToo == true {
            Label(
                "Its stream, \(stream.name), is trusted with it: it's what tells \(review.name) something happened.",
                systemImage: "antenna.radiowaves.left.and.right"
            )
            .font(.subheadline)
            .fixedSize(horizontal: false, vertical: true)
        }
        ForEach(review.appsTrustedToo, id: \.name) { app in
            Label(
                "Its app, \(app.name), is trusted with it: its scripts check whether it's running, start it and stop it.",
                systemImage: "app.badge"
            )
            .font(.subheadline)
            .fixedSize(horizontal: false, vertical: true)
        }
        if let stream = review.stream, !stream.trusted, stream.trustedToo != true {
            RowError(
                message:
                    "It listens to \(stream.name): \(stream.untrusted ?? "no such stream"). It hears nothing until there is one."
            )
        }
        if let error = review.toolsError, !error.isEmpty {
            RowError(message: "Couldn't check which of its tools write: \(error)")
        }
        DisclosureGroup("Details", isExpanded: $detailsOpen) {
            SettingsCard(nested: true) {
                TrustReviewView(review: review, error: nil, trust: nil, actionTitle: "", note: nil)
                if let stream = review.stream, stream.trustedToo == true, let program = stream.program {
                    Divider().padding(.leading, SettingsMetrics.rowInset)
                    CardTitle("Its stream, \(stream.name)", systemImage: "antenna.radiowaves.left.and.right")
                    if let description = stream.description, !description.isEmpty {
                        InfoRow(label: "Watches") { Text(description) }
                    }
                    ProgramRows(program: program, showsWrites: false)
                    if let events = stream.events, !events.isEmpty {
                        InfoRow(label: "Prints") {
                            ForEach(events, id: \._type) { Text($0.label).font(.subheadline) }
                        }
                    }
                    ChangedRow(changes: stream.changes ?? [])
                }
                ForEach(review.appsTrustedToo, id: \.name) { app in
                    Divider().padding(.leading, SettingsMetrics.rowInset)
                    CardTitle("Its app, \(app.name)", systemImage: "app.badge")
                    InfoRow(label: "Running") {
                        PathText(path: app.runningScript?.path ?? "")
                        ChecksumLine(checksum: app.runningScript?.checksum ?? "")
                    }
                    InfoRow(label: "Start") {
                        PathText(path: app.start?.path ?? "")
                        ChecksumLine(checksum: app.start?.checksum ?? "")
                    }
                    InfoRow(label: "Stop") {
                        PathText(path: app.stop?.path ?? "")
                        ChecksumLine(checksum: app.stop?.checksum ?? "")
                    }
                    ChangedRow(changes: app.changes ?? [])
                }
            }
            .padding(.top, 6)
        }
    }
}

struct ChangedRow: View {
    let changes: [String]

    var body: some View {
        if !changes.isEmpty {
            InfoRow(label: "Changed") {
                ForEach(changes, id: \.self) { Text($0).font(.subheadline) }
            }
        }
    }
}

struct TurnOnSheet: View {
    @ObservedObject var turnOn: TurnOn
    let summary: String?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Turn on \(turnOn.name)").font(.title3.weight(.semibold))
            FittingScrollView(maxHeight: 520) {
                TurnOnReview(
                    summary: summary, review: turnOn.review, loadError: turnOn.loadError,
                    retry: { Task { await turnOn.load() } }, signingIn: turnOn.signingIn,
                    signInError: turnOn.signInError,
                    signIn: { name, kind in Task { await turnOn.signIn(name, kind: kind) } },
                    granter: turnOn.granter
                )
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            if let error = turnOn.error { RowError(message: error) }
            if let wontRun = (turnOn.review?.permissions ?? []).wontRunText {
                Label(wontRun, systemImage: "hand.raised.fill")
                    .font(.subheadline)
                    .foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack {
                if turnOn.working { ProgressView().controlSize(.small) }
                Spacer()
                Button("Cancel") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                Button(turnOn.review?.confirmTitle ?? "Trust and Turn On") { Task { await turnOn.confirm() } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(turnOn.review == nil || turnOn.working)
            }
        }
        .padding(20)
        .frame(width: 540)
    }
}

struct TurnOnPresenter: ViewModifier {
    @ObservedObject var turnOn: TurnOn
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
                VStack(alignment: .leading, spacing: 4) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Image(systemName: need.blocking ? "hand.raised.fill" : "checkmark.circle.fill")
                            .foregroundStyle(need.blocking ? Color.orange : Color.green)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(need.label).font(.body.weight(need.blocking ? .medium : .regular))
                            Text([need.reason, need.stateText].filter { !$0.isEmpty }.joined(separator: " · "))
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        if need.blocking {
                            if granter.granting == need.permission {
                                ProgressView().controlSize(.small)
                            } else {
                                Button("Grant…") { Task { await granter.grant(need.permission) } }
                                    .disabled(granter.granting != nil)
                                    .help("Ask macOS to allow \(AppInfo.name) \(need.label)")
                            }
                        }
                    }
                    if need.blocking, let note = granter.notes[need.permission] {
                        Text(note).font(.subheadline).fixedSize(horizontal: false, vertical: true)
                    }
                    if let error = granter.errors[need.permission] { RowError(message: error) }
                }
            }
        }
    }
}

struct PermissionsBanner: View {
    let name: String
    let permissions: [PermissionView]
    let granter: PermissionGranter

    var body: some View {
        let blocking = permissions.blocking
        if !blocking.isEmpty {
            VStack(alignment: .leading, spacing: 10) {
                Label(
                    blocking.count == 1 ? "\(name) needs a permission" : "\(name) needs permissions",
                    systemImage: "hand.raised.fill"
                )
                .font(.headline)
                if let wontRun = permissions.wontRunText {
                    Text(wontRun).font(.subheadline).foregroundStyle(.secondary)
                }
                PermissionRows(permissions: blocking, granter: granter)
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

struct PermissionsCard: View {
    let permissions: [PermissionView]
    let granter: PermissionGranter

    var body: some View {
        let shown = permissions.filter(\.shown)
        if !shown.isEmpty {
            SettingsCard {
                CardTitle("Permissions", systemImage: "hand.raised")
                Divider().padding(.leading, SettingsMetrics.rowInset)
                PermissionRows(permissions: shown, granter: granter)
                    .padding(.horizontal, SettingsMetrics.rowInset)
                    .padding(.vertical, 10)
            }
        }
    }
}
