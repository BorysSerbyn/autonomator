import AutomatorUICore
import SwiftUI

/// When a gap was due, with its weekday (they're about days): "Wed, Nov 18
/// at 17:00" (as the locale has it).
private func due(_ date: Date) -> String {
    date.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).hour().minute())
}

/// Resolve Missed Occurrences…, beside Run Now and Pause while there are
/// any: its yellow dot is the screen's, and says why.
struct ResolveButton: View {
    @ObservedObject var resolve: Resolve
    let gaps: Int

    var body: some View {
        Button(action: resolve.start) {
            Label {
                Text(ResolveWords.button)
            } icon: {
                Circle().fill(.yellow).frame(width: 8, height: 8)
                    .overlay(Circle().strokeBorder(Color.primary.opacity(0.15), lineWidth: 0.5))
            }
        }
        .help(ResolveWords.why(gaps))
    }
}

/// Why it's yellow, under the controls: the missed occurrences Resolve
/// Missed Occurrences… is for.
struct ResolveNote: View {
    let gaps: Int

    var body: some View {
        HStack(spacing: 5) {
            Circle().fill(.yellow).frame(width: 7, height: 7)
            Text(ResolveWords.why(gaps))
        }
        .font(.caption)
        .foregroundStyle(.secondary)
    }
}

/// Opens Resolve Missed Occurrences… as a sheet.
struct ResolvePresenter: ViewModifier {
    @ObservedObject var resolve: Resolve
    let can: (String) -> Bool

    func body(content: Content) -> some View {
        content.sheet(isPresented: $resolve.showing) { ResolveSheet(resolve: resolve, can: can) }
    }
}

/// Resolve Missed Occurrences…: Catch Up or Dismiss, set against each
/// other, with what each does folded under them; each then has its own
/// step: what it takes, in a small table (all of them: nothing to pick),
/// and its confirm.
struct ResolveSheet: View {
    @ObservedObject var resolve: Resolve
    let can: (String) -> Bool
    @State private var explained = false

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            switch resolve.step {
            case .choose: choice
            case .catchUp: catchUp
            case .dismiss: dismiss
            }
            if let error = resolve.loadError { RowError(message: error) }
            if let error = resolve.error { RowError(message: error) }
            buttons
        }
        .padding(20)
        .frame(width: 540)
    }

    // MARK: The choice

    @ViewBuilder private var choice: some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.system(size: 26))
                .foregroundStyle(.yellow)
            VStack(alignment: .leading, spacing: 4) {
                Text("Resolve missed occurrences of \(resolve.name)").font(.headline)
                Group {
                    if let gaps = resolve.gaps, let oldest = gaps.first {
                        Text(
                            "\(ResolveWords.count(gaps.count)), the oldest \(due(oldest.at)): they're why \(resolve.name) is yellow. Catch them up, or dismiss them."
                        )
                    } else if resolve.gaps != nil {
                        Text("Nothing is missed any more.")
                    } else if resolve.loadError == nil {
                        Text("Reading what was missed…")
                    }
                }
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            }
        }
        if !can("catch-up") && can("dismiss") {
            Label("A catch-up is under way: it can be caught up again once it's done.", systemImage: "clock")
                .font(.subheadline)
                .foregroundStyle(.secondary)
        }
        DisclosureGroup("What's the difference?", isExpanded: $explained) {
            VStack(alignment: .leading, spacing: 10) {
                explanation("Catch Up", ResolveWords.catchUp, systemImage: "arrow.clockwise")
                explanation("Dismiss", ResolveWords.dismiss, systemImage: "checkmark.circle")
            }
            .padding(.top, 8)
        }
    }

    private func explanation(_ title: String, _ text: String, systemImage: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: systemImage).foregroundStyle(.secondary).frame(width: 16)
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.subheadline.weight(.semibold))
                Text(text)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    // MARK: Each one's own step

    @ViewBuilder private var catchUp: some View {
        stepTitle("Catch up \(resolve.name)", ResolveWords.catchUp)
        if let plan = resolve.plan {
            GapTable(gaps: plan.gaps)
            if plan.left > 0 {
                Label(
                    "\(plan.left) more \(plan.left == 1 ? "stays" : "stay") missed after these: catch up again once they're done.",
                    systemImage: "exclamationmark.triangle.fill"
                )
                .font(.subheadline)
                .foregroundStyle(.orange)
                .fixedSize(horizontal: false, vertical: true)
            }
        } else if resolve.loadError == nil {
            reading("Reading what it would catch up…")
        }
    }

    @ViewBuilder private var dismiss: some View {
        stepTitle(
            "Dismiss \(ResolveWords.count(resolve.gaps?.count ?? 0))",
            "\(ResolveWords.dismiss) It can't be undone.")
        if let gaps = resolve.gaps {
            GapTable(gaps: gaps)
        } else if resolve.loadError == nil {
            reading("Reading what was missed…")
        }
    }

    private func stepTitle(_ title: String, _ text: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.headline)
            Text(text)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func reading(_ text: String) -> some View {
        HStack(spacing: 8) {
            ProgressView().controlSize(.small)
            Text(text).font(.subheadline).foregroundStyle(.secondary)
        }
    }

    // MARK: Buttons

    private var buttons: some View {
        HStack {
            if resolve.step != .choose {
                Button {
                    Task { await resolve.choose(.choose) }
                } label: {
                    Label("Back", systemImage: "chevron.left")
                }
                .disabled(resolve.working)
            }
            if resolve.working { ProgressView().controlSize(.small) }
            Spacer()
            Button("Cancel") { resolve.showing = false }
                .keyboardShortcut(.cancelAction)
            switch resolve.step {
            case .choose:
                Button("Dismiss…") { Task { await resolve.choose(.dismiss) } }
                    .disabled(!can("dismiss"))
                    .help("Count them all as done, without running them")
                Button("Catch Up…") { Task { await resolve.choose(.catchUp) } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!can("catch-up"))
                    .help("Run them as they would have run when they were due")
            case .catchUp:
                let count = resolve.plan?.gaps.count ?? 0
                Button(count > 0 ? "Catch Up \(count)" : "Catch Up") { Task { await resolve.confirm() } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(count == 0 || resolve.working || !can("catch-up"))
            case .dismiss:
                Button("Dismiss All", role: .destructive) { Task { await resolve.confirm() } }
                    .keyboardShortcut(.defaultAction)
                    .disabled((resolve.gaps ?? []).isEmpty || resolve.working || !can("dismiss"))
            }
        }
    }
}

/// Gaps in a small table that scrolls: when each was due, how its latest
/// run ended and why. Nothing in it can be picked.
struct GapTable: View {
    let gaps: [Gap]

    var body: some View {
        Table(gaps) {
            TableColumn("Due") { gap in Text(due(gap.at)).monospacedDigit() }
                .width(150)
            TableColumn("Outcome") { gap in
                // None: a backfilled occurrence not run yet.
                OutcomeTag(outcome: gap.outcome?.rawValue ?? "not run yet")
            }
            .width(96)
            TableColumn("Why") { gap in
                Text(gap.reason ?? "").foregroundStyle(.secondary).help(gap.reason ?? "")
            }
        }
        .tableStyle(.bordered(alternatesRowBackgrounds: true))
        .frame(height: min(CGFloat(gaps.count) * 24 + 30, 210))
    }
}

/// A catch-up under way, from run status: how far it got, and Stop.
struct CatchingUpCard: View {
    let progress: CatchingUp
    @ObservedObject var pending: PendingAction
    let canStop: Bool
    let stop: () -> Void

    var body: some View {
        SettingsCard {
            HStack(alignment: .center, spacing: 12) {
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 6) {
                        ProgressView().controlSize(.small)
                        Text("Catching up").font(.headline)
                    }
                    Text(ResolveWords.progress(progress)).font(.subheadline).foregroundStyle(.secondary)
                    ProgressView(value: fraction).progressViewStyle(.linear)
                }
                Button(role: .destructive, action: stop) {
                    PendingLabel(pending: pending, actions: ["stop"], title: "Stop", systemImage: "stop.fill")
                }
                .disabled(!canStop || pending.busy)
                .help("Stop the catch-up: what it hasn't run stays missed")
            }
            .padding(.horizontal, SettingsMetrics.rowInset)
            .padding(.vertical, 12)
        }
    }

    private var fraction: Double {
        let taken = progress.done + progress.failed + progress.left
        return taken == 0 ? 0 : Double(progress.done + progress.failed) / Double(taken)
    }
}

/// How its runs relate, in words, and (when they stand alone) how many
/// occurrences are missed: rows of its Status card.
struct EachRunRows: View {
    let eachRun: String?
    let window: String?
    let gaps: Int

    var body: some View {
        if let words = ResolveWords.eachRun(eachRun, window: window) {
            InfoRow(label: "Each run") {
                Text(words.words)
                Text(words.detail)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if gaps > 0 {
                InfoRow(label: "Missed") {
                    HStack(spacing: 6) {
                        Circle().fill(.yellow).frame(width: 8, height: 8)
                        Text("\(ResolveWords.count(gaps)): why it's yellow")
                    }
                }
            }
        }
    }
}
