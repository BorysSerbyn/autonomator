// swift-tools-version: 6.0
import PackageDescription

let autonomatorUI = Context.environment["AUTONOMATOR_UI"] ?? "../../../autonomator-ui"

let package = Package(
    name: "PagesUI",
    platforms: [.macOS(.v14)],
    dependencies: [.package(name: "autonomator-ui", path: autonomatorUI)],
    targets: [
        .executableTarget(
            name: "PagesUI", dependencies: [.product(name: "AutonomatorApp", package: "autonomator-ui")])
    ]
)
