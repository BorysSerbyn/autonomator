import AutonomatorUICore
import SwiftUI

struct UsageView: View {
    let report: Components.Schemas.UsageReport?
    let error: String?

    var body: some View {
        CardTitle(title: "LLM usage", systemImage: "gauge.with.dots.needle.33percent") {
            if let report, report.titleInBody != true, !report.title.isEmpty {
                Text(report.title).font(.subheadline).foregroundStyle(.secondary)
            }
        }
        Divider().padding(.leading, SettingsMetrics.rowInset)
        if let report {
            if report.titleInBody == true {
                Text(report.title)
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, SettingsMetrics.rowInset)
                    .padding(.vertical, 12)
            }
            ForEach(report.windows, id: \.name) { window in
                UsageRowLayout(label: window.label) {
                    UsageBar(share: share(window), tick: report.limitPercent.map { $0 / 100 }, over: window.over)
                } amount: {
                    Text(window.text)
                        .foregroundStyle(
                            window.over ? Color.red : share(window) == nil ? Color.secondary : Color.primary)
                } caption: {
                    if let caption = window.caption, !caption.isEmpty { Text(caption) }
                }
            }
            if let notes = report.notes, !notes.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    ForEach(notes, id: \.self) { Text($0) }
                }
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.leading, SettingsMetrics.rowInset + 122)
                .padding(.trailing, SettingsMetrics.rowInset)
                .padding(.bottom, 12)
            }
            if report.over, let reason = report.reason, !reason.isEmpty {
                RowError(message: reason)
                    .padding(.horizontal, SettingsMetrics.rowInset)
                    .padding(.bottom, 10)
            }
        } else if let error {
            RowError(message: error)
                .padding(.horizontal, SettingsMetrics.rowInset)
                .padding(.vertical, 10)
        } else {
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text("Reading usage…").foregroundStyle(.secondary)
            }
            .padding(.horizontal, SettingsMetrics.rowInset)
            .padding(.vertical, 12)
        }
    }

    private func share(_ window: Components.Schemas.UsageWindow) -> Double? {
        if let used = window.usedPercent { return used / 100 }
        guard let budget = window.budgetUsd, budget > 0 else { return nil }
        return (window.spentUsd ?? 0) / budget
    }
}

struct UsageRowLayout<Bar: View, Amount: View, Caption: View>: View {
    let label: String
    @ViewBuilder var bar: Bar
    @ViewBuilder var amount: Amount
    @ViewBuilder var caption: Caption

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 12) {
                Text(label).frame(width: 110, alignment: .leading)
                bar
                amount
                    .font(.body.monospacedDigit())
                    .frame(width: 160, alignment: .trailing)
            }
            caption
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .padding(.leading, 122)
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 10)
    }
}

struct UsageBar: View {
    let share: Double?
    let tick: Double?
    let over: Bool

    var body: some View {
        GeometryReader { geometry in
            let width = geometry.size.width
            let clamp = { (value: Double) in CGFloat(min(max(value, 0), 1)) }
            ZStack(alignment: .leading) {
                Capsule().fill(Color.primary.opacity(share == nil ? 0.05 : 0.08))
                if let share {
                    Capsule()
                        .fill(over ? Color.red : Color.accentColor)
                        .frame(width: max(clamp(share) * width, share > 0 ? 6 : 0))
                }
                if let tick {
                    Rectangle()
                        .fill(Color.primary.opacity(0.5))
                        .frame(width: 2, height: 14)
                        .offset(x: clamp(tick) * width - 1)
                }
            }
            .frame(height: 8)
            .frame(maxHeight: .infinity)
        }
        .frame(height: 14)
        .accessibilityElement()
        .accessibilityLabel(share.map { "\(Int(($0 * 100).rounded()))% used" } ?? "Not known")
    }
}
