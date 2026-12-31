// swift-tools-version:5.10
import PackageDescription

let package = Package(
    name: "ExtCoreMLGuest",
    platforms: [.macOS(.v12)],
    products: [
        .executable(name: "ext-coreml-guest", targets: ["ExtCoreMLGuest"]),
    ],
    dependencies: [
        // ext-macos-0.7.0 on dist/ext-macos. SwiftPM cannot resolve this
        // distribution's prefixed tag as a version, so pin its commit.
        .package(url: "https://github.com/webong/ext.git",
                 revision: "f39a0c91079bf69a5d5755134a77495e49e930aa"),
    ],
    targets: [
        .executableTarget(name: "ExtCoreMLGuest", dependencies: [
            .product(name: "ExtML", package: "ext"),
            .product(name: "ExtPluginGuest", package: "ext"),
        ]),
    ],
    swiftLanguageVersions: [.v5]
)
