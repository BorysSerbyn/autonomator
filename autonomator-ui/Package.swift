// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "AutonomatorUI",
    platforms: [.macOS(.v14)],
    dependencies: [
        .package(url: "https://github.com/apple/swift-openapi-generator", from: "1.14.0"),
        .package(url: "https://github.com/apple/swift-openapi-runtime", from: "1.13.0"),
    ],
    targets: [
        .target(
            name: "AutonomatorUICore",
            dependencies: [.product(name: "OpenAPIRuntime", package: "swift-openapi-runtime")],
            plugins: [.plugin(name: "OpenAPIGenerator", package: "swift-openapi-generator")]
        ),
        .executableTarget(name: "AutonomatorUI", dependencies: ["AutonomatorUICore"]),
        .testTarget(name: "AutonomatorUICoreTests", dependencies: ["AutonomatorUICore"]),
    ]
)
