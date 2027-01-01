import AppKit
import AutonomatorUICore
import SwiftUI

struct FollowedPalette {
    static let page = Color(nsColor: .windowBackgroundColor)
    static let paper = over(light: 0, dark: 0.06)
    static let third = Color(nsColor: .tertiaryLabelColor)
    static let rule = Color(nsColor: .separatorColor)
    static let hover = Color.primary.opacity(0.06)
    static let line = over(light: 0.2, dark: 0.2)
    static let faint = over(light: 0.115, dark: 0.115)
    static let soft = Color(
        nsColor: NSColor(name: nil) { appearance in
            appearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
                ? NSColor(srgbRed: 0.114, green: 0.2, blue: 0.314, alpha: 1)
                : NSColor(srgbRed: 0.89, green: 0.937, blue: 0.996, alpha: 1)
        })

    static func of(_ health: String?) -> Color { Color(nsColor: RunStatus.Light(health: health).colour) }

    static func tone(_ name: String?) -> Color {
        switch name {
        case nil: .primary
        case "second": .secondary
        case "third": third
        case "accent": .accentColor
        case "onAccent": .white
        case "page": page
        case "paper": paper
        case "faint": faint
        case "line": line
        case "soft": soft
        default: of(name)
        }
    }

    private static func over(light: CGFloat, dark: CGFloat) -> Color {
        Color(
            nsColor: NSColor(name: nil) { appearance in
                var mixed = NSColor.gridColor
                appearance.performAsCurrentDrawingAppearance {
                    let isDark = appearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
                    let background = NSColor.windowBackgroundColor.usingColorSpace(.sRGB)
                    mixed =
                        background?.blended(withFraction: isDark ? dark : light, of: isDark ? .white : .black) ?? mixed
                }
                return mixed
            })
    }
}

struct FollowedPen {
    private typealias Palette = FollowedPalette
    private typealias Mark = FollowedMark

    private var context: GraphicsContext
    private let look: FollowedLook
    private let stage: FollowedStage
    private let slide: FollowedSlide?
    private let date: Date

    private static let dimmedMark = 0.25
    private static let dimmedLine = 0.22
    private static let dimmedText = 0.35
    private static let named = 12.0

    init(
        _ context: GraphicsContext, _ look: FollowedLook, on stage: FollowedStage, slide: FollowedSlide?, at date: Date
    ) {
        self.context = context
        self.context.translateBy(x: stage.viewport.origin.x, y: stage.viewport.origin.y)
        self.context.scaleBy(x: stage.viewport.zoom, y: stage.viewport.zoom)
        self.look = look
        self.stage = stage
        self.slide = slide
        self.date = date
    }

    private var told: Components.Schemas.RunStatusFollowed { look.now.told }
    private var slid: Double { slide?.share(at: date) ?? 1 }

    private func hides(_ key: String?) -> Bool { slide?.isNew(key) == true && slid < 0.75 }

    private func faded(_ opacity: Double) -> GraphicsContext {
        var context = context
        context.opacity = opacity
        return context
    }

    private func y(_ y: Double, _ stays: Bool?) -> Double { stage.y(y, stays, in: look.now) }

    func drawGround() {
        for mark in told.marks where mark.under == true { draw(mark) }
        for frame in told.frames ?? [] {
            let box = CGRect(x: frame.x, y: frame.y, width: frame.width, height: frame.height)
            context.stroke(Path(roundedRect: box, cornerRadius: frame.radius), with: .color(Palette.rule), lineWidth: 1)
        }
        if let row = look.pointed?.row, row.press != nil {
            let box = CGRect(x: row.x, y: row.y, width: row.width, height: row.head ?? row.height)
            context.fill(Path(roundedRect: box, cornerRadius: 5), with: .color(Palette.hover))
        }
        let context = faded(slide?.comesIn(at: date) ?? 1)
        for i in told.lines.indices { drawLine(i, in: context) }
        var joints = context
        if look.lit != nil { joints.opacity *= Self.dimmedLine }
        for joint in told.joints ?? [] {
            joints.fill(disc(joint.x, y(joint.y, joint.stays), 1.5), with: .color(Palette.line))
        }
        for health in ["ok", "attention", "error"] {
            for (i, line) in told.lines.enumerated()
            where line.dashed != true && look.health(ofLine: i) == health && isSeen(i) {
                stroke(route(i), max(1.6, line.width), Palette.of(health).opacity(lineOpacity(i)), in: context)
            }
        }
        for light in look.lights where look.isMarked(by: light) && told.lines[light.line].unseen != true {
            let opacity = covering(light.line) * lineOpacity(light.line)
            stroke(route(light.line), marked(light.line), colour(of: light).opacity(opacity), in: context)
            if told.lines[light.line].dashed == true {
                stroke(
                    arrowhead(light.line), 1.2, colour(of: light).opacity(lineOpacity(light.line)), in: context)
            }
        }
    }

    private func isSeen(_ i: Int) -> Bool { told.lines[i].unseen != true || look.lit?.lines.contains(i) == true }

    private func lineOpacity(_ i: Int) -> Double { look.lit?.lines.contains(i) == false ? Self.dimmedLine : 1 }

    private func covering(_ i: Int) -> Double { told.lines[i].health == nil ? 0.8 : 1 }

    private func marked(_ i: Int) -> Double { max(1.7, told.lines[i].width * 0.8) }

    private func colour(of light: Components.Schemas.RunStatusFollowedLight) -> Color {
        light.health.map { Palette.of($0.rawValue) } ?? .accentColor
    }

    private func drawLine(_ i: Int, in context: GraphicsContext) {
        let line = told.lines[i]
        guard isSeen(i) else { return }
        if line.dashed == true {
            let colour = Palette.third.opacity(look.lit == nil ? 1 : 0.3)
            context.stroke(route(i), with: .color(colour), style: StrokeStyle(lineWidth: line.width, dash: [3, 4]))
            stroke(arrowhead(i), 1.2, colour, in: context)
            return
        }
        if let tone = line.tone {
            let colour = Palette.tone(tone.rawValue).opacity(line.faint == true ? 0.5 : 1)
            return stroke(route(i), line.width, colour.opacity(lineOpacity(i)), in: context)
        }
        let lit = look.lit?.lines.contains(i) == true
        let colour = lit ? Color.primary.opacity(0.75) : line.faint == true ? Palette.faint : Palette.line
        stroke(route(i), line.width, lit ? colour : colour.opacity(lineOpacity(i)), in: context)
    }

    private func arrowhead(_ i: Int) -> Path {
        let ends = told.lines[i].points.suffix(2).map { CGPoint(x: $0.x, y: y($0.y, $0.stays)) }
        let (from, to) = (ends[0], ends[1])
        var head = Path()
        head.addLines([CGPoint(x: -4.5, y: 4), CGPoint(x: 0.5, y: 0), CGPoint(x: -4.5, y: -4)])
        let turned = CGAffineTransform(translationX: to.x, y: to.y).rotated(by: atan2(to.y - from.y, to.x - from.x))
        return head.applying(turned)
    }

    private func route(_ i: Int) -> Path {
        let points = told.lines[i].points
        let at = points.map { CGPoint(x: $0.x, y: y($0.y, $0.stays)) }
        var path = Path()
        path.move(to: at[0])
        for n in at.indices.dropFirst() {
            if let bend = points[n].bend, bend.count == 2 {
                path.addCurve(
                    to: at[n], control1: CGPoint(x: bend[0].x, y: y(bend[0].y, points[n - 1].stays)),
                    control2: CGPoint(x: bend[1].x, y: y(bend[1].y, points[n].stays)))
            } else if let turn = points[n].turn, n + 1 < at.count {
                let sides = [at[n - 1], at[n + 1]].map { hypot($0.x - at[n].x, $0.y - at[n].y) }
                path.addArc(tangent1End: at[n], tangent2End: at[n + 1], radius: min(turn, sides[0] / 2, sides[1] / 2))
            } else {
                path.addLine(to: at[n])
            }
        }
        return path
    }

    func drawLights() {
        guard look.player.isPlaying else { return }
        for light in look.lights where look.isRunning(light) {
            let (path, colour) = (route(light.line), colour(of: light))
            let share = min(1, (look.at - Double(light.from)) / max(1, Double(light.to - light.from)))
            let fades = Double((light.fades ?? 0) - light.to)
            let left = min(1, 1 - (look.at - Double(light.to)) / max(1, fades))
            let run = path.trimmedPath(from: 0, to: share)
            if told.lines[light.line].unseen != true {
                stroke(
                    run, marked(light.line), colour.opacity(look.quiet ? 0.3 * left : covering(light.line)), in: context
                )
            }
            let leaves = told.lines[light.line].points[0]
            let head = run.currentPoint ?? CGPoint(x: leaves.x, y: y(leaves.y, leaves.stays))
            guard share < 1 else { continue }
            let comet = look.quiet ? 0.45 : 1
            context.fill(disc(head.x, head.y, 7.5), with: .color(colour.opacity(0.22 * comet)))
            context.fill(disc(head.x, head.y, 3.3), with: .color(colour.opacity(comet)))
        }
    }

    func drawMarks() {
        for mark in told.marks where mark.under != true { draw(mark) }
        for row in told.rows ?? [] where !hides(row.key) {
            guard let arrow = row.arrow else { continue }
            let (long, short) = (3.8, 2.15)
            var head = Path()
            head.addLines([CGPoint(x: -short, y: -long), CGPoint(x: short, y: 0), CGPoint(x: -short, y: long)])
            let turned = CGAffineTransform(translationX: arrow.x, y: arrow.y).rotated(
                by: row.open == true ? .pi / 2 : 0)
            stroke(head.applying(turned), 1.4, Palette.third, in: faded(textOpacity(row.key)))
        }
    }

    func drawMovingMarks() {
        guard look.player.isPlaying else { return }
        for mark in told.marks where moves(mark) { draw(mark) }
    }

    private func moves(_ mark: Mark) -> Bool {
        func within(_ since: Double, _ lasts: Int) -> Bool { since >= 0 && since < Double(lasts) }
        switch mark.kind {
        case .state: return mark.width == mark.height && within(look.since(state: mark.key), told.pace.rings)
        case .status: return within(look.since(mark.key), told.pace.turns)
        case .app: return within(look.since(mark.key), told.pace.rings)
        case .end: return !look.quiet && within(look.since(mark.key), told.pace.glows)
        case .evaluator:
            guard let fill = look.fill(mark.key) else { return false }
            return within(look.at - Double(fill.from), fill.to - fill.from)
                || look.quiet && within(look.at - Double(fill.to), (fill.fades ?? 0) - fill.to)
        case .told, .reached, .box: return false
        }
    }

    private func draw(_ mark: Mark) {
        let by = slide?.offset(of: mark.key, at: date)
        var context = context
        context.opacity = look.lit?.has(mark.of ?? mark.key) == false ? Self.dimmedMark : 1
        context.opacity *= look.landed(mark.of ?? mark.key)
        if slide?.isNew(mark.key) == true { context.opacity *= max(0, slid * 2 - 1) }
        var mark = mark
        mark.x += by?.x ?? 0
        mark.y = y(mark.y, mark.stays) + (by?.y ?? 0)
        mark.width += by?.width ?? 0
        mark.height += by?.height ?? 0
        switch mark.kind {
        case .state: drawState(mark, in: context)
        case .told: drawTold(mark, in: context)
        case .evaluator: drawEvaluator(mark, in: context)
        case .status: drawStatus(mark, in: context)
        case .app: drawApp(mark, in: context)
        case .end: drawEnd(mark, in: context)
        case .reached: drawReached(mark, in: context)
        case .box: drawBox(mark, in: context)
        }
    }

    private func outline(_ mark: Mark, _ more: Double = 0) -> Path {
        let round = mark.kind == .evaluator ? min(mark.height / 2, Self.named) : min(mark.width, mark.height) / 2
        let box = CGRect(
            x: mark.x - mark.width / 2, y: mark.y - mark.height / 2, width: mark.width, height: mark.height)
        return Path(roundedRect: box.insetBy(dx: -more, dy: -more), cornerRadius: (mark.radius ?? round) + more)
    }

    private func edge(_ mark: Mark, _ path: Path, _ width: Double, _ dash: [CGFloat], in context: GraphicsContext) {
        let dashed = mark.dashed == true
        context.stroke(
            path, with: .color(dashed ? Palette.third : Palette.line),
            style: StrokeStyle(lineWidth: width, dash: dashed ? dash : []))
    }

    private func ring(
        _ mark: Mark, _ share: Double, _ spread: Double, _ width: Double, _ colour: Color, in context: GraphicsContext
    ) {
        guard look.moving, share >= 0, share < 1 else { return }
        let ring = disc(mark.x, mark.y, mark.width / 2 + spread * share)
        context.stroke(ring, with: .color(colour.opacity(1 - share)), lineWidth: width)
    }

    private func drawState(_ mark: Mark, in context: GraphicsContext) {
        let since = look.since(state: mark.key)
        if mark.width == mark.height { ring(mark, since / Double(told.pace.rings), 7, 1.5, .accentColor, in: context) }
        context.fill(outline(mark), with: .color(since >= 0 ? .accentColor : Palette.of(nil)))
    }

    private func drawTold(_ mark: Mark, in context: GraphicsContext) {
        let told = look.since(mark.key) >= 0
        context.fill(outline(mark), with: .color(told ? .accentColor : Palette.page))
        context.stroke(outline(mark), with: .color(told ? .accentColor : Palette.third), lineWidth: 1)
    }

    private func drawEvaluator(_ mark: Mark, in context: GraphicsContext) {
        let shape = outline(mark)
        let named = mark.height > Self.named
        let width = named ? 1.1 : 0.9
        context.fill(shape, with: .color(Palette.paper))
        guard let fill = look.fill(mark.key), look.at >= Double(look.moving ? fill.from : fill.to) else {
            return edge(mark, shape, width, [3, 2.5], in: context)
        }
        let over = look.at >= Double(fill.to)
        var strength = look.quiet ? 0.5 : 1
        if look.quiet, over {
            let gone = (look.at - Double(fill.to)) / max(1, Double((fill.fades ?? 0) - fill.to))
            strength = look.moving ? max(0, 1 - gone) : 0
        }
        if !over || fill.new == true {
            let share = over ? 1 : (look.at - Double(fill.from)) / max(1, Double(fill.to - fill.from))
            let filled = !over ? 0.6 : named || look.quiet ? 0.26 : 0.75
            var part = shape.boundingRect
            if mark.down == true { part.size.height *= share } else { part.size.width *= share }
            var inside = context
            inside.clip(to: shape)
            inside.fill(Path(part), with: .color(.accentColor.opacity(filled * strength)))
        }
        if strength > 0 {
            context.stroke(shape, with: .color(.accentColor.opacity(strength)), lineWidth: width)
        } else {
            edge(mark, shape, width, [3, 2.5], in: context)
        }
        if over, fill.new != true {
            let size = named ? 13 : max(9, mark.height * 1.7)
            drawEquals(mark.x + mark.width / 2 + 2.5, mark.y, size, strength, in: context)
        }
    }

    private func drawEquals(_ x: Double, _ y: Double, _ size: Double, _ opacity: Double, in context: GraphicsContext) {
        for at in [y - size * 0.13, y + size * 0.13] {
            var path = Path()
            path.addLines([CGPoint(x: x, y: at), CGPoint(x: x + size * 0.52, y: at)])
            stroke(path, size * 0.12, .accentColor.opacity(opacity), in: context)
        }
    }

    private func drawStatus(_ mark: Mark, in context: GraphicsContext) {
        let colour = Palette.of(look.health(of: mark))
        if mark.dashed == true {
            context.fill(outline(mark, 2.6), with: .color(Palette.page))
            context.stroke(
                outline(mark, 2.6), with: .color(look.since(mark.key) >= 0 ? .accentColor : Palette.third),
                style: StrokeStyle(lineWidth: 1, dash: [2, 2.2]))
        }
        context.fill(outline(mark), with: .color(colour))
        ring(mark, look.since(mark.key) / Double(told.pace.turns), 9, 2, colour, in: context)
    }

    private func drawApp(_ mark: Mark, in context: GraphicsContext) {
        let (colour, radius) = (Palette.of(look.health(of: mark)), mark.width / 2)
        context.fill(outline(mark, radius * 0.22), with: .color(colour.opacity(0.16)))
        context.fill(outline(mark), with: .color(Palette.paper))
        context.stroke(
            outline(mark), with: .color(colour),
            style: StrokeStyle(lineWidth: radius * 0.14, dash: mark.dashed == true ? [4, 3] : []))
        ring(mark, look.since(mark.key) / Double(told.pace.rings), 16, 3, colour, in: context)
    }

    private func drawEnd(_ mark: Mark, in context: GraphicsContext) {
        let (since, glows) = (look.since(mark.key), Double(told.pace.glows))
        let hit = since >= 0 && !look.quiet
        if hit, look.moving, since < glows {
            context.fill(outline(mark, 4), with: .color(.accentColor.opacity(0.22 * (1 - since / glows))))
        }
        context.fill(outline(mark), with: .color(Palette.paper))
        context.stroke(outline(mark), with: .color(hit ? .accentColor : Palette.rule), lineWidth: hit ? 1.5 : 1)
        if !look.quiet, let fill = look.fill(mark.key), fill.new != true, look.at >= Double(fill.to) {
            let x = mark.x - mark.width / 2 - 9
            context.fill(disc(x, mark.y, 7.5), with: .color(Palette.page))
            drawEquals(x - 3.4, mark.y, 13, 1, in: context)
        }
    }

    private func drawReached(_ mark: Mark, in context: GraphicsContext) {
        guard !look.quiet, look.since(mark.key) >= 0 else { return }
        context.fill(outline(mark), with: .color(.accentColor.opacity(0.16)))
    }

    private func drawBox(_ mark: Mark, in context: GraphicsContext) {
        if let colour = mark.colour {
            let opacity = mark.pale == true ? 0.24 : 1
            context.fill(outline(mark), with: .color(Palette.tone(colour.rawValue).opacity(opacity)))
        }
        if let line = mark.outline {
            context.stroke(
                outline(mark), with: .color(Palette.tone(line.rawValue)),
                style: StrokeStyle(lineWidth: 1.2, dash: mark.dashed == true ? [3, 2.5] : []))
        } else if mark.colour == .paper {
            edge(mark, outline(mark), 1, [3, 2.5], in: context)
        }
    }

    private func textOpacity(_ of: String?) -> Double { look.lit?.has(of) == false ? Self.dimmedText : 1 }

    func drawWords() {
        for icon in told.icons ?? [] {
            write(icon.of, icon.x, icon.y, icon.stays) { context, at in
                let image = Text(Image(systemName: iconSymbol(icon.name.rawValue)))
                context.draw(
                    image.font(.system(size: icon.size * 0.86, weight: .medium))
                        .foregroundStyle(Palette.tone(icon.tone?.rawValue)), at: at)
            }
        }
        for text in told.texts ?? [] {
            write(text.of, text.x, text.y, text.stays) { context, at in
                context.translateBy(x: at.x, y: at.y)
                if text.upright == true { context.rotate(by: .degrees(-90)) }
                let anchor: UnitPoint = text.align == .center ? .center : text.align == .right ? .trailing : .leading
                context.draw(
                    Text(verbatim: look.says(text))
                        .font(.system(size: text.size, weight: text.bold == true ? .semibold : .regular))
                        .foregroundStyle(look.since(state: text.of) >= 0 ? .primary : Palette.tone(text.tone?.rawValue)),
                    at: .zero, anchor: anchor)
            }
        }
    }

    private func write(
        _ of: String?, _ x: Double, _ y: Double, _ stays: Bool?, _ draw: (inout GraphicsContext, CGPoint) -> Void
    ) {
        guard !hides(of) else { return }
        let by = slide?.offset(of: of, at: date)
        var context = faded(textOpacity(of) * look.landed(of))
        draw(&context, CGPoint(x: x + (by?.x ?? 0), y: self.y(y, stays) + (by?.y ?? 0)))
    }

    private func stroke(_ path: Path, _ width: Double, _ colour: Color, in context: GraphicsContext) {
        context.stroke(
            path, with: .color(colour), style: StrokeStyle(lineWidth: width, lineCap: .round, lineJoin: .round))
    }

    private func disc(_ x: Double, _ y: Double, _ radius: Double) -> Path {
        Path(ellipseIn: CGRect(x: x - radius, y: y - radius, width: 2 * radius, height: 2 * radius))
    }
}
