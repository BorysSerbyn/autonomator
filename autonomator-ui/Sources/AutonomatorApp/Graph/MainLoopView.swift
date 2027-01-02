import AppKit
import AutonomatorUICore
import SwiftUI

struct MainLoopView: View {
    @ObservedObject var model: MainLoopModel
    let opensReliesOn: () -> Void
    @State private var pointer: CGPoint?
    @Environment(\.colorScheme) private var scheme

    private func palette(_ drawing: MainLoop) -> MainLoopPalette {
        MainLoopPalette(tones: drawing.tones.additionalProperties, dark: scheme == .dark)
    }

    var body: some View {
        if let drawing = model.drawing {
            VStack(spacing: 0) {
                GeometryReader { room in
                    ScrollView(.vertical) {
                        stage(drawing)
                            .frame(width: CGFloat(drawing.asked.width ?? 0), height: drawing.height.at(model.turning.at))
                            .frame(width: room.size.width, alignment: .center)
                    }
                    .scrollBounceBehavior(.basedOnSize)
                }
                foot(drawing)
            }
            .background { ticking }
            .background(palette(drawing).color("page"))
        }
    }

    private func stage(_ drawing: MainLoop) -> some View {
        ZStack(alignment: .topLeading) {
            light(drawing)
            Canvas { [moment = model.turning.at, palette = palette(drawing)] context, _ in
                MainLoopPen(drawing: drawing, moment: moment, palette: palette).draw(in: context)
            }
            .opacity(model.shown)
            .accessibilityElement()
            .accessibilityLabel(drawing.says)
            .allowsHitTesting(false)
            if lit(drawing) {
                let words = RunStatus.says(model.appStatus)
                Circle().fill(.clear).contentShape(Circle())
                    .frame(width: drawing.light.radius * 2, height: drawing.light.radius * 2)
                    .onContinuousHover(coordinateSpace: .named(Self.stage)) { phase in
                        if case .active(let point) = phase { pointer = point } else { pointer = nil }
                    }
                    .onTapGesture(perform: opensReliesOn)
                    .accessibilityElement()
                    .accessibilityLabel(words.joined(separator: ". "))
                    .accessibilityHint(drawing.light.does)
                    .accessibilityAddTraits(.isButton)
                    .accessibilityAction(.default, opensReliesOn)
                    .position(x: drawing.light.x, y: drawing.light.y)
                if let pointer {
                    NearPointer(pointer: pointer) {
                        PointedCard(label: words[0], says: Array(words.dropFirst()), does: drawing.light.does)
                    }
                    .allowsHitTesting(false)
                }
            }
        }
        .coordinateSpace(.named(Self.stage))
        .onChange(of: lit(drawing)) { pointer = nil }
    }

    private static let stage = "main loop"

    private func lit(_ drawing: MainLoop) -> Bool { drawing.light.opacity.at(model.turning.at) == 1 }

    private func light(_ drawing: MainLoop) -> some View {
        StatusLight(
            colour: palette(drawing).light(RunStatus.light(for: model.appStatus)),
            pulses: lit(drawing) && !model.still && RunStatus.pulsing(for: model.appStatus), pace: drawing.pace
        )
        .frame(width: drawing.light.radius * 2, height: drawing.light.radius * 2)
        .position(x: drawing.light.x, y: drawing.light.y)
        .opacity(drawing.light.opacity.at(model.turning.at) * model.shown)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }

    private func foot(_ drawing: MainLoop) -> some View {
        let other = drawing.views[1 - model.turning.to]
        return Button(action: model.turnOver) {
            HStack(spacing: 7) {
                Image(systemName: iconSymbol(other.icon.rawValue)).frame(width: 15, height: 15)
                Text(other.title)
            }
            .font(.system(size: 13, weight: .semibold))
            .padding(.horizontal, 13)
            .frame(height: 32)
            .background(palette(drawing).color("button"), in: RoundedRectangle(cornerRadius: 7))
            .contentShape(RoundedRectangle(cornerRadius: 7))
        }
        .buttonStyle(.plain)
        .padding(.bottom, 8)
        .frame(maxWidth: .infinity)
        .frame(height: CGFloat(drawing.foot))
    }

    @ViewBuilder private var ticking: some View {
        if model.moves {
            TimelineView(.animation) { timeline in
                Color.clear.onChange(of: timeline.date) { _, date in model.tick(date) }
            }
        }
    }
}

private struct StatusLight: NSViewRepresentable {
    let colour: NSColor
    let pulses: Bool
    let pace: MainLoopPace

    final class Dot: NSView {
        private static let pulseKey = "pulse"
        var colour = NSColor.clear { didSet { layer?.backgroundColor = colour.cgColor } }

        override init(frame: NSRect) {
            super.init(frame: frame)
            wantsLayer = true
        }

        required init?(coder: NSCoder) { nil }

        override func layout() {
            super.layout()
            layer?.cornerRadius = bounds.height / 2
        }

        func pulse(_ on: Bool, _ pace: MainLoopPace) {
            let active = layer?.animation(forKey: Self.pulseKey) != nil
            if on, !active {
                layer?.add(Pulse.animation(to: pace.dims, in: Double(pace.pulses) / 1000), forKey: Self.pulseKey)
            } else if !on, active {
                layer?.removeAnimation(forKey: Self.pulseKey)
            }
        }
    }

    func makeNSView(context: Context) -> Dot { Dot(frame: .zero) }

    func updateNSView(_ dot: Dot, context: Context) {
        dot.colour = colour
        dot.pulse(pulses, pace)
    }
}
