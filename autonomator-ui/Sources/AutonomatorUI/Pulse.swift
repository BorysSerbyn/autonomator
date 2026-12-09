import QuartzCore
import SwiftUI

/// How a dot pulses while something runs, the menu bar's and every row's:
/// it fades to `dimmed` over `halfPeriod`, and back.
enum Pulse {
    static let dimmed = 0.25
    static let halfPeriod = 0.8

    /// The menu bar dot's pulse.
    static func animation() -> CABasicAnimation {
        let pulse = CABasicAnimation(keyPath: "opacity")
        pulse.fromValue = 1.0
        pulse.toValue = dimmed
        pulse.duration = halfPeriod
        pulse.autoreverses = true
        pulse.repeatCount = .infinity
        pulse.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        return pulse
    }
}

/// A row's dot, pulsing while `on`.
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
