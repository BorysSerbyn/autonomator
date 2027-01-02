import AppKit
import AutonomatorUICore
import SwiftUI

struct MainLoopPalette {
    struct Colour {
        let red, green, blue, alpha: Double

        init(_ written: String) {
            let digits = written.dropFirst()
            let hex = UInt32(digits.count == 6 ? digits + "ff" : digits, radix: 16) ?? 0
            let channel = { (shift: UInt32) in Double(hex >> shift & 0xff) / 255 }
            (red, green, blue, alpha) = (channel(24), channel(16), channel(8), channel(0))
        }

        private init(red: Double, green: Double, blue: Double, alpha: Double) {
            (self.red, self.green, self.blue, self.alpha) = (red, green, blue, alpha)
        }

        func towards(_ other: Colour, _ share: Double) -> Colour {
            Colour(
                red: red + (other.red - red) * share, green: green + (other.green - green) * share,
                blue: blue + (other.blue - blue) * share, alpha: alpha)
        }

        var color: Color { Color(.sRGB, red: red, green: green, blue: blue, opacity: alpha) }
    }

    let tones: [String: Components.Schemas.RunStatusMainLoopTone]
    let dark: Bool

    func colour(_ tone: String) -> Colour {
        let written = tones[tone]
        return Colour((dark ? written?.dark : written?.light) ?? "")
    }

    func color(_ tone: String) -> Color { colour(tone).color }

    func light(_ light: RunStatus.Light) -> NSColor {
        let shade = switch light {
        case .green: colour("green")
        case .yellow: colour("yellow")
        case .red: colour("red")
        case .grey: colour("grey")
        }
        return NSColor(srgbRed: shade.red, green: shade.green, blue: shade.blue, alpha: 1)
    }
}

struct MainLoopPen {
    private typealias Line = Components.Schemas.RunStatusMainLoopLine

    let drawing: MainLoop
    let moment: Double
    let palette: MainLoopPalette
    private static let filled = ["bolt": "bolt.fill", "eye": "eye.fill", "hand": "hand.tap.fill"]

    func draw(in context: GraphicsContext) {
        for tint in drawing.tints where tint.opacity.at(moment) > 0 {
            var faded = context
            faded.opacity = tint.opacity.at(moment)
            faded.fill(path(tint), with: shading(tint))
        }
        var veiled = context
        veiled.opacity = drawing.veil
        veiled.drawLayer { layer in
            for band in drawing.bands where band.opacity.at(moment) > 0 {
                var faded = layer
                faded.opacity = band.opacity.at(moment)
                stroke(band, in: faded)
            }
        }
        for arrow in drawing.arrows where arrow.opacity.at(moment) > 0 {
            if arrow.opacity.at(moment) == 1 {
                drawArrow(arrow, in: context)
            } else {
                var faded = context
                faded.opacity = arrow.opacity.at(moment)
                faded.drawLayer { drawArrow(arrow, in: $0) }
            }
        }
        for shape in drawing.shapes where shape.opacity.at(moment) > 0 {
            var faded = context
            faded.opacity = shape.opacity.at(moment)
            if let box = shape.box { draw(box, in: faded) }
            if let icon = shape.icon { draw(icon, in: faded) }
            if let text = shape.text { draw(text, in: faded) }
        }
    }

    private func path(_ line: Line) -> Path {
        Path { path in
            let at = line.path.map { $0.at(moment) }
            guard let first = at.first else { return }
            path.move(to: first)
            for i in stride(from: 1, to: at.count - 2, by: 3) {
                path.addCurve(to: at[i + 2], control1: at[i], control2: at[i + 1])
            }
        }
    }

    private func shading(_ line: Line) -> GraphicsContext.Shading {
        let (from, to) = (palette.colour(line.from), palette.colour(line.to))
        let colours = [line.starts, line.ends].map { from.towards(to, $0.at(moment)).color }
        return .linearGradient(
            Gradient(colors: colours), startPoint: line.along[0].at(moment), endPoint: line.along[1].at(moment))
    }

    private func stroke(_ line: Line, in context: GraphicsContext) {
        context.stroke(
            path(line), with: shading(line),
            style: StrokeStyle(lineWidth: line.width?.at(moment) ?? 1, lineCap: .round, lineJoin: .round))
    }

    private func drawArrow(_ arrow: Line, in context: GraphicsContext) {
        stroke(arrow, in: context)
        let at = arrow.path.map { $0.at(moment) }
        guard at.count >= 4 else { return }
        tip(at: at[at.count - 1], from: at[at.count - 2], palette.colour(arrow.to).color, in: context)
        if arrow.both == true { tip(at: at[0], from: at[1], palette.colour(arrow.from).color, in: context) }
    }

    private func tip(at: CGPoint, from: CGPoint, _ color: Color, in context: GraphicsContext) {
        var tip = Path()
        tip.addLines(drawing.tip.corners.map { CGPoint(x: $0.x, y: $0.y) })
        tip.closeSubpath()
        let placed = tip.applying(
            CGAffineTransform(translationX: at.x, y: at.y).rotated(by: atan2(at.y - from.y, at.x - from.x)))
        context.fill(placed, with: .color(color))
        context.stroke(
            placed, with: .color(color),
            style: StrokeStyle(lineWidth: drawing.tip.outline, lineCap: .round, lineJoin: .round))
    }

    private func draw(_ box: Components.Schemas.RunStatusMainLoopBox, in context: GraphicsContext) {
        let size = CGSize(width: box.width.at(moment), height: box.height.at(moment))
        let origin = CGPoint(x: box.x.at(moment) - size.width / 2, y: box.y.at(moment) - size.height / 2)
        let shape = Path(
            roundedRect: CGRect(origin: origin, size: size), cornerRadius: box.radius.at(moment), style: .circular)
        context.fill(shape, with: .color(palette.color(box.tone)))
        if let outline = box.outline {
            context.stroke(shape, with: .color(palette.color(outline)), lineWidth: drawing.outline)
        }
    }

    private func draw(_ icon: Components.Schemas.RunStatusMainLoopIcon, in context: GraphicsContext) {
        let middle = CGPoint(x: icon.x.at(moment), y: icon.y.at(moment))
        if icon.name == .hook { return drawHook(at: middle, icon.size, palette.color(icon.tone), in: context) }
        let symbol = Text(Image(systemName: Self.filled[icon.name.rawValue] ?? iconSymbol(icon.name.rawValue)))
            .font(.system(size: icon.size * 0.8, weight: .semibold))
            .foregroundStyle(palette.color(icon.tone))
        context.draw(symbol, at: middle)
    }

    private func drawHook(at middle: CGPoint, _ size: Double, _ color: Color, in context: GraphicsContext) {
        var placed = context
        placed.translateBy(x: middle.x - size / 2, y: middle.y - size / 2)
        placed.scaleBy(x: size / 24, y: size / 24)
        let shank = Path { path in
            path.move(to: CGPoint(x: 15, y: 6.5))
            path.addLine(to: CGPoint(x: 15, y: 15))
            path.addArc(
                center: CGPoint(x: 10, y: 15), radius: 5, startAngle: .zero, endAngle: .degrees(180), clockwise: false)
            path.addLine(to: CGPoint(x: 5, y: 11.5))
            path.addLine(to: CGPoint(x: 8.5, y: 14))
        }
        placed.stroke(shank, with: .color(color), style: StrokeStyle(lineWidth: 2.3, lineCap: .round, lineJoin: .round))
        let eye = Path(ellipseIn: CGRect(x: 12.8, y: 1.8, width: 4.4, height: 4.4))
        placed.stroke(eye, with: .color(color), lineWidth: 1.9)
    }

    private func draw(_ text: Components.Schemas.RunStatusMainLoopText, in context: GraphicsContext) {
        let words = Text(text.text)
            .font(.system(size: text.size.at(moment), weight: text.bold == true ? .semibold : .regular))
            .foregroundStyle(palette.color(text.tone))
        context.draw(
            words, at: CGPoint(x: text.x.at(moment), y: text.y.at(moment)),
            anchor: UnitPoint(x: text.align.at(moment), y: 0.5))
    }
}
