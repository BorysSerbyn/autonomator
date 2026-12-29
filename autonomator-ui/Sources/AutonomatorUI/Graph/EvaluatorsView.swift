import AppKit
import AutonomatorUICore
import SwiftUI

struct EvaluatorsStage: View {
    let player: EvaluatorsPlayer
    let viewport: GraphViewport
    let pointed: String?
    let pointedRow: String?
    let advance: (Date) -> Void

    private static let playing = 1.0 / 60
    private static let beating = 0.1

    var body: some View {
        let moves = player.playing != nil || beats
        TimelineView(.animation(minimumInterval: player.playing == nil ? Self.beating : Self.playing, paused: !moves)) {
            timeline in
            ZStack(alignment: .topLeading) {
                ForEach([false, true], id: \.self) { reached in
                    EvaluatorsStill(
                        reached: reached, player: player, date: timeline.date,
                        turned: reached ? player.turned(at: timeline.date) : 0, viewport: viewport, pointed: pointed,
                        pointedRow: pointedRow
                    )
                    .equatable()
                }
                if moves, !player.still {
                    Canvas { context, _ in
                        guard let look = look(at: timeline.date) else { return }
                        EvaluatorsPen(context: context, viewport: viewport, look: look).drawMoving(at: timeline.date)
                    }
                }
            }
            .onChange(of: player.isOver(at: timeline.date)) { _, over in if over { advance(timeline.date) } }
        }
        .overlay(alignment: .top) {
            if let drawing = player.now, drawing.worded(at: viewport.zoom) {
                EvaluatorsColumns(columns: drawing.evaluators.columns, viewport: viewport)
            }
        }
    }

    private var beats: Bool {
        !player.still && player.now?.marks.contains { $0.node?.status.idling == false } == true
    }

    private func look(at date: Date) -> EvaluatorsLook? {
        player.look(
            at: date, moving: true, pointingAt: pointed, group: player.now?.row(pointedRow)?.closes)
    }
}

extension EvaluatorsRow {
    var closes: String? { press.map { $0.flag != .open } == true ? group : nil }
}

private struct EvaluatorsStill: View, Equatable {
    let reached: Bool
    let player: EvaluatorsPlayer
    let date: Date
    let turned: Int
    let viewport: GraphViewport
    let pointed: String?
    let pointedRow: String?

    nonisolated static func == (a: Self, b: Self) -> Bool {
        a.reached == b.reached && a.player.message == b.player.message
            && a.player.playing?.change.key == b.player.playing?.change.key
            && a.player.shown == b.player.shown && a.player.still == b.player.still && a.turned == b.turned
            && a.viewport == b.viewport && a.pointed == b.pointed && a.pointedRow == b.pointedRow
    }

    var body: some View {
        Canvas { context, _ in
            let row = player.now?.row(pointedRow)
            guard
                let look = player.look(at: date, moving: false, pointingAt: pointed, group: row?.closes)
            else { return }
            let pen = EvaluatorsPen(context: context, viewport: viewport, look: look)
            if reached {
                pen.drawReached()
            } else {
                pen.drawGround(under: player.playing == nil && pointed == nil ? row : nil)
            }
        }
    }
}

struct EvaluatorsPen {
    let context: GraphicsContext
    let viewport: GraphViewport
    let look: EvaluatorsLook

    private static let background = Color(nsColor: .windowBackgroundColor)
    private static let paper = Color(nsColor: .controlBackgroundColor)
    private static let line = over(0.2)
    private static let faint = over(0.115)
    private static let home: CGFloat = 0.46
    private static let homeRing: CGFloat = 4.5
    private static let homeGlow: CGFloat = 9

    private static func over(_ share: CGFloat) -> Color {
        Color(
            nsColor: NSColor(name: nil) { appearance in
                var mixed = NSColor.gridColor
                appearance.performAsCurrentDrawingAppearance {
                    let dark = appearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
                    let background = NSColor.windowBackgroundColor.usingColorSpace(.sRGB)
                    mixed = background?.blended(withFraction: share, of: dark ? .white : .black) ?? mixed
                }
                return mixed
            })
    }

    private static func colour(_ health: String?) -> Color {
        Color(nsColor: RunStatus.Light(health: health).colour)
    }

    private static func brought(_ health: String?) -> Color { health == nil ? .accentColor : colour(health) }

    private var zoom: CGFloat { viewport.zoom }
    private var drawing: EvaluatorsDrawing { look.now }
    private var worded: Bool { drawing.worded(at: zoom) }

    func drawGround(under row: EvaluatorsRow?) {
        if let row, row.press != nil, row.frame == nil {
            let box = CGRect(x: row.x, y: row.y, width: row.width, height: row.height).insetBy(dx: 0, dy: 0.5)
            context.fill(shape(box, radius: 5), with: .color(Color.primary.opacity(0.05)))
        }
        for frame in drawing.evaluators.rows.compactMap(\.frame) {
            let box = shape(
                CGRect(x: frame.x, y: frame.y, width: frame.width, height: frame.height), radius: frame.radius)
            context.fill(box, with: .color(Self.paper.opacity(0.62)))
            context.stroke(box, with: .color(Self.faint), lineWidth: 1)
        }
        drawLines()
        if let paths = look.paths {
            for line in paths.lines where drawing.evaluators.lines[line].unseen != true {
                stroke(drawing.routes[line].points, 1.6, 1.4, .accentColor, in: context)
            }
        }
        drawHealthOfLines(reached: false)
        for row in drawing.evaluators.rows {
            var context = context
            context.opacity = look.group == nil || row.group == look.group ? 1 : 0.35
            draw(row.title, in: context)
        }
        for mark in drawing.marks where !look.beats(mark) && !look.reaches(mark) { draw(mark) }
    }

    func drawReached() {
        drawHealthOfLines(reached: true)
        drawMarkedLines()
        draw(look.head, in: context)
        for mark in drawing.marks where !look.beats(mark) && look.reaches(mark) { draw(mark) }
    }

    func drawMoving(at date: Date) {
        for comet in look.running {
            let colour = Self.brought(comet.health)
            for piece in comet.tail {
                stroke(piece.points, piece.width, piece.width, colour.opacity(piece.opacity), in: context)
            }
            if let head = comet.head { context.fill(disc(head.at, head.radius), with: .color(colour)) }
        }
        let beat = 0.62 + 0.38 * cos(date.timeIntervalSinceReferenceDate * 1000 / 255)
        for mark in drawing.marks where look.moves(mark) { draw(mark, beat: look.beats(mark) ? beat : 1) }
    }

    private func drawLines() {
        let pale = look.paths != nil || look.group != nil
        for faint in [true, false] {
            var path = Path()
            for (line, route) in zip(drawing.evaluators.lines, drawing.routes)
            where line.unseen != true && (line.faint == true) == faint {
                path.addLines(route.points.map(on))
            }
            context.stroke(
                path, with: .color(faint || pale ? Self.faint : Self.line),
                style: StrokeStyle(lineWidth: max((faint ? 0.9 : 1.1) * zoom, faint ? 0.9 : 1), lineJoin: .round))
        }
        var joints = Path()
        for joint in drawing.evaluators.joints { joints.addPath(disc(CGPoint(x: joint.x, y: joint.y), 1.6)) }
        context.fill(joints, with: .color(look.paths == nil ? Self.line : Self.faint))
    }

    private func drawHealthOfLines(reached: Bool) {
        guard look.paths == nil else { return }
        for (i, line) in drawing.evaluators.lines.enumerated()
        where line.unseen != true && look.reaches(line: i) == reached {
            guard let health = look.health(ofLine: i) else { continue }
            let opacity = look.group == nil ? 0.8 : 0.25
            stroke(drawing.routes[i].points, 1.6, 1.3, Self.colour(health).opacity(opacity), in: context)
        }
    }

    private func drawMarkedLines() {
        guard look.paths == nil, look.group == nil else { return }
        for marked in look.lines {
            let colour = Self.brought(marked.health).opacity(marked.quiet ? 0.3 : 0.5)
            stroke(drawing.routes[marked.line].points, 1.5, 1.2, colour, in: context)
        }
    }

    private func draw(_ mark: EvaluatorsMark, beat: Double = 1) {
        var context = context
        context.opacity = look.opacity(of: mark.key, in: mark.group)
        switch mark.kind {
        case .status: drawStatus(mark, beat, in: context)
        case .state: drawState(mark, in: context)
        case .evaluator: drawEvaluator(mark, in: context)
        case .end: drawEnd(mark, in: context)
        }
    }

    private func drawStatus(_ mark: EvaluatorsMark, _ beat: Double, in context: GraphicsContext) {
        let colour = Self.colour(look.health(of: mark))
        let radius = mark.frame.width / 2
        if let gone = look.ring(of: mark) {
            let far = radius > 20 ? 21 : radius * 1.8 + 3
            let ring = disc(mark.centre, radius + gone * far)
            context.stroke(ring, with: .color(colour.opacity(0.5 * (1 - gone))), lineWidth: 1.5 * zoom)
        }
        if mark.key == drawing.home {
            context.fill(disc(mark.centre, radius + Self.homeGlow), with: .color(colour.opacity(0.13)))
            context.fill(disc(mark.centre, radius), with: .color(Self.paper))
            context.stroke(
                disc(mark.centre, radius), with: .color(colour.opacity(beat)), lineWidth: Self.homeRing * zoom)
            let icon = mark.node?.drawn?.icon.rawValue ?? ""
            draw(icon: icon, at: mark.centre, size: mark.frame.width * Self.home, .primary, in: context)
            return
        }
        context.fill(disc(mark.centre, radius + 1.3), with: .color(Self.background))
        context.fill(
            disc(mark.centre, radius * (1 + 0.6 * look.pop(of: mark))), with: .color(colour.opacity(beat)))
        if look.paths?.keys.contains(mark.key) == true {
            context.stroke(disc(mark.centre, radius + 2.5), with: .color(.accentColor), lineWidth: max(1.5 * zoom, 1))
        }
    }

    private func drawState(_ mark: EvaluatorsMark, in context: GraphicsContext) {
        let lit = look.lights(mark)
        let colour = lit ? Color.accentColor : mark.words == nil ? Color(nsColor: .tertiaryLabelColor) : .secondary
        context.fill(shape(mark.frame), with: .color(colour))
        if let gone = look.flash(of: mark) {
            context.stroke(
                disc(mark.centre, 3 + 13 * gone), with: .color(.accentColor.opacity(0.7 * (1 - gone))),
                lineWidth: 1.6 * zoom)
        }
        if let words = mark.words { draw(words, lit ? .primary : .secondary, in: context) }
    }

    private func drawEvaluator(_ mark: EvaluatorsMark, in context: GraphicsContext) {
        let filled = look.filled(mark)
        let capsule = shape(mark.frame)
        context.fill(capsule, with: .color(Self.paper))
        if filled.part > 0 {
            var inside = context
            inside.clip(to: capsule)
            var part = mark.frame
            part.size.width *= filled.part
            inside.fill(shape(part, radius: 0), with: .color(.accentColor.opacity(filled.strength)))
        }
        let blue = filled.ran || look.paths?.keys.contains(mark.key) == true
        let least = mark.words == nil ? 0.9 : 1
        context.stroke(
            capsule, with: .color(blue ? .accentColor : Color(nsColor: .tertiaryLabelColor)),
            lineWidth: max(least * zoom, 0.9))
        if let words = mark.words {
            draw(words, filled.strength > 0.6 && filled.part > 0.5 ? .white : .primary, in: context)
        }
        guard filled.same else { return }
        let size = mark.words == nil ? 0.7 : 1
        let centre = CGPoint(x: mark.frame.maxX + (mark.words == nil ? 5 : 9), y: mark.frame.midY)
        context.fill(disc(centre, 6.5 * size), with: .color(Self.background))
        for y in [centre.y - 2 * size, centre.y + 2 * size] {
            stroke(
                [CGPoint(x: centre.x - 3.6 * size, y: y), CGPoint(x: centre.x + 3.6 * size, y: y)], 1.7 * size, 0,
                .accentColor, in: context)
        }
    }

    private func drawEnd(_ mark: EvaluatorsMark, in context: GraphicsContext) {
        context.fill(shape(mark.frame), with: .color(Self.background))
        context.stroke(
            shape(mark.frame), with: .color(look.lights(mark) ? .accentColor : Color(nsColor: .tertiaryLabelColor)),
            lineWidth: 1.4 * zoom)
        if look.told(mark) { context.fill(disc(mark.centre, 1.6), with: .color(.accentColor)) }
        if let words = mark.words { draw(words, .secondary, in: context) }
    }

    private func draw(_ title: Components.Schemas.RunStatusTitle, in context: GraphicsContext) {
        if let arrow = title.arrow {
            let size = arrow.size / 7
            let head =
                arrow.open == true
                ? [(-3.4, -1.6), (0, 1.8), (3.4, -1.6)] : [(-1.6, -3.4), (1.8, 0), (-1.6, 3.4)]
            stroke(
                head.map { CGPoint(x: arrow.x + $0.0 * size, y: arrow.y + $0.1 * size) }, 1.5 * size, 0,
                Color(nsColor: .tertiaryLabelColor), in: context)
        }
        if let icon = title.icon {
            draw(
                icon: icon.name.rawValue, at: CGPoint(x: icon.x, y: icon.y), size: icon.size * 0.94, .secondary,
                in: context)
        }
        for words in title.words ?? [] { draw(words, words.faint == true ? .secondary : .primary, in: context) }
    }

    private func draw(_ words: Components.Schemas.RunStatusText, _ colour: Color, in context: GraphicsContext) {
        guard worded else { return }
        let anchor: UnitPoint = words.align == .center ? .center : words.align == .right ? .trailing : .leading
        context.draw(
            Text(verbatim: words.text)
                .font(.system(size: words.size * zoom, weight: words.bold == true ? .semibold : .regular))
                .foregroundStyle(colour),
            at: on(CGPoint(x: words.x, y: words.y)), anchor: anchor)
    }

    private func draw(icon: String, at centre: CGPoint, size: Double, _ colour: Color, in context: GraphicsContext) {
        context.draw(
            Text(Image(systemName: iconSymbol(icon))).font(.system(size: size * zoom, weight: .medium))
                .foregroundStyle(colour), at: on(centre))
    }

    private func stroke(
        _ points: [CGPoint], _ width: Double, _ least: Double, _ colour: Color, in context: GraphicsContext
    ) {
        var path = Path()
        path.addLines(points.map(on))
        context.stroke(
            path, with: .color(colour),
            style: StrokeStyle(lineWidth: max(width * zoom, least), lineCap: .round, lineJoin: .round))
    }

    private func on(_ point: CGPoint) -> CGPoint { viewport.onScreen(x: point.x, y: point.y) }

    private func shape(_ box: CGRect, radius: CGFloat? = nil) -> Path {
        let size = CGSize(width: box.width * zoom, height: box.height * zoom)
        let round = min(radius ?? .infinity, box.width / 2, box.height / 2)
        return Path(roundedRect: CGRect(origin: on(box.origin), size: size), cornerRadius: round * zoom)
    }

    private func disc(_ centre: CGPoint, _ radius: CGFloat) -> Path {
        shape(CGRect(x: centre.x - radius, y: centre.y - radius, width: 2 * radius, height: 2 * radius))
    }
}

private struct EvaluatorsColumns: View {
    let columns: [Components.Schemas.RunStatusColumn]
    let viewport: GraphViewport

    var body: some View {
        Canvas { context, _ in
            let placed = columns.map { column in
                (
                    x: viewport.onScreen(x: column.x, y: 0).x,
                    title: context.resolve(Text(column.title).font(.system(size: 11.5, weight: .semibold))),
                    says: context.resolve(Text(column.says).font(.system(size: 10.5)).foregroundStyle(.secondary))
                )
            }
            let halves = placed.map { $0.says.measure(in: CGSize(width: 1000, height: 100)).width / 2 }
            let fits = zip(placed.indices, placed.indices.dropFirst()).allSatisfy { a, b in
                placed[a].x + halves[a] + 4 < placed[b].x - halves[b]
            }
            for column in placed {
                context.draw(column.title, at: CGPoint(x: column.x, y: fits ? 13 : 20))
                if fits { context.draw(column.says, at: CGPoint(x: column.x, y: 28)) }
            }
        }
        .frame(height: GraphViewport.columns)
        .background { if viewport.origin.y < GraphViewport.columns { Color(nsColor: .windowBackgroundColor) } }
        .overlay(alignment: .bottom) { if viewport.origin.y < GraphViewport.columns { Divider() } }
        .allowsHitTesting(false)
    }
}

struct EvaluatorsCard: View {
    let label: String
    let says: [String]
    var node: StatusNode?

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(label).font(.headline)
            if let node, let drawn = node.drawn {
                HStack(spacing: 6) {
                    HealthDot(health: node.status.health.rawValue, size: 8)
                    Text(drawn.summary).fixedSize(horizontal: false, vertical: true)
                }
                .font(.subheadline)
            }
            ForEach(says, id: \.self) { said in
                Text(said).font(.subheadline).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }
        }
        .graphCard()
    }
}

struct Under: Layout {
    let mark: CGRect
    private static let widest: CGFloat = 290
    private static let clearance: CGFloat = 9
    private static let margin: CGFloat = 8

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        proposal.replacingUnspecifiedDimensions()
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for card in subviews {
            let size = card.sizeThatFits(ProposedViewSize(width: Self.widest, height: nil))
            var y = mark.maxY + Self.clearance
            if y + size.height > bounds.height - Self.margin { y = mark.minY - Self.clearance - size.height }
            let x = max(Self.margin, min(mark.midX - 24, bounds.width - size.width - Self.margin))
            card.place(
                at: CGPoint(x: bounds.minX + x, y: bounds.minY + max(Self.margin, y)), proposal: ProposedViewSize(size))
        }
    }
}

struct LatestChanges: View {
    private struct Shown: Equatable {
        let key: String?
        let place: Int?
        let height: CGFloat
    }

    let player: EvaluatorsPlayer
    let roomy: Bool
    let replay: (String) -> Void
    @State private var all: CGFloat = 0
    @State private var shown: CGFloat = 0

    private static let width: CGFloat = 262
    private static let more: CGFloat = 60
    private static let peek: CGFloat = 10

    var body: some View {
        if !rows.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                Text("Latest changes").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                    .padding(.horizontal, 6)
                ScrollViewReader { list in
                    ScrollView {
                        VStack(alignment: .leading, spacing: 1) {
                            ForEach(rows, id: \.key) { change in
                                LatestChange(change: change.told, shown: change.key == player.shown) {
                                    replay(change.key)
                                }
                                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height in
                                    if change.key == first { shown = height }
                                }
                            }
                        }
                        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { all = $0 }
                    }
                    .frame(height: min(all, shown + (roomy ? Self.more : Self.peek)))
                    .onChange(of: Shown(key: player.shown, place: place, height: shown)) { _, now in
                        if let key = now.key { list.scrollTo(key) }
                    }
                }
            }
            .frame(width: Self.width)
            .graphPanel(padding: 6)
        }
    }

    private var rows: [EvaluatorsChange] { player.now?.changes.filter { !$0.quiet } ?? [] }

    private var place: Int? { rows.firstIndex { $0.key == player.shown } }

    private var first: String? { place == nil ? rows.first?.key : player.shown }
}

private struct LatestChange: View {
    let change: Components.Schemas.RunStatusChange
    let shown: Bool
    let replay: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: replay) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(change.name).font(.callout.weight(shown ? .semibold : .regular)).lineLimit(1)
                    if !shown { Text(change.what).font(.caption).foregroundStyle(.secondary).lineLimit(1) }
                    Spacer(minLength: 0)
                    Text(change.at).font(.caption.monospacedDigit()).foregroundStyle(.tertiary).fixedSize()
                }
                if shown {
                    did(change.changed) { Circle().fill(Color.accentColor).frame(width: 7, height: 7) }
                    if let new = change.new { did(new) { Capsule().fill(Color.accentColor).frame(width: 16, height: 9) } }
                    if let same = change.same { did(same) { unchanged } }
                    Text(change.took).font(.caption).foregroundStyle(.tertiary)
                }
            }
            .padding(.horizontal, 6)
            .padding(.vertical, 4)
            .background(
                shown ? Color.accentColor.opacity(0.12) : Color.primary.opacity(hovered ? 0.05 : 0),
                in: RoundedRectangle(cornerRadius: 6)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .help("Click to play it again")
    }

    private var unchanged: some View {
        HStack(spacing: 3) {
            Capsule().strokeBorder(Color.accentColor, lineWidth: 1.3).frame(width: 16, height: 9)
            VStack(spacing: 2) { ForEach(0..<2, id: \.self) { _ in Color.accentColor.frame(width: 5, height: 1.3) } }
        }
    }

    private func did(_ words: String, @ViewBuilder mark: () -> some View) -> some View {
        HStack(alignment: .top, spacing: 4) {
            mark().frame(width: 26, height: 14, alignment: .leading)
            Text(words).font(.subheadline).fixedSize(horizontal: false, vertical: true)
        }
    }
}
