import AppKit
import AutonomatorUICore
import SwiftUI

struct LoopsKey: View {
    static let room: CGFloat = 44
    let kinds: [Components.Schemas.RunStatusGraphKind]

    var body: some View {
        ViewThatFits(in: .horizontal) {
            row(kinds)
            VStack(alignment: .leading, spacing: 5) {
                row(kinds.dropLast())
                row(kinds.suffix(1))
            }
            VStack(alignment: .leading, spacing: 5) {
                ForEach(kinds.indices, id: \.self) { row(kinds[$0...$0]) }
            }
        }
        .font(.callout)
        .graphPanel()
    }

    private func row(_ shown: some Collection<Components.Schemas.RunStatusGraphKind>) -> some View {
        HStack(spacing: 14) {
            ForEach(Array(shown), id: \.title) { kind in
                HStack(spacing: 5) {
                    Image(systemName: iconSymbol(kind.icon.rawValue)).foregroundStyle(.secondary)
                    Text(kind.title).lineLimit(1).fixedSize()
                }
            }
        }
    }
}

struct LoopsCanvas: View {
    let loops: Components.Schemas.RunStatusLoops
    let nodes: [StatusNode]
    let iconSize: Double
    let viewport: GraphViewport
    let hovered: String?
    let hoveredGroup: String?

    private static let line = Color(nsColor: .systemGray)
    private static let paper = Color(nsColor: .controlBackgroundColor)
    private static let headLength: CGFloat = 7
    private static let headWidth: CGFloat = 6.8
    private static let heavyHead: CGFloat = 1.25
    private static let hatchPitch: Double = 8

    private var zoom: CGFloat { viewport.zoom }
    private var worded: Bool { zoom >= GraphViewport.worded }

    var body: some View {
        Canvas { context, _ in
            let things = Dictionary(uniqueKeysWithValues: nodes.map { ($0.key, $0) })
            for outside in loops.outside { draw(outside, in: context) }
            for loop in loops.each {
                if let frame = loop.frame { draw(frame, in: layer(context, for: loop)) }
            }
            for loop in loops.each {
                for line in loop.lines ?? [] { draw(line, in: layer(context, for: loop)) }
            }
            for loop in loops.each { drawMarks(of: loop, things, in: layer(context, for: loop)) }
        }
    }

    private func layer(_ context: GraphicsContext, for loop: Components.Schemas.RunStatusLoop) -> GraphicsContext {
        var layer = context
        layer.opacity = hoveredGroup == nil || loop.group == hoveredGroup ? 1 : 0.25
        return layer
    }

    private func draw(_ outside: Components.Schemas.RunStatusOutside, in context: GraphicsContext) {
        var edge = Path()
        edge.move(to: viewport.onScreen(x: outside.x, y: outside.y))
        edge.addLine(to: viewport.onScreen(x: outside.x + outside.width, y: outside.y))
        context.stroke(edge, with: .color(Self.line), lineWidth: 1.3)
        var hatch = Path()
        for x in stride(
            from: outside.hatch, through: outside.x + outside.width - outside.depth, by: Self.hatchPitch)
        {
            hatch.move(to: viewport.onScreen(x: x, y: outside.y + outside.depth))
            hatch.addLine(to: viewport.onScreen(x: x + outside.depth, y: outside.y))
        }
        context.stroke(hatch, with: .color(Color.primary.opacity(0.1)), lineWidth: 1)
        draw(outside.words, size: loops.textSize, .regular, .secondary, in: context)
    }

    private func draw(_ frame: Components.Schemas.RunStatusFrame, in context: GraphicsContext) {
        let corner = viewport.onScreen(x: frame.x, y: frame.y)
        let box = Path(
            roundedRect: CGRect(
                origin: corner, size: CGSize(width: frame.width * zoom, height: frame.height * zoom)),
            cornerRadius: frame.radius * zoom)
        context.fill(box, with: .color(Self.paper.opacity(0.55)))
        context.stroke(box, with: .color(Color.primary.opacity(0.2)), lineWidth: 1)
    }

    private func draw(_ line: Components.Schemas.RunStatusLine, in context: GraphicsContext) {
        let route = line.points.map { point in
            (
                end: viewport.onScreen(x: point.x, y: point.y),
                bend: (point.bend ?? []).map { viewport.onScreen(x: $0.x, y: $0.y) }
            )
        }
        guard route.count > 1, let last = route.last else { return }
        let tip = last.end
        let before = last.bend.last ?? route[route.count - 2].end
        let along = max(hypot(tip.x - before.x, tip.y - before.y), 0.001)
        let step = CGVector(dx: (tip.x - before.x) / along, dy: (tip.y - before.y) / along)
        let heavy = line.heavy == true
        let scale = zoom * (heavy ? Self.heavyHead : 1)
        let length = Self.headLength * scale
        let half = Self.headWidth * scale / 2
        func short(of point: CGPoint) -> CGPoint {
            CGPoint(x: point.x - step.dx * length / 2, y: point.y - step.dy * length / 2)
        }
        var path = Path()
        path.move(to: route[0].end)
        for (index, stretch) in route.enumerated().dropFirst() {
            let underHead = line.arrow == true && index == route.count - 1
            let end = underHead ? short(of: stretch.end) : stretch.end
            if stretch.bend.count == 2 {
                path.addCurve(
                    to: end, control1: stretch.bend[0],
                    control2: underHead ? short(of: stretch.bend[1]) : stretch.bend[1])
            } else {
                path.addLine(to: end)
            }
        }
        context.stroke(
            path, with: .color(heavy ? Color.primary : Self.line),
            style: StrokeStyle(
                lineWidth: heavy ? max(2.2 * zoom, 1.8) : max(1.3 * zoom, 1), lineJoin: .round,
                dash: line.dotted == true ? [2 * zoom, 5 * zoom] : []))
        guard line.arrow == true else { return }
        let base = CGPoint(x: tip.x - step.dx * length, y: tip.y - step.dy * length)
        var head = Path()
        head.addLines([
            tip, CGPoint(x: base.x - step.dy * half, y: base.y + step.dx * half),
            CGPoint(x: base.x + step.dy * half, y: base.y - step.dx * half),
        ])
        head.closeSubpath()
        context.fill(head, with: .color(heavy ? Color.primary : Color.secondary))
    }

    private func drawMarks(
        of loop: Components.Schemas.RunStatusLoop, _ things: [String: StatusNode], in context: GraphicsContext
    ) {
        let heavy = loop.open == true
        for key in loop.things {
            guard let node = things[key], let drawn = node.drawn else { continue }
            let centre = viewport.onScreen(x: drawn.x, y: drawn.y)
            drawCircle(at: centre, size: iconSize * zoom, heavy: heavy, lit: key == hovered, in: context)
            draw(icon: drawn.icon.rawValue, at: centre, size: iconSize * 0.45, .primary, in: context)
            let shift: CGFloat = iconSize * 0.35 * zoom
            draw(health: node, at: CGPoint(x: centre.x + shift, y: centre.y + shift), in: context)
            if let name = drawn.name { draw(name, size: loops.nameSize, .semibold, .primary, in: context) }
        }
        for element in loop.elements ?? [] {
            let centre = viewport.onScreen(x: element.x, y: element.y)
            drawCircle(
                at: centre, size: loops.elementSize * zoom, heavy: heavy, lit: element.key == hovered, in: context)
            draw(icon: element.icon.rawValue, at: centre, size: loops.elementSize * 0.5, .primary, in: context)
            if let name = element.name { draw(name, size: loops.textSize, .regular, .primary, in: context) }
            if let wake = element.wake { draw(wake, size: loops.textSize, .regular, .secondary, in: context) }
        }
        if let you = loop.you {
            draw(
                icon: you.icon.rawValue, at: viewport.onScreen(x: you.x, y: you.y), size: loops.elementSize * 0.8,
                you.key == hovered ? .accentColor : .secondary, in: context)
        }
        if let end = loop.end {
            drawCircle(
                at: viewport.onScreen(x: end.x, y: end.y), size: end.size * zoom, heavy: true, lit: false, in: context)
            draw(end.words, size: loops.textSize, .semibold, .primary, in: context)
        }
    }

    private func drawCircle(at centre: CGPoint, size: CGFloat, heavy: Bool, lit: Bool, in context: GraphicsContext) {
        let circle = Path(ellipseIn: square(around: centre, size))
        context.fill(circle, with: .color(Self.paper))
        let colour = lit ? Color.accentColor : heavy ? Color.primary : Color.primary.opacity(0.25)
        context.stroke(circle, with: .color(colour), lineWidth: heavy ? max(2.2 * zoom, 1.8) : lit ? 2 : 1)
    }

    private func draw(health node: StatusNode, at centre: CGPoint, in context: GraphicsContext) {
        let size = max(11 * zoom, 6)
        context.fill(
            Path(ellipseIn: square(around: centre, size + 3)), with: .color(Color(nsColor: .windowBackgroundColor)))
        let light = RunStatus.Light(health: node.status.health.rawValue)
        context.fill(Path(ellipseIn: square(around: centre, size)), with: .color(Color(nsColor: light.colour)))
    }

    private func draw(
        icon: String, at centre: CGPoint, size: Double, _ colour: Color, in context: GraphicsContext
    ) {
        let symbol = Text(Image(systemName: iconSymbol(icon)))
            .font(.system(size: size * zoom, weight: .medium))
            .foregroundStyle(colour)
        context.draw(symbol, at: centre)
    }

    private func draw(
        _ words: Components.Schemas.RunStatusWords, size: Double, _ weight: Font.Weight, _ colour: Color,
        in context: GraphicsContext
    ) {
        guard worded else { return }
        for (index, line) in words.lines.enumerated() {
            let text = Text(verbatim: line)
                .font(.system(size: size * zoom, weight: weight))
                .foregroundStyle(colour)
            context.draw(text, at: viewport.onScreen(x: words.x, y: words.y + Double(index) * loops.lineHeight))
        }
        if let icon = words.icon {
            draw(
                icon: icon.name.rawValue, at: viewport.onScreen(x: icon.x, y: icon.y), size: icon.size * 0.94, colour,
                in: context)
        }
    }

    private func square(around centre: CGPoint, _ size: CGFloat) -> CGRect {
        CGRect(x: centre.x - size / 2, y: centre.y - size / 2, width: size, height: size)
    }
}
