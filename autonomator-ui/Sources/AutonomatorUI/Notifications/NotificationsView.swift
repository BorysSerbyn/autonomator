import AutonomatorUICore
import SwiftUI

/// The Notifications screen: every one of the app's notifications, in the
/// core's order (those waiting to be acknowledged first, then the rest, each
/// newest first). Pills at the top filter it (Needs acknowledgement, System,
/// Routines & hooks: one at a time, the chosen one again shows every one);
/// the list is one card of rows, a page at a time, Show More at its foot.
/// Acknowledge All in the header while more than one waits.
struct NotificationsView: View {
    @ObservedObject var model: NotificationsModel
    /// Does what clicking one opens (`notifications open`).
    let open: (Components.Schemas.ClickOutput) -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                pills
                if let error = model.error {
                    Banner(title: "Couldn't do that", message: error, systemImage: "xmark.octagon.fill", tint: .red)
                }
                if let error = model.loadError {
                    Banner(
                        title: "Couldn't read notifications", message: error, systemImage: "xmark.octagon.fill",
                        tint: .red)
                } else if model.loaded && model.notes.isEmpty {
                    NotificationsEmpty(filter: model.filter)
                } else if !model.notes.isEmpty {
                    list
                } else {
                    ProgressView().controlSize(.small).frame(maxWidth: .infinity).padding(24)
                }
            }
            .padding(20)
            .frame(maxWidth: 760)
            .frame(maxWidth: .infinity)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .frame(minWidth: 520, idealWidth: 600, minHeight: 320, idealHeight: 560)
    }

    private var header: some View {
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text("Notifications").font(.title2.weight(.semibold))
                Text(Self.subtitle(waiting: model.waitingCount))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 12)
            if model.waitingCount > 1 {
                Button {
                    Task { await model.acknowledgeAll() }
                } label: {
                    if model.acknowledging.contains("*") {
                        ProgressView().controlSize(.small)
                    } else {
                        Text("Acknowledge All")
                    }
                }
                .disabled(model.acknowledging.contains("*"))
                .help("Acknowledge every notification waiting")
            }
        }
    }

    /// The header's line: how many wait, or what the screen holds.
    static func subtitle(waiting: Int) -> String {
        switch waiting {
        case 0: "Everything the app, your routines and your hooks told you, newest first."
        case 1: "1 needs acknowledgement. The dot stays yellow until you acknowledge it."
        default: "\(waiting) need acknowledgement. The dot stays yellow until you acknowledge them."
        }
    }

    private var pills: some View {
        HStack(spacing: 8) {
            ForEach(NotificationFilter.allCases, id: \.self) { pill in
                Pill(title: pill.title, selected: model.filter == pill) {
                    Task { await model.choose(pill) }
                }
            }
        }
    }

    private var list: some View {
        VStack(spacing: 14) {
            SettingsCard {
                ForEach(Array(model.notes.enumerated()), id: \.element.id) { index, note in
                    if index > 0 { Divider().padding(.leading, 50) }
                    NotificationRow(
                        note: note, working: model.acknowledging.contains(note.id),
                        open: {
                            Task {
                                if let click = await model.click(note.id) { open(click) }
                            }
                        },
                        acknowledge: { Task { await model.acknowledge(note.id) } })
                }
            }
            if model.more {
                Button {
                    Task { await model.showMore() }
                } label: {
                    Label("Show More", systemImage: "chevron.down").labelStyle(.titleAndIcon)
                }
                .buttonStyle(.borderless)
                .frame(maxWidth: .infinity)
                .help("Show \(NotificationsModel.page) older notifications")
            }
        }
    }
}

/// A filter's pill: rounded all round, filled with the accent colour while
/// chosen, quiet otherwise.
struct Pill: View {
    let title: String
    let selected: Bool
    let action: () -> Void
    @State private var hovering = false

    var body: some View {
        Button(action: action) {
            Text(title)
                .font(.subheadline.weight(selected ? .semibold : .regular))
                .foregroundStyle(selected ? Color.white : Color.primary)
                .padding(.horizontal, 12)
                .padding(.vertical, 5)
                .background(
                    Capsule().fill(
                        selected ? Color.accentColor : Color.primary.opacity(hovering ? 0.1 : 0.06))
                )
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(selected ? "Show every notification" : "Show only these")
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// Nothing to show: said plainly, in a card like the list's, for the pill
/// chosen.
struct NotificationsEmpty: View {
    let filter: NotificationFilter?

    var body: some View {
        SettingsCard {
            VStack(spacing: 8) {
                Image(systemName: filter == .waiting ? "checkmark.circle.fill" : "bell.slash")
                    .font(.system(size: 30))
                    .foregroundStyle(filter == .waiting ? Color.green : Color.secondary)
                Text(Self.title(filter)).font(.headline)
                if let hint = Self.hint(filter) {
                    Text(hint)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                }
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 32)
            .padding(.horizontal, 24)
        }
    }

    static func title(_ filter: NotificationFilter?) -> String {
        switch filter {
        case nil: "No notifications"
        case .waiting: "All caught up"
        case .system: "No system notifications"
        case .run: "No notifications from routines or hooks"
        }
    }

    static func hint(_ filter: NotificationFilter?) -> String? {
        switch filter {
        case nil: "What the app, your routines and your hooks tell you shows here."
        case .waiting: "Nothing needs acknowledgement."
        default: nil
        }
    }
}

/// One notification in the list: an icon for what made it (the app, a
/// routine, a hook), its title and when, its text clipped to two lines. One
/// waiting is taller: its icon in the accent colour, its text clipped to
/// four lines, and Acknowledge on a line of its own under it, where the text
/// starts, so nothing beside the text squeezes it. The row opens what it's
/// about, and its context menu copies its title and text.
struct NotificationRow: View {
    let note: CoreNotification
    let working: Bool
    let open: () -> Void
    let acknowledge: () -> Void
    @State private var hovering = false

    /// Its source's symbol: the app's own (a gear), a routine's (the
    /// Routines clock) or a hook's (the Hooks bolt), as the sidebar has them;
    /// in the accent colour while it waits.
    static func symbol(_ note: CoreNotification) -> String {
        if note.source == .system { return SidebarSection.settings.systemImage }
        return note.hook == true ? SidebarSection.hooks.systemImage : SidebarSection.routines.systemImage
    }

    private static let iconSize: CGFloat = 26
    private static let spacing: CGFloat = 12

    private var bodyText: String { note.body?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "" }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: open) {
                HStack(alignment: .top, spacing: Self.spacing) {
                    Image(systemName: Self.symbol(note))
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(note.waiting ? Color.accentColor : Color.secondary)
                        .frame(width: Self.iconSize, height: Self.iconSize)
                        .background(
                            (note.waiting ? Color.accentColor.opacity(0.14) : Color.primary.opacity(0.06)), in: Circle()
                        )
                    VStack(alignment: .leading, spacing: 3) {
                        HStack(alignment: .firstTextBaseline, spacing: 8) {
                            Text(verbatim: note.title)
                                .font(.body.weight(.semibold))
                                .lineLimit(1)
                                .truncationMode(.tail)
                            if let remote = note.remote, !remote.isEmpty { Tag(text: remote) }
                            Spacer(minLength: 8)
                            Text(Formats.when(note.at))
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                        if !bodyText.isEmpty {
                            Text(verbatim: bodyText)
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                                .lineLimit(note.textLines)
                                .truncationMode(.tail)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    Image(systemName: "chevron.right")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(.tertiary)
                        .frame(height: Self.iconSize)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help([note.title, bodyText].filter { !$0.isEmpty }.joined(separator: "\n\n"))
            if note.waiting {
                Button(action: acknowledge) {
                    if working {
                        ProgressView().controlSize(.small).frame(minWidth: 84)
                    } else {
                        Text("Acknowledge").frame(minWidth: 84)
                    }
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.small)
                .disabled(working)
                .padding(.leading, Self.iconSize + Self.spacing)
                .help("It stops waiting; once none waits, the dot is no longer yellow for it")
            }
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, note.waiting ? 12 : 10)
        .background(hovering ? Color.primary.opacity(0.05) : .clear)
        .onHover { hovering = $0 }
        .copyMenu(CopyItem(title: "Copy Title", text: note.title), CopyItem(title: "Copy Text", text: bodyText))
    }
}
