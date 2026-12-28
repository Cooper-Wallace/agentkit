import AppKit
import SwiftUI

/// Native macOS Control Center-style popover for `AgentKitCaffeine`.
public struct PopoverView: View {
    @ObservedObject public var store: CaffeineStore

    public init(store: CaffeineStore) {
        self.store = store
    }

    private static let presets: [(label: String, duration: String)] = [
        ("30m", "30m"),
        ("1h", "1h"),
        ("2h", "2h"),
        ("Indefinite", "indefinite")
    ]

    private var controlsDisabled: Bool {
        store.offline || store.status.circuitBreakers.tripped
    }

    private var quickToggleBinding: Binding<Bool> {
        Binding(
            get: {
                !store.offline && store.status.isActiveState
            },
            set: { enabled in
                Task {
                    if enabled {
                        await store.setOverride(enabled: true, duration: "indefinite")
                    } else {
                        await store.releaseLock()
                    }
                }
            }
        )
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            headerSection

            if !store.offline && store.status.isActiveState {
                let subtitle = store.status.statusSubtitle(offline: store.offline)
                if !subtitle.isEmpty {
                    Text(subtitle)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }

            if !store.offline && store.status.circuitBreakers.tripped {
                breakerWarningBanner
            }

            if store.offline {
                offlineNoticeBanner
            }

            Divider()

            forceAwakeSection

            Divider()

            footerSection
        }
        .padding(14)
        .frame(width: 280)
    }

    private var headerSection: some View {
        HStack(spacing: 10) {
            CaffeineIconView(status: store.status, offline: store.offline, size: 28)

            VStack(alignment: .leading, spacing: 1) {
                Text("AgentKit Caffeine")
                    .font(.headline)
                Text(store.status.statusHeading(offline: store.offline))
                    .font(.subheadline)
                    .foregroundStyle(statusHeadingColor)
            }

            Spacer(minLength: 8)

            Toggle("Force Awake", isOn: quickToggleBinding)
                .toggleStyle(.switch)
                .labelsHidden()
                .disabled(controlsDisabled)
                .accessibilityLabel("Force Awake")
        }
    }

    private var breakerWarningBanner: some View {
        HStack(spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill")
                .foregroundStyle(.white)
                .font(.caption)

            Text("Caffeine disabled: \(store.status.breakerWarning)")
                .font(.caption.weight(.medium))
                .foregroundStyle(.white)
                .fixedSize(horizontal: false, vertical: true)

            Spacer(minLength: 0)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(
            Capsule()
                .fill(Color.orange.gradient)
        )
    }

    private var offlineNoticeBanner: some View {
        Text("Daemon offline — run agentkit caffeine daemon")
            .font(.caption)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }

    private var forceAwakeSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Force Awake")
                .font(.subheadline.weight(.medium))
                .foregroundStyle(.secondary)

            HStack(spacing: 6) {
                ForEach(Self.presets, id: \.duration) { preset in
                    Button(preset.label) {
                        Task {
                            await store.setOverride(enabled: true, duration: preset.duration)
                        }
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(controlsDisabled)
                }
            }

            Button {
                Task {
                    await store.releaseLock()
                }
            } label: {
                Text("Release Lock")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.bordered)
            .controlSize(.small)
            .disabled(!store.status.canReleaseLock(offline: store.offline))
        }
    }

    private var footerSection: some View {
        HStack {
            if let lastError = store.lastError, !store.offline {
                Text(lastError)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }

            Spacer()

            Button("Quit") {
                NSApplication.shared.terminate(nil)
            }
            .buttonStyle(.plain)
            .font(.footnote)
            .foregroundStyle(.secondary)
        }
    }

    private var statusHeadingColor: Color {
        if store.offline {
            return .secondary
        }
        if store.status.circuitBreakers.tripped {
            return .orange
        }
        if store.status.isActiveState {
            return Color(red: 0xc9 / 255.0, green: 0x8a / 255.0, blue: 0x4c / 255.0)
        }
        return .secondary
    }
}
