import AutonomatorUICore
import SwiftUI

typealias RunSummary = Components.Schemas.RunSummary
typealias RunEntry = Components.Schemas.RunRecord
typealias ScheduleInfo = Components.Schemas.ScheduleInfo
typealias Memory = Components.Schemas.Memory
typealias ProgramView = Components.Schemas.ProgramView

struct HealthDot: View {
    let health: String?
    var running = false
    var size: CGFloat = 9

    var body: some View {
        Circle()
            .fill(Color(nsColor: RunStatus.Light(health: health).colour))
            .frame(width: size, height: size)
            .overlay(Circle().strokeBorder(Color.primary.opacity(0.12), lineWidth: 0.5))
            .modifier(Pulsing(on: running))
            .accessibilityLabel((health ?? "unknown") + (running ? ", running" : ""))
    }

}

struct Tag: View {
    let text: String
    var tint: Color = .secondary

    var body: some View {
        Text(text)
            .font(.caption.weight(.medium))
            .foregroundStyle(tint == .secondary ? Color.secondary : tint)
            .padding(.horizontal, 6)
            .padding(.vertical, 1)
            .background((tint == .secondary ? Color.primary : tint).opacity(0.12), in: Capsule())
    }
}

struct OutcomeTag: View {
    let outcome: String
    var health: String?

    var body: some View {
        Tag(
            text: outcome,
            tint: [nil, "none"].contains(health) ? .secondary : Color(nsColor: RunStatus.Light(health: health).colour))
    }
}

struct CardTitle<Accessory: View>: View {
    let title: String
    var systemImage: String?
    @ViewBuilder var accessory: Accessory

    var body: some View {
        HStack(spacing: 8) {
            if let systemImage {
                Image(systemName: systemImage).foregroundStyle(.secondary).frame(width: 16)
            }
            Text(title).font(.headline)
            Spacer(minLength: 8)
            accessory
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 10)
    }
}

extension CardTitle where Accessory == EmptyView {
    init(_ title: String, systemImage: String? = nil) {
        self.init(title: title, systemImage: systemImage) { EmptyView() }
    }
}

struct ProblemLine: View {
    let problem: RunStatusReason

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            HealthDot(health: problem.health.rawValue, size: 8)
            Text(problem.text).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
        }
        if let fix = problem.fix, !fix.isEmpty {
            Text(fix).font(.subheadline).foregroundStyle(.secondary).textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

struct ProblemsRow: View {
    let problems: [RunStatusReason]

    var body: some View {
        if !problems.isEmpty {
            InfoRow(label: "Problems") { ProblemLines(problems: problems) }
        }
    }
}

struct ProblemLines: View {
    let problems: [RunStatusReason]

    var body: some View {
        ForEach(problems, id: \.text) { problem in
            VStack(alignment: .leading, spacing: 2) { ProblemLine(problem: problem) }
                .withCopyButton(problem.text)
        }
    }
}

struct InfoRow<Content: View>: View {
    let label: String
    @ViewBuilder var content: Content

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            Text(label)
                .foregroundStyle(.secondary)
                .frame(width: 92, alignment: .leading)
            VStack(alignment: .leading, spacing: 4) { content }
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 9)
    }
}

struct Chips: View {
    let names: [String]
    var marked: Set<String> = []
    var markTint: Color = .orange

    var body: some View {
        FlowLayout(spacing: 4) {
            ForEach(names, id: \.self) { name in
                let tint = marked.contains(name) ? markTint : Color.primary
                Text(name)
                    .font(.callout.monospaced())
                    .foregroundStyle(tint)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(tint.opacity(0.08), in: RoundedRectangle(cornerRadius: 5, style: .continuous))
            }
        }
    }
}

struct FlowLayout: Layout {
    var spacing: CGFloat = 4

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let rows = arrange(subviews, width: proposal.width ?? .infinity)
        let width = rows.map { $0.width }.max() ?? 0
        let height = rows.map(\.height).reduce(0, +) + spacing * CGFloat(max(rows.count - 1, 0))
        return CGSize(width: proposal.width ?? width, height: height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var y = bounds.minY
        for row in arrange(subviews, width: bounds.width) {
            var x = bounds.minX
            for index in row.indices {
                let size = subviews[index].sizeThatFits(.unspecified)
                subviews[index].place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(size))
                x += size.width + spacing
            }
            y += row.height + spacing
        }
    }

    private struct Row {
        var indices: [Int] = []
        var width: CGFloat = 0
        var height: CGFloat = 0
    }

    private func arrange(_ subviews: Subviews, width: CGFloat) -> [Row] {
        var rows = [Row()]
        for index in subviews.indices {
            let size = subviews[index].sizeThatFits(.unspecified)
            if !rows[rows.count - 1].indices.isEmpty, rows[rows.count - 1].width + spacing + size.width > width {
                rows.append(Row())
            }
            var row = rows[rows.count - 1]
            row.width += (row.indices.isEmpty ? 0 : spacing) + size.width
            row.height = max(row.height, size.height)
            row.indices.append(index)
            rows[rows.count - 1] = row
        }
        return rows
    }
}

enum Formats {
    static func when(_ date: Date) -> String {
        let formatter = DateFormatter()
        formatter.dateStyle = .medium
        formatter.timeStyle = .short
        formatter.doesRelativeDateFormatting = true
        return formatter.string(from: date)
    }

    static func occurrence(_ date: Date) -> String {
        date.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).hour().minute())
    }

    static func cost(_ usd: Double) -> String {
        usd.formatted(.currency(code: "USD").precision(.fractionLength(2)))
    }
}

struct Loading: View {
    var body: some View {
        ProgressView()
            .controlSize(.regular)
            .frame(maxWidth: .infinity)
            .padding(.vertical, 40)
    }
}

struct Banner<Actions: View>: View {
    let title: String
    let message: String?
    let systemImage: String
    var tint: Color = .orange
    @ViewBuilder var actions: Actions

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: systemImage)
                .font(.title3)
                .foregroundStyle(tint)
            VStack(alignment: .leading, spacing: 3) {
                Text(title).font(.headline)
                if let message, !message.isEmpty {
                    Text(message)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                        .withCopyButton(message)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            actions
        }
        .padding(12)
        .background(
            tint.opacity(0.1), in: RoundedRectangle(cornerRadius: SettingsMetrics.cornerRadius, style: .continuous)
        )
        .overlay(
            RoundedRectangle(cornerRadius: SettingsMetrics.cornerRadius, style: .continuous)
                .strokeBorder(tint.opacity(0.3)))
    }
}

extension Banner where Actions == EmptyView {
    init(title: String, message: String?, systemImage: String, tint: Color = .orange) {
        self.init(title: title, message: message, systemImage: systemImage, tint: tint) { EmptyView() }
    }
}

struct FittingScrollView<Content: View>: View {
    let maxHeight: CGFloat
    @ViewBuilder let content: Content
    @State private var height: CGFloat = 0

    var body: some View {
        ScrollView {
            content.background(
                GeometryReader { proxy in
                    Color.clear.preference(key: ContentHeight.self, value: proxy.size.height)
                })
        }
        .frame(height: min(max(height, 1), maxHeight))
        .onPreferenceChange(ContentHeight.self) { height = $0 }
    }
}

private struct ContentHeight: PreferenceKey {
    static let defaultValue: CGFloat = 0
    static func reduce(value: inout CGFloat, nextValue: () -> CGFloat) { value = max(value, nextValue()) }
}

struct PendingLabel: View {
    @ObservedObject var pending: PendingAction
    let actions: [String]
    let title: String
    var systemImage: String?

    var body: some View {
        if let current = pending.pending, actions.contains(current.action) {
            HStack(spacing: 6) {
                ProgressView().controlSize(.small)
                Text(current.label)
            }
        } else if let systemImage {
            Label(title, systemImage: systemImage)
        } else {
            Text(title)
        }
    }
}

enum Clipboard {
    static func copy(_ text: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }
}

struct CopyButton: View {
    let text: String
    @State private var copied = false

    var body: some View {
        Button {
            Clipboard.copy(text)
            copied = true
            Task {
                try? await Task.sleep(for: .milliseconds(1500))
                copied = false
            }
        } label: {
            Image(systemName: copied ? "checkmark" : "doc.on.doc")
                .frame(width: 14, height: 14)
        }
        .buttonStyle(.borderless)
        .help(copied ? "Copied" : "Copy")
    }
}

struct CopyItem {
    let title: String
    let text: String?
}

extension View {
    func copyable(_ text: String) -> some View {
        overlay(alignment: .topTrailing) { CopyButton(text: text).padding(6) }
    }

    func withCopyButton(_ text: String) -> some View {
        HStack(alignment: .top) {
            self
            Spacer(minLength: 8)
            CopyButton(text: text)
        }
    }

    @ViewBuilder func copyMenu(_ items: CopyItem...) -> some View {
        let items = items.compactMap { item in item.text.flatMap { $0.isEmpty ? nil : (item.title, $0) } }
        if items.isEmpty {
            self
        } else {
            contextMenu {
                ForEach(items, id: \.0) { title, text in
                    Button(title) { Clipboard.copy(text) }
                }
            }
        }
    }
}
