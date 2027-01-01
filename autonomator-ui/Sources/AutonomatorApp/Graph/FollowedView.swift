import AppKit
import AutonomatorUICore
import SwiftUI

struct FollowedView: View {
    @ObservedObject var model: FollowedModel
    let zooming: GraphZooming
    let open: (Target) -> Void

    static let zoomRoom: CGFloat = 112
    private static let listAbove: CGFloat = 44

    var body: some View {
        if let told = model.player.now?.told {
            let page = told.page
            let line = page.changes
            ZStack(alignment: .topLeading) {
                FollowedStageView(model: model, open: open).placed(page.drawing)
                if page.legend.height > 0 { FollowedLegend(model: model).placed(page.legend) }
                if page.listed == true {
                    FollowedList(model: model)
                        .overlay(alignment: .trailing) { FollowedPalette.rule.frame(width: 1) }
                        .placed(line)
                } else if line.height > 0 {
                    FollowedLatest(model: model)
                        .overlay(alignment: .top) { Divider() }
                        .placed(line)
                    if model.opensList {
                        Color.clear.contentShape(Rectangle())
                            .onTapGesture { model.opensList = false }
                            .placed(page.drawing)
                        FollowedList(model: model)
                            .frame(width: min(340, line.width - 16))
                            .followedPopup()
                            .frame(maxHeight: min(440, page.drawing.height - 8), alignment: .bottom)
                            .frame(height: line.y + line.height - Self.listAbove, alignment: .bottom)
                            .padding(.leading, line.x + 8)
                    }
                }
                Group {
                    if line.height == 0 {
                        EmptyView()
                    } else if page.listed == true {
                        zooming.padding(8).followedPopup()
                    } else {
                        zooming
                    }
                }
                .padding(.trailing, 12)
                .frame(height: page.listed == true ? nil : line.height)
                .padding(.bottom, page.listed == true ? 8 : 0)
                .frame(
                    width: page.drawing.x + page.drawing.width,
                    height: max(line.y + line.height, page.drawing.y + page.drawing.height), alignment: .bottomTrailing)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
    }
}

extension View {
    fileprivate func placed(_ frame: Components.Schemas.RunStatusFrame) -> some View {
        self.frame(width: frame.width, height: frame.height, alignment: .topLeading).offset(x: frame.x, y: frame.y)
    }

    func followedPopup() -> some View {
        background(FollowedPalette.paper, in: RoundedRectangle(cornerRadius: 10))
            .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Color.primary.opacity(0.1)))
            .shadow(color: .black.opacity(0.24), radius: 13, y: 6)
    }
}

private struct FollowedStageView: View {
    @ObservedObject var model: FollowedModel
    let open: (Target) -> Void
    @State private var dragged: CGSize?
    @State private var pinched: CGFloat?

    private typealias Draws = (FollowedPen) -> Void

    var body: some View {
        ZStack(alignment: .topLeading) {
            still { $0.drawGround() }
            moving { $0.drawLights() }
            still { $0.drawMarks() }
            moving { $0.drawMovingMarks() }
            still { $0.drawWords() }
            if let now = model.player.now {
                headings(now.told)
                if let bar = model.stage.bar(in: now) {
                    Capsule().fill(Color(nsColor: .systemGray).opacity(0.55))
                        .frame(width: bar.width, height: bar.height)
                        .offset(x: bar.minX, y: bar.minY)
                }
            }
            if dragged == nil, let pointed = model.pointed, pointed.label != nil, let pointer = model.pointer {
                NearPointer(pointer: pointer) {
                    PointedCard(
                        label: pointed.label ?? "",
                        says: pointed.says + [model.player.isPlaying ? nil : pointed.ran].compactMap { $0 },
                        does: pointed.does)
                }
                    .allowsHitTesting(false)
            }
        }
        .clipped()
        .contentShape(Rectangle())
        .onContinuousHover { phase in
            switch phase {
            case .active(let point): model.point(at: point)
            case .ended: model.point(at: nil)
            }
        }
        .gesture(drag)
        .simultaneousGesture(pinch)
        .overlay(ScrollWheel(scrolled: scrolled))
        .background { ticking }
        .accessibilityChildren { spoken }
    }

    private func still(_ draw: @escaping Draws) -> some View {
        layer(at: model.drawnAt, moving: false, draw)
    }

    @ViewBuilder private func moving(_ draw: @escaping Draws) -> some View {
        if model.player.isPlaying, !model.player.still {
            TimelineView(.animation) { layer(at: $0.date, moving: true, draw) }
        }
    }

    private func layer(at date: Date, moving: Bool, _ draw: @escaping Draws) -> some View {
        let look = FollowedLook(model.player, at: date, moving: moving, pointed: model.pointed)
        let (stage, slide) = (model.stage, model.slide)
        return Canvas { context, _ in
            if let look { draw(FollowedPen(context, look, on: stage, slide: slide, at: date)) }
        }
        .allowsHitTesting(false)
    }

    @ViewBuilder private var ticking: some View {
        if model.moves {
            TimelineView(.animation) { timeline in
                Color.clear.onChange(of: timeline.date) { _, date in model.tick(date) }
            }
        }
    }

    @ViewBuilder private func headings(_ told: Components.Schemas.RunStatusFollowed) -> some View {
        if let headings = told.headings, !headings.isEmpty {
            let high = told.page.headings
            ZStack(alignment: .topLeading) {
                FollowedPalette.page
                ForEach(headings, id: \.title) { heading in
                    VStack(spacing: 1) {
                        Text(heading.title).font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(heading.press == nil ? Color.primary : .accentColor)
                        if let says = heading.says {
                            Text(says).font(.system(size: 11)).foregroundStyle(.secondary)
                        }
                    }
                    .fixedSize()
                    .position(x: model.stage.viewport.onScreen(x: heading.x, y: 0).x, y: high > 30 ? 22 : 13)
                }
            }
            .frame(height: high)
            .allowsHitTesting(false)
        }
    }

    private var drag: some Gesture {
        DragGesture(minimumDistance: 0)
            .onChanged { drag in
                guard dragged != nil || hypot(drag.translation.width, drag.translation.height) >= 3 else { return }
                let was = dragged ?? .zero
                dragged = drag.translation
                model.pan(
                    by: CGSize(
                        width: drag.translation.width - was.width, height: drag.translation.height - was.height))
            }
            .onEnded { drag in
                if dragged == nil { press(at: drag.location) }
                dragged = nil
            }
    }

    private var pinch: some Gesture {
        MagnifyGesture()
            .onChanged { pinch in
                model.zoom(by: pinch.magnification / (pinched ?? 1), around: pinch.startLocation)
                pinched = pinch.magnification
            }
            .onEnded { _ in pinched = nil }
    }

    private func scrolled(_ event: NSEvent, at point: CGPoint) {
        let lines: CGFloat = event.hasPreciseScrollingDeltas ? 1 : 16
        let by = CGSize(width: event.scrollingDeltaX * lines, height: event.scrollingDeltaY * lines)
        if event.modifierFlags.contains(.command) {
            model.zoom(by: exp(by.height * 0.01), around: point)
        } else {
            model.pan(by: by)
        }
    }

    private func press(at point: CGPoint) {
        model.point(at: point)
        if let press = model.pointed?.press {
            model.go(to: press)
        } else if let target = model.pointed?.opens {
            open(target)
        }
    }

    @ViewBuilder private var spoken: some View {
        if let told = model.player.now?.told {
            ForEach(told.rows ?? [], id: \.key) { row in
                if let press = row.press {
                    place(row.x + row.width / 2, row.y + row.height / 2, row.width, row.height)
                        .accessibilityLabel(row.label ?? "")
                        .accessibilityAddTraits(.isButton)
                        .accessibilityAction { model.go(to: press) }
                }
            }
            ForEach(told.marks.filter { $0.label != nil && ($0.opens != nil || $0.press != nil) }, id: \.key) { mark in
                place(mark.x, mark.y, mark.width, mark.height)
                    .accessibilityLabel(mark.label ?? "")
                    .accessibilityValue((mark.says ?? []).joined(separator: ". "))
                    .accessibilityAddTraits(.isButton)
                    .accessibilityAction {
                        if let press = mark.press {
                            model.go(to: press)
                        } else if let target = mark.opens {
                            open(target.opens)
                        }
                    }
            }
        }
    }

    private func place(_ x: Double, _ y: Double, _ width: Double, _ height: Double) -> some View {
        let viewport = model.stage.viewport
        return Rectangle()
            .frame(width: width * viewport.zoom, height: height * viewport.zoom)
            .position(viewport.onScreen(x: x, y: y))
    }
}

struct PointedCard: View {
    let label: String
    let says: [String]
    let does: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(label).font(.headline)
            ForEach(says, id: \.self) { said in
                Text(said).font(.subheadline).foregroundStyle(.secondary)
            }
            if let does { Text(does).font(.subheadline).foregroundStyle(Color.accentColor) }
        }
        .fixedSize(horizontal: false, vertical: true)
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .followedPopup()
    }
}

struct NearPointer: Layout {
    let pointer: CGPoint
    private static let widest: CGFloat = 270
    private static let margin: CGFloat = 6

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        proposal.replacingUnspecifiedDimensions()
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for card in subviews {
            let size = card.sizeThatFits(ProposedViewSize(width: Self.widest, height: nil))
            let fits = pointer.x + 16 + size.width <= bounds.width
            let x = min(fits ? pointer.x + 16 : pointer.x - 14 - size.width, bounds.width - size.width - Self.margin)
            let y = min(pointer.y + 14, bounds.height - size.height - Self.margin)
            card.place(
                at: CGPoint(x: bounds.minX + max(Self.margin, x), y: bounds.minY + max(Self.margin, y)),
                proposal: ProposedViewSize(size))
        }
    }
}

private struct FollowedLegend: View {
    @ObservedObject var model: FollowedModel

    var body: some View {
        if let look = FollowedLook(model.player, at: model.drawnAt, moving: false, pointed: model.pointed) {
            let told = look.now.told
            switch told.page._as {
            case .column:
                VStack(alignment: .leading, spacing: 0) {
                    Text(told.title).font(.system(size: 11, weight: .semibold)).foregroundStyle(.secondary)
                        .padding(.leading, 8)
                        .frame(height: 31)
                    rows(look)
                }
                .padding(.horizontal, 8)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                .overlay(alignment: .trailing) { FollowedPalette.rule.frame(width: 1) }
            case .names, .icons:
                HStack(spacing: told.page._as == .names ? 1 : 0) { rows(look) }
                    .padding(.horizontal, 6)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
                    .overlay(alignment: .bottom) { Divider() }
            case .path:
                HStack(spacing: 6) {
                    ForEach(told.graphs, id: \.word) { graph in
                        if graph.word != told.graphs.first?.word { Text(verbatim: "›").foregroundStyle(.tertiary) }
                        if graph.here == true {
                            Text(graph.title).fontWeight(.semibold)
                        } else {
                            Button(graph.title) { model.go(to: graph.press) }.buttonStyle(.link)
                        }
                    }
                }
                .font(.system(size: 13))
                .lineLimit(1)
                .padding(.horizontal, 14)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
                .overlay(alignment: .bottom) { Divider() }
            }
        }
    }

    private func rows(_ look: FollowedLook) -> some View {
        let told = look.now.told
        return ForEach(told.graphs, id: \.word) { graph in
            if told.page._as == .icons, graph.word != told.graphs.first?.word { Spacer(minLength: 0) }
            let now = look.legend(graph)
            FollowedLegendRow(graph: now.graph, hit: now.hit, as: told.page._as) {
                model.go(to: graph.press)
            }
            .opacity(now.dimmed ? 0.3 : 1)
        }
    }
}

private struct FollowedLegendRow: View {
    let graph: FollowedGraph
    let hit: FollowedLook.Hit?
    let `as`: Components.Schemas.RunStatusFollowedPage._asPayload
    let go: () -> Void

    private var column: Bool { `as` == .column }
    private var icons: Bool { `as` == .icons }
    private var here: Bool { graph.here == true }

    var body: some View {
        Button(action: go) {
            HStack(spacing: column ? 8 : 4) {
                if column || icons {
                    Image(systemName: iconSymbol(graph.icon.rawValue)).font(.system(size: 13))
                        .foregroundStyle(here ? Color.accentColor : .secondary)
                        .frame(width: column ? 20 : 16)
                } else {
                    dot
                }
                if column {
                    VStack(alignment: .leading, spacing: 1) {
                        title(13, .medium)
                        HStack(spacing: 5) {
                            dot
                            Text(graph.says).font(.system(size: 11)).foregroundStyle(.secondary).lineLimit(1)
                        }
                    }
                    Spacer(minLength: 0)
                } else if here || !icons {
                    title(12, .regular).fixedSize()
                }
                mark(column ? 9 : 7)
            }
            .padding(.leading, icons ? 6 : 8)
            .padding(.trailing, icons ? 3 : 5)
            .frame(height: column ? 40 : 26)
            .contentShape(Rectangle())
        }
        .buttonStyle(FollowedPress(on: here, radius: 6))
        .help(graph.says)
        .accessibilityLabel(graph.title)
        .accessibilityValue(graph.says)
        .accessibilityAddTraits(here ? .isSelected : [])
    }

    private func title(_ size: CGFloat, _ weight: Font.Weight) -> some View {
        Text(graph.title).font(.system(size: size, weight: here ? .semibold : weight)).lineLimit(1)
    }

    @ViewBuilder private var dot: some View {
        if let health = graph.health { HealthDot(health: health, size: 8) }
    }

    private func mark(_ size: CGFloat) -> some View {
        ZStack {
            switch hit {
            case .reached: Circle().fill(Color.accentColor).frame(width: size, height: size)
            case .same:
                Text(verbatim: "=").font(.system(size: 11, weight: .semibold)).foregroundStyle(Color.accentColor)
            case nil: EmptyView()
            }
        }
        .frame(width: 9, height: 14)
    }
}

private struct FollowedPress: ButtonStyle {
    var on = false
    let radius: CGFloat

    func makeBody(configuration: Configuration) -> some View {
        Pressed(on: on, radius: radius, label: configuration.label)
    }

    private struct Pressed: View {
        let on: Bool
        let radius: CGFloat
        let label: Configuration.Label
        @State private var over = false

        var body: some View {
            label
                .background(
                    on ? Color.accentColor.opacity(0.15) : over ? FollowedPalette.hover : .clear,
                    in: RoundedRectangle(cornerRadius: radius)
                )
                .onHover { over = $0 }
        }
    }
}

private struct FollowedLatest: View {
    @ObservedObject var model: FollowedModel

    var body: some View {
        if let told = model.player.now?.told {
            HStack(spacing: 6) {
                if let shown = told.shown {
                    Button {
                        model.again(shown.key)
                    } label: {
                        HStack(spacing: 7) {
                            Text(shown.name).font(.system(size: 13, weight: .semibold)).layoutPriority(1)
                            if told.page._as != .icons {
                                Text(shown.what).font(.system(size: 12)).foregroundStyle(.secondary)
                                Text(shown.at).font(.system(size: 11)).monospacedDigit().foregroundStyle(.tertiary)
                                    .fixedSize()
                            }
                        }
                        .lineLimit(1)
                        .padding(.horizontal, 8)
                        .frame(height: 26)
                    }
                    .buttonStyle(FollowedPress(radius: 6))
                    FollowedEnds(shown: shown, oneLine: true, go: model.go).layoutPriority(1)
                } else {
                    Text(told.changes.none ?? "").font(.system(size: 12)).foregroundStyle(.secondary)
                        .padding(.horizontal, 8)
                }
                Spacer(minLength: 0)
                Button {
                    model.opensList.toggle()
                } label: {
                    Text("\(told.changes.latest) \(Image(systemName: "chevron.up"))").font(.system(size: 12))
                        .foregroundStyle(.secondary)
                        .fixedSize()
                        .padding(.horizontal, 8)
                        .frame(height: 26)
                }
                .buttonStyle(FollowedPress(radius: 6))
                .layoutPriority(2)
            }
            .padding(.leading, 8)
            .padding(.trailing, FollowedView.zoomRoom)
            .frame(maxHeight: .infinity)
        }
    }
}

private struct FollowedEnds: View {
    let shown: Components.Schemas.RunStatusFollowedShown
    let oneLine: Bool
    let go: (FollowedAsked) -> Void

    var body: some View {
        FollowedWrap(oneLine: oneLine) {
            Text(shown.reached).font(.system(size: 11.5)).foregroundStyle(.secondary).fixedSize()
            ForEach(shown.ends ?? [], id: \.title) { end in
                let here = end.here == true
                Button {
                    go(end.press)
                } label: {
                    Text(end.title).font(.system(size: 11)).foregroundStyle(here ? Color.primary : .white).fixedSize()
                        .padding(.horizontal, 7)
                        .padding(.vertical, 1.5)
                        .background(here ? Color.clear : .accentColor, in: Capsule())
                        .overlay { if here { Capsule().strokeBorder(FollowedPalette.line) } }
                }
                .buttonStyle(.plain)
                .allowsHitTesting(!here)
            }
        }
        .clipped()
    }
}

private struct FollowedWrap: Layout {
    let oneLine: Bool
    private static let gap: CGFloat = 4

    private func places(of subviews: Subviews, in width: CGFloat) -> (at: [CGPoint], size: CGSize) {
        var (at, line, size): ([CGPoint], CGPoint, CGSize) = ([], .zero, .zero)
        var high: CGFloat = 0
        for part in subviews {
            let own = part.sizeThatFits(.unspecified)
            if line.x > 0, line.x + own.width > width { line = CGPoint(x: 0, y: line.y + high + Self.gap) }
            at.append(line)
            high = max(high, own.height)
            if !oneLine || line.y == 0 {
                size = CGSize(width: max(size.width, line.x + own.width), height: max(size.height, line.y + own.height))
            }
            line.x += own.width + Self.gap
        }
        return (at, size)
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        places(of: subviews, in: proposal.width ?? .infinity).size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (part, at) in zip(subviews, places(of: subviews, in: bounds.width + 0.5).at) {
            let beyond = oneLine && at.y > 0
            part.place(
                at: CGPoint(x: bounds.minX + at.x, y: bounds.minY + at.y + (beyond ? 1000 : 0)), proposal: .unspecified)
        }
    }
}

private struct FollowedList: View {
    @ObservedObject var model: FollowedModel

    var body: some View {
        if let told = model.player.now?.told {
            VStack(alignment: .leading, spacing: 0) {
                Text(told.changes.title).font(.system(size: 11, weight: .semibold)).foregroundStyle(.secondary)
                    .padding(EdgeInsets(top: 11, leading: 16, bottom: 5, trailing: 16))
                ViewThatFits(in: .vertical) {
                    rows(told)
                    ScrollView { rows(told) }
                }
            }
        }
    }

    private func rows(_ told: Components.Schemas.RunStatusFollowed) -> some View {
        let listed = told.changes.each.filter {
            $0.key == told.shown?.key || $0.here == .reached || $0.here != nil && model.listsOthers
        }
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(listed, id: \.key) { change in
                if let shown = told.shown, shown.key == change.key {
                    FollowedShown(shown: shown, again: { model.again(change.key) }, go: model.go)
                } else {
                    row(change)
                }
            }
            if listed.isEmpty, let none = told.changes.none { small(none) }
            if let others = told.changes.others {
                Button {
                    model.listsOthers.toggle()
                } label: {
                    small(model.listsOthers ? told.changes.fewer ?? "" : others)
                }
                .buttonStyle(FollowedPress(radius: 7))
            }
        }
        .padding(.horizontal, 8)
        .padding(.bottom, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func small(_ words: String) -> some View {
        Text(words).font(.system(size: 11)).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            .padding(EdgeInsets(top: 6, leading: 8, bottom: 6, trailing: 8))
    }

    private func row(_ change: FollowedListed) -> some View {
        Button {
            model.again(change.key)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(change.name).font(.system(size: 12, weight: .medium)).frame(maxWidth: 108, alignment: .leading)
                    .fixedSize(horizontal: true, vertical: false)
                Text(change.what).font(.system(size: 11)).foregroundStyle(.secondary)
                Spacer(minLength: 0)
                Text(change.at).font(.system(size: 11)).monospacedDigit().foregroundStyle(.tertiary).fixedSize()
            }
            .lineLimit(1)
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .contentShape(Rectangle())
        }
        .buttonStyle(FollowedPress(radius: 7))
    }
}

private struct FollowedShown: View {
    let shown: Components.Schemas.RunStatusFollowedShown
    let again: () -> Void
    let go: (FollowedAsked) -> Void

    private enum Did { case changed, new, same }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Button(action: again) {
                HStack(alignment: .firstTextBaseline) {
                    Text(shown.name).font(.system(size: 13, weight: .semibold)).lineLimit(1)
                    Spacer(minLength: 6)
                    Text(shown.at).font(.system(size: 11)).monospacedDigit().foregroundStyle(.tertiary)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            did(.changed, shown.changed)
            if let new = shown.new { did(.new, new) }
            if let same = shown.same { did(.same, same) }
            FollowedEnds(shown: shown, oneLine: false, go: go).padding(.top, 3)
            Text(shown.took).font(.system(size: 11)).foregroundStyle(.secondary).padding(.top, 3)
        }
        .padding(EdgeInsets(top: 4, leading: 8, bottom: 8, trailing: 8))
        .background(Color.accentColor.opacity(0.11), in: RoundedRectangle(cornerRadius: 7))
        .padding(.vertical, 2)
    }

    private func did(_ did: Did, _ says: String) -> some View {
        HStack(alignment: .top, spacing: 7) {
            HStack(spacing: 3) {
                switch did {
                case .changed: Circle().fill(Color.accentColor).frame(width: 7, height: 7).padding(.leading, 5)
                case .new: Capsule().fill(Color.accentColor).frame(width: 16, height: 9)
                case .same:
                    Capsule().fill(FollowedPalette.paper).strokeBorder(Color.accentColor, lineWidth: 1.3)
                        .frame(width: 16, height: 9)
                    Text(verbatim: "=").font(.system(size: 10, weight: .semibold)).foregroundStyle(Color.accentColor)
                }
            }
            .frame(width: 26, height: 14, alignment: .leading)
            Text(says).font(.system(size: 11.5)).fixedSize(horizontal: false, vertical: true)
        }
    }
}
