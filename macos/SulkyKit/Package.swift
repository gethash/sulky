// swift-tools-version: 6.2
// SulkyKit: the sulky daemon API for Swift (client, live feed, models), and
// in Sources/SulkyKit/Core/ the app's pure logic (parsers, rules; no SwiftUI,
// no localized text), tested by SulkyCoreTests without a hosted app or a
// daemon (`make app-unit`).
// Sources/SulkyKit/SulkyAPI.swift is a symlink to api/swift/SulkyAPI.swift,
// which `make api` generates from internal/api; never edit it here.

import PackageDescription

let package = Package(
    name: "SulkyKit",
    platforms: [.macOS(.v26)],
    products: [
        .library(name: "SulkyKit", targets: ["SulkyKit"])
    ],
    dependencies: [
        // Block Markdown (cmark-gfm) for the transcript's headings, lists,
        // quotes, rules and images; parsing lives in Core.
        .package(url: "https://github.com/swiftlang/swift-markdown", from: "0.6.0"),
    ],
    targets: [
        .target(name: "SulkyKit", dependencies: [.product(name: "Markdown", package: "swift-markdown")]),
        .testTarget(name: "SulkyKitTests", dependencies: ["SulkyKit"]),
        .testTarget(name: "SulkyCoreTests", dependencies: ["SulkyKit"]),
    ],
    swiftLanguageModes: [.v6]
)
