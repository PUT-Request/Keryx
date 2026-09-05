import Foundation
@preconcurrency import Speech
@preconcurrency import AVFoundation

// MARK: - IPC Protocol (length-prefixed binary frames over stdin/stdout)
// Go -> Swift:  [4 bytes BE length][PCM16 LE audio @ 16kHz mono]
// Swift -> Go:  [4 bytes BE length][JSON {"type":"transcript","text":"...","final":true}]
//              [4 bytes BE length][JSON {"type":"ready"}]
//              [4 bytes BE length][JSON {"type":"error","error":"..."}]

func writeFrame(_ data: Data) {
    var length = UInt32(data.count).bigEndian
    FileHandle.standardOutput.write(Data(bytes: &length, count: 4))
    FileHandle.standardOutput.write(data)
}

func writeJSON(_ dict: [String: Any]) {
    guard let data = try? JSONSerialization.data(withJSONObject: dict) else { return }
    writeFrame(data)
}

func readFrame() -> Data? {
    let lenData = FileHandle.standardInput.readData(ofLength: 4)
    guard lenData.count == 4 else { return nil }

    let length = lenData.withUnsafeBytes { $0.load(as: UInt32.self).bigEndian }
    guard length > 0, length < 10 * 1024 * 1024 else { return nil }

    let data = FileHandle.standardInput.readData(ofLength: Int(length))
    return data.count == Int(length) ? data : nil
}

// MARK: - Main

func main() async {
    // Check availability
    guard #available(macOS 26, *) else {
        writeJSON(["type": "error", "error": "SpeechAnalyzer requires macOS 26+ (iOS 26+). Current OS does not support this API."])
        return
    }

    // Find supported locale
    let locale: Locale
    if let supported = await SpeechTranscriber.supportedLocale(equivalentTo: Locale.current) {
        locale = supported
    } else {
        locale = Locale(identifier: "en-US")
    }

    // Create transcriber with progressive preset for live results
    let transcriber = SpeechTranscriber(
        locale: locale,
        preset: .progressiveTranscription
    )

    // Ensure model is available (downloads if needed)
    if let request = try? await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
        do {
            try await request.downloadAndInstall()
        } catch {
            writeJSON(["type": "error", "error": "Failed to download model: \(error)"])
            return
        }
    }

    // Create analyzer
    let analyzer = SpeechAnalyzer(modules: [transcriber])

    // Get preferred audio format (typically 16kHz Float32 mono)
    let analyzerFormat = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [transcriber])

    // Create input stream
    let (inputSequence, inputBuilder) = AsyncStream<AnalyzerInput>.makeStream()

    // Signal ready
    writeJSON(["type": "ready"])

    // Start consuming results in background
    let resultsTask = Task {
        do {
            for try await result in transcriber.results {
                let text = String(result.text.characters)
                if !text.isEmpty {
                    writeJSON([
                        "type": "transcript",
                        "text": text,
                        "final": result.isFinal
                    ])
                }
            }
        } catch {
            writeJSON(["type": "error", "error": "\(error)"])
        }
    }

    // Start analysis in background
    Task {
        do {
            let _ = try await analyzer.analyzeSequence(inputSequence)
        } catch {
            writeJSON(["type": "error", "error": "Analyzer error: \(error)"])
        }
    }

    // Set up audio converter (16kHz Int16 -> analyzer's preferred format)
    guard let analyzerFormat else {
        writeJSON(["type": "error", "error": "Could not determine audio format"])
        return
    }

    let inputFormat = AVAudioFormat(
        commonFormat: .pcmFormatInt16,
        sampleRate: 16000,
        channels: 1,
        interleaved: true
    )!

    guard let converter = AVAudioConverter(from: inputFormat, to: analyzerFormat) else {
        writeJSON(["type": "error", "error": "Could not create audio converter"])
        return
    }

    // Read loop: PCM16 @ 16kHz from stdin -> feed to analyzer
    while let frameData = readFrame() {
        let sampleCount = frameData.count / 2

        guard let inputBuffer = AVAudioPCMBuffer(
            pcmFormat: inputFormat,
            frameCapacity: AVAudioFrameCount(sampleCount)
        ) else {
            continue
        }
        inputBuffer.frameLength = AVAudioFrameCount(sampleCount)

        // Copy PCM16 data into AVAudioPCMBuffer
        if let channelData = inputBuffer.int16ChannelData?[0] {
            frameData.withUnsafeBytes { ptr in
                let src = ptr.bindMemory(to: Int16.self)
                for i in 0..<sampleCount {
                    channelData[i] = src[i]
                }
            }
        }

        // Convert to analyzer format
        let ratio = analyzerFormat.sampleRate / 16000.0
        let outputFrames = AVAudioFrameCount(Double(sampleCount) * ratio) + 32
        guard let outputBuffer = AVAudioPCMBuffer(
            pcmFormat: analyzerFormat,
            frameCapacity: outputFrames
        ) else {
            continue
        }

        var error: NSError?
        let buf = inputBuffer
        converter.convert(to: outputBuffer, error: &error) { _, outStatus in
            outStatus.pointee = .haveData
            return buf
        }

        if error == nil {
            inputBuilder.yield(AnalyzerInput(buffer: outputBuffer))
        }
    }

    // Finalize
    inputBuilder.finish()
    try? await analyzer.finalizeAndFinishThroughEndOfInput()
    resultsTask.cancel()
}

await main()
