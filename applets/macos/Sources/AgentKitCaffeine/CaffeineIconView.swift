import SwiftUI

/// Vector `Canvas` rendering the shared warm espresso/crema mug silhouette contract defined in ADR 0015.
public struct CaffeineIconView: View {
    public let status: EngineStatus
    public let offline: Bool
    public var size: CGFloat = 18

    public init(status: EngineStatus, offline: Bool, size: CGFloat = 18) {
        self.status = status
        self.offline = offline
        self.size = size
    }

    private var warning: Bool {
        !offline && status.circuitBreakers.tripped
    }

    private var isLit: Bool {
        !offline && !warning && status.state != .idle
    }

    public var body: some View {
        Canvas { context, canvasSize in
            let side = min(canvasSize.width, canvasSize.height)
            guard side > 0 else { return }

            let scale = side / 64.0
            let offsetX = (canvasSize.width - side) / 2.0
            let offsetY = (canvasSize.height - side) / 2.0

            context.translateBy(x: offsetX, y: offsetY)
            context.scaleBy(x: scale, y: scale)

            let mugColor = offline ? Palette.mutedTaupe : Palette.warmCream

            // 1. Frameless coffee cup body (x: 10..44, y: 24..50, rounded bottom + flat top rim)
            let cupBody = Path(
                roundedRect: CGRect(x: 10, y: 24, width: 34, height: 26),
                cornerRadius: 7
            )
            context.fill(cupBody, with: .color(mugColor))

            let topRim = Path(CGRect(x: 10, y: 24, width: 34, height: 10))
            context.fill(topRim, with: .color(mugColor))

            // 2. Bold cup handle on the right side (center: 44.5, 36.5, mid-radius: 6.8, width: 4.8)
            var handlePath = Path()
            handlePath.addArc(
                center: CGPoint(x: 44.5, y: 36.5),
                radius: 6.8,
                startAngle: .degrees(-90),
                endAngle: .degrees(90),
                clockwise: false
            )
            context.stroke(
                handlePath,
                with: .color(mugColor),
                style: StrokeStyle(lineWidth: 4.8, lineCap: .round)
            )

            // 3. Crisp saucer base beneath the cup (x: 6..48, y: 53..57)
            let saucer = Path(
                roundedRect: CGRect(x: 6, y: 53, width: 42, height: 4),
                cornerRadius: 2
            )
            context.fill(saucer, with: .color(mugColor))

            // 4. Bold state-colored power symbol (⏻) and rising steam waves when active
            if isLit {
                let activeColor = stateColor(for: status.state)

                // Open circular arc centered at (27, 38) with [-38°, +38°] gap at 12 o'clock (-90°)
                var powerArc = Path()
                powerArc.addArc(
                    center: CGPoint(x: 27, y: 38),
                    radius: 7.2,
                    startAngle: .degrees(-52),
                    endAngle: .degrees(232),
                    clockwise: false
                )
                context.stroke(
                    powerArc,
                    with: .color(activeColor),
                    style: StrokeStyle(lineWidth: 3.3, lineCap: .round)
                )

                // Vertical power stem at 12 o'clock (x: 27, y: 30.7..35.3)
                var powerStem = Path()
                powerStem.move(to: CGPoint(x: 27, y: 30.7))
                powerStem.addLine(to: CGPoint(x: 27, y: 35.3))
                context.stroke(
                    powerStem,
                    with: .color(activeColor),
                    style: StrokeStyle(lineWidth: 3.4, lineCap: .round)
                )

                // Three rising steam waves above the mug (y: 10..21)
                let steamOffsets: [Double] = [18.0, 27.0, 36.0]
                for (index, baseX) in steamOffsets.enumerated() {
                    let phase = Double(index) * 0.9
                    var wave = Path()
                    var y = 10.0
                    while y <= 21.0 {
                        let x = baseX + sin(y * 0.45 + phase) * 1.6
                        let pt = CGPoint(x: x, y: y)
                        if y == 10.0 {
                            wave.move(to: pt)
                        } else {
                            wave.addLine(to: pt)
                        }
                        y += 0.5
                    }
                    context.stroke(
                        wave,
                        with: .color(activeColor),
                        style: StrokeStyle(lineWidth: 2.3, lineCap: .round, lineJoin: .round)
                    )
                }
            }

            // 5. Corner notifier badges
            if isLit && status.state == .override {
                drawNotifierDot(
                    in: &context,
                    center: CGPoint(x: 51, y: 51),
                    dotRadius: 6.5,
                    borderRadius: 9.0,
                    dotColor: Palette.overrideBadge,
                    borderColor: Palette.darkEspressoCutout
                )
            }

            if warning {
                drawNotifierDot(
                    in: &context,
                    center: CGPoint(x: 51, y: 13),
                    dotRadius: 6.8,
                    borderRadius: 9.0,
                    dotColor: Palette.warningBadge,
                    borderColor: Palette.warmCream
                )
            }
        }
        .frame(width: size, height: size)
        .accessibilityLabel("AgentKit Caffeine: \(status.statusHeading(offline: offline))")
    }

    private func drawNotifierDot(
        in context: inout GraphicsContext,
        center: CGPoint,
        dotRadius: CGFloat,
        borderRadius: CGFloat,
        dotColor: Color,
        borderColor: Color
    ) {
        let outerRect = CGRect(
            x: center.x - borderRadius,
            y: center.y - borderRadius,
            width: borderRadius * 2,
            height: borderRadius * 2
        )
        context.fill(Path(ellipseIn: outerRect), with: .color(borderColor))

        let innerRect = CGRect(
            x: center.x - dotRadius,
            y: center.y - dotRadius,
            width: dotRadius * 2,
            height: dotRadius * 2
        )
        context.fill(Path(ellipseIn: innerRect), with: .color(dotColor))
    }

    private func stateColor(for state: CaffeineState) -> Color {
        switch state {
        case .active:
            return Palette.cremaGold
        case .cooldown:
            return Palette.roastedCaramel
        case .override:
            return Palette.amberRoast
        case .waitingApproval:
            return Palette.burntSienna
        case .idle:
            return Palette.mutedTaupe
        }
    }

    private enum Palette {
        static let warmCream = Color(red: 0xf4 / 255.0, green: 0xee / 255.0, blue: 0xe6 / 255.0)
        static let mutedTaupe = Color(red: 0x9e / 255.0, green: 0x8b / 255.0, blue: 0x7d / 255.0)
        static let cremaGold = Color(red: 0xc9 / 255.0, green: 0x8a / 255.0, blue: 0x4c / 255.0)
        static let roastedCaramel = Color(red: 0xad / 255.0, green: 0x6a / 255.0, blue: 0x3b / 255.0)
        static let amberRoast = Color(red: 0xb5 / 255.0, green: 0x76 / 255.0, blue: 0x42 / 255.0)
        static let burntSienna = Color(red: 0xbd / 255.0, green: 0x62 / 255.0, blue: 0x38 / 255.0)
        static let overrideBadge = Color(red: 0xd9 / 255.0, green: 0x90 / 255.0, blue: 0x44 / 255.0)
        static let darkEspressoCutout = Color(red: 0x16 / 255.0, green: 0x11 / 255.0, blue: 0x0e / 255.0)
        static let warningBadge = Color(red: 0xc4 / 255.0, green: 0x55 / 255.0, blue: 0x4d / 255.0)
    }
}
