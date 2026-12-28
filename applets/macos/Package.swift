// swift-tools-version: 5.9

import PackageDescription

let package = Package(
    name: "AgentKitCaffeine",
    platforms: [
        .macOS(.v13)
    ],
    products: [
        .executable(
            name: "AgentKitCaffeine",
            targets: ["AgentKitCaffeine"]
        )
    ],
    targets: [
        .executableTarget(
            name: "AgentKitCaffeine",
            path: "Sources/AgentKitCaffeine"
        ),
        .testTarget(
            name: "AgentKitCaffeineTests",
            dependencies: ["AgentKitCaffeine"],
            path: "Tests/AgentKitCaffeineTests"
        )
    ]
)
