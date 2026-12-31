// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "SkrinMenuBar",
    platforms: [.macOS(.v13)],
    dependencies: [
        .package(url: "https://github.com/sparkle-project/Sparkle", exact: "2.11.1")
    ],
    targets: [
        .executableTarget(
            name: "SkrinMenuBar",
            dependencies: [.product(name: "Sparkle", package: "Sparkle")],
            path: "Sources/SkrinMenuBar",
            linkerSettings: [
                .unsafeFlags(["-Xlinker", "-rpath", "-Xlinker", "@executable_path/../Frameworks"])
            ]
        )
    ]
)
