import Foundation

public struct FollowedPlayer: Sendable {
    struct Play: Sendable {
        var change: FollowedChange
        let again: Bool
        let quiet: Bool
        let from: Date
    }

    public var still = false
    public private(set) var question = FollowedAsked()
    public private(set) var now: FollowedDrawing?
    public private(set) var before: FollowedDrawing?
    private(set) var playing: Play?
    private var played: FollowedChange?
    private(set) var passing: (change: FollowedListed, until: Date)?
    private var waiting: [FollowedListed] = []
    private var replays = false

    public init() {}

    public mutating func asks(_ next: FollowedAsked) {
        if next.graph != question.graph {
            (playing, played, passing, waiting, replays) = (nil, nil, nil, [], true)
        }
        question = next
    }

    public mutating func forgets() {
        (now, before, playing, played, passing, waiting) = (nil, nil, nil, nil, nil, [])
    }

    public mutating func comes(_ drawing: FollowedDrawing, at date: Date) {
        let was = now
        let stays = was.map { !drawing.isElsewhere(than: $0) } ?? false
        let moved = stays && was.map(drawing.hasRows) == false
        if !news { before = stays ? was : drawing }
        now = drawing
        keepsPlaying(in: drawing)
        if played != nil { played = drawing.shown }
        if let was { waiting += drawing.told.changes.each.reversed().filter { !was.lists($0.key) } }
        waiting.removeAll { !drawing.lists($0.key) }
        if waiting.count > drawing.told.pace.waiting { waiting = waiting.suffix(1) }
        if replays || was == nil, let shown = drawing.shown {
            play(shown, again: true, at: was == nil || still ? date : drawing.told.pace.settles.milliseconds(after: date))
        } else if !busy {
            next(at: moved ? drawing.told.pace.slides.milliseconds(after: date) : date)
        }
        replays = false
        if let quiet = drawing.quiet, let was, was.quiet?.key != quiet.key, !busy, waiting.isEmpty {
            playing = Play(change: quiet, again: false, quiet: true, from: date)
        }
    }

    private mutating func keepsPlaying(in drawing: FollowedDrawing) {
        guard let key = playing?.change.key else { return }
        if let same = [drawing.shown, drawing.quiet].compactMap({ $0 }).first(where: { $0.key == key }) {
            playing?.change = same
        } else {
            playing = nil
        }
    }

    private mutating func play(_ change: FollowedChange, again: Bool, at date: Date) {
        (playing, played, passing) = (Play(change: change, again: again, quiet: false, from: date), nil, nil)
    }

    private mutating func next(at date: Date) {
        guard let now, let change = waiting.first else { return }
        if change.here == nil {
            waiting.removeFirst()
            passing = (change, now.told.pace.passes.milliseconds(after: date))
        } else if let shown = now.shown, shown.key == change.key {
            waiting.removeFirst()
            play(shown, again: false, at: date)
        } else {
            asks(change.press)
        }
    }

    public mutating func again(_ key: String, at date: Date) {
        waiting = []
        if let shown = now?.shown, shown.key == key {
            play(shown, again: true, at: date)
        } else if let change = now?.told.changes.each.first(where: { $0.key == key }) {
            replays = true
            asks(change.press)
        }
    }

    public var busy: Bool { playing != nil || passing != nil }
    public var isPlaying: Bool { playing != nil }

    private func steps(in since: Double) -> Int { now.map { Int(max(0, since) / Double($0.told.pace.steps)) } ?? 0 }

    public func isOver(at date: Date) -> Bool {
        if let passing { return date >= passing.until }
        guard let playing else { return false }
        let since = date.timeIntervalSince(playing.from) * 1000
        return still
            ? steps(in: since) >= (playing.change.told.play.steps ?? []).count
            : since > Double(playing.change.told.play.took)
    }

    public mutating func advance(to date: Date) {
        guard isOver(at: date) else { return }
        if passing == nil, playing?.quiet == false { played = now?.shown }
        (playing, passing, before) = (nil, nil, now)
        next(at: date)
    }

    func elapsed(at date: Date) -> Double {
        guard let playing else { return .infinity }
        let since = date.timeIntervalSince(playing.from) * 1000
        guard still else { return since }
        let steps = playing.change.told.play.steps ?? []
        return steps.isEmpty ? 0 : Double(steps[min(self.steps(in: since), steps.count - 1)])
    }

    public func turned(at date: Date) -> Int {
        guard let play = playing?.change.told.play else { return -1 }
        let since = elapsed(at: date)
        return ((still ? play.steps : play.turns) ?? []).filter { Double($0) <= since }.count
    }

    func comes(_ key: String) -> Int? {
        news && before?.marks[key] == nil ? playing?.change.reach[key] : nil
    }

    public func isLanding(at date: Date) -> Bool {
        let since = elapsed(at: date)
        return playing?.change.reach.keys.contains { key in
            comes(key).map { (0..<Self.lands).contains(since - Double($0)) } == true
        } == true
    }

    static let lands = 180.0

    var change: FollowedChange? { playing?.change ?? played }
    var news: Bool { playing?.again == false }
    var quiet: Bool { playing?.quiet == true }
}

public struct FollowedLook: Sendable {
    public let player: FollowedPlayer
    public let now: FollowedDrawing
    public let at: Double
    public let moving: Bool
    public let pointed: FollowedPointed?

    public init?(_ player: FollowedPlayer, at date: Date, moving: Bool, pointed: FollowedPointed?) {
        guard let now = player.now else { return nil }
        self.player = player
        self.now = now
        self.moving = moving
        self.pointed = pointed
        at = player.elapsed(at: date)
    }

    public var quiet: Bool { player.quiet }
    public var lit: FollowedLit? { pointed?.lit }

    public func since(_ key: String) -> Double { player.change?.reach[key].map { at - Double($0) } ?? -.infinity }

    public func landed(_ key: String?) -> Double {
        guard let comes = key.flatMap(player.comes) else { return 1 }
        let since = at - Double(comes)
        return player.still ? (since >= 0 ? 1 : 0) : min(1, max(0, since / FollowedPlayer.lands))
    }

    public func since(state: String?) -> Double {
        guard let state, let change = player.change, change.state.contains(state) else { return -.infinity }
        return at - Double(change.told.play.begins ?? 0)
    }

    public func fill(_ key: String) -> Components.Schemas.RunStatusFollowedFill? { player.change?.fills[key] }

    private func isYetToReach(_ key: String?) -> Bool {
        guard player.news, let reached = key.flatMap({ player.playing?.change.reach[$0] }) else { return false }
        return at < Double(reached)
    }

    public func health(of mark: FollowedMark) -> String? {
        if let was = player.before?.marks[mark.key], isYetToReach(mark.key) { return was.health }
        return mark.health
    }

    public func says(_ text: Components.Schemas.RunStatusFollowedText) -> String {
        guard let was = text.key.flatMap({ player.before?.written[$0] }), isYetToReach(text.of) else {
            return text.text
        }
        return was
    }

    public func health(ofLine i: Int) -> String? {
        let line = now.told.lines[i]
        if player.news, let arrives = player.change?.arrives[i], at < Double(arrives) {
            return player.before?.brought[[line.from, line.to]]
        }
        return line.health?.rawValue
    }

    public var lights: [Components.Schemas.RunStatusFollowedLight] { player.change?.told.play.lights ?? [] }

    public func isMarked(by light: Components.Schemas.RunStatusFollowedLight) -> Bool {
        !quiet && at >= Double(player.still ? light.from : light.to) && light.fades.map { at < Double($0) } ?? true
    }

    public func isRunning(_ light: Components.Schemas.RunStatusFollowedLight) -> Bool {
        at >= Double(light.from) && (at < Double(light.to) || quiet && at < Double(light.fades ?? 0))
    }

    public enum Hit: Sendable { case reached, same }

    public func legend(_ graph: FollowedGraph) -> (graph: FollowedGraph, hit: Hit?, dimmed: Bool) {
        let passing = player.passing.map { FollowedChange.cameInto($0.change.graphs) }
        let dimmed = !graph.word.isEmpty && pointed?.leads?.contains(graph.word) == false
        guard let came = (passing ?? (quiet ? nil : player.change?.graphs))?[graph.word] else {
            return (graph, nil, dimmed)
        }
        if passing == nil, at < Double(came.at) {
            var was = player.news ? player.before?.legend[graph.word] ?? graph : graph
            was.here = graph.here
            return (was, nil, dimmed)
        }
        return (graph, came.same == true ? .same : .reached, dimmed)
    }
}

extension Int {
    func milliseconds(after date: Date) -> Date { date.addingTimeInterval(Double(self) / 1000) }
}
