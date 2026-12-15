import SwiftUI

/// The live view of the PC's screen. Tap = click, long press = right click, drag = scroll, plus a key bar and a typing box.
struct ScreenView: View {
    @EnvironmentObject var model: AppModel
    let pc: Pc

    var body: some View {
        ScreenContent(model: model, pc: pc)
    }
}

private struct ScreenContent: View {
    let model: AppModel
    let pc: Pc
    @StateObject private var session: ScreenSession
    @State private var showKeys = true
    @State private var showSpeed = false
    @State private var ring: (CGPoint, Date)?

    init(model: AppModel, pc: Pc) {
        self.model = model
        self.pc = pc
        _session = StateObject(wrappedValue: ScreenSession(model: model, pc: pc))
    }

    var body: some View {
        VStack(spacing: 0) {
            GeometryReader { geo in
                ZStack(alignment: .topLeading) {
                    Color.black
                    if let image = session.image {
                        let fit = fitted(image, in: geo.size)
                        Image(decorative: image, scale: 1).resizable().interpolation(.high)
                            .frame(width: fit.width, height: fit.height)
                            .position(x: geo.size.width / 2, y: geo.size.height / 2)
                            .gesture(touch(fit))
                            .overlay(alignment: .topLeading) { rings(fit, in: geo.size) }
                    } else {
                        ProgressView().tint(.white).frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                    if let problem = session.problem {
                        Text(problem).font(.footnote).padding(8).background(.black.opacity(0.7), in: Capsule())
                            .foregroundStyle(.white).padding(8)
                    }
                    if showSpeed {
                        Text("\(session.picturesPerSecond) updates/s" + (session.delayMs.map { " · delay \($0) ms" } ?? ""))
                            .font(.caption.monospacedDigit()).padding(6).background(.black.opacity(0.7), in: RoundedRectangle(cornerRadius: 6))
                            .foregroundStyle(.white).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing).padding(8)
                    }
                }
            }
            if showKeys { KeyBar(send: { event in Task { await model.sendInput(pc, event) } }) }
        }
        .background(Color.black)
        .navigationTitle(pc.name)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItemGroup(placement: .primaryAction) {
                Button { showSpeed.toggle() } label: { Image(systemName: "speedometer") }
                Button { showKeys.toggle() } label: { Image(systemName: "keyboard") }
            }
        }
        .onAppear { session.start(); UIApplication.shared.isIdleTimerDisabled = true }
        .onDisappear { session.stop(); UIApplication.shared.isIdleTimerDisabled = false }
    }

    /// The picture's size when it is scaled to fit the area while keeping its shape.
    private func fitted(_ image: CGImage, in size: CGSize) -> CGSize {
        let ratio = CGFloat(image.width) / CGFloat(max(image.height, 1))
        if size.width / max(size.height, 1) > ratio { return CGSize(width: size.height * ratio, height: size.height) }
        return CGSize(width: size.width, height: size.width / ratio)
    }

    @State private var touchStart: Date?
    @State private var carried: CGFloat = 0
    @State private var lastY: CGFloat = 0
    @State private var scrolled = false

    /// One gesture does it all: a short touch is a click, a long one a right click, moving the finger scrolls.
    private func touch(_ fit: CGSize) -> some Gesture {
        DragGesture(minimumDistance: 0, coordinateSpace: .local)
            .onChanged { value in
                if touchStart == nil { touchStart = Date(); carried = 0; lastY = value.location.y; scrolled = false }
                let moved = hypot(value.translation.width, value.translation.height)
                if moved > 12 || scrolled {
                    scrolled = true
                    carried += value.location.y - lastY
                    let step: CGFloat = 40
                    while abs(carried) >= step {
                        // Dragging the finger up pulls the page up, which is scrolling down.
                        Task { await model.sendInput(pc, .scroll(dy: carried < 0 ? 1 : -1)) }
                        carried -= carried < 0 ? -step : step
                    }
                }
                lastY = value.location.y
            }
            .onEnded { value in
                defer { touchStart = nil }
                guard !scrolled, let start = touchStart else { return }
                let held = Date().timeIntervalSince(start)
                let x = min(max(value.location.x / fit.width, 0), 1), y = min(max(value.location.y / fit.height, 0), 1)
                ring = (value.location, Date())
                Task { await model.sendInput(pc, .click(x: x, y: y, button: held >= 0.5 ? "right" : "left", double: false)) }
            }
    }

    /// A quick ring where the finger was, so a tap is answered at once, before the PC's picture changes.
    @ViewBuilder private func rings(_ fit: CGSize, in size: CGSize) -> some View {
        if let (point, at) = ring {
            TimelineView(.animation) { timeline in
                let t = timeline.date.timeIntervalSince(at)
                if t < 0.35 {
                    Circle().stroke(Color.white, lineWidth: 2).frame(width: 20 + 40 * t / 0.35, height: 20 + 40 * t / 0.35)
                        .opacity(1 - t / 0.35).position(point)
                }
            }.allowsHitTesting(false)
        }
    }
}

/// Three rows of keys and shortcuts, and a box whose text goes to the PC as it is typed.
private struct KeyBar: View {
    let send: (InputEvent) -> Void
    @State private var typed = ""
    @FocusState private var focused: Bool

    private let rows: [[(String, String, [String])]] = [
        [("Esc", "esc", []), ("Tab", "tab", []), ("Win", "win", []), ("Backspace", "backspace", []), ("Enter", "enter", [])],
        [("←", "left", []), ("↑", "up", []), ("↓", "down", []), ("→", "right", []), ("Del", "delete", [])],
        [("Ctrl+C", "c", ["ctrl"]), ("Ctrl+V", "v", ["ctrl"]), ("Alt+Tab", "tab", ["alt"]), ("Win+R", "r", ["win"])],
    ]

    var body: some View {
        VStack(spacing: 6) {
            ForEach(rows.indices, id: \.self) { r in
                HStack(spacing: 6) {
                    ForEach(rows[r].indices, id: \.self) { i in
                        let k = rows[r][i]
                        Button(k.0) { send(.key(k.1, modifiers: k.2)) }
                            .frame(maxWidth: .infinity, minHeight: 34).background(Color(white: 0.2), in: RoundedRectangle(cornerRadius: 8))
                            .foregroundStyle(.white).font(.footnote.weight(.medium))
                    }
                }
            }
            TextField("Type here: it appears on the PC", text: $typed)
                .textFieldStyle(.roundedBorder).textInputAutocapitalization(.never).autocorrectionDisabled()
                .focused($focused).submitLabel(.send)
                .onChange(of: typed) { next in
                    // Every change is sent as it happens (just the difference), so the PC always shows what is in the box.
                    // (previous is kept in `sent` rather than read from the old value, which SwiftUI can coalesce)
                    let diff = typingDiff(sent, next)
                    sent = next
                    if !diff.isEmpty { send(.text(diff)) }
                }
                .onSubmit { send(.text("\n")); typed = ""; sent = ""; focused = true }
        }
        .padding(8).background(Color(white: 0.08))
    }

    @State private var sent = ""
}
