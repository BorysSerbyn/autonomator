import AutonomatorUICore
import SwiftUI

struct UsageRows: View {
    let report: Components.Schemas.UsageReport

    var body: some View {
        ForEach(Array(report.windows.enumerated()), id: \.element.name) { index, window in
            if index > 0 { Divider().padding(.leading, SettingsMetrics.rowInset) }
            UsageRowLayout(label: window.label) {
                UsageBar(share: share(window), tick: report.limitPercent.map { $0 / 100 }, over: window.over)
            } amount: {
                Text(window.text)
                    .foregroundStyle(window.over ? Color.red : share(window) == nil ? Color.secondary : Color.primary)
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
    }

    private func share(_ window: Components.Schemas.UsageWindow) -> Double? {
        if let used = window.usedPercent { return used / 100 }
        guard let budget = window.budgetUsd, budget > 0 else { return nil }
        return (window.spentUsd ?? 0) / budget
    }
}

struct UsageInBrief: View {
    let usage: Components.Schemas.ProviderUsage

    var body: some View {
        if let percent = usage.percent {
            VStack(alignment: .leading, spacing: 1) {
                UsageBar(share: percent / 100, tick: usage.limitPercent.map { $0 / 100 }, over: usage.over)
                Text(usage.text).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
            .frame(width: 128)
        }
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
