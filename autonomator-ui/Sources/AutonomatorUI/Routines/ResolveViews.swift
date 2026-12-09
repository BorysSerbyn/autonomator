import AutonomatorUICore
import SwiftUI

struct DetailHeader<Controls: View>: View {
    let name: String
    let health: String?
    let running: Bool
    let summary: String?
    let gaps: Int?
    @ViewBuilder let controls: Controls

    var body: some View {
        VStack(alignment: .trailing, spacing: 6) {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .center, spacing: 12) {
                    title
                    Spacer(minLength: 12)
                    HStack(spacing: 12) { controls }
                }
                VStack(alignment: .trailing, spacing: 10) {
                    title.frame(maxWidth: .infinity, alignment: .leading)
                    HStack(spacing: 12) { controls }
                }
            }
            if let gaps {
                HStack(spacing: 5) {
                    Circle().fill(.yellow).frame(width: 7, height: 7)
                    Text(ResolveWords.why(gaps))
                }
                .font(.caption)
                .foregroundStyle(.secondary)
            }
        }
    }

    private var title: some View {
        HStack(alignment: .center, spacing: 12) {
            HealthDot(health: health, running: running, size: 12)
            VStack(alignment: .leading, spacing: 2) {
                Text(name).font(.title2.weight(.semibold))
                if let summary {
                    Text(summary)
                        .font(.subheadline)
                        .foregroundStyle(health == "error" ? Color.red : Color.secondary)
                        .textSelection(.enabled)
                }
            }
        }
    }
}

struct ResolveButton: View {
    let resolve: Resolve

    var body: some View {
        Button(action: resolve.start) {
            Label {
                Text(ResolveWords.button)
            } icon: {
                Circle().fill(.yellow).frame(width: 8, height: 8)
            }
        }
    }
}

struct ResolvePresenter: ViewModifier {
    @ObservedObject var resolve: Resolve
    let gaps: Int
    let can: (String) -> Bool

    func body(content: Content) -> some View {
        content.sheet(item: $resolve.dialog) { dialog in
            switch dialog {
            case .choose: ResolveChoice(resolve: resolve, gaps: gaps, can: can)
            case .catchUp, .dismiss: ResolveConfirm(resolve: resolve, catchUp: dialog == .catchUp, can: can)
            }
        }
    }
}

struct ResolveChoice: View {
    @ObservedObject var resolve: Resolve
    let gaps: Int
    let can: (String) -> Bool
    @State private var explained = false

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(alignment: .top, spacing: 12) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .font(.system(size: 26))
                    .foregroundStyle(.yellow)
                VStack(alignment: .leading, spacing: 4) {
                    Text("Resolve missed occurrences of \(resolve.name)").font(.headline)
                    Text("\(ResolveWords.count(gaps)): they're why \(resolve.name) is yellow.")
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            DisclosureGroup("What's the difference?", isExpanded: $explained) {
                VStack(alignment: .leading, spacing: 10) {
                    explanation("Catch Up", ResolveWords.catchUp)
                    explanation("Dismiss", ResolveWords.dismiss)
                }
                .padding(.top, 8)
            }
            HStack {
                Spacer()
                Button("Cancel") { resolve.dialog = nil }
                    .keyboardShortcut(.cancelAction)
                Button("Dismiss…") { Task { await resolve.show(.dismiss) } }
                    .disabled(!can("dismiss"))
                Button("Catch Up…") { Task { await resolve.show(.catchUp) } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!can("catch-up"))
            }
        }
        .padding(20)
        .frame(width: 540)
    }

    private func explanation(_ title: String, _ text: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.subheadline.weight(.semibold))
            Text(text)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

struct ResolveConfirm: View {
    @ObservedObject var resolve: Resolve
    let catchUp: Bool
    let can: (String) -> Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 4) {
                Text("\(catchUp ? "Catch up" : "Dismiss") missed occurrences of \(resolve.name)").font(.headline)
                Text(catchUp ? ResolveWords.catchUp : "\(ResolveWords.dismiss) It can't be undone.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let gaps = resolve.gaps {
                GapTable(gaps: gaps)
            } else if resolve.error == nil {
                ProgressView().controlSize(.small)
            }
            if resolve.left > 0 {
                Label(
                    "\(resolve.left) more \(resolve.left == 1 ? "stays" : "stay") missed after these: catch up again once they're done.",
                    systemImage: "exclamationmark.triangle.fill"
                )
                .font(.subheadline)
                .foregroundStyle(.orange)
                .fixedSize(horizontal: false, vertical: true)
            }
            if let error = resolve.error { RowError(message: error) }
            HStack {
                if resolve.working { ProgressView().controlSize(.small) }
                Spacer()
                Button("Cancel") { resolve.dialog = nil }
                    .keyboardShortcut(.cancelAction)
                Button(confirm, role: catchUp ? nil : .destructive) { Task { await resolve.confirm() } }
                    .keyboardShortcut(.defaultAction)
                    .disabled((resolve.gaps ?? []).isEmpty || resolve.working || !can(catchUp ? "catch-up" : "dismiss"))
            }
        }
        .padding(20)
        .frame(width: 540)
    }

    private var confirm: String {
        guard catchUp else { return "Dismiss All" }
        return resolve.gaps.map { "Catch Up \($0.count)" } ?? "Catch Up"
    }
}

struct GapTable: View {
    let gaps: [Gap]

    var body: some View {
        Table(gaps) {
            TableColumn("Due") { gap in
                Text(gap.at.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).hour().minute()))
                    .monospacedDigit()
            }
            .width(150)
            TableColumn("Outcome") { gap in OutcomeTag(outcome: gap.outcome?.rawValue ?? "not run yet") }
                .width(96)
            TableColumn("Why") { gap in
                Text(gap.reason ?? "").foregroundStyle(.secondary).help(gap.reason ?? "")
            }
        }
        .tableStyle(.bordered(alternatesRowBackgrounds: true))
        .frame(height: min(CGFloat(gaps.count) * 24 + 30, 210))
    }
}

struct CatchingUpCard: View {
    let progress: CatchingUp

    var body: some View {
        SettingsCard {
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 6) {
                    ProgressView().controlSize(.small)
                    Text("Catching up").font(.headline)
                }
                Text(ResolveWords.progress(progress)).font(.subheadline).foregroundStyle(.secondary)
                ProgressView(
                    value: Double(progress.done + progress.failed),
                    total: Double(max(progress.done + progress.failed + progress.left, 1))
                )
                .progressViewStyle(.linear)
            }
            .padding(.horizontal, SettingsMetrics.rowInset)
            .padding(.vertical, 12)
        }
    }
}

struct EachRunRow: View {
    let eachRun: String?
    let window: String?

    var body: some View {
        if let words = ResolveWords.eachRun(eachRun, window: window) {
            InfoRow(label: "Each run") {
                Text(words.words)
                Text(words.detail)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }
}
