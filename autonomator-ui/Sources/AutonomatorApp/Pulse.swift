import QuartzCore
import SwiftUI

enum Pulse {
    static let dimmed = 0.25
    static let halfPeriod = 0.8

    static func animation(to dimmed: Double = dimmed, in halfPeriod: Double = halfPeriod) -> CABasicAnimation {
        let pulse = CABasicAnimation(keyPath: "opacity")
        pulse.fromValue = 1.0
        pulse.toValue = dimmed
        pulse.duration = halfPeriod
        pulse.autoreverses = true
        pulse.repeatCount = .infinity
        pulse.timeOffset = CACurrentMediaTime().truncatingRemainder(dividingBy: 2 * halfPeriod)
        pulse.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        return pulse
    }
}

struct Pulsing: ViewModifier {
    let on: Bool
    @State private var dim = false

    func body(content: Content) -> some View {
        content
            .opacity(on && dim ? Pulse.dimmed : 1)
            .animation(
                on ? .easeInOut(duration: Pulse.halfPeriod).repeatForever(autoreverses: true) : .default, value: dim
            )
            .onAppear { dim = on }
            .onChange(of: on) { dim = $1 }
    }
}
