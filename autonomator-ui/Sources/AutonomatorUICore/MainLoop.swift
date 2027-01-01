import CoreGraphics
import Foundation

public typealias MainLoop = Components.Schemas.RunStatusMainLoop
public typealias MainLoopPace = Components.Schemas.RunStatusMainLoopPace

public struct MainLoopTurning: Equatable, Sendable {
    public private(set) var at = 0.0
    public private(set) var to = 0
    private var speed = 0.0
    private var pull = 0.0
    private var since = 0.0

    public init() {}

    public var moves: Bool { at != Double(to) }

    public mutating func turnOver(from rest: Bool) {
        to = 1 - to
        if rest { (speed, pull, since) = (0, 0, 0) }
    }

    public mutating func lands() { at = Double(to) }

    public mutating func step(_ milliseconds: Double, _ pace: MainLoopPace) {
        let took = max(0, min(milliseconds, Double(pace.longest)))
        since += took
        let share = pace.starts + (1 - pace.starts) * min(1, since / Double(pace.ramp))
        let full = (to == 1 ? 1 : -1) * share / Double(pace.takes)
        let follows = min(1, took / Double(pace.smooths))
        pull += (full - pull) * follows
        speed += (pull - speed) * follows
        at = max(0, min(1, at + speed * took))
    }
}

extension Array where Element == Double {
    public func at(_ moment: Double) -> Double {
        guard count > 1 else { return first ?? 0 }
        let place = moment * Double(count - 1)
        let before = Swift.min(Int(place), count - 2)
        return self[before] + (self[before + 1] - self[before]) * (place - Double(before))
    }
}

extension Components.Schemas.RunStatusMainLoopPoint {
    public func at(_ moment: Double) -> CGPoint { CGPoint(x: x.at(moment), y: y.at(moment)) }
}
