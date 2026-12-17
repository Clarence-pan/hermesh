import HermeshProto
import SwiftUI

/// 自动审批。保存时写 hermeshd 的配置文件，不另存一份手机偏好。
struct AutoApprovalSettingsView: View {
    @Environment(AppModel.self) private var model
    @State private var settings = Hermesh_Session_V1_AutoApprovalSettings()
    @State private var extraBranches = ""
    @State private var prefixes = ""
    @State private var loaded = false
    @State private var error = ""

    private let locked = ["main", "master"]

    var body: some View {
        Form {
            if !error.isEmpty {
                Text(verbatim: error).foregroundStyle(.red)
            }
            if settings.killedByEnv {
                Text("HERMESH_AUTO_APPROVAL=off forces this off.")
            }
            Section {
                Picker("Auto-approval", selection: mode) {
                    Text("Off").tag("off")
                    Text("Shadow").tag("shadow")
                    Text("Enforce").tag("enforce")
                }
                .accessibilityIdentifier("auto-approval-mode")
                modeNote.font(.footnote).foregroundStyle(.secondary)
                textRow("Threshold", text: threshold)
                textRow("Timeout (ms)", text: attempt)
                textRow("Retries", text: retries)
                textRow("Budget (ms)", text: budget)
            } footer: {
                Text("The config file is the source of truth. Saving here writes that file.")
            }
            Section {
                Text("main and master stay protected.").font(.footnote).foregroundStyle(.secondary)
                textRow("Protected branches", text: branches)
                textRow("Allow prefixes", text: prefixText)
            }
            chain("Judge models", slots: judge)
            chain("Summarizer", slots: summarizer)
            if loaded {
                Text(verbatim: "Shadow \(settings.shadowCount), dangerous \(settings.shadowDangerous)")
                    .font(.footnote).foregroundStyle(.secondary)
            }
        }
        .navigationTitle("Auto-approval")
        .navigationBarTitleDisplayMode(.inline)
        .task { await load() }
    }

    private var mode: Binding<String> {
        Binding(get: { settings.mode.isEmpty ? "off" : settings.mode }, set: { settings.mode = $0; Task { await save() } })
    }
    private var threshold: Binding<String> { number(\.threshold, { settings.threshold = $0 }, 0.9) }
    private var attempt: Binding<String> { int(\.attemptTimeoutMs, { settings.attemptTimeoutMs = $0 }, 1500) }
    private var retries: Binding<String> { int(\.maxRetries, { settings.maxRetries = $0 }, 2) }
    private var budget: Binding<String> { int(\.budgetMs, { settings.budgetMs = $0 }, 8000) }
    private var branches: Binding<String> {
        Binding(get: { extraBranches }, set: { extraBranches = $0; Task { await save() } })
    }
    private var prefixText: Binding<String> {
        Binding(get: { prefixes }, set: { prefixes = $0; Task { await save() } })
    }
    private var judge: Binding<[Hermesh_Session_V1_AutoApprovalSlot]> {
        Binding(get: { settings.judge }, set: { settings.judge = $0; Task { await save() } })
    }
    private var summarizer: Binding<[Hermesh_Session_V1_AutoApprovalSlot]> {
        Binding(get: { settings.summarizer }, set: { settings.summarizer = $0; Task { await save() } })
    }

    @ViewBuilder private var modeNote: some View {
        switch settings.mode {
        case "shadow": Text("Shadow records the judge and still asks you.")
        case "enforce": Text("Enforce lets the judge allow or deny. Uncertain actions still ask you.")
        default: Text("When off, every tool approval waits for you.")
        }
    }

    private func textRow(_ title: String, text: Binding<String>) -> some View {
        TextField(title, text: text)
            .accessibilityIdentifier("auto-approval-\(title)")
    }

    private func number(_ get: KeyPath<Hermesh_Session_V1_AutoApprovalSettings, Double>, _ set: @escaping (Double) -> Void, _ fallback: Double) -> Binding<String> {
        Binding(get: { String(settings[keyPath: get]) }, set: { raw in
            set(Double(raw) ?? fallback)
            Task { await save() }
        })
    }

    private func int(_ get: KeyPath<Hermesh_Session_V1_AutoApprovalSettings, Int32>, _ set: @escaping (Int32) -> Void, _ fallback: Int32) -> Binding<String> {
        Binding(get: { String(settings[keyPath: get]) }, set: { raw in
            set(Int32(raw) ?? fallback)
            Task { await save() }
        })
    }

    @ViewBuilder private func chain(_ title: String, slots: Binding<[Hermesh_Session_V1_AutoApprovalSlot]>) -> some View {
        Section(title) {
            ForEach(slots.wrappedValue.indices, id: \.self) { i in
                VStack(alignment: .leading) {
                    Picker("Provider", selection: slot(slots, i, \.provider)) {
                        ForEach(providerChoices(title, slots.wrappedValue[i].provider), id: \.self) { name in
                            Text(verbatim: name).tag(name)
                        }
                    }
                    TextField("Model", text: slot(slots, i, \.model))
                    TextField("Base URL", text: slot(slots, i, \.baseURL))
                    TextField("API key variable", text: slot(slots, i, \.apiKeyEnv))
                    if slots.wrappedValue[i].provider == "bailian" {
                        Text(verbatim: "decision-model, DASHSCOPE_API_KEY, workspace host")
                            .font(.footnote).foregroundStyle(.secondary)
                    }
                    if slots.wrappedValue[i].leavesMachine {
                        Text("This model call leaves this computer.").font(.footnote).foregroundStyle(.secondary)
                    }
                    HStack {
                        Button("↑") { move(slots, i, -1) }.disabled(i == 0)
                        Button("↓") { move(slots, i, 1) }.disabled(i + 1 == slots.wrappedValue.count)
                        Spacer()
                        Button("Remove") {
                            var rows = slots.wrappedValue
                            rows.remove(at: i)
                            slots.wrappedValue = rows
                        }
                    }
                }
            }
            Button("Add model") {
                var slot = Hermesh_Session_V1_AutoApprovalSlot()
                slot.provider = title == "Summarizer" ? "openai-compatible" : "typesafe"
                slots.wrappedValue.append(slot)
            }
        }
    }

    private func providerChoices(_ title: String, _ current: String) -> [String] {
        var list = title == "Summarizer"
            ? ["openai-compatible"]
            : ["typesafe", "openrouter", "systemone", "bailian"]
        if !current.isEmpty && !list.contains(current) {
            list.append(current)
        }
        return list
    }

    private func slot(_ slots: Binding<[Hermesh_Session_V1_AutoApprovalSlot]>, _ i: Int, _ key: WritableKeyPath<Hermesh_Session_V1_AutoApprovalSlot, String>) -> Binding<String> {
        Binding(get: { slots.wrappedValue[i][keyPath: key] }, set: { value in
            var rows = slots.wrappedValue
            rows[i][keyPath: key] = value
            slots.wrappedValue = rows
        })
    }

    private func move(_ slots: Binding<[Hermesh_Session_V1_AutoApprovalSlot]>, _ i: Int, _ delta: Int) {
        let j = i + delta
        var rows = slots.wrappedValue
        guard rows.indices.contains(j) else { return }
        rows.swapAt(i, j)
        slots.wrappedValue = rows
    }

    private func load() async {
        guard !model.isDemo, let api = model.api else { loaded = true; return }
        do {
            let got = try await api.getAutoApproval(machineID: model.devices.first?.machineID ?? "")
            settings = got
            extraBranches = got.protectedBranches.filter { !locked.contains($0) }.joined(separator: ", ")
            prefixes = got.allowPrefixes.joined(separator: "\n")
            loaded = true
            error = ""
        } catch {
            self.error = "Could not load auto-approval settings."
            loaded = true
        }
    }

    private func save() async {
        guard loaded, !model.isDemo, let api = model.api else { return }
        var next = settings
        let extra = extraBranches.split { $0 == "," || $0 == " " || $0 == "\n" }.map { String($0).trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty && !locked.contains($0) }
        next.protectedBranches = locked + extra
        next.allowPrefixes = prefixes.split(separator: "\n").map { String($0).trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        if next.mode.isEmpty { next.mode = "off" }
        do {
            settings = try await api.setAutoApproval(machineID: model.devices.first?.machineID ?? "", settings: next)
            error = ""
        } catch {
            self.error = "Could not load auto-approval settings."
        }
    }
}
