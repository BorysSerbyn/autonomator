import AutonomatorUICore
import SwiftUI

struct FireSheet: View {
    @ObservedObject var model: RoutineModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Fire \(model.name) with a sample event").font(.headline)
            Text(
                "One event as its stream would print it: an id, a type, and optionally at and data. It runs whatever its staleness and rate."
            )
            .font(.subheadline)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
            TextEditor(text: $model.sampleEvent)
                .font(.callout.monospaced())
                .autocorrectionDisabled()
                .frame(minHeight: 130)
                .padding(4)
                .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(Color.primary.opacity(0.15)))
            if let extra = model.detail?.extra {
                ExtraField(extra: extra, text: $model.extraText)
            }
            if let note = model.detail?.fireNote {
                Text(note).font(.subheadline).foregroundStyle(.secondary)
            }
            result
            HStack {
                if let dryRun = model.firing {
                    ProgressView().controlSize(.small)
                    Text(dryRun ? "Dry run going…" : "Running…").font(.subheadline).foregroundStyle(.secondary)
                }
                Spacer()
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                    .help("Close this; a run going carries on, and a real one shows in Runs")
                Group {
                    Button("Dry Run") { model.fire(dryRun: true) }
                        .offered(
                            model.can("fire-dry-run"), on: model.detail,
                            help: model.detail?.fireNote ?? "")
                    Button("Fire") { model.fire(dryRun: false) }
                        .keyboardShortcut(.defaultAction)
                        .offered(
                            model.can("fire"), on: model.detail,
                            help: "Run it for real on this event; it needs trusting")
                }
                .disabled(model.firing != nil)
            }
        }
        .padding(20)
        .frame(width: 520)
    }

    @ViewBuilder private var result: some View {
        if let error = model.fireError {
            RowError(message: error)
        } else if let output = model.fireResult {
            FittingScrollView(maxHeight: 320) {
                VStack(alignment: .leading, spacing: 8) {
                    HStack(spacing: 6) {
                        Text("How it went").font(.subheadline.weight(.semibold)).foregroundStyle(.secondary)
                        if let outcome = output.outcome { Tag(text: outcome) }
                        if output.dryRun == true { Tag(text: "dry run", tint: .blue) }
                    }
                    if let text = output.text ?? output.reason, !text.isEmpty {
                        Text(verbatim: text).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
                            .withCopyButton(text)
                    }
                    if let program = output.program {
                        ProgramRunView(run: program, finishedAt: nil)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }
}

struct RoutineTrigger: View {
    let detail: HookView
    let on: Components.Schemas.On
    let openStream: (String) -> Void
    @State private var open = false

    private func toggle() { withAnimation { open.toggle() } }

    private var title: String { detail.triggerTitle ?? "" }

    private var stream: StreamView? { detail.dependencies.compactMap(\.stream).first }

    var body: some View {
        DisclosureRow(open: open, help: title.lowercased(), toggle: toggle) {
            Image(systemName: "bolt").foregroundStyle(.secondary).frame(width: 16)
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.headline)
                Text(detail.when).font(.subheadline).foregroundStyle(.secondary)
            }
            Spacer(minLength: 8)
            if let stream { StreamState(stream: stream) }
        }
        if open {
            Divider().padding(.leading, SettingsMetrics.rowInset)
            InfoRow(label: "Stream") {
                HStack(spacing: 6) {
                    Button(on.stream) { openStream(on.stream) }
                        .buttonStyle(.link)
                        .help("Open \(on.stream)")
                    if let stream { StreamState(stream: stream) }
                }
                if let mode = stream?.modeText {
                    Text(mode).font(.subheadline).foregroundStyle(.secondary)
                }
            }
            InfoRow(label: "Events") {
                if let type = on._type, !type.isEmpty {
                    Text(verbatim: type).font(.callout.monospaced())
                } else {
                    Text("Every type")
                }
            }
            if let url = detail.pingUrl {
                InfoRow(label: "Ping URL") {
                    Text(verbatim: url)
                        .font(.callout.monospaced())
                        .textSelection(.enabled)
                        .withCopyButton(url)
                }
            }
            if let batch = detail.batchText {
                InfoRow(label: "Batches") { Text(batch) }
            }
            if let staleness = detail.stalenessText {
                InfoRow(label: "Staleness") { Text(staleness) }
            }
            if let rate = detail.rateText {
                InfoRow(label: "Rate") { Text(rate) }
            }
            Spacer().frame(height: 4)
        }
    }
}
