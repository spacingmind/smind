// swift-tools-version:6.0
import PackageDescription

// SmindKit has no UI and builds on Linux too, so its tests can run anywhere.
// The app needs AppKit: its target and SwiftTerm exist only on macOS.
var products: [Product] = [.library(name: "SmindKit", targets: ["SmindKit"])]
var dependencies: [Package.Dependency] = []
var targets: [Target] = [
    .target(name: "SmindKit"),
    .testTarget(name: "SmindKitTests", dependencies: ["SmindKit"]),
]

#if os(macOS)
products.append(.executable(name: "SmindMac", targets: ["SmindMac"]))
// Pinned by commit rather than by a Package.resolved, which SwiftPM deletes on Linux because nothing is resolved there.
let swiftTerm1_21_0 = "222bb3b8dfeeb64ebc37873f5564e5fd241fcbb5"
dependencies.append(.package(url: "https://github.com/migueldeicaza/SwiftTerm", revision: swiftTerm1_21_0))
targets.append(
    .executableTarget(
        name: "SmindMac",
        dependencies: ["SmindKit", .product(name: "SwiftTerm", package: "SwiftTerm")]
    )
)
targets.append(.testTarget(name: "SmindMacTests", dependencies: ["SmindKit", "SmindMac"]))
#endif

let package = Package(
    name: "SmindMac",
    platforms: [.macOS(.v14)],
    products: products,
    dependencies: dependencies,
    targets: targets,
    swiftLanguageModes: [.v6]
)
