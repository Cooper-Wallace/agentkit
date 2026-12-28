import AppKit
import SwiftUI

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApplication.shared.setActivationPolicy(.accessory)
    }
}

@main
struct AgentKitCaffeineApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @StateObject private var store = CaffeineStore(autoStart: true)

    var body: some Scene {
        MenuBarExtra {
            PopoverView(store: store)
        } label: {
            CaffeineIconView(status: store.status, offline: store.offline, size: 18)
                .accessibilityLabel("AgentKit Caffeine: \(store.status.statusHeading(offline: store.offline))")
        }
        .menuBarExtraStyle(.window)
    }
}
