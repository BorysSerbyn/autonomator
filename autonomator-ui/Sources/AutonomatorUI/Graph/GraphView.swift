import AppKit
import AutonomatorUICore
import SwiftUI

@MainActor
final class GraphModel: ObservableObject {
    private struct Shown {
        var groups: GraphGroups
        var status: RunStatus?
        var viewport: GraphViewport?
    }

    @Published private(set) var side = GraphSide.graph
    @Published private(set) var reading = false
    private var asked = GraphSide.graph
    @Published private(set) var views: [Components.Schemas.RunStatusGraphView] = []
    @Published private var sides = Dictionary(
        uniqueKeysWithValues: GraphSide.allCases.map { ($0, Shown(groups: GraphGroups(of: $0))) })
    private let cli: CLI
    private var following: Task<Void, Never>?

    init(cli: CLI) {
        self.cli = cli
    }

    private var shown: Shown {
        get { sides[side] ?? Shown(groups: GraphGroups(of: side)) }
        set { sides[side] = newValue }
    }

    var status: RunStatus? { shown.status }
    var drawing: GraphDrawing? { reading ? nil : status?.graph }
    var nodes: [StatusNode] { status?.nodes.filter { $0.drawn != nil } ?? [] }

    var viewport: GraphViewport? {
        get { shown.viewport }
        set { shown.viewport = newValue }
    }

    func turn(to side: GraphSide) async {
        asked = side
        let turned = { @MainActor in
            guard side == self.asked else { return }
            (self.side, self.reading) = (side, false)
        }
        let late = {
            turned()
            if side == self.asked { self.reading = true }
        }
        await patiently(late: late) {
            await self.follow(side)
            return turned
        }
    }

    func toggle(_ group: GraphLegendGroup) {
        shown.groups.toggle(group)
        asked = side
        Task { await follow(side) }
    }

    func read() async { await follow(side) }

    private func follow(_ side: GraphSide) async {
        guard let asked = sides[side]?.groups else { return }
        following?.cancel()
        await withCheckedContinuation { answered in
            following = Task { [weak self, cli] in
                var unanswered: CheckedContinuation<Void, Never>? = answered
                for await status in Following.statuses(cli: cli, arguments: asked.arguments) {
                    self?.followed(status, asked: asked)
                    unanswered?.resume()
                    unanswered = nil
                }
                unanswered?.resume()
            }
        }
    }

    func left() { following?.cancel() }

    deinit { following?.cancel() }

    private func followed(_ status: RunStatus?, asked: GraphGroups) {
        guard sides[asked.side]?.groups == asked else { return }
        sides[asked.side]?.status = status
        if let drawing = status?.graph { views = drawing.views }
    }

    func shown(in size: CGSize) -> GraphViewport? {
        guard viewport == nil else { return viewport }
        guard let drawing, let room = room(in: size) else { return nil }
        return .opening(side, drawing, in: room)
    }

    func fit(in size: CGSize) {
        guard let drawing, let room = room(in: size) else { return }
        viewport = .fitting(drawing, in: room)
    }

    func zoom(by factor: CGFloat, in size: CGSize) {
        viewport = shown(in: size)?.zoomed(by: factor, around: CGPoint(x: size.width / 2, y: size.height / 2))
    }

    private func room(in size: CGSize) -> CGSize? {
        let height = size.height - (side == .loops ? LoopsKey.room : 0)
        return size.width > 0 && height > 0 ? CGSize(width: size.width, height: height) : nil
    }
}

struct GraphSwitch: View {
    @ObservedObject var model: GraphModel

    var body: some View {
        if !model.views.isEmpty {
            Picker("View", selection: side) {
                ForEach(model.views, id: \.detail) { view in
                    if let side = GraphSide(rawValue: view.detail.rawValue) { Text(view.title).tag(side) }
                }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .fixedSize()
        }
    }

    private var side: Binding<GraphSide> {
        Binding(get: { model.side }, set: { side in Task { await model.turn(to: side) } })
    }
}

struct GraphView: View {
    @ObservedObject var model: GraphModel
    let open: (Target) -> Void

    @State private var area = CGSize.zero
    @State private var hovered: String?
    @State private var hoveredGroup: String?
    @State private var dragFrom: GraphViewport?
    @State private var pinchFrom: GraphViewport?

    var body: some View {
        GeometryReader { geometry in
            surface(in: geometry.size)
                .frame(width: geometry.size.width, height: geometry.size.height)
                .overlay(alignment: .bottom) { panels.padding(12) }
                .onAppear { area = geometry.size }
                .onChange(of: geometry.size) { _, size in area = size }
        }
        .clipped()
        .background(Color(nsColor: .windowBackgroundColor))
        .frame(minWidth: 520, minHeight: 320)
        .onChange(of: model.side) {
            hovered = nil
            hoveredGroup = nil
        }
    }

    private var panels: some View {
        HStack(alignment: .bottom, spacing: 12) {
            if let loops = model.drawing?.loops { LoopsKey(kinds: loops.key).layoutPriority(1) }
            Spacer(minLength: 0)
            VStack(alignment: .trailing, spacing: 8) {
                if let drawing = model.drawing { legend(drawing) }
                zoomButtons
            }
            .fixedSize()
        }
    }

    private var zoomButtons: some View {
        HStack(spacing: 12) {
            Button { model.zoom(by: 1 / GraphViewport.step, in: area) } label: {
                Image(systemName: "minus.magnifyingglass")
            }
            .help("Zoom Out (⌘−)")
            .accessibilityLabel("Zoom Out")
            .keyboardShortcut("-")
            Button { model.fit(in: area) } label: {
                Image(systemName: "arrow.up.left.and.down.right.magnifyingglass")
            }
            .help("Zoom to Fit (⌘0)")
            .accessibilityLabel("Zoom to Fit")
            .keyboardShortcut("0")
            Button { model.zoom(by: GraphViewport.step, in: area) } label: {
                Image(systemName: "plus.magnifyingglass")
            }
            .help("Zoom In (⌘+)")
            .accessibilityLabel("Zoom In")
            .keyboardShortcut("=")
        }
        .buttonStyle(.borderless)
        .disabled(model.drawing == nil)
        .graphPanel()
    }

    @ViewBuilder private func surface(in size: CGSize) -> some View {
        if model.reading {
            ProgressView()
        } else if let drawing = model.drawing {
            if let viewport = model.shown(in: size) { drawn(drawing, viewport) }
        } else {
            ContentUnavailableView {
                Label("Not Responding", systemImage: "exclamationmark.triangle")
            } description: {
                Text("The graph shows once the app's status can be read.")
            }
        }
    }

    private func drawn(_ drawing: GraphDrawing, _ viewport: GraphViewport) -> some View {
        let nodes = model.nodes
        let near = hovered.map { neighbours(of: $0, in: nodes) }
        let size = drawing.iconSize * viewport.zoom
        return ZStack(alignment: .topLeading) {
            Color.clear.contentShape(Rectangle())
            if let loops = drawing.loops {
                LoopsCanvas(
                    loops: loops, nodes: nodes, iconSize: drawing.iconSize, viewport: viewport, hovered: hovered,
                    hoveredGroup: hoveredGroup
                )
                .onContinuousHover { phase in
                    switch phase {
                    case .active(let point): hovered = model.status?.graphTarget(at: point, in: viewport)?.drawn.key
                    case .ended: hovered = nil
                    }
                }
                .accessibilityChildren { spoken(viewport) }
            } else {
                Canvas { context, _ in drawEdges(of: nodes, in: &context, viewport) }
            }
            ForEach(drawing.loops == nil ? nodes : [], id: \.key) { node in
                if let place = node.drawn {
                    GraphNodeView(
                        node: node, drawn: place, size: size, lit: node.key == hovered, named: viewport.zoom >= 1)
                        .opacity(dimmed(node, near: near) ? 0.25 : 1)
                        .accessibilityAddTraits(place.opens == nil ? [] : .isButton)
                        .accessibilityAction { if let target = place.opens { open(target.opens) } }
                        .onHover { inside in
                            if inside {
                                hovered = node.key
                            } else if hovered == node.key {
                                hovered = nil
                            }
                        }
                        .position(viewport.onScreen(x: place.x, y: place.y))
                }
            }
            if dragFrom == nil, let target = pointedAt {
                Beside(
                    anchor: viewport.onScreen(x: target.drawn.x, y: target.drawn.y),
                    clearance: target.radius * viewport.zoom + 8
                ) {
                    GraphCard(target: target)
                }
                .allowsHitTesting(false)
            }
        }
        .gesture(pan(viewport))
        .simultaneousGesture(pinch(viewport))
        .overlay(ScrollWheel { event, point in scrolled(event, at: point) })
        .overlay {
            if let nothing = drawing.nothing { Text(nothing).foregroundStyle(.secondary) }
        }
    }

    private var pointedAt: GraphTarget? { model.status?.graphTargets.first { $0.drawn.key == hovered } }

    private func spoken(_ viewport: GraphViewport) -> some View {
        ForEach(model.status?.graphTargets ?? [], id: \.drawn.key) { target in
            Circle()
                .frame(width: target.radius * 2 * viewport.zoom, height: target.radius * 2 * viewport.zoom)
                .position(viewport.onScreen(x: target.drawn.x, y: target.drawn.y))
                .accessibilityLabel(target.drawn.label)
                .accessibilityValue(target.drawn.summary)
                .accessibilityAddTraits(target.drawn.opens == nil ? [] : .isButton)
                .accessibilityAction { if let target = target.drawn.opens { open(target.opens) } }
        }
    }

    private func dimmed(_ node: StatusNode, near: Set<String>?) -> Bool {
        if let near { return !near.contains(node.key) }
        if let hoveredGroup { return node.drawn?.group != hoveredGroup }
        return false
    }

    private func neighbours(of key: String, in nodes: [StatusNode]) -> Set<String> {
        var near: Set = [key]
        for node in nodes {
            for edge in node.drawn?.edges ?? [] where node.key == key || edge.to == key {
                near.formUnion([node.key, edge.to])
            }
        }
        return near
    }

    private func drawEdges(of nodes: [StatusNode], in context: inout GraphicsContext, _ viewport: GraphViewport) {
        let quiet = hovered != nil || hoveredGroup != nil
        for lit in [false, true] {
            for node in nodes {
                for edge in node.drawn?.edges ?? [] where (hovered == node.key || hovered == edge.to) == lit {
                    context.stroke(
                        route(edge.points, viewport),
                        with: .color(lit ? Color.accentColor : Color.primary.opacity(quiet ? 0.08 : 0.3)),
                        style: StrokeStyle(lineWidth: lit ? 2 : 1, lineCap: .round, lineJoin: .round))
                }
            }
        }
    }

    private func route(_ points: [Components.Schemas.RunStatusPoint], _ viewport: GraphViewport) -> Path {
        let at = points.map { viewport.onScreen(x: $0.x, y: $0.y) }
        return Path { path in
            guard let first = at.first, let last = at.last else { return }
            path.move(to: first)
            for i in at.indices.dropFirst().dropLast() {
                path.addArc(tangent1End: at[i], tangent2End: at[i + 1], radius: 8 * viewport.zoom)
            }
            path.addLine(to: last)
        }
    }

    private func pan(_ viewport: GraphViewport) -> some Gesture {
        DragGesture(minimumDistance: 0)
            .onChanged { drag in
                guard dragFrom != nil || hypot(drag.translation.width, drag.translation.height) >= 3 else { return }
                let from = dragFrom ?? viewport
                dragFrom = from
                model.viewport = from.panned(by: drag.translation)
            }
            .onEnded { _ in
                if dragFrom == nil, let target = pointedAt?.drawn.opens { open(target.opens) }
                dragFrom = nil
            }
    }

    private func pinch(_ viewport: GraphViewport) -> some Gesture {
        MagnifyGesture()
            .onChanged { pinch in
                let from = pinchFrom ?? viewport
                pinchFrom = from
                model.viewport = from.zoomed(by: pinch.magnification, around: pinch.startLocation)
            }
            .onEnded { _ in pinchFrom = nil }
    }

    private func scrolled(_ event: NSEvent, at point: CGPoint) {
        guard let viewport = model.shown(in: area) else { return }
        if event.hasPreciseScrollingDeltas {
            model.viewport = viewport.panned(by: CGSize(width: event.scrollingDeltaX, height: event.scrollingDeltaY))
        } else {
            let notches = event.isDirectionInvertedFromDevice ? -event.scrollingDeltaY : event.scrollingDeltaY
            model.viewport = viewport.zoomed(by: pow(GraphViewport.step, min(max(notches, -2), 2)), around: point)
        }
    }

    private func legend(_ drawing: GraphDrawing) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            ForEach(drawing.legend, id: \.word) { group in
                Button {
                    hoveredGroup = nil
                    model.toggle(group)
                } label: {
                    legendEntry(group)
                }
                .buttonStyle(.plain)
                .help(group.shown ? "Click to hide" : "Click to show")
                .accessibilityValue(group.shown ? "Shown" : "Hidden")
            }
        }
        .graphPanel()
    }

    private func legendEntry(_ group: GraphLegendGroup) -> some View {
        Label {
            Text(group.title)
        } icon: {
            Image(systemName: iconSymbol(group.icon.rawValue)).foregroundStyle(.secondary).frame(width: 18)
        }
        .font(.callout)
        .foregroundStyle(hoveredGroup == group.word ? Color.accentColor : Color.primary)
        .opacity(group.shown ? 1 : 0.35)
        .contentShape(Rectangle())
        .onHover { inside in
            if inside, group.shown {
                hoveredGroup = group.word
            } else if hoveredGroup == group.word {
                hoveredGroup = nil
            }
        }
    }
}

struct GraphNodeView: View {
    let node: StatusNode
    let drawn: Components.Schemas.RunStatusDrawn
    let size: CGFloat
    let lit: Bool
    let named: Bool

    var body: some View {
        Image(systemName: iconSymbol(drawn.icon.rawValue))
            .font(.system(size: size * 0.45, weight: .medium))
            .foregroundStyle(lit ? Color.accentColor : Color.secondary)
            .frame(width: size, height: size)
            .background(Circle().fill(Color(nsColor: .controlBackgroundColor)))
            .overlay(
                Circle().strokeBorder(lit ? Color.accentColor : Color.primary.opacity(0.2), lineWidth: lit ? 2 : 1))
            .overlay(alignment: .bottomTrailing) {
                HealthDot(health: node.status.health.rawValue, size: max(size * 0.3, 6))
                    .background(Circle().fill(Color(nsColor: .windowBackgroundColor)).padding(-1.5))
            }
            .overlay(alignment: .top) {
                if named {
                    Text(node.name.isEmpty ? drawn.title : node.name)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .frame(width: size * 1.7)
                        .offset(y: size + 3)
                }
            }
            .contentShape(Circle())
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(drawn.label)
            .accessibilityValue(drawn.summary)
    }
}

extension View {
    func graphPanel() -> some View {
        padding(10)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 8))
            .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(Color.primary.opacity(0.1)))
    }
}

struct GraphCard: View {
    let target: GraphTarget

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(target.drawn.label).font(.headline)
            HStack(spacing: 6) {
                if let health = target.health { HealthDot(health: health, size: 8) }
                Text(target.drawn.summary).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }
            .font(.subheadline)
            if target.drawn.opens != nil {
                Text("Click to open").font(.caption).foregroundStyle(.tertiary)
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 8))
        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(Color.primary.opacity(0.1)))
        .shadow(color: .black.opacity(0.15), radius: 6, y: 2)
    }
}

struct Beside: Layout {
    let anchor: CGPoint
    let clearance: CGFloat
    static let widest: CGFloat = 280

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        proposal.replacingUnspecifiedDimensions()
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for card in subviews {
            let size = card.sizeThatFits(ProposedViewSize(width: Self.widest, height: nil))
            var x = anchor.x + clearance
            if x + size.width > bounds.width { x = anchor.x - clearance - size.width }
            let y = min(max(anchor.y - size.height / 2, 0), bounds.height - size.height)
            card.place(
                at: CGPoint(x: bounds.minX + max(x, 0), y: bounds.minY + y), proposal: ProposedViewSize(size))
        }
    }
}

struct ScrollWheel: NSViewRepresentable {
    let scrolled: (NSEvent, CGPoint) -> Void

    func makeNSView(context: Context) -> Catcher { Catcher() }

    func updateNSView(_ view: Catcher, context: Context) { view.scrolled = scrolled }

    final class Catcher: NSView {
        var scrolled: (NSEvent, CGPoint) -> Void = { _, _ in }
        private var monitor: Any?

        override var isFlipped: Bool { true }

        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        override func viewDidMoveToWindow() {
            if let monitor { NSEvent.removeMonitor(monitor) }
            monitor = nil
            guard window != nil else { return }
            monitor = NSEvent.addLocalMonitorForEvents(matching: .scrollWheel) { [weak self] event in
                guard let self, event.window === self.window else { return event }
                let point = self.convert(event.locationInWindow, from: nil)
                guard self.bounds.contains(point) else { return event }
                self.scrolled(event, point)
                return nil
            }
        }
    }
}
