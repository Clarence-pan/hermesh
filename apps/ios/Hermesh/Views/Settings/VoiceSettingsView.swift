import HermeshSessions
import SwiftUI

/// 本机智能语音输入设置：默认关闭，Key 只存在这台 iPhone。
struct VoiceSettingsView: View {
    @State private var settings = VoiceStore.load()
    @State private var apiKey = ""
    @State private var error = ""
    @State private var ok = ""
    @State private var testing = false

    var body: some View {
        Form {
            Section {
                Toggle(String(localized: "Enable Smart Voice Input"), isOn: $settings.enabled)
                    .accessibilityIdentifier("voice-enable")
                    .onChange(of: settings.enabled) { _, _ in VoiceStore.save(settings) }
                Text("Recording and transcription stay on this device and use your own API key.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            Section {
                Picker(String(localized: "Region"), selection: $settings.region) {
                    Text("China (Beijing)").tag("cn-beijing")
                    Text("Singapore").tag("ap-southeast-1")
                }
                .onChange(of: settings.region) { _, _ in VoiceStore.save(settings) }
                TextField(String(localized: "Workspace ID"), text: $settings.workspaceId)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .onChange(of: settings.workspaceId) { _, _ in VoiceStore.save(settings) }
                SecureField(VoiceStore.hasApiKey ? String(localized: "Saved on this device") : String(localized: "API Key"), text: $apiKey)
                    .textInputAutocapitalization(.never)
                    .onChange(of: apiKey) { _, next in
                        if !next.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { VoiceStore.apiKey = next }
                    }
                TextField(String(localized: "Custom endpoint"), text: $settings.customEndpoint)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .onChange(of: settings.customEndpoint) { _, _ in VoiceStore.save(settings) }
                TextField(String(localized: "Model"), text: $settings.model)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .onChange(of: settings.model) { _, _ in VoiceStore.save(settings) }
            } header: {
                Text("Alibaba Cloud Bailian")
            }
            Section {
                TextField(String(localized: "Language hints"), text: $settings.languageHints)
                    .onChange(of: settings.languageHints) { _, _ in VoiceStore.save(settings) }
                Toggle(String(localized: "Keep dialect expression"), isOn: $settings.keepDialect)
                    .onChange(of: settings.keepDialect) { _, _ in VoiceStore.save(settings) }
                Toggle(String(localized: "Include project and session metadata"), isOn: $settings.includeMeta)
                    .onChange(of: settings.includeMeta) { _, _ in VoiceStore.save(settings) }
                Toggle(String(localized: "Include recent conversation turns"), isOn: $settings.includeTurns)
                    .onChange(of: settings.includeTurns) { _, _ in VoiceStore.save(settings) }
                TextField(String(localized: "Custom glossary"), text: $settings.glossary, axis: .vertical)
                    .lineLimit(3...8)
                    .onChange(of: settings.glossary) { _, _ in VoiceStore.save(settings) }
            } header: {
                Text("Recognition")
            }
            Section {
                Button(testing ? String(localized: "Testing…") : String(localized: "Test Connection")) {
                    Task { await test() }
                }
                .disabled(testing)
                .accessibilityIdentifier("voice-test")
                if !error.isEmpty { Text(verbatim: error).foregroundStyle(.red) }
                if !ok.isEmpty { Text(verbatim: ok).foregroundStyle(.secondary) }
            }
        }
        .navigationTitle(String(localized: "Voice Input"))
        .onAppear {
            settings = VoiceStore.load()
        }
    }

    private func test() async {
        error = ""
        ok = ""
        if !apiKey.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { VoiceStore.apiKey = apiKey }
        if settings.customEndpoint.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && settings.workspaceId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            error = String(localized: "Workspace ID is required.")
            return
        }
        if !VoiceStore.hasApiKey {
            error = String(localized: "API Key is required.")
            return
        }
        testing = true
        defer { testing = false }
        let provider = BailianVoiceProvider(
            region: settings.region,
            workspaceId: settings.workspaceId,
            apiKey: VoiceStore.apiKey,
            customEndpoint: settings.customEndpoint,
            model: settings.model
        )
        do {
            _ = try await provider.transcribe(
                wav: silentWav(ms: 250),
                context: VoiceBuiltContext(messages: [], vocabulary: [:]),
                keepDialect: false,
                languageHints: parseLanguageHints(settings.languageHints),
                model: settings.model
            )
            ok = String(localized: "Connection succeeded.")
        } catch {
            let msg = error.localizedDescription
            if msg == "empty transcript" { ok = String(localized: "Connection succeeded.") }
            else { self.error = msg }
        }
    }
}
