import AVFoundation
import Observation
import Speech
import SwiftUI

/// Dictation into the composer (⇧⌘D): speech becomes text on
/// this Mac with SpeechAnalyzer; no audio leaves it, and the words go out
/// as the prompt's text. macOS asks for the microphone on first use. The
/// field writes the words in as they come (`SpokenSpan`); 10 s without new
/// words stops listening (Dictation README).
@Observable final class Dictation {
    /// What was recognised for good, and what is still being recognised.
    private(set) var final = ""
    private(set) var volatile = ""
    private(set) var listening = false
    /// Counts the stops after silence, so the field can take the words.
    private(set) var silentStops = 0
    /// How long without a new word before listening stops by itself.
    static let silence: TimeInterval = 10
    private var starting = false
    private var lastHeard = Date()
    private var silenceTask: Task<Void, Never>?
    /// Level bars, 0…1 (Dictation README: eight).
    static let bars = 8
    private(set) var levels: [Float] = Array(repeating: 0, count: Dictation.bars)
    private(set) var language = ""

    private var engine: AVAudioEngine?
    private var input: AsyncStream<AnalyzerInput>.Continuation?
    private var analyzer: SpeechAnalyzer?
    private var resultsTask: Task<Void, Never>?

    /// Starts listening; throws with a message for the result line.
    func start() async throws {
        guard !listening, !starting else { return }
        starting = true
        defer { starting = false }
        guard await AVCaptureDevice.requestAccess(for: .audio) else {
            throw DictationError(String(localized: "Dictation needs the microphone – allow it in System Settings › Privacy & Security › Microphone.", comment: "Dictation"))
        }
        let locale = await SpeechTranscriber.supportedLocale(equivalentTo: Locale.current) ?? Locale(identifier: "en-US")
        let transcriber = SpeechTranscriber(locale: locale, transcriptionOptions: [], reportingOptions: [.volatileResults], attributeOptions: [])
        if let request = try await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
            try await request.downloadAndInstall()
        }
        guard let format = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [transcriber]) else {
            throw DictationError(String(localized: "dictation is not available for this language", comment: "Dictation"))
        }
        let analyzer = SpeechAnalyzer(modules: [transcriber])
        let (stream, continuation) = AsyncStream<AnalyzerInput>.makeStream()
        final = ""
        volatile = ""
        language = locale.localizedString(forLanguageCode: locale.language.languageCode?.identifier ?? "") ?? locale.identifier
        let results = Task { [weak self] in
            do {
                for try await result in transcriber.results {
                    guard let self else { return }
                    let text = String(result.text.characters)
                    lastHeard = Date()
                    if result.isFinal {
                        final += text
                        volatile = ""
                    } else {
                        volatile = text
                    }
                }
            } catch {}
        }
        let engine = AVAudioEngine()
        do {
            try await analyzer.start(inputSequence: stream)
            let node = engine.inputNode
            let micFormat = node.outputFormat(forBus: 0)
            node.installTap(onBus: 0, bufferSize: 4096, format: micFormat,
                            block: Self.tap(from: micFormat, to: format, into: continuation) { [weak self] level in
                                Task { @MainActor in self?.push(level) }
                            })
            engine.prepare()
            try engine.start()
        } catch {
            engine.inputNode.removeTap(onBus: 0)
            continuation.finish()
            await analyzer.cancelAndFinishNow()
            results.cancel()
            throw error
        }
        self.engine = engine
        self.analyzer = analyzer
        input = continuation
        resultsTask = results
        listening = true
        lastHeard = Date()
        silenceTask = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                guard let self, listening else { return }
                if Date().timeIntervalSince(lastHeard) >= Self.silence {
                    await stop()
                    silentStops += 1
                    return
                }
            }
        }
        AccessibilityNotification.Announcement(String(localized: "Listening", comment: "Dictation, for VoiceOver")).post()
    }

    /// The microphone tap: runs on the audio thread, so it captures nothing
    /// of the main actor; it converts each buffer to the analyzer's format.
    private nonisolated static func tap(from mic: AVAudioFormat, to format: AVAudioFormat, into continuation: AsyncStream<AnalyzerInput>.Continuation,
                                        level report: @escaping @Sendable (Float) -> Void) -> AVAudioNodeTapBlock {
        let converter = AVAudioConverter(from: mic, to: format)
        return { @Sendable buffer, _ in
            guard let converter else { return }
            report(level(buffer))
            let frames = AVAudioFrameCount(Double(buffer.frameLength) * format.sampleRate / mic.sampleRate) + 1
            guard let out = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: frames) else { return }
            nonisolated(unsafe) var fed = false
            converter.convert(to: out, error: nil) { _, status in
                if fed { status.pointee = .noDataNow; return nil }
                fed = true
                status.pointee = .haveData
                return buffer
            }
            continuation.yield(AnalyzerInput(buffer: out))
        }
    }

    /// Stops listening; the text recognised so far stays.
    func stop() async {
        guard listening else { return }
        listening = false
        silenceTask?.cancel()
        silenceTask = nil
        engine?.inputNode.removeTap(onBus: 0)
        engine?.stop()
        engine = nil
        input?.finish()
        input = nil
        try? await analyzer?.finalizeAndFinishThroughEndOfInput()
        analyzer = nil
        await resultsTask?.value
        resultsTask = nil
        if !volatile.isEmpty { final += volatile }
        volatile = ""
        levels = Array(repeating: 0, count: Self.bars)
        AccessibilityNotification.Announcement(String(localized: "Dictation stopped", comment: "Dictation, for VoiceOver")).post()
    }

    /// Esc: stops and forgets what was dictated.
    func discard() async {
        await stop()
        final = ""
    }

    /// Takes the dictated text (it goes into the field).
    func take() -> String {
        defer { final = "" }
        return final
    }

    private func push(_ level: Float) {
        levels.removeFirst()
        levels.append(level)
    }

    nonisolated static func level(_ buffer: AVAudioPCMBuffer) -> Float {
        guard let data = buffer.floatChannelData?[0], buffer.frameLength > 0 else { return 0 }
        var sum: Float = 0
        for i in 0..<Int(buffer.frameLength) { sum += data[i] * data[i] }
        let rms = (sum / Float(buffer.frameLength)).squareRoot()
        return min(1, rms * 12)
    }
}

/// Dictated words written into a field at its insertion point while you
/// speak: finished phrases stay put, the words still settling are
/// replaced as the recognizer revises them. You can type meanwhile: the
/// settling words are found again by their text.
struct SpokenSpan {
    /// Whether words go into the field now.
    private(set) var active = false
    /// Where the settling words begin, in characters.
    private(set) var at = 0
    /// The settling words as written into the text.
    private(set) var shown = ""
    /// How much of the recognizer's final text is in the field.
    private var used = 0
    /// The text before listening, and as the last write left it: Esc
    /// restores the first while nobody typed since.
    private var original = ""
    private var written: String?

    /// Listening starts: words go to `offset` (the insertion point).
    mutating func begin(at offset: Int, in text: String) {
        self = SpokenSpan()
        active = true
        at = min(max(0, offset), text.count)
        original = text
    }

    /// Listening ended: what is written stays.
    mutating func end() { active = false }

    /// Writes what the recognizer has now into `text`.
    mutating func apply(final: String, volatile: String, to text: inout String) {
        guard active else { return }
        let fresh = String(final.dropFirst(min(used, final.count)))
        used = final.count
        var start = min(at, text.count)
        if !shown.isEmpty, let r = Self.range(of: shown, at: start, in: text) ?? text.range(of: shown, options: .backwards) {
            start = text.distance(from: text.startIndex, to: r.lowerBound)
            text.removeSubrange(r)
        }
        var insert = fresh + volatile
        // A space after a word already there.
        if let first = insert.first, start > 0, !first.isWhitespace, !first.isPunctuation,
           !text[text.index(text.startIndex, offsetBy: start - 1)].isWhitespace {
            insert = " " + insert
        }
        let lead = insert.count - fresh.count - volatile.count
        text.insert(contentsOf: insert, at: text.index(text.startIndex, offsetBy: start))
        at = start + lead + fresh.count
        shown = volatile
        written = text
    }

    /// Esc: the field as before listening when nobody typed since;
    /// otherwise only the settling words go.
    mutating func discard(_ text: inout String) {
        defer { self = SpokenSpan() }
        guard active, let written else { return }
        if text == written {
            text = original
        } else if !shown.isEmpty, let r = Self.range(of: shown, at: min(at, text.count), in: text) {
            text.removeSubrange(r)
        }
    }

    private static func range(of s: String, at offset: Int, in text: String) -> Range<String.Index>? {
        guard offset >= 0, offset + s.count <= text.count else { return nil }
        let lo = text.index(text.startIndex, offsetBy: offset)
        let hi = text.index(lo, offsetBy: s.count)
        return text[lo..<hi] == s ? lo..<hi : nil
    }
}

struct DictationError: LocalizedError {
    let message: String
    init(_ message: String) { self.message = message }
    var errorDescription: String? { message }
}
