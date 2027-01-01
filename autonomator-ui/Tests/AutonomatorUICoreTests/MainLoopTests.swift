import Testing

@testable import AutonomatorUICore

private let pace = MainLoopPace(
    takes: 1500, ramp: 600, starts: 0.2, smooths: 80, longest: 50, fades: 200, pulses: 800, dims: 0.7)

@Test func turningRoundHalfwayGoesBackWithoutAJolt() {
    var turning = MainLoopTurning()
    var (places, steps) = ([0.0], 0)
    func runs(_ most: Int) {
        for _ in 0..<most where turning.moves {
            turning.step(1000 / 60, pace)
            places.append(turning.at)
            steps += 1
        }
    }
    turning.turnOver(from: true)
    runs(50)
    let halfway = turning.at
    turning.turnOver(from: false)
    runs(300)
    #expect(halfway > 0.2 && halfway < 0.9)
    #expect(turning.at == 0 && !turning.moves && steps < 200)
    let speeds = zip(places.dropFirst(), places).map { $0 - $1 }.dropLast()
    #expect(zip(speeds.dropFirst(), speeds).allSatisfy { abs($0 - $1) < 0.005 })
}

@Test func aTrackIsBlendedBetweenItsMoments() {
    #expect([3.0].at(0.7) == 3)
    #expect([0.0, 10, 30].at(0.75) == 20)
    #expect([0.0, 10, 30].at(1) == 30)
}
