// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "keryx-stt",
    platforms: [.macOS(.v15)],
    targets: [
        .executableTarget(
            name: "keryx-stt",
            path: ".",
            swiftSettings: [
                .swiftLanguageMode(.v5),
            ],
            linkerSettings: [
                .linkedFramework("Speech"),
                .linkedFramework("AVFoundation"),
            ]
        ),
    ]
)
