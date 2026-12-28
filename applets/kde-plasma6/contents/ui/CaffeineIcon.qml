import QtQuick

Canvas {
    id: iconCanvas

    state: "IDLE"
    property bool offline: false
    property bool warning: false

    antialiasing: true

    onStateChanged: requestPaint()
    onOfflineChanged: requestPaint()
    onWarningChanged: requestPaint()
    onWidthChanged: requestPaint()
    onHeightChanged: requestPaint()
    onAvailableChanged: {
        if (available) {
            requestPaint();
        }
    }

    function stateColorFor(st) {
        switch (st) {
        case "ACTIVE":
            return "#c98a4c";
        case "COOLDOWN":
            return "#ad6a3b";
        case "OVERRIDE":
            return "#b57642";
        case "WAITING_APPROVAL":
            return "#bd6238";
        default:
            return "#9e8b7d";
        }
    }

    function fillRoundedRect(ctx, x, y, w, h, r, color) {
        const rad = Math.min(r, w / 2, h / 2);
        ctx.beginPath();
        ctx.moveTo(x + rad, y);
        ctx.lineTo(x + w - rad, y);
        ctx.arcTo(x + w, y, x + w, y + rad, rad);
        ctx.lineTo(x + w, y + h - rad);
        ctx.arcTo(x + w, y + h, x + w - rad, y + h, rad);
        ctx.lineTo(x + rad, y + h);
        ctx.arcTo(x, y + h, x, y + h - rad, rad);
        ctx.lineTo(x, y + rad);
        ctx.arcTo(x, y, x + rad, y, rad);
        ctx.closePath();
        ctx.fillStyle = color;
        ctx.fill();
    }

    function drawNotifierDot(ctx, cx, cy, dotR, borderR, dotColor, borderColor) {
        ctx.beginPath();
        ctx.arc(cx, cy, borderR, 0, Math.PI * 2, false);
        ctx.fillStyle = borderColor;
        ctx.fill();

        ctx.beginPath();
        ctx.arc(cx, cy, dotR, 0, Math.PI * 2, false);
        ctx.fillStyle = dotColor;
        ctx.fill();
    }

    onPaint: {
        const ctx = getContext("2d");
        if (!ctx) {
            return;
        }

        ctx.reset();
        ctx.clearRect(0, 0, width, height);

        const size = Math.min(width, height);
        if (size <= 0) {
            return;
        }

        const scale = size / 64.0;
        const offsetX = (width - size) / 2.0;
        const offsetY = (height - size) / 2.0;

        ctx.save();
        ctx.translate(offsetX, offsetY);
        ctx.scale(scale, scale);

        const mugColor = offline ? "#9e8b7d" : "#f4eee6";
        const lit = !offline && !warning && state !== "IDLE";
        const accentColor = stateColorFor(state);

        // 1. Frameless coffee cup body (x:[10..44], y:[24..50], flat top rim, rounded bottom)
        ctx.beginPath();
        ctx.moveTo(10, 24);
        ctx.lineTo(44, 24);
        ctx.lineTo(44, 43);
        ctx.arcTo(44, 50, 37, 50, 7);
        ctx.lineTo(17, 50);
        ctx.arcTo(10, 50, 10, 43, 7);
        ctx.closePath();
        ctx.fillStyle = mugColor;
        ctx.fill();

        // 2. Bold cup handle on the right side (center 44.5, 36.5; inner 4.4, outer 9.2)
        ctx.beginPath();
        ctx.arc(44.5, 36.5, 6.8, -Math.PI / 2, Math.PI / 2, false);
        ctx.strokeStyle = mugColor;
        ctx.lineWidth = 4.8;
        ctx.lineCap = "round";
        ctx.stroke();

        // 3. Crisp saucer base beneath the cup (x:[6..48], y:[53..57])
        fillRoundedRect(ctx, 6, 53, 42, 4, 2.0, mugColor);

        // 4 & 5. Active power symbol and rising steam waves
        if (lit) {
            // Open circular arc (radius 7.2, thickness 3.3) with [-38°, +38°] top gap around 12 o'clock
            const startAng = (-90 + 38) * Math.PI / 180.0;
            const endAng = (-90 - 38 + 360) * Math.PI / 180.0;
            ctx.beginPath();
            ctx.arc(27.0, 38.0, 7.2, startAng, endAng, false);
            ctx.strokeStyle = accentColor;
            ctx.lineWidth = 3.3;
            ctx.lineCap = "round";
            ctx.stroke();

            // Vertical power stem at 12 o'clock
            ctx.beginPath();
            ctx.moveTo(27.0, 30.7);
            ctx.lineTo(27.0, 35.3);
            ctx.strokeStyle = accentColor;
            ctx.lineWidth = 3.4;
            ctx.lineCap = "round";
            ctx.stroke();

            // Rising steam waves above the mug (y:[10..21])
            const steamOffsets = [18.0, 27.0, 36.0];
            ctx.strokeStyle = accentColor;
            ctx.lineWidth = 2.6;
            ctx.lineCap = "round";
            ctx.lineJoin = "round";
            for (let idx = 0; idx < steamOffsets.length; idx++) {
                const sx = steamOffsets[idx];
                const phase = idx * 0.9;
                ctx.beginPath();
                for (let y = 21.0; y >= 10.0; y -= 0.5) {
                    const waveX = sx + Math.sin(y * 0.45 + phase) * 1.6;
                    if (y === 21.0) {
                        ctx.moveTo(waveX, y);
                    } else {
                        ctx.lineTo(waveX, y);
                    }
                }
                ctx.stroke();
            }
        }

        // 6. Corner notifier dots
        if (lit && state === "OVERRIDE") {
            drawNotifierDot(ctx, 51.0, 51.0, 6.5, 9.0, "#d99044", "#16110e");
        }
        if (warning && !offline) {
            drawNotifierDot(ctx, 51.0, 13.0, 6.8, 9.0, "#c4554d", "#f4eee6");
        }

        ctx.restore();
    }
}
