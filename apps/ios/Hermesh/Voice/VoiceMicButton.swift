import HermeshSessions
import SwiftUI
import UIKit

/// 输入框上的麦克风：设置打开后才显示。点一下开始，再点结束并识别，结果交给输入框。
struct VoiceMicButton: View {
    var context: () -> VoiceContextInput
    var insert: (String) -> Void
    @State private var enabled = VoiceStore.load().enabled
    @State private var recording = false
    @State private var transcribing = false
    @State private var elapsed = 0
    @State private var error = ""
    @State private var recorder = VoiceRecorder()
    @State private var tick: Task<Void, Never>?

    var body: some View {
        if enabled {
            HStack(spacing: 6) {
                if recording {
                    Text(timeText).font(.caption.monospacedDigit()).foregroundStyle(.red)
                    Button(String(localized: "Cancel")) { cancel() }
                        .font(.caption)
                        .accessibilityIdentifier("voice-cancel")
                }
                if transcribing { ProgressView().controlSize(.small).accessibilityIdentifier("voice-transcribing") }
                if !error.isEmpty {
                    Text(verbatim: error).font(.caption2).foregroundStyle(.red).lineLimit(1)
                }
                Button {
                    Task { await toggle() }
                } label: {
                    Image(systemName: recording ? "stop.fill" : "mic")
                        .font(.body.weight(.medium))
                        .frame(width: 36, height: 36)
                        .foregroundStyle(recording ? Color.red : Color.primary)
                        .background(Palette.fill2, in: .circle)
                }
                .disabled(transcribing)
                .accessibilityLabel(Text(recording ? String(localized: "Stop and transcribe") : String(localized: "Start voice input")))
                .accessibilityIdentifier("voice-mic")
            }
            .onAppear { enabled = VoiceStore.load().enabled }
            .onReceive(NotificationCenter.default.publisher(for: UserDefaults.didChangeNotification)) { _ in
                enabled = VoiceStore.load().enabled
            }
        } else {
            Color.clear.frame(width: 0, height: 0)
                .onAppear { enabled = VoiceStore.load().enabled }
                .onReceive(NotificationCenter.default.publisher(for: UserDefaults.didChangeNotification)) { _ in
                    enabled = VoiceStore.load().enabled
                }
        }
    }

    private var timeText: String {
        String(format: "%d:%02d", elapsed / 60, elapsed % 60)
    }

    private func toggle() async {
        if recording { await finish() } else { await begin() }
    }

    private func begin() async {
        error = ""
        let ok = await VoiceMicPermission.request()
        guard ok else {
            error = String(localized: "Microphone access was denied.")
            return
        }
        do {
            try recorder.start()
            recording = true
            elapsed = 0
            tick = Task {
                while !Task.isCancelled {
                    try? await Task.sleep(for: .milliseconds(200))
                    elapsed = Int(recorder.elapsed)
                }
            }
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func finish() async {
        tick?.cancel()
        recording = false
        transcribing = true
        let wav = recorder.stop()
        let settings = VoiceStore.load()
        var ctx = context()
        ctx.glossary = parseGlossary(settings.glossary)
        ctx.includeMeta = settings.includeMeta
        ctx.includeTurns = settings.includeTurns
        let built = buildVoiceContext(ctx)
        let provider = BailianVoiceProvider(
            region: settings.region,
            workspaceId: settings.workspaceId,
            apiKey: VoiceStore.apiKey,
            customEndpoint: settings.customEndpoint,
            model: settings.model
        )
        do {
            let text = try await provider.transcribe(
                wav: wav,
                context: built,
                keepDialect: settings.keepDialect,
                languageHints: parseLanguageHints(settings.languageHints),
                model: settings.model
            )
            insert(text)
        } catch {
            self.error = error.localizedDescription
        }
        transcribing = false
    }

    private func cancel() {
        tick?.cancel()
        recorder.cancel()
        recording = false
    }
}

func insertVoiceText(_ extra: String, into text: inout String) {
    let piece = extra.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !piece.isEmpty else { return }
    if let tv = ComposerFocus.view, tv.markedTextRange == nil {
        let range = tv.selectedRange
        let ns = (tv.text ?? "") as NSString
        let next = ns.replacingCharacters(in: range, with: piece)
        tv.text = next
        tv.selectedRange = NSRange(location: range.location + (piece as NSString).length, length: 0)
        text = next
        return
    }
    if text.isEmpty { text = piece }
    else if text.last?.isWhitespace == true { text += piece }
    else { text += " " + piece }
}

enum ComposerFocus {
    static weak var view: UITextView?
}
