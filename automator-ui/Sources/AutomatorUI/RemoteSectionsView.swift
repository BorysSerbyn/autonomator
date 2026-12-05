import AutomatorUICore
import SwiftUI

extension RemoteRow {
    var doneOnRemote: String { "Done on \(remote ?? "")" }
}

struct RemoteNote: View {
    let row: (any RemoteRow)?

    var body: some View {
        if let row, row.isRemote {
            Text("Edited, trusted and deleted on \(row.remote ?? "").")
                .font(.subheadline)
                .foregroundStyle(.secondary)
        }
    }
}

struct RowsCard<Row, RowView: View>: View {
    let rows: [Row]
    var dividerInset: CGFloat = 38
    @ViewBuilder let row: (Row) -> RowView

    var body: some View {
        SettingsCard {
            ForEach(rows.indices, id: \.self) { index in
                if index > 0 { Divider().padding(.leading, dividerInset) }
                row(rows[index])
            }
        }
    }
}

struct RemoteSectionsView<Row: RemoteRow, RowView: View>: View {
    let sections: [RemoteSection<Row>]
    let status: RunStatus?
    var dividerInset: CGFloat = 38
    @ViewBuilder let row: (Row) -> RowView

    var body: some View {
        ForEach(sections.indices, id: \.self) { index in
            let section = sections[index]
            VStack(alignment: .leading, spacing: 2) {
                Text(section.remote ?? "").font(.headline)
                Text(state(section)).font(.subheadline).foregroundStyle(.secondary)
            }
            .padding(.top, 6)
            RowsCard(rows: section.rows, dividerInset: dividerInset, row: row)
        }
    }

    private func state(_ section: RemoteSection<Row>) -> String {
        let lastSeen = section.remote.flatMap { status?.remote($0)?.lastSeen }.map { "last seen \(Formats.when($0))" }
        return [section.state, lastSeen].compactMap { $0 }.joined(separator: " · ")
    }
}
