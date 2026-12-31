import HermeshHer
import HermeshKit
import HermeshProto
import HermeshSessions
import SwiftUI
import WebKit

// The pages under Her's Settings tab (docs/her-panel-demo.html): her model with the environment's model sign-ins and
// providers (what the console's Models page manages), a provider's models, and her environment: where she runs, the
// storage of her data there, its console, and turning her off there.

// MARK: - Memory

/// What Her remembers, for her page's Memory card.
struct HerMemoryRoute: View {
    let chat: HerChat
    let machine: HerMachine

    var body: some View {
        if let bot = chat.bot {
            HerMemoryPage(chat: chat, bot: bot.id)
        } else {
            PageLoader(text: "Reading the conversation…", bare: true)
        }
    }
}

// MARK: - Shared pieces

/// A Token Plan by the name the app gives it (her's catalog names them in English only), and the line that tells it
/// from the others.
func herPlanTitle(_ id: String) -> (name: String, note: String)? {
    switch id {
    case "bailian-token-plan": (String(localized: "Bailian Token Plan"), String(localized: "Alibaba Cloud · multi-model"))
    case "tencent-token-plan": (String(localized: "Tencent Cloud Token Plan"), String(localized: "General and Hy share a key"))
    case "volcengine-agent-plan": (String(localized: "Volcengine Ark Agent Plan"), String(localized: "Agent Plan key only"))
    case "volcengine-coding-plan": (String(localized: "Volcengine Ark Coding Plan"), String(localized: "Coding Plan key only"))
    case "zai-coding-plan": (String(localized: "Z.ai GLM Coding Plan"), String(localized: "International account"))
    case "zhipu-coding-plan": (String(localized: "Zhipu GLM Coding Plan"), String(localized: "China account"))
    case "opencode-go": (String(localized: "OpenCode Go"), String(localized: "OpenCode subscription · multi-model"))
    default: nil
    }
}

/// A provider's name in the app's language.
func herProviderTitle(_ p: HerProviderRow) -> String {
    herPlanTitle(p.id)?.name ?? p.name(language: Locale.current.language.languageCode?.identifier ?? "en")
}

/// A provider's mark: its logo where the app has one, else its first letters.
struct HerProviderTile: View {
    let id: String
    let name: String
    var size: CGFloat = 34

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: size * 0.26, style: .continuous)
        Group {
            if let logo = logo {
                Image(logo).resizable().interpolation(.high).scaledToFit().padding(size * 0.16).background(Color.white)
            } else {
                Text(String(name.prefix(1)).uppercased()).font(.system(size: size * 0.42, weight: .bold)).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity).background(Palette.fill2)
            }
        }
        .frame(width: size, height: size)
        .clipShape(shape)
        .overlay(shape.strokeBorder(Color.primary.opacity(0.1), lineWidth: 0.5))
        .accessibilityHidden(true)
    }

    private var logo: String? {
        let known = ["deepseek": "deepseek", "anthropic": "claude", "google": "gemini", "gemini": "gemini", "xai": "grok", "moonshot": "kimi",
                     "moonshotai": "kimi", "kimi": "kimi", "qwen": "qwen", "alibaba": "qwen", "bailian-token-plan": "qwen", "opencode-go": "opencode"]
        return known[id].map { "Logos/\($0)" }
    }
}

/// Bytes as people read them: "1.8 GB".
func herBytes(_ n: Int64) -> String { n.formatted(.byteCount(style: .file)) }

/// The calls of the console's pages, on the environment's connection.
extension HerChat {
    /// What her pages read and change, each on a request of its own (callAlone): a page asks at once, not after the
    /// environment's connection has opened through the relay, which can take long on a phone, or not come at all.
    var abilities: HerAbilityCalls { HerAbilityCalls { [weak self] m, p in
        guard let self else { throw CancellationError() }
        return try await self.callAlone(m, p)
    } }
}

// MARK: - Model

/// Her's model and how hard she thinks, then where the environment's models come from: a ChatGPT subscription, Token
/// Plans and providers' keys (the console's Models page). Each provider opens a page of its own.
struct HerModelPage: View {
    var body: some View {
        HerEnvironmentPage { chat, machine in HerModelList(chat: chat, machine: machine) }
            .navigationTitle("Model")
            .navigationBarTitleDisplayMode(.inline)
    }
}

private struct HerFallbackDraft: Identifiable, Equatable {
    var id = UUID()
    var model: String
    var thinking: String
}

/// Whose model a choice is: the main conversation's, or that of the sub-agents the assistant starts.
enum HerModelTarget: Hashable { case main, subAgents }

/// The model menu as a page of its own, wrapped in `HerEnvironmentPage` so Her's connections stay open while the
/// owner browses models (a `.pickerStyle(.navigationLink)` destination lets `HerModelPage` disappear and tears down
/// `HerChat` after its 1 s `letGo` grace period).
struct HerModelChoicePage: View {
    let target: HerModelTarget

    var body: some View {
        HerEnvironmentPage { chat, _ in HerModelChoiceList(chat: chat, target: target) }
            .navigationTitle(target == .main ? "Model" : "Sub-agent Model")
            .navigationBarTitleDisplayMode(.inline)
    }
}

private func herModelMenuTitle(_ m: HerModel, models: HerModels) -> String {
    models.provider(m.provider).map { "\(m.name) · \($0.name)" } ?? m.name
}

private struct HerModelChoiceList: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let chat: HerChat
    let target: HerModelTarget

    var body: some View {
        List {
            switch target {
            case .main:
                if let s = chat.live {
                    menu(current: s.model) { choose($0, from: s) }
                }
            case .subAgents:
                if let bot = chat.bot {
                    Section {
                        row(String(localized: "Same as Main Conversation"), chosen: bot.subAgent == nil) { chooseForSubAgents(nil, of: bot) }
                            .accessibilityIdentifier("her-sub-agent-follow")
                    }
                    Section { menu(current: bot.subAgent?.model) { chooseForSubAgents($0, of: bot) } }
                }
            }
        }
    }

    private func menu(current: String?, choose: @escaping (String) -> Void) -> some View {
        ForEach(chat.models.menu(current: current), id: \.id) { m in
            row(herModelMenuTitle(m, models: chat.models), chosen: m.id == current) { choose(m.id) }
        }
    }

    private func row(_ title: String, chosen: Bool, choose: @escaping () -> Void) -> some View {
        Button(action: choose) {
            HStack(spacing: 12) {
                Text(title)
                Spacer()
                if chosen {
                    Image(systemName: "checkmark")
                        .foregroundStyle(Color.accentColor)
                        .fontWeight(.semibold)
                        .accessibilityHidden(true)
                }
            }
            .contentShape(Rectangle())
        }
        .tint(.primary)
        .accessibilityAddTraits(chosen ? .isSelected : [])
    }

    /// `m` nil: what the conversation that starts them runs on.
    private func chooseForSubAgents(_ m: String?, of bot: HerBot) {
        if m != bot.subAgent?.model { herSetSubAgents(chat, model, bot, m) }
        dismiss()
    }

    private func choose(_ m: String, from s: HerSession) {
        if m != s.model {
            // Her keeps the level when the new model offers it, else takes the one it starts with: said when it changes.
            let after = chat.models.thinking(for: m, current: s.thinking)
            if s.thinking != "default", after != s.thinking {
                model.show(String(localized: "\(chat.models.title(m)) has no “\(herThinkingName(s.thinking))” level; thinking is now “\(herThinkingName(after))”"))
            }
            Task { await chat.op(["type": "set_model", "model": .string(m)]) }
        }
        dismiss()
    }
}

/// Sets the model the assistant's sub-agents run on, and how hard they think; without a level her keeps the one they
/// have when the model offers it.
@MainActor private func herSetSubAgents(_ chat: HerChat, _ model: AppModel, _ bot: HerBot, _ m: String?, thinking: String? = nil) {
    var params: [String: JSON] = ["bot_id": .string(bot.id)]
    if let m { params["model"] = .string(m) }
    if let thinking { params["thinking"] = .string(thinking) }
    Task {
        do { _ = try await chat.callAlone("bots/set_sub_agent", .object(params)) } catch { model.show(error.localizedDescription) }
    }
}

/// The model the assistant's sub-agents run on, in all of its conversations.
private struct HerSubAgentSection: View {
    @Environment(AppModel.self) private var model
    let chat: HerChat
    let machine: HerMachine
    let bot: HerBot

    var body: some View {
        Section {
            if herAnswers(machine.her, "bots/set_sub_agent") == false {
                LabeledContent("Model") { Text("Needs Update") }
                    .accessibilityIdentifier("her-sub-agent-model")
            } else {
                let chosen = bot.subAgent
                NavigationLink(value: Route.herModelChoice(.subAgents)) {
                    LabeledContent("Model", value: chosen.map { c in
                        chat.models.menu(current: c.model).first { $0.id == c.model }.map { herModelMenuTitle($0, models: chat.models) } ?? chat.models.title(c.model)
                    } ?? String(localized: "Same as Main Conversation"))
                }
                .accessibilityIdentifier("her-sub-agent-model")
                if let chosen {
                    let levels = chat.models.thinkingLevels(chosen.model)
                    if !levels.isEmpty {
                        Picker("Thinking", selection: Binding(get: { chosen.thinking }, set: { l in
                            if l != chosen.thinking { herSetSubAgents(chat, model, bot, chosen.model, thinking: l) }
                        })) {
                            ForEach(["default"] + levels, id: \.self) { l in Text(herThinkingName(l)) }
                        }
                        .accessibilityIdentifier("her-sub-agent-thinking")
                    }
                }
            }
        } header: {
            Text("Sub-agents")
        } footer: {
            VStack(alignment: .leading, spacing: 6) {
                switch bot.subAgent.flatMap({ chat.models.trouble($0.model) }) {
                case .unavailable: Text("This model isn’t available right now. Sub-agents use the main conversation’s model for the time being.").foregroundStyle(.orange)
                case .noImages: Text("This model doesn’t support images, so sub-agents can’t view screenshots or document pages.")
                case nil: EmptyView()
                }
                Text("Applies to sub-agents started from now on. Coding agents and scheduled tasks are not affected.")
            }
        }
    }
}

private struct HerModelList: View {
    @Environment(AppModel.self) private var model
    @Environment(\.openURL) private var openURL
    let chat: HerChat
    let machine: HerMachine
    @State private var gpt: HerChatGPT?
    @State private var opencode: HerOpenCode?
    @State private var providers: HerProviders?
    @State private var models = HerModels.none
    @State private var failed: String?
    @State private var signingIn: Task<Void, Never>?
    @State private var ocPolling: Task<Void, Never>?
    @State private var forgetting = false
    @State private var forgettingOc = false
    @State private var enablingThinking: String?
    @State private var adding: HerKeySheet.Kind?
    @State private var drafts: [HerFallbackDraft] = []
    @State private var threshold = 3
    @State private var cooldownMinutes = 60
    @State private var editing = EditMode.inactive

    var body: some View {
        List {
            if let s = chat.live {
                Section {
                    let chosen = chat.models.menu(current: s.model).first { $0.id == s.model }
                        .map { herModelMenuTitle($0, models: chat.models) } ?? chat.models.title(s.model)
                    NavigationLink(value: Route.herModelChoice(.main)) {
                        LabeledContent("Model", value: chosen)
                    }
                    .accessibilityIdentifier("her-model")
                    let levels = chat.models.thinkingLevels(s.model)
                    if !levels.isEmpty {
                        Picker("Thinking", selection: Binding(get: { s.thinking }, set: { l in
                            guard l != s.thinking else { return }
                            if s.thinking == "off", l != "off" {
                                enablingThinking = l
                            } else {
                                Task { await chat.op(["type": "set_model", "model": .string(s.model), "thinking": .string(l)]) }
                            }
                        })) {
                            ForEach(["default"] + levels, id: \.self) { l in Text(herThinkingName(l)) }
                        }
                        .accessibilityIdentifier("her-thinking")
                    }
                } header: {
                    Text("Main Conversation")
                }
                fallbackSection(s)
                codeSection(s)
            }
            if let bot = chat.bot {
                HerSubAgentSection(chat: chat, machine: machine, bot: bot)
            }
            if herAnswers(machine.her, "chatgpt/status") == false {
                Section { Text(APIError.needsUpdateText).foregroundStyle(.secondary) }
            } else if let providers {
                Section {
                    chatGPTRow
                    if herAnswers(machine.her, "opencode/status") != false {
                        openCodeRow
                    }
                } header: {
                    Text("Use a Subscription")
                } footer: {
                    Text("Uses the account’s subscription; API keys are billed separately.")
                }
                if !providers.plans.isEmpty {
                    Section("Token Plan") {
                        ForEach(providers.addedPlans) { p in providerRow(p) }
                        if !providers.plansLeft.isEmpty {
                            Button { adding = .plan } label: {
                                HStack(spacing: 12) {
                                    Image(systemName: "plus").font(.body.weight(.medium)).frame(width: 34, height: 34).background(Palette.fill2, in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text("Connect a Token Plan")
                                        Text("Connect a model plan you already have").font(.footnote).foregroundStyle(.secondary)
                                    }
                                }
                            }
                            .tint(.primary)
                            .accessibilityIdentifier("her-plan-add")
                        }
                    }
                }
                Section("API and Custom Services") {
                    ForEach(providers.keyed) { p in providerRow(p) }
                    Button("Add an API Service") { adding = .key }
                        .disabled(providers.keyChoices.isEmpty)
                        .accessibilityIdentifier("her-provider-add")
                }
            } else if let failed {
                Section { Text(failed).foregroundStyle(.secondary) }
            } else {
                Section { HStack { Spacer(); ProgressView(); Spacer() } }
            }
        }
        .listSectionSpacing(.compact)
        .environment(\.editMode, $editing)
        .onAppear {
            syncDrafts()
            rememberHerBuild(machine)
        }
        .onChange(of: chat.settingsChanged) { _, _ in syncDrafts() }
        .task(id: "\(herReachable(machine)) \(chat.settingsChanged)") { await load() }
        .alert("Turn on thinking?", isPresented: Binding(get: { enablingThinking != nil }, set: { if !$0 { enablingThinking = nil } }), presenting: enablingThinking) { level in
            Button("Cancel", role: .cancel) {}
            Button("Turn On Anyway") {
                enablingThinking = nil
                if let s = chat.live {
                    Task { await chat.op(["type": "set_model", "model": .string(s.model), "thinking": .string(level)]) }
                }
            }
        } message: { _ in
            Text("For better results and faster responses, turning on thinking isn’t recommended.")
        }
        .sheet(item: $adding) { kind in
            HerKeySheet(chat: chat, machine: machine, kind: kind, choices: kind == .plan ? providers?.plansLeft ?? [] : providers?.keyChoices ?? []) {
                Task { await load() }
            }
            .environment(model)
        }
        .onDisappear { signingIn?.cancel(); ocPolling?.cancel() }
    }

    /// 主模型下面的降级列表。拖动顺序就是失败后的尝试顺序。同一服务商只提示，不拦截。
    @ViewBuilder private func fallbackSection(_ s: HerSession) -> some View {
        Section {
            if let active = s.activeModel {
                Text("Now answering with \(chat.models.title(active))")
                    .font(.footnote)
                    .foregroundStyle(.orange)
            }
            Stepper(value: Binding(get: { threshold }, set: { n in
                threshold = n
                sendFallbacks()
            }), in: 1...20) {
                Text("Failures before switching")
            }
            .accessibilityIdentifier("her-failover-threshold")
            Stepper(value: Binding(get: { cooldownMinutes }, set: { n in
                cooldownMinutes = n
                sendFallbacks()
            }), in: 1...10080) {
                Text("Cooldown (minutes)")
            }
            .accessibilityIdentifier("her-failover-cooldown")
            ForEach(drafts) { row in
                VStack(alignment: .leading, spacing: 4) {
                    HStack {
                        Text("Fallback \(fallbackIndex(row) + 1)")
                        Spacer()
                        Button("Remove", role: .destructive) {
                            drafts.removeAll { $0.id == row.id }
                            sendFallbacks()
                        }
                        .font(.footnote)
                        .accessibilityIdentifier("her-fallback-remove-\(fallbackIndex(row))")
                    }
                    Picker("Model", selection: Binding(get: { row.model }, set: { m in
                        guard let i = drafts.firstIndex(where: { $0.id == row.id }) else { return }
                        drafts[i].model = m
                        drafts[i].thinking = chat.models.thinking(for: m, current: drafts[i].thinking)
                        sendFallbacks()
                    })) {
                        ForEach(chat.models.menu(current: row.model), id: \.id) { m in
                            Text(chat.models.provider(m.provider).map { "\(m.name) · \($0.name)" } ?? m.name).tag(m.id)
                        }
                    }
                    .pickerStyle(.navigationLink)
                    let levels = chat.models.thinkingLevels(row.model)
                    if !levels.isEmpty {
                        Picker("Thinking", selection: Binding(get: { row.thinking }, set: { l in
                            guard let i = drafts.firstIndex(where: { $0.id == row.id }) else { return }
                            drafts[i].thinking = l
                            sendFallbacks()
                        })) {
                            ForEach(["default"] + levels, id: \.self) { l in Text(herThinkingName(l)) }
                        }
                    }
                    let others = [s.model] + drafts.filter { $0.id != row.id }.map(\.model)
                    if sharesProvider(row.model, others) {
                        Text("Same provider as another model. A different provider is more likely to help.")
                            .font(.footnote)
                            .foregroundStyle(.orange)
                    }
                }
            }
            .onMove { from, to in
                drafts.move(fromOffsets: from, toOffset: to)
                sendFallbacks()
            }
            Button("Add a fallback") { addFallback(primary: s.model) }
                .disabled(drafts.count >= 8 || nextFallback(primary: s.model) == nil)
                .accessibilityIdentifier("her-fallback-add")
        } header: {
            HStack {
                Text("Fallback models")
                Spacer()
                Button(editing.isEditing ? String(localized: "Done") : String(localized: "Reorder")) {
                    withAnimation { editing = editing.isEditing ? .inactive : .active }
                }
                .font(.footnote.weight(.semibold)).textCase(nil)
                .accessibilityIdentifier("her-fallback-reorder")
            }
        } footer: {
            Text("Tried in this order after the primary. A different provider is more likely to be up when the primary is not.")
        }
    }

    /// 代码编排。总闸默认关，模型要逐个勾，超时只展示。
    @ViewBuilder private func codeSection(_ s: HerSession) -> some View {
        let menu = chat.models.menu(current: s.model)
        let extra = s.codeModels.filter { id in !menu.contains { $0.id == id } }
        Section {
            Toggle("Let a script call tools", isOn: Binding(get: { s.codeEnabled }, set: { on in
                sendCode(s, enabled: on)
            }))
            .accessibilityIdentifier("her-code-enabled")
            Stepper(value: Binding(get: { s.codeMaxCalls }, set: { n in
                sendCode(s, maxCalls: min(1000, max(1, n)))
            }), in: 1...1000) {
                Text("Max tool calls")
            }
            .accessibilityIdentifier("her-code-max-calls")
            if s.codeMaxCalls > 100 {
                Text("More than 100 calls in one script is hard to review. The hard limit is 1000.")
                    .font(.footnote)
                    .foregroundStyle(.orange)
                    .accessibilityIdentifier("her-code-calls-warn")
            }
            ForEach(menu, id: \.id) { m in
                Toggle(m.name, isOn: Binding(get: { s.codeModels.contains(m.id) }, set: { _ in
                    sendCode(s, models: toggleCodeModel(s, m.id))
                }))
                .accessibilityIdentifier("her-code-model-\(m.id)")
            }
            ForEach(extra, id: \.self) { id in
                Toggle(chat.models.title(id), isOn: Binding(get: { s.codeModels.contains(id) }, set: { _ in
                    sendCode(s, models: toggleCodeModel(s, id))
                }))
                .accessibilityIdentifier("her-code-model-\(id)")
            }
            Text("Each run times out at \(s.codeTimeoutSecs)s by default, and at most \(s.codeTimeoutMaxSecs)s, the same as bash.")
                .font(.footnote)
                .foregroundStyle(.secondary)
        } header: {
            Text("Code mode")
        } footer: {
            Text("A script can call tools. The chat shows one run_code row; each call inside it is on the log tab. Nothing is checked until you choose a model.")
        }
    }

    private func toggleCodeModel(_ s: HerSession, _ id: String) -> [String] {
        s.codeModels.contains(id) ? s.codeModels.filter { $0 != id } : s.codeModels + [id]
    }

    private func sendCode(_ s: HerSession, enabled: Bool? = nil, maxCalls: Int? = nil, models: [String]? = nil) {
        let on = enabled ?? s.codeEnabled
        let calls = min(1000, max(1, maxCalls ?? s.codeMaxCalls))
        let ids = models ?? s.codeModels
        Task {
            await chat.op([
                "type": "set_code_mode",
                "enabled": .bool(on),
                "max_calls": .number(Double(calls)),
                "models": .array(ids.map { .string($0) }),
            ])
        }
    }

    private func fallbackIndex(_ row: HerFallbackDraft) -> Int {
        drafts.firstIndex(where: { $0.id == row.id }) ?? 0
    }

    private func syncDrafts() {
        guard let s = chat.live else { return }
        let pairs = s.fallbacks.map { ($0.model, $0.thinking) }
        let old = drafts.map { ($0.model, $0.thinking) }
        if old.count != pairs.count || zip(old, pairs).contains(where: { $0 != $1 }) {
            drafts = s.fallbacks.map { HerFallbackDraft(model: $0.model, thinking: $0.thinking) }
        }
        threshold = min(20, max(1, s.failoverThreshold))
        cooldownMinutes = min(10080, max(1, s.failoverCooldownSecs / 60))
    }

    private func addFallback(primary: String) {
        guard drafts.count < 8, let id = nextFallback(primary: primary) else { return }
        drafts.append(HerFallbackDraft(model: id, thinking: "default"))
        sendFallbacks()
    }

    private func sharesProvider(_ model: String, _ others: [String]) -> Bool {
        let provider = model.split(separator: "/", maxSplits: 1).first.map(String.init) ?? model
        guard !provider.isEmpty, !model.trimmingCharacters(in: .whitespaces).isEmpty else { return false }
        return others.contains { other in
            let theirs = other.split(separator: "/", maxSplits: 1).first.map(String.init) ?? other
            return !other.isEmpty && theirs == provider
        }
    }

    private func nextFallback(primary: String) -> String? {
        let used = Set([primary] + drafts.map(\.model))
        let provider = primary.split(separator: "/", maxSplits: 1).first.map(String.init) ?? primary
        let menu = chat.models.menu(current: nil)
        let free = menu.filter { !used.contains($0.id) }
        return (free.first { $0.provider != provider } ?? free.first)?.id ?? menu.first { $0.id == primary }?.id
    }

    private func sendFallbacks() {
        rememberHerBuild(machine)
        let models: JSON = .array(drafts.map { .object(["model": .string($0.model), "thinking": .string($0.thinking)]) })
        let secs = min(10080, max(1, cooldownMinutes)) * 60
        Task {
            await chat.op([
                "type": "set_fallbacks",
                "models": models,
                "threshold": .number(Double(min(20, max(1, threshold)))),
                "cooldown_secs": .number(Double(secs)),
            ])
        }
    }

    @ViewBuilder private var openCodeRow: some View {
        let count = opencode?.provider.map { p in (models.models.filter { $0.provider == p }.count, models.models.filter { $0.provider == p && $0.shown }.count) }
        HStack(spacing: 12) {
            HerProviderTile(id: "opencode-go", name: "OpenCode Go")
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: "OpenCode Go")
                Group {
                    if opencode?.pending == true {
                        if let code = opencode?.userCode {
                            Text("Confirm code \(code) in the browser…")
                        } else {
                            Text("Waiting for the sign-in in the browser…")
                        }
                    } else if opencode?.ready == true, let count {
                        Text("Connected · \(count.1) of \(count.0) models shown")
                    } else if opencode?.expired == true {
                        Text("The sign-in expired; sign in again").foregroundStyle(.orange)
                    } else {
                        Text("Sign in with an OpenCode account (Go)")
                    }
                }
                .font(.footnote).foregroundStyle(.secondary)
            }
            Spacer(minLength: 8)
            if opencode?.pending == true {
                Button("Cancel") { cancelOpenCode() }.buttonStyle(.bordered).controlSize(.small)
            } else if opencode?.ready == true {
                Button("Disconnect") { forgettingOc = true }.buttonStyle(.bordered).controlSize(.small)
                    .accessibilityIdentifier("her-opencode-disconnect")
                    .confirmationDialog("Disconnect OpenCode Go?", isPresented: $forgettingOc, titleVisibility: .visible) {
                        Button("Disconnect", role: .destructive) { disconnectOpenCode() }
                    } message: {
                        Text("Her stops using the OpenCode Go subscription on \(machine.machineName), and its sign-in is deleted there.")
                    }
            } else {
                Button("Sign In") { signInOpenCode() }.buttonStyle(.borderedProminent).controlSize(.small)
                    .disabled(!herReachable(machine))
                    .accessibilityIdentifier("her-opencode-sign-in")
            }
        }
    }

    @ViewBuilder private var chatGPTRow: some View {
        let count = gpt?.provider.map { p in (models.models.filter { $0.provider == p }.count, models.models.filter { $0.provider == p && $0.shown }.count) }
        HStack(spacing: 12) {
            HerProviderTile(id: "openai", name: "ChatGPT")
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: "ChatGPT")
                Group {
                    if signingIn != nil || gpt?.pending == true {
                        Text("Waiting for the sign-in in the browser…")
                    } else if gpt?.ready == true, let count {
                        Text("Connected · \(count.1) of \(count.0) models shown")
                    } else if gpt?.expired == true {
                        Text("The sign-in expired; sign in again").foregroundStyle(.orange)
                    } else {
                        Text("Sign in with a ChatGPT account")
                    }
                }
                .font(.footnote).foregroundStyle(.secondary)
            }
            Spacer(minLength: 8)
            if signingIn != nil {
                Button("Cancel") { signingIn?.cancel() }.buttonStyle(.bordered).controlSize(.small)
            } else if gpt?.ready == true {
                Button("Forget Account") { forgetting = true }.buttonStyle(.bordered).controlSize(.small)
                    .accessibilityIdentifier("her-chatgpt-forget")
                    .confirmationDialog("Forget the ChatGPT account?", isPresented: $forgetting, titleVisibility: .visible) {
                        Button("Forget Account", role: .destructive) { forget() }
                    } message: {
                        Text("Her stops using the subscription on \(machine.machineName), and its sign-in is deleted there.")
                    }
            } else {
                Button("Sign In") { signIn() }.buttonStyle(.borderedProminent).controlSize(.small)
                    .disabled(!herReachable(machine))
                    .accessibilityIdentifier("her-chatgpt-sign-in")
            }
        }
    }

    private func providerRow(_ p: HerProviderRow) -> some View {
        NavigationLink(value: Route.herProvider(p.id)) {
            HStack(spacing: 12) {
                HerProviderTile(id: p.id, name: herProviderTitle(p))
                VStack(alignment: .leading, spacing: 2) {
                    Text(herProviderTitle(p))
                    Text(herProviderLine(p, models: models)).font(.footnote).foregroundStyle(.secondary).lineLimit(2)
                    if let e = p.listingError { Text("The last refresh failed: \(e)").font(.footnote).foregroundStyle(.orange).lineLimit(2) }
                }
            }
        }
        .accessibilityIdentifier("her-provider-\(p.id)")
    }

    private func load() async {
        guard herReachable(machine) else { return }
        do {
            let (p, m) = try await chat.abilities.providers()
            providers = p
            models = m
            gpt = herAnswers(machine.her, "chatgpt/status") == false ? nil : try? await chat.abilities.chatGPT()
            opencode = herAnswers(machine.her, "opencode/status") == false ? nil : try? await chat.abilities.openCode()
            failed = nil
        } catch {
            failed = error.localizedDescription
        }
    }

    private func signIn() {
        signingIn = Task {
            let end = await chat.signInChatGPTAlone()
            signingIn = nil
            switch end {
            case .connected: model.show(String(localized: "Signed in to ChatGPT"))
            case .cancelled: break
            case .failed(let why): model.show(why.isEmpty ? String(localized: "Couldn’t sign in to ChatGPT") : why)
            }
            await load()
        }
    }

    private func signInOpenCode() {
        ocPolling?.cancel()
        ocPolling = Task {
            do {
                let started = try await chat.abilities.openCodeLogin()
                opencode = started
                if let url = started.authorizeUrl { openURL(url) }
                while !Task.isCancelled {
                    try await Task.sleep(for: .seconds(2))
                    let next = try await chat.abilities.openCode()
                    opencode = next
                    if !next.pending {
                        if next.ready {
                            model.show(String(localized: "Signed in to OpenCode Go"))
                        } else if next.state == "failed", let msg = next.message {
                            model.show(msg)
                        }
                        break
                    }
                }
            } catch is CancellationError {
            } catch {
                model.show(error.localizedDescription)
            }
            ocPolling = nil
            await load()
        }
    }

    private func cancelOpenCode() {
        ocPolling?.cancel()
        ocPolling = nil
        guard let id = opencode?.loginId else { return }
        Task {
            opencode = try? await chat.abilities.openCodeCancel(id)
            await load()
        }
    }

    private func disconnectOpenCode() {
        Task {
            do { opencode = try await chat.abilities.openCodeLogout() } catch { model.show(error.localizedDescription) }
            await load()
        }
    }

    private func forget() {
        Task {
            do { gpt = try await chat.abilities.forgetChatGPT() } catch { model.show(error.localizedDescription) }
            await load()
        }
    }
}

/// What a provider's row says: where its key comes from, how many of its models the menu shows, when its list was read.
func herProviderLine(_ p: HerProviderRow, models: HerModels) -> String {
    let source: String? = if let host = p.customHost { host } else { switch p.credential {
    case "stored": String(localized: "Credential store")
    case "env": p.credentialSource.map { String(localized: "Environment variable \($0)") }
    case "config": "models.toml"
    case "command": String(localized: "From a command")
    default: nil
    } }
    let all = models.models.filter { $0.provider == p.id }
    let shown = String(localized: "\(p.shown ?? all.filter(\.shown).count) of \(p.models ?? all.count) models shown")
    let updated: String? = p.refreshing ? String(localized: "Refreshing…")
        : p.fetchedAt.map { String(localized: "Updated \($0.formatted(.relative(presentation: .named)))") }
    return [source, shown, updated].compactMap { $0 }.joined(separator: " · ")
}

// MARK: - A provider

/// A provider's models, each in the model menu or not; refreshing its list, replacing its key and removing it.
struct HerProviderPage: View {
    let id: String

    var body: some View {
        HerEnvironmentPage { chat, machine in HerProviderList(chat: chat, machine: machine, id: id) }
            .navigationBarTitleDisplayMode(.inline)
    }
}

private struct HerProviderList: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let chat: HerChat
    let machine: HerMachine
    let id: String
    @State private var provider: HerProviderRow?
    @State private var models = HerModels.none
    @State private var query = ""
    @State private var removing = false
    @State private var replacing = false
    @State private var refreshing = false
    /// Switches turned here, shown at once until the list says so too.
    @State private var showing: [String: Bool] = [:]

    var body: some View {
        let mine = models.models.filter { $0.provider == id }
        let found = query.isEmpty ? mine : mine.filter { $0.name.localizedCaseInsensitiveContains(query) || $0.id.localizedCaseInsensitiveContains(query) }
        List {
            if let p = provider {
                Section {
                    LabeledContent("Models", value: herProviderLine(p, models: models))
                    if let e = p.listingError { Text("The last refresh failed: \(e)").foregroundStyle(.orange) }
                } footer: {
                    if p.credential == "env" {
                        Text("Set in her environment on \(machine.machineName); to remove it, delete \(p.credentialSource ?? "")")
                    } else if p.credential == "config" {
                        Text("Set in ~/.her/models.toml on \(machine.machineName); to remove it, edit that file")
                    }
                }
                Section {
                    ForEach(found, id: \.id) { m in
                        Toggle(isOn: Binding(get: { showing[m.id] ?? m.shown }, set: { on in show(m, on) })) {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(m.name)
                                if m.name != herModelName(m.id) { Text(herModelName(m.id)).font(.footnote.monospaced()).foregroundStyle(.secondary) }
                            }
                        }
                        .accessibilityIdentifier("her-model-shown-\(m.id)")
                    }
                    if found.isEmpty { Text("No models match").foregroundStyle(.secondary) }
                } footer: {
                    Text("Those turned on show in the model menu.")
                }
                Section {
                    if !p.plan || p.dynamicModels {
                        Button(refreshing || p.refreshing ? String(localized: "Refreshing…") : String(localized: "Refresh the List")) { refresh() }
                            .disabled(refreshing || p.refreshing)
                    }
                    if p.removable {
                        if p.credential == "stored" {
                            Button(p.plan ? String(localized: "Replace Key…") : String(localized: "Replace Key…")) { replacing = true }
                        }
                        Button("Remove", role: .destructive) { removing = true }
                            .accessibilityIdentifier("her-provider-remove")
                            .confirmationDialog("Remove \(provider.map(herProviderTitle) ?? "")?", isPresented: $removing, titleVisibility: .visible) {
                                Button("Remove", role: .destructive) { remove() }
                            } message: {
                                Text(provider?.plan == true ? "The key saved in this environment is removed; your plan with the provider is not cancelled."
                                    : provider?.customHost != nil ? "Its models leave the menu, and its saved key goes too."
                                    : "Its key is deleted from the credential store on \(machine.machineName), and its models leave the menu.")
                            }
                    }
                }
            } else {
                Section { HStack { Spacer(); ProgressView(); Spacer() } }
            }
        }
        .listSectionSpacing(.compact)
        .searchable(text: $query, prompt: Text("Search Models"))
        .navigationTitle(provider.map(herProviderTitle) ?? "")
        .task(id: "\(herReachable(machine)) \(chat.settingsChanged)") { await load() }
        .sheet(isPresented: $replacing) {
            if let p = provider {
                HerKeySheet(chat: chat, machine: machine, kind: p.plan ? .plan : .key, choices: [p], replacing: true) { Task { await load() } }
                    .environment(model)
            }
        }
    }

    private func load() async {
        guard herReachable(machine), let (p, m) = try? await chat.abilities.providers() else { return }
        provider = p.all.first { $0.id == id }
        models = m
        showing = showing.filter { k, v in m.models.first { $0.id == k }?.shown != v }
    }

    private func show(_ m: HerModel, _ on: Bool) {
        showing[m.id] = on
        Task {
            do { try await chat.abilities.showModel(m.id, shown: on) } catch {
                showing[m.id] = nil
                model.show(error.localizedDescription)
            }
            await load()
        }
    }

    private func refresh() {
        refreshing = true
        Task {
            do { try await chat.abilities.refreshModels(id) } catch { model.show(error.localizedDescription) }
            refreshing = false
            await load()
        }
    }

    private func remove() {
        Task {
            do {
                if provider?.customHost != nil { try await chat.abilities.removeProvider(id) } else { try await chat.abilities.removeKey(id) }
                model.show(String(localized: "Removed \(provider.map(herProviderTitle) ?? id)"))
                dismiss()
            } catch { model.show(error.localizedDescription) }
        }
    }
}

// MARK: - A key

/// Connecting a provider with its key, or a Token Plan with its own: choose one, paste its key. her asks the provider
/// first, and a key it refuses is not saved. The key goes to her's credential store on the machine; nothing here keeps it.
struct HerKeySheet: View {
    enum Kind: Identifiable { case key, plan
        var id: Self { self }
    }

    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    let chat: HerChat
    let machine: HerMachine
    let kind: Kind
    let choices: [HerProviderRow]
    var replacing = false
    let done: () -> Void
    @State private var chosen: HerProviderRow?
    @State private var key = ""
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Group {
                if let p = chosen ?? (choices.count == 1 ? choices[0] : nil) {
                    entry(p)
                } else {
                    List {
                        Section {
                            ForEach(choices) { p in
                                Button { chosen = p } label: {
                                    HStack(spacing: 12) {
                                        HerProviderTile(id: p.id, name: herProviderTitle(p))
                                        VStack(alignment: .leading, spacing: 2) {
                                            Text(herProviderTitle(p)).foregroundStyle(.primary)
                                            Text(herPlanTitle(p.id)?.note ?? "API Key").font(.footnote).foregroundStyle(.secondary)
                                        }
                                        Spacer()
                                        Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(.tertiary)
                                    }
                                }
                                .tint(.primary)
                                .accessibilityIdentifier("her-key-choice-\(p.id)")
                            }
                        } footer: {
                            if kind == .plan { Text("Choose the service you subscribe to; its API key comes next.") }
                        }
                    }
                }
            }
            .navigationTitle(replacing ? String(localized: "Replace Key") : kind == .plan ? String(localized: "Connect a Token Plan") : String(localized: "Add an API Service"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                if chosen != nil, choices.count > 1 {
                    ToolbarItem(placement: .navigation) { Button("Back") { chosen = nil; key = ""; error = nil } }
                }
            }
        }
    }

    private func entry(_ p: HerProviderRow) -> some View {
        Form {
            Section {
                HStack(spacing: 12) {
                    HerProviderTile(id: p.id, name: herProviderTitle(p), size: 40)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(herProviderTitle(p)).font(.headline)
                        Text(herPlanTitle(p.id)?.note ?? String(localized: "Paste this provider’s API key")).font(.footnote).foregroundStyle(.secondary)
                    }
                }
            }
            Section {
                SecureField(p.plan ? String(localized: "Paste this plan’s API key") : "API Key", text: $key)
                    .textContentType(.oneTimeCode).autocorrectionDisabled().textInputAutocapitalization(.never)
                    .submitLabel(.done).onSubmit { save(p) }
                    .accessibilityIdentifier("her-key")
                if let page = p.keyPage ?? herKeyPage(p.id) {
                    Button(p.plan ? String(localized: "Get a Key") : String(localized: "Get a key from \(herProviderTitle(p))")) { openURL(page) }
                }
            } footer: {
                VStack(alignment: .leading, spacing: 6) {
                    if let error { Text(error).foregroundStyle(.red) }
                    if p.credential == "env", let env = p.credentialSource {
                        Text("A key was read from the environment variable \(env); one saved here is used only when it is not set.")
                    }
                    Text("Kept on \(machine.machineName), where only Her reads it.")
                }
            }
            Section {
                Button { save(p) } label: {
                    HStack { Spacer(); if busy { ProgressView() } else { Text("Save") }; Spacer() }
                }
                .disabled(busy || key.trimmingCharacters(in: .whitespaces).isEmpty)
                .accessibilityIdentifier("her-key-save")
            }
        }
    }

    private func save(_ p: HerProviderRow) {
        let k = key.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !k.isEmpty, !busy else { return }
        busy = true
        error = nil
        Task {
            do {
                let verified = try await chat.abilities.setKey(p.id, key: k)
                if !verified {
                    model.show(p.plan ? String(localized: "Saved. A plan’s key is checked on its first reply.")
                        : String(localized: "Saved, though the provider couldn’t confirm this key yet"))
                } else {
                    model.show(replacing ? String(localized: "Key replaced") : String(localized: "Connected \(herProviderTitle(p))"))
                }
                done()
                dismiss()
            } catch {
                self.error = error.localizedDescription
            }
            busy = false
        }
    }
}

// MARK: - Environment

/// Where Her runs: her environments, with the one shown checked; another machine to run her on; the storage of her
/// data there and its console; and turning her off there, her data kept or erased (docs/her-server.md §5.6).
struct HerEnvironmentSettings: View {
    var body: some View {
        HerEnvironmentPage { chat, machine in HerEnvironmentList(chat: chat, machine: machine) }
            .navigationTitle("Environment")
            .navigationBarTitleDisplayMode(.inline)
    }
}

/// An environment in a list of them, here and from the name tag: its name, whether it is online and what is unread
/// there, checked while it shows; a tap goes there.
struct HerEnvironmentRow: View {
    @Environment(AppModel.self) private var model: AppModel?
    let environment: HerMachine
    let current: Bool
    let choose: () -> Void

    var body: some View {
        let st = model?.environmentState(environment) ?? environmentConnectionState(environment)
        Button(action: choose) {
            HStack(spacing: 12) {
                EnvironmentBadge(
                    machine: environment,
                    explicitState: st,
                    size: .md,
                    tiled: true
                )
                Text(environment.machineName)
                    .foregroundStyle(st.isLit ? .primary : .secondary)
                    .lineLimit(1)
                Spacer()
                if environment.her.unread > 0 {
                    Text(verbatim: "\(environment.her.unread)")
                        .font(.caption2.weight(.semibold))
                        .monospacedDigit()
                        .foregroundStyle(.white)
                        .padding(.horizontal, 6)
                        .frame(minWidth: 18, minHeight: 18)
                        .background(Color.accentColor, in: Capsule())
                }
                if current { Image(systemName: "checkmark").foregroundStyle(Color.accentColor).fontWeight(.semibold) }
            }
            .contentShape(.rect)
        }
        .tint(.primary)
        .accessibilityLabel(Text(verbatim: "\(environment.machineName), \(herEnvironmentDetail(environment))"))
        .accessibilityAddTraits(current ? .isSelected : [])
        .accessibilityIdentifier("her-env-\(environment.machineName)")
    }
}

/// Whether an environment is online, and what is unread there.
func herEnvironmentDetail(_ e: HerMachine) -> String {
    let reach = herReachable(e) ? String(localized: "Online") : String(localized: "Offline")
    return e.her.unread > 0 ? String(localized: "\(reach) · \(e.her.unread) unread") : reach
}

private struct HerEnvironmentList: View {
    @Environment(AppModel.self) private var model
    let chat: HerChat
    let machine: HerMachine
    @State private var adding = false
    @State private var turningOff = false
    @State private var total: Int64?

    var body: some View {
        let envs = herEnvironments(model.machines)
        List {
            Section("Runs On") {
                ForEach(envs, id: \.machineID) { e in
                    HerEnvironmentRow(environment: e, current: e.machineID == machine.machineID) { model.her.machine = e.machineID }
                }
                Button("Turn On Her on Another Machine…") { adding = true }
                    .accessibilityIdentifier("her-env-add")
            }
            Section {
                NavigationLink(value: Route.herStorage) {
                    LabeledContent("Storage") { if let total { Text(herBytes(total)) } }
                }
                .disabled(herAnswers(machine.her, "storage/usage") == false)
                .accessibilityIdentifier("her-storage")
                NavigationLink(value: Route.herConsole) {
                    Text("Manage Configuration")
                }
                .disabled(!herReachable(machine))
                .accessibilityIdentifier("her-console")
            } footer: {
                Text("The console is the web page that manages \(machine.machineName): models, connectors, skills, web search, the browser and storage.")
            }
            Section {
                Button("Turn Off Her on \(machine.machineName)…", role: .destructive) { turningOff = true }
                    .disabled(!herReachable(machine))
                    .accessibilityIdentifier("her-turn-off")
            }
        }
        .listSectionSpacing(.compact)
        .task(id: herReachable(machine)) {
            if herReachable(machine), herAnswers(machine.her, "storage/usage") != false { total = (try? await chat.abilities.storage())?.total }
        }
        // Her data stays unless the owner chooses to erase it too (docs/her-server.md §5.6).
        .alert("Turn off Her on “\(machine.machineName)”?", isPresented: $turningOff) {
            Button("Cancel", role: .cancel) {}
            Button("Turn Off, Keep Her Data") { turnOff(erase: false) }
            Button("Turn Off and Erase Her Data", role: .destructive) { turnOff(erase: true) }
        } message: {
            Text("Her stops there and can no longer use your computers. Kept, her data stays, and she carries on when you turn her on again. Erasing deletes her assistants, conversations, memory, routines, files, connectors and model logins on \(machine.machineName), and can’t be undone.")
        }
        .sheet(isPresented: $adding) { HerAddSheet().environment(model) }
    }

    /// Turns Her off on her machine (SetHer), erasing her data there if chosen. The dialog said which, so Face ID
    /// asks at once; the pages go, the environment with them.
    private func turnOff(erase: Bool) {
        guard let api = model.api else { return }
        model.signer.expect(.types([SigningPreview.adminCommand]))
        var r = Hermesh_Local_V1_SetHerRequest()
        r.machineID = machine.machineID
        r.enabled = false
        r.erase = erase
        Task {
            do {
                let _: Hermesh_Local_V1_SetHerResponse = try await api.call("SetHer", r, timeout: signingTimeout)
                model.show(erase ? String(localized: "Her is off on \(machine.machineName), and her data is erased") : String(localized: "Her is off on \(machine.machineName)"))
                // From the path, not dismiss(): the page may be empty by now, its environment gone.
                model.path.removeAll { [.herSettings, .herEnvironment, .herStorage, .herConsole].contains($0) }
            } catch { model.report(error) }
        }
    }
}

// MARK: - Storage

/// Where Her's data is on her machine, that it is the only copy, and how much of each kind there is. Only to read.
struct HerStoragePage: View {
    var body: some View {
        HerEnvironmentPage { chat, machine in HerStorageList(chat: chat, machine: machine) }
            .navigationTitle("Storage")
            .navigationBarTitleDisplayMode(.inline)
    }
}

/// A kind of her data: its name, what it holds, its colour in the bar.
private func herStorageKind(_ kind: String) -> (name: String, about: String, color: Color) {
    switch kind {
    case "conversations": (String(localized: "Conversations"), String(localized: "Every conversation, with its tools’ full output"), Color(red: 0.35, green: 0.41, blue: 0.81))
    case "sent": (String(localized: "Files Sent to You"), String(localized: "A copy of each file an assistant sent you, as it was when sent; the same content is kept once"), Color(red: 0.15, green: 0.58, blue: 0.55))
    case "files": (String(localized: "Files"), String(localized: "What assistants and conversations made"), Color(red: 0.77, green: 0.53, blue: 0.12))
    case "browser": (String(localized: "Browser"), String(localized: "The built-in browser’s sign-ins and downloads"), Color(red: 0.56, green: 0.36, blue: 0.84))
    case "cache": (String(localized: "Cache"), String(localized: "Model lists, connectors’ tools, icons and logs; fetched again when gone"), Color(red: 0.54, green: 0.55, blue: 0.6))
    case "trash": (String(localized: "Deleted Conversations"), String(localized: "Moved aside when deleted, and not removed on their own"), Color(red: 0.9, green: 0.28, blue: 0.3))
    case "memory": (String(localized: "Memory"), String(localized: "What each assistant remembers about you and your work"), Color(red: 0.91, green: 0.31, blue: 0.55))
    default: (String(localized: "Settings and Other"), String(localized: "Settings, skills, routines and the rest"), Color(red: 0.23, green: 0.59, blue: 0.32))
    }
}

private struct HerStorageList: View {
    @Environment(AppModel.self) private var model
    let chat: HerChat
    let machine: HerMachine
    @State private var storage: HerStorage?
    @State private var failed: String?

    var body: some View {
        List {
            if let s = storage {
                Section {
                    GeometryReader { g in
                        HStack(spacing: 2) {
                            ForEach(s.bySize.filter { $0.bytes > 0 }) { p in
                                herStorageKind(p.kind).color
                                    .frame(width: max(3, (g.size.width - CGFloat(s.parts.count) * 2) * CGFloat(p.bytes) / CGFloat(max(s.total, 1))))
                            }
                        }
                        .clipShape(Capsule())
                    }
                    .frame(height: 10)
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets(top: 8, leading: 4, bottom: 4, trailing: 4))
                    .accessibilityHidden(true)
                }
                Section {
                    ForEach(s.bySize) { p in
                        let k = herStorageKind(p.kind)
                        HStack(spacing: 12) {
                            RoundedRectangle(cornerRadius: 3).fill(k.color).frame(width: 10, height: 10)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(k.name)
                                Text(k.about).font(.footnote).foregroundStyle(.secondary)
                            }
                            Spacer(minLength: 8)
                            Text(herBytes(p.bytes)).foregroundStyle(.secondary).monospacedDigit()
                        }
                        .accessibilityElement(children: .combine)
                    }
                } header: {
                    Text("What It Holds · \(herBytes(s.total)) in All")
                } footer: {
                    Text("Counted each time this page opens.")
                }
                Section {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(s.home).font(.body.monospaced()).textSelection(.enabled)
                            Text(s.custom ? "Chosen with HER_HOME" : "The default location").font(.footnote).foregroundStyle(.secondary)
                        }
                        Spacer(minLength: 8)
                        Button("Copy Path") {
                            UIPasteboard.general.string = s.home
                            model.show(String(localized: "Path copied"))
                        }
                        .buttonStyle(.bordered).controlSize(.small)
                    }
                } header: {
                    Text("Location")
                } footer: {
                    Text("This folder is the only copy of Her’s assistants, conversations, memory and the files they make. The relay and your other devices don’t keep it, so include it in this computer’s backups. Erasing Her’s data deletes it.")
                }
            } else if let failed {
                Section { Text(failed).foregroundStyle(.secondary) }
            } else {
                Section { HStack { Spacer(); ProgressView(); Spacer() } }
            }
        }
        .listSectionSpacing(.compact)
        .task(id: herReachable(machine)) {
            guard herReachable(machine) else { return }
            do { storage = try await chat.abilities.storage() } catch { failed = error.localizedDescription }
        }
        .accessibilityIdentifier("her-storage-page")
    }
}

// MARK: - Console

/// The environment's console (docs/her-server.md §10): the web page that manages it, served by this iPhone on a
/// loopback address under a token and reaching the machine through the tunnel, as the Mac's console window does. It
/// opens once the owner is known to hold the phone. The page stays on the console: a sign-in's page and other https
/// links open in the browser.
struct HerConsolePage: View {
    var body: some View {
        HerEnvironmentPage { chat, machine in HerConsoleView(chat: chat, machine: machine) }
            .navigationBarTitleDisplayMode(.inline)
    }
}

private struct HerConsoleView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let chat: HerChat
    let machine: HerMachine
    @State private var url: URL?
    @State private var failed: String?

    var body: some View {
        Group {
            if let url {
                HerConsoleWeb(url: url).ignoresSafeArea(edges: .bottom)
            } else if let failed {
                ContentUnavailableView("Can’t Open the Console", systemImage: "exclamationmark.triangle", description: Text(failed))
            } else {
                ProgressView()
            }
        }
        .navigationTitle(machine.machineName)
        .task {
            guard url == nil else { return }
            guard await Authentication.confirm(String(localized: "Manage \(machine.machineName)")) != nil else { return dismiss() }
            do { url = try await chat.consoleURL() } catch { failed = error.localizedDescription }
        }
        .accessibilityIdentifier("her-console-page")
    }
}

/// The console in a web view: it stays on its own origin, and https links open in the in-app browser.
private struct HerConsoleWeb: UIViewRepresentable {
    let url: URL

    func makeCoordinator() -> Coordinator { Coordinator(origin: url) }

    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        let web = WKWebView(frame: .zero, configuration: config)
        web.navigationDelegate = context.coordinator
        web.uiDelegate = context.coordinator
        web.allowsBackForwardNavigationGestures = false
        web.isInspectable = true
        web.accessibilityIdentifier = "her-console-web"
        web.load(URLRequest(url: url))
        return web
    }

    func updateUIView(_ web: WKWebView, context: Context) {}

    final class Coordinator: NSObject, WKNavigationDelegate, WKUIDelegate {
        let origin: URL

        init(origin: URL) { self.origin = origin }

        private func inConsole(_ u: URL) -> Bool { u.scheme == origin.scheme && u.host == origin.host && u.port == origin.port }

        func webView(_ web: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            guard let u = action.request.url else { return .cancel }
            if inConsole(u) || u.scheme == "about" { return .allow }
            if u.scheme == "https" { await UIApplication.shared.open(u) }
            return .cancel
        }

        /// window.open: a sign-in's page, or a link the console opens apart.
        func webView(_ web: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
            // The sign-in sheet shares Safari's sign-ins, and the core on this iPhone catches its redirect.
            if let u = action.request.url, u.scheme == "https" { Task { @MainActor in HerBrowser.shared.open(u, closed: {}) } }
            return nil
        }
    }
}
