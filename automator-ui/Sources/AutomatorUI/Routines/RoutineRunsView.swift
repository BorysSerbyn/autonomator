import AutomatorUICore
import OpenAPIRuntime
import SwiftUI

/// What a window with a run history has: a routine's and a hook's.
@MainActor
protocol RunHistoryModel: ObservableObject {
    var runs: [RunSummary]? { get }
    var runsError: String? { get }
    var runEntries: [String: RunEntry] { get }
    var runErrors: [String: String] { get }
    var openRuns: Set<String> { get }
    func toggleRun(_ id: String)
    func openReport(_ id: String)
}

/// The run history, newest first: each run opens to what it did (its final
/// text, writes, tokens and cost; a program's exit code and output; a hook's
/// events), read from `runs show`.
struct RoutineRunsView<Model: RunHistoryModel>: View {
    @ObservedObject var model: Model

    var body: some View {
        SettingsCard {
            CardTitle(title: "Runs", systemImage: "clock.arrow.circlepath") {
                if let runs = model.runs, !runs.isEmpty {
                    Text(runs.count == 1 ? "1 run" : "\(runs.count) runs")
                        .font(.subheadline)
                        .foregroundStyle(.tertiary)
                }
            }
            if let error = model.runsError {
                RowError(message: error)
                    .padding(.horizontal, SettingsMetrics.rowInset)
                    .padding(.bottom, 10)
            } else if let runs = model.runs {
                if runs.isEmpty {
                    Divider().padding(.leading, SettingsMetrics.rowInset)
                    Text("It hasn't run yet.")
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity)
                        .padding(20)
                }
                ForEach(runs, id: \.id) { run in
                    Divider().padding(.leading, SettingsMetrics.rowInset)
                    RunRow(
                        run: run, open: model.openRuns.contains(run.id), entry: model.runEntries[run.id],
                        error: model.runErrors[run.id], toggle: { model.toggleRun(run.id) },
                        openReport: { model.openReport(run.id) }
                    )
                    .id(run.id)
                }
            } else {
                ProgressView().controlSize(.small).frame(maxWidth: .infinity).padding(16)
            }
        }
    }
}

/// One run: when, how it ended, how many tool calls and what it cost; open,
/// what it did. Its context menu copies why it ended so.
struct RunRow: View {
    let run: RunSummary
    let open: Bool
    let entry: RunEntry?
    let error: String?
    let toggle: () -> Void
    let openReport: () -> Void

    var body: some View {
        DisclosureRow(open: open, prominent: false, help: "this run", toggle: toggle) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(Formats.when(run.startedAt)).font(.body.weight(.medium))
                    OutcomeTag(outcome: run.outcome)
                    Tag(text: run.trigger)
                    if run.dismissed == true {
                        // Its occurrence was dismissed since: it stays as it ended, resolved.
                        Tag(text: "dismissed").help("Its occurrence was dismissed: it no longer counts as missed")
                    }
                }
                if let reason = run.reason, !reason.isEmpty {
                    Text(reason)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .lineLimit(open ? nil : 1)
                        .truncationMode(.tail)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            VStack(alignment: .trailing, spacing: 3) {
                if let calls = run.toolCalls {
                    Text(calls == 1 ? "1 tool call" : "\(calls) tool calls")
                }
                if let cost = run.costUsd { Text(Formats.cost(cost)) }
            }
            .font(.subheadline.monospacedDigit())
            .foregroundStyle(.secondary)
        }
        .copyMenu(CopyItem(title: "Copy Reason", text: run.reason))
        if open {
            RunDetail(entry: entry, error: error, openReport: openReport)
                .padding(.leading, 34)
                .padding(.trailing, SettingsMetrics.rowInset)
                .padding(.bottom, 14)
        }
    }
}

/// What a run did: the agent's final text, its writes, and its tokens; a
/// program's summary, exit code and output; a hook's events.
struct RunDetail: View {
    let entry: RunEntry?
    let error: String?
    let openReport: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let error {
                RowError(message: error)
            } else if let entry {
                if let events = entry.events, !events.isEmpty {
                    EventsView(events: events)
                }
                if let result = entry.result {
                    resultView(result)
                } else if let text = entry.reason ?? entry.error {
                    Text(text).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
                        .withCopyButton(text)
                }
                if let program = entry.program {
                    ProgramRunView(run: program, finishedAt: entry.finishedAt)
                }
                HStack {
                    if let result = entry.result {
                        Text(tokens(result))
                            .font(.caption.monospacedDigit())
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Open Report", action: openReport)
                        .controlSize(.small)
                        .help("Open a readable report of this run")
                }
            } else {
                ProgressView().controlSize(.small)
            }
        }
    }

    @ViewBuilder private func resultView(_ result: Components.Schemas.Result) -> some View {
        if result.dryRun || result.outcome != nil {
            HStack(spacing: 6) {
                if let outcome = result.outcome { Tag(text: outcome) }
                if result.dryRun { Tag(text: "dry run", tint: .blue) }
            }
        }
        if let kase = result._case, !kase.isEmpty {
            Text("Nothing to do: \(kase)").font(.subheadline).fixedSize(horizontal: false, vertical: true)
        }
        if let evidence = result.evidence, !evidence.isEmpty {
            Text(verbatim: evidence)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
        if !result.text.isEmpty {
            Text(markdown(result.text))
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .padding(12)
                .padding(.trailing, 20)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(
                    Color.primary.opacity(0.035), in: RoundedRectangle(cornerRadius: 8, style: .continuous)
                )
                .copyable(result.text)
        }
        if let calls = result.calls, !calls.isEmpty {
            ToolCallsView(calls: calls)
        } else if !result.writes.isEmpty {
            // Records from before every call was kept: only the writes.
            VStack(alignment: .leading, spacing: 8) {
                Text(result.writes.count == 1 ? "1 write" : "\(result.writes.count) writes")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(.secondary)
                ForEach(Array(result.writes.enumerated()), id: \.offset) { _, write in
                    WriteView(write: write)
                }
            }
        }
    }

    private func tokens(_ result: Components.Schemas.Result) -> String {
        let n = { (value: Int) in value.formatted() }
        return "\(n(result.inputTokens)) in · \(n(result.outputTokens)) out · \(n(result.cachedTokens)) cached"
            + " · \(result.backend)"
    }

    /// The agent's text keeps its line breaks; **bold**, `code` and links show.
    private func markdown(_ text: String) -> AttributedString {
        (try? AttributedString(
            markdown: text, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
            ?? AttributedString(text)
    }
}

/// What a program did in a run: its exit code, whether it was a dry run,
/// when it finished, and what it printed (monospace; long output scrolls),
/// saying so when the core kept only its start and end.
struct ProgramRunView: View {
    let run: Components.Schemas.Execution
    let finishedAt: Date?

    /// Output longer than this many lines scrolls in a box of its own.
    private static let scrollingLines = 24

    var body: some View {
        HStack(spacing: 6) {
            Tag(text: "exit \(run.exitCode)")
            if run.dryRun { Tag(text: "dry run", tint: .blue) }
            Spacer(minLength: 8)
            if let finishedAt {
                Text("Finished \(Formats.when(finishedAt))")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
        if let output = run.output, !output.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                outputBox(output)
                if let note = run.truncatedText {
                    Label(note, systemImage: "scissors")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        } else {
            Text("It printed nothing.").font(.subheadline).foregroundStyle(.secondary)
        }
    }

    @ViewBuilder private func outputBox(_ output: String) -> some View {
        let text = Text(output)
            .font(.caption.monospaced())
            .textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
            .padding(10)
            .padding(.trailing, 20)
            .frame(maxWidth: .infinity, alignment: .leading)
        let shape = RoundedRectangle(cornerRadius: 8, style: .continuous)
        if output.split(separator: "\n", omittingEmptySubsequences: false).count > Self.scrollingLines {
            ScrollView { text }
                .frame(height: 320)
                .background(Color.primary.opacity(0.035), in: shape)
                .copyable(output)
        } else {
            text.background(Color.primary.opacity(0.035), in: shape).copyable(output)
        }
    }
}

/// Every tool call a run made, in order, folded under its heading: one row
/// each, opening to its arguments and what it returned or its error; writes
/// are tinted and start open.
struct ToolCallsView: View {
    let calls: [Components.Schemas.Call]
    @State private var open = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                open.toggle()
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "chevron.right")
                        .font(.system(size: 9, weight: .bold))
                        .rotationEffect(.degrees(open ? 90 : 0))
                        .frame(width: 12)
                    Text(heading).font(.subheadline.weight(.semibold))
                }
                .foregroundStyle(.secondary)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityValue(open ? "expanded" : "collapsed")
            .help(open ? "Hide the tool calls" : "Show the tool calls")
            if open {
                SettingsCard(nested: true) {
                    ForEach(Array(calls.enumerated()), id: \.offset) { index, call in
                        if index > 0 { Divider().padding(.leading, 34) }
                        CallRow(number: index + 1, call: call)
                    }
                }
            }
        }
    }

    private var heading: String {
        let writes = calls.filter(\.write).count
        let failed = calls.filter(\.failed).count
        var text = calls.count == 1 ? "1 tool call" : "\(calls.count) tool calls"
        if writes > 0 { text += ", \(writes == 1 ? "1 write" : "\(writes) writes")" }
        if failed > 0 { text += ", \(failed) failed" }
        return text
    }
}

/// One tool call: its number, tool, whether it writes, and whether it
/// failed; open, its arguments, and what it returned or its error.
struct CallRow: View {
    let number: Int
    let call: Components.Schemas.Call
    @State private var open: Bool?

    private var isOpen: Bool { open ?? call.write }

    private func toggle() { open = !isOpen }

    var body: some View {
        DisclosureRow(open: isOpen, prominent: false, help: "what it was called with and returned", toggle: toggle) {
            Text("\(number)")
                .font(.caption.monospacedDigit())
                .foregroundStyle(.tertiary)
                .frame(minWidth: 16, alignment: .trailing)
            Text(call.tool)
                .font(.callout.monospaced())
                .foregroundStyle(call.write ? Color.orange : Color.primary)
            if call.write { Tag(text: "write", tint: .orange) }
            if call.intercepted == true { Tag(text: "intercepted", tint: .blue) }
            Spacer(minLength: 8)
            if let at = call.at {
                Text(at.formatted(date: .omitted, time: .standard))
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.tertiary)
            }
            if call.failed {
                Image(systemName: "exclamationmark.circle.fill").foregroundStyle(.red).help("It failed")
            }
        }
        if isOpen {
            VStack(alignment: .leading, spacing: 6) {
                ArgumentsView(args: call.args)
                if let error = call.error, !error.isEmpty {
                    RowError(message: error)
                } else if let result = call.result, !result.isEmpty {
                    CallResultView(text: result)
                }
                if let note = call.truncatedText {
                    Label(note, systemImage: "scissors").font(.caption).foregroundStyle(.secondary)
                }
            }
            .padding(.leading, 58)
            .padding(.trailing, SettingsMetrics.rowInset)
            .padding(.bottom, 10)
        }
    }
}

/// What a tool returned, as it came (monospace, never read as markup); a
/// long one scrolls in a box of its own.
struct CallResultView: View {
    let text: String

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 6, style: .continuous)
        let label = Text(verbatim: text)
            .font(.caption.monospaced())
            .textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
            .padding(8)
            .padding(.trailing, 20)
            .frame(maxWidth: .infinity, alignment: .leading)
        if text.split(separator: "\n", omittingEmptySubsequences: false).count > 16 || text.count > 1500 {
            ScrollView { label }
                .frame(height: 220)
                .background(Color.primary.opacity(0.035), in: shape)
                .copyable(text)
        } else {
            label.background(Color.primary.opacity(0.035), in: shape).copyable(text)
        }
    }
}

/// A side-effecting tool call: the tool, its arguments, and its error if it
/// failed (for runs recorded before every call was kept).
struct WriteView: View {
    let write: Components.Schemas.Write

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: "square.and.pencil").foregroundStyle(.orange)
                Text(write.tool).font(.callout.monospaced().weight(.medium))
            }
            ArgumentsView(args: write.args)
            if let error = write.error, !error.isEmpty { RowError(message: error) }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.orange.opacity(0.06), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Color.orange.opacity(0.18)))
    }
}

/// A tool call's arguments by name: text as is, anything else as JSON.
struct ArgumentsView: View {
    let args: OpenAPIObjectContainer

    var body: some View {
        if arguments.isEmpty {
            Text("No arguments").font(.caption).foregroundStyle(.secondary)
        }
        ForEach(arguments, id: \.key) { argument in
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(argument.key)
                    .font(.caption.monospaced())
                    .foregroundStyle(.secondary)
                    .frame(width: 84, alignment: .leading)
                Text(argument.value)
                    .font(.caption.monospaced())
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 8)
                CopyButton(text: argument.value)
            }
        }
    }

    private var arguments: [(key: String, value: String)] {
        guard let data = try? JSONEncoder().encode(args),
            let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
        else { return [] }
        return object.keys.sorted().map { key in
            let value = object[key]
            if let text = value as? String { return (key, text) }
            let json = value.flatMap {
                try? JSONSerialization.data(withJSONObject: $0, options: [.fragmentsAllowed, .sortedKeys])
            }
            return (key, json.map { String(decoding: $0, as: UTF8.self) } ?? "")
        }
    }
}

/// The events a hook's run was for: each one's type, when it happened, its
/// watcher and its data. Events are outside data: their text is shown as
/// is, in monospace, never read as markup.
struct EventsView: View {
    let events: [Components.Schemas.Event]

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(events.count == 1 ? "For this event" : "For these \(events.count) events")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.secondary)
            ForEach(Array(events.enumerated()), id: \.offset) { _, event in
                EventView(event: event)
            }
        }
    }
}

/// One event: its type, time and watcher, then its data as plain text.
struct EventView: View {
    let event: Components.Schemas.Event

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Text(verbatim: event._type).font(.callout.monospaced().weight(.medium))
                Text(Formats.when(event.at)).font(.caption).foregroundStyle(.secondary)
                if let watcher = event.watcher, !watcher.isEmpty {
                    Text(verbatim: "from \(watcher)").font(.caption).foregroundStyle(.secondary)
                }
                Spacer(minLength: 0)
                Text(verbatim: event.id).font(.caption.monospaced()).foregroundStyle(.tertiary).lineLimit(1)
            }
            let data = event.dataText
            if !data.isEmpty {
                Text(verbatim: data)
                    .font(.caption.monospaced())
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .withCopyButton(data)
            }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.primary.opacity(0.035), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .help("Outside data, from the watcher: shown as it came")
    }
}
