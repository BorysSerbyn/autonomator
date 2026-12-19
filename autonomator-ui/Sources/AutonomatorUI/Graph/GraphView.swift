import AppKit
import AutonomatorUICore
import SwiftUI

@MainActor
final class GraphModel: ObservableObject {
    @Published private(set) var status: RunStatus?
    @Published private(set) var read = false
    @Published var viewport: GraphViewport?
    @Published var kinds = GraphKinds()
    private let cli: CLI

    init(cli: CLI) {
        self.cli = cli
    }

    var drawing: GraphDrawing? { status?.graph }
    var nodes: [GraphNode] { status?.nodes?.filter { $0.drawn != nil } ?? [] }

    func follow() async {
        let asked = kinds
        let stream = StatusStream(cli: cli, arguments: asked.arguments) { [weak self] status in
            DispatchQueue.main.async {
                MainActor.assumeIsolated { self?.followed(status, asked: asked) }
            }
        }
        stream.start()
        while !Task.isCancelled { try? await Task.sleep(for: .seconds(60)) }
        stream.stop()
    }

    private func followed(_ status: RunStatus?, asked: GraphKinds) {
        guard asked == kinds else { return }
        read = true
        self.status = status
    }

    func shown(in size: CGSize) -> GraphViewport? {
        viewport ?? fitting(in: size, atLeast: GraphViewport.readable)
    }

    func fit(in size: CGSize) {
        viewport = fitting(in: size, atLeast: GraphViewport.zooms.lowerBound)
    }

    func zoom(by factor: CGFloat, in size: CGSize) {
        viewport = shown(in: size)?.zoomed(by: factor, around: CGPoint(x: size.width / 2, y: size.height / 2))
    }

    private func fitting(in size: CGSize, atLeast smallest: CGFloat) -> GraphViewport? {
        guard let drawing, size.width > 0, size.height > 0 else { return nil }
        return .fitting(drawing, in: size, atLeast: smallest)
    }
}

struct GraphView: View {
    @ObservedObject var model: GraphModel
    let open: (Target) -> Void

    @State private var area = CGSize.zero
    @State private var hovered: String?
    @State private var hoveredKind: String?
    @State private var dragFrom: GraphViewport?
    @State private var pinchFrom: GraphViewport?

    var body: some View {
        VStack(spacing: 0) {
            header
            Divider()
            GeometryReader { geometry in
                surface(in: geometry.size)
                    .frame(width: geometry.size.width, height: geometry.size.height)
                    .onAppear { area = geometry.size }
                    .onChange(of: geometry.size) { _, size in area = size }
            }
            .clipped()
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .frame(minWidth: 520, minHeight: 320)
        .task(id: model.kinds) { await model.follow() }
    }

    private var header: some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(Destination.graph.title).font(.title2.weight(.semibold))
                if let summary = model.status?.summary {
                    Text(summary).font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                }
            }
            Spacer()
            ControlGroup {
                Button { model.zoom(by: 1 / GraphViewport.step, in: area) } label: {
                    Image(systemName: "minus.magnifyingglass")
                }
                .help("Zoom Out (⌘−)")
                .keyboardShortcut("-")
                Button { model.fit(in: area) } label: {
                    Image(systemName: "arrow.up.left.and.down.right.magnifyingglass")
                }
                .help("Zoom to Fit (⌘0)")
                .keyboardShortcut("0")
                Button { model.zoom(by: GraphViewport.step, in: area) } label: {
                    Image(systemName: "plus.magnifyingglass")
                }
                .help("Zoom In (⌘+)")
                .keyboardShortcut("=")
            }
            .fixedSize()
            .disabled(model.drawing == nil)
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 12)
    }

    @ViewBuilder private func surface(in size: CGSize) -> some View {
        if let drawing = model.drawing {
            if let viewport = model.shown(in: size) { drawn(drawing, viewport) }
        } else if model.read {
            ContentUnavailableView {
                Label("Not Responding", systemImage: "exclamationmark.triangle")
            } description: {
                Text("The graph shows once the app's status can be read.")
            }
        } else {
            ProgressView()
        }
    }

    private func drawn(_ drawing: GraphDrawing, _ viewport: GraphViewport) -> some View {
        let nodes = model.nodes
        let near = hovered.map { neighbours(of: $0, in: nodes) }
        let size = drawing.iconSize * viewport.zoom
        return ZStack(alignment: .topLeading) {
            Color.clear.contentShape(Rectangle())
            Canvas { context, _ in drawEdges(of: nodes, in: &context, viewport) }
            ForEach(nodes, id: \.key) { node in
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
            if dragFrom == nil, let node = nodes.first(where: { $0.key == hovered }), let place = node.drawn {
                Beside(anchor: viewport.onScreen(x: place.x, y: place.y), clearance: size / 2 + 8) {
                    GraphCard(node: node, drawn: place)
                }
                .allowsHitTesting(false)
            }
        }
        .gesture(pan(viewport))
        .simultaneousGesture(pinch(viewport))
        .overlay(ScrollWheel { event, point in scrolled(event, at: point) })
        .overlay(alignment: .bottomLeading) { legend(drawing).padding(12) }
    }

    private func dimmed(_ node: GraphNode, near: Set<String>?) -> Bool {
        if let near { return !near.contains(node.key) }
        if let hoveredKind { return node.drawn?.title != hoveredKind }
        return false
    }

    private func neighbours(of key: String, in nodes: [GraphNode]) -> Set<String> {
        var near: Set = [key]
        for node in nodes {
            for edge in node.drawn?.edges ?? [] where node.key == key || edge.to == key {
                near.formUnion([node.key, edge.to])
            }
        }
        return near
    }

    private func drawEdges(of nodes: [GraphNode], in context: inout GraphicsContext, _ viewport: GraphViewport) {
        let quiet = hovered != nil || hoveredKind != nil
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
                if dragFrom == nil, let target = model.nodes.first(where: { $0.key == hovered })?.drawn?.opens {
                    open(target.opens)
                }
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
            ForEach(drawing.legend, id: \.title) { kind in
                if kind.word == nil {
                    legendEntry(kind)
                } else {
                    Button {
                        hoveredKind = nil
                        model.kinds.toggle(kind)
                    } label: {
                        legendEntry(kind)
                    }
                    .buttonStyle(.plain)
                    .help(kind.shown ? "Click to hide" : "Click to show")
                    .accessibilityValue(kind.shown ? "Shown" : "Hidden")
                }
            }
        }
        .padding(10)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 8))
        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(Color.primary.opacity(0.1)))
    }

    private func legendEntry(_ kind: GraphLegendKind) -> some View {
        Label {
            Text(kind.title)
        } icon: {
            Image(systemName: iconSymbol(kind.icon.rawValue)).foregroundStyle(.secondary).frame(width: 18)
        }
        .font(.callout)
        .foregroundStyle(hoveredKind == kind.title ? Color.accentColor : Color.primary)
        .opacity(kind.shown ? 1 : 0.35)
        .contentShape(Rectangle())
        .onHover { inside in
            if inside, kind.shown {
                hoveredKind = kind.title
            } else if hoveredKind == kind.title {
                hoveredKind = nil
            }
        }
    }
}

struct GraphNodeView: View {
    let node: GraphNode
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
                HealthDot(health: node.health.rawValue, size: max(size * 0.3, 6))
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

struct GraphCard: View {
    let node: GraphNode
    let drawn: Components.Schemas.RunStatusDrawn

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(drawn.label).font(.headline)
            HStack(spacing: 6) {
                HealthDot(health: node.health.rawValue, size: 8)
                Text(drawn.summary).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }
            .font(.subheadline)
            if drawn.opens != nil {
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
