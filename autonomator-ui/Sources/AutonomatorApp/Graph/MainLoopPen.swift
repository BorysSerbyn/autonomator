import AppKit
import AutonomatorUICore
import SwiftUI

struct MainLoopPalette {
    struct Colour {
        let red, green, blue: Double

        init(_ hex: UInt32) {
            (red, green, blue) = (Double(hex >> 16 & 0xff) / 255, Double(hex >> 8 & 0xff) / 255, Double(hex & 0xff) / 255)
        }

        private init(red: Double, green: Double, blue: Double) { (self.red, self.green, self.blue) = (red, green, blue) }

        func towards(_ other: Colour, _ share: Double) -> Colour {
            Colour(
                red: red + (other.red - red) * share, green: green + (other.green - green) * share,
                blue: blue + (other.blue - blue) * share)
        }

        var color: Color { Color(.sRGB, red: red, green: green, blue: blue) }
    }

    let dark: Bool

    func colour(_ tone: String) -> Colour {
        let (light, dark) = Self.tones[tone] ?? Self.text
        return Colour(self.dark ? dark : light)
    }

    func color(_ tone: String) -> Color {
        switch tone {
        case "onMiddle": .white
        case "onMiddleSoft": .white.opacity(0.2)
        default: colour(tone).color
        }
    }

    func light(_ light: RunStatus.Light) -> NSColor {
        let shade = switch light {
        case .green: colour("green")
        case .yellow: colour("yellow")
        case .red: colour("red")
        case .grey: colour("grey")
        }
        return NSColor(srgbRed: shade.red, green: shade.green, blue: shade.blue, alpha: 1)
    }

    private static let text: (UInt32, UInt32) = (0x1D1D1F, 0xECECF0)
    private static let tones: [String: (UInt32, UInt32)] = [
        "state": (0x0A8FC0, 0x3CC4F0), "dispatcher": (0x1F7CF2, 0x55A2FF), "outside": (0x4F5CF0, 0x868FFF),
        "writer": (0x7C4DF0, 0xAB8BFF), "middle": (0x4B52E0, 0x7D83FF),
        "statePale": (0xC9ECF8, 0x173E4D), "dispatcherPale": (0xCFE3FD, 0x1A3458), "outsidePale": (0xD9DCFD, 0x2A2D5C),
        "writerPale": (0xE4DAFD, 0x3A2D5E), "middlePale": (0xE8E9FD, 0x2B2D52),
        "stateVeil": (0x9DE3F9, 0x0F5D79), "dispatcherVeil": (0xA9D1FF, 0x15498F), "outsideVeil": (0xBDC3FF, 0x353B97),
        "writerVeil": (0xD3BFFF, 0x553B9B), "middleVeil": (0xDBDDFF, 0x373B83),
        "paper": (0xFFFFFF, 0x2A2A2D), "line": (0xC4C4CA, 0x515157), "page": (0xF5F5F7, 0x1F1F21),
        "text": text, "second": (0x6E6E73, 0xA1A1A6),
        "green": (0xC4ECCE, 0x22502F), "yellow": (0xF7E6A1, 0x57491A), "red": (0xF9CDCA, 0x612D2D),
        "grey": (0xD9D9DE, 0x46464B),
    ]
}

struct MainLoopPen {
    private typealias Line = Components.Schemas.RunStatusMainLoopLine

    let drawing: MainLoop
    let moment: Double
    let palette: MainLoopPalette
    private static let veil = 0.5
    private static let outline = 1.2
    private static let tipScale = 1.3
    private static let filled = ["bolt": "bolt.fill", "eye": "eye.fill", "hand": "hand.tap.fill"]

    func draw(in context: GraphicsContext) {
        for tint in drawing.tints where tint.opacity.at(moment) > 0 {
            var faded = context
            faded.opacity = tint.opacity.at(moment)
            faded.fill(path(tint), with: shading(tint))
        }
        var veiled = context
        veiled.opacity = Self.veil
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
        let (from, to) = (palette.colour(line.from.rawValue), palette.colour(line.to.rawValue))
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
        tip(at: at[at.count - 1], from: at[at.count - 2], palette.colour(arrow.to.rawValue).color, in: context)
        if arrow.both == true { tip(at: at[0], from: at[1], palette.colour(arrow.from.rawValue).color, in: context) }
    }

    private func tip(at: CGPoint, from: CGPoint, _ color: Color, in context: GraphicsContext) {
        let corners = [(1.5, 1.0), (9, 5), (1.5, 9), (3.2, 5)].map {
            CGPoint(x: ($0.0 - 6.5) * Self.tipScale, y: ($0.1 - 5) * Self.tipScale)
        }
        var tip = Path()
        tip.addLines(corners)
        tip.closeSubpath()
        let placed = tip.applying(
            CGAffineTransform(translationX: at.x, y: at.y).rotated(by: atan2(at.y - from.y, at.x - from.x)))
        context.fill(placed, with: .color(color))
        context.stroke(
            placed, with: .color(color),
            style: StrokeStyle(lineWidth: Self.tipScale, lineCap: .round, lineJoin: .round))
    }

    private func draw(_ box: Components.Schemas.RunStatusMainLoopBox, in context: GraphicsContext) {
        let size = CGSize(width: box.width.at(moment), height: box.height.at(moment))
        let origin = CGPoint(x: box.x.at(moment) - size.width / 2, y: box.y.at(moment) - size.height / 2)
        let shape = Path(
            roundedRect: CGRect(origin: origin, size: size), cornerRadius: box.radius.at(moment), style: .circular)
        context.fill(shape, with: .color(palette.color(box.tone.rawValue)))
        if let outline = box.outline {
            context.stroke(shape, with: .color(palette.color(outline.rawValue)), lineWidth: Self.outline)
        }
    }

    private func draw(_ icon: Components.Schemas.RunStatusMainLoopIcon, in context: GraphicsContext) {
        let middle = CGPoint(x: icon.x.at(moment), y: icon.y.at(moment))
        if icon.name == .hook { return drawHook(at: middle, icon.size, palette.color(icon.tone.rawValue), in: context) }
        let symbol = Text(Image(systemName: Self.filled[icon.name.rawValue] ?? iconSymbol(icon.name.rawValue)))
            .font(.system(size: icon.size * 0.8, weight: .semibold))
            .foregroundStyle(palette.color(icon.tone.rawValue))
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
            .foregroundStyle(palette.color(text.tone.rawValue))
        context.draw(
            words, at: CGPoint(x: text.x.at(moment), y: text.y.at(moment)),
            anchor: UnitPoint(x: text.align.at(moment), y: 0.5))
    }
}
