import HermeshHer
import HermeshKit
import SwiftUI

// 触发任务：与定时任务并列的独立页面。列表、新建/编辑、一条任务和一次检查。
// 定时任务页保持原样。

/// 当前 Her 环境，给触发任务页用。
private struct TriggersPlace<Content: View>: View {
    @Environment(AppModel.self) private var model
    @ViewBuilder let content: (HerChat, HerMachine, HerBot) -> Content

    var body: some View {
        if let m = herPick(herEnvironments(model.machines), remembered: model.her.machine) {
            let chat = model.her.chat(m.machineID, model: model)
            Group {
                if herAnswers(m.her, "bots/triggers") == false {
                    NeedsUpdateView(machineName: m.machineName)
                } else if let bot = chat.bot {
                    content(chat, m, bot)
                } else {
                    PageLoader(text: "Reading the conversation…", bare: true)
                }
            }
            .herConnections(chat, machine: m)
        } else {
            ContentUnavailableView {
                Label("Her isn’t on", systemImage: "bolt")
            } description: {
                Text("Her’s triggers show here once she runs on one of your machines.")
            }
        }
    }
}

/// 列表：在跑的，然后是暂停的。
struct TriggersPage: View {
    var body: some View {
        TriggersPlace { chat, machine, bot in
            TriggersList(chat: chat, machine: machine, bot: bot)
        }
        .navigationTitle("Triggers")
        .navigationBarTitleDisplayMode(.inline)
    }
}

private struct TriggersList: View {
    @Environment(AppModel.self) private var model
    let chat: HerChat
    let machine: HerMachine
    let bot: HerBot
    @State private var triggers: [HerTrigger]?
    @State private var error: String?

    var body: some View {
        let rows = triggers ?? []
        let active = rows.filter { $0.state == "active" }
        let paused = rows.filter { $0.state == "paused" }
        List {
            if !rows.isEmpty {
                Section {
                    ForEach(active) { TriggerRow(chat: chat, bot: bot, trigger: $0, onChanged: { Task { await load() } }) }
                }
                if !paused.isEmpty {
                    Section("Paused") {
                        ForEach(paused) { TriggerRow(chat: chat, bot: bot, trigger: $0, onChanged: { Task { await load() } }) }
                    }
                }
                Section {} footer: {
                    Text("Triggers run their check script on \(machine.machineName) at this interval. They don’t run while it is off or asleep.")
                }
            }
        }
        .listSectionSpacing(.compact)
        .overlay {
            if let error {
                ContentUnavailableView("Triggers Aren’t Available", systemImage: "exclamationmark.triangle", description: Text(error))
            } else if triggers?.isEmpty == true {
                ContentUnavailableView {
                    Label("No Triggers Yet", systemImage: "bolt")
                } description: {
                    Text("Add a check script, and Her wakes when the condition holds.")
                } actions: {
                    Button("New Trigger") { model.path.append(.triggerNew) }
                        .buttonStyle(.glass)
                        .accessibilityIdentifier("triggers-new-empty")
                }
            }
        }
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button("New Trigger", systemImage: "plus") { model.path.append(.triggerNew) }
                    .accessibilityIdentifier("triggers-new")
            }
        }
        .task(id: chat.envUp) { await load() }
        .refreshable { await load() }
        .accessibilityIdentifier("triggers")
    }

    private func load() async {
        guard chat.envUp else { return }
        do {
            let r = try await chat.call("bots/triggers", ["bot_id": .string(bot.id)])
            triggers = (r["triggers"].array ?? []).compactMap(HerTrigger.init)
            error = r["error"].string
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// 一行：名字、间隔和方式，开关暂停。
private struct TriggerRow: View {
    @Environment(AppModel.self) private var model
    let chat: HerChat
    let bot: HerBot
    let trigger: HerTrigger
    let onChanged: () -> Void

    var body: some View {
        HStack(spacing: 12) {
            Button {
                model.path.append(.trigger(trigger.id))
            } label: {
                VStack(alignment: .leading, spacing: 2) {
                    Text(trigger.name).foregroundStyle(.primary)
                    Text(trigger.when).font(.footnote).foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            Toggle("Enabled", isOn: Binding {
                trigger.state == "active"
            } set: { on in
                Task {
                    do {
                        _ = try await chat.call("bots/trigger_set_enabled", ["bot_id": .string(bot.id), "trigger_id": .string(trigger.id), "enabled": .bool(on)])
                        onChanged()
                    } catch { model.show(error.localizedDescription) }
                }
            })
            .labelsHidden()
        }
        .accessibilityIdentifier("trigger-row")
    }
}

/// 一条触发任务。
struct TriggerPage: View {
    let triggerID: String

    var body: some View {
        TriggersPlace { chat, _, bot in
            TriggerDetailList(chat: chat, bot: bot, triggerID: triggerID)
        }
        .navigationBarTitleDisplayMode(.inline)
    }
}

private struct TriggerDetailList: View {
    @Environment(AppModel.self) private var model
    let chat: HerChat
    let bot: HerBot
    let triggerID: String
    @State private var detail: HerTriggerDetail?
    @State private var runs: [HerRoutineRun] = []
    @State private var busy = false

    var body: some View {
        List {
            if let detail {
                Section {
                    Toggle("Enabled", isOn: Binding {
                        detail.summary.state == "active"
                    } set: { on in
                        Task {
                            do {
                                _ = try await chat.call("bots/trigger_set_enabled", ask(["enabled": .bool(on)]))
                                await load()
                            } catch { model.show(error.localizedDescription) }
                        }
                    })
                    LabeledContent("Interval", value: intervalText(detail.intervalSecs))
                    LabeledContent("Trigger Mode", value: detail.mode == "direct" ? String(localized: "Direct Trigger") : String(localized: "Edge Trigger"))
                    LabeledContent("Error Retries", value: "\(detail.retries)")
                }
                Section("Check Script") {
                    Text(detail.script).font(.system(.footnote, design: .monospaced)).textSelection(.enabled)
                }
                Section("Tell Her when it fires") {
                    Text(detail.prompt).textSelection(.enabled)
                }
                Section {
                    if detail.summary.running {
                        Button("Stop", systemImage: "stop.fill") { act("bots/trigger_stop") }.disabled(busy)
                    } else {
                        Button("Check Now", systemImage: "play.fill") { act("bots/trigger_run_now") }.disabled(busy)
                            .accessibilityIdentifier("trigger-run-now")
                    }
                    Button("Edit") { model.path.append(.triggerEdit(triggerID)) }
                    Button("Delete", role: .destructive) { remove(detail.summary.name) }
                }
                Section("Recent Checks") {
                    if runs.isEmpty { Text("No runs yet.").foregroundStyle(.secondary) }
                    ForEach(runs) { run in
                        Button {
                            model.path.append(.triggerRun(triggerID, run.id))
                        } label: {
                            HStack {
                                Text(run.started.map { momentText($0, now: model.now) } ?? "")
                                Spacer()
                                Text(run.outcome ?? String(localized: "Running…")).foregroundStyle(.secondary)
                            }
                        }
                        .buttonStyle(.plain)
                    }
                }
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .navigationTitle(detail?.summary.name ?? "")
        .task(id: chat.envUp) { await load() }
        .accessibilityIdentifier("trigger")
    }

    private func ask(_ more: [String: JSON] = [:]) -> JSON {
        .object(["bot_id": .string(bot.id), "trigger_id": .string(triggerID)].merging(more) { $1 })
    }

    private func load() async {
        guard chat.envUp else { return }
        if let d = try? await chat.call("bots/trigger", ask()) { detail = HerTriggerDetail(d["trigger"]) }
        if let r = try? await chat.call("bots/trigger_runs", ask(["limit": .number(20)])) {
            runs = (r["runs"].array ?? []).compactMap(HerRoutineRun.init)
        }
    }

    private func act(_ method: String) {
        busy = true
        Task {
            do { _ = try await chat.call(method, ask()) } catch { model.show(error.localizedDescription) }
            busy = false
            await load()
        }
    }

    private func remove(_ name: String) {
        busy = true
        Task {
            do {
                _ = try await chat.call("bots/trigger_delete", ask())
                if model.path.last == .trigger(triggerID) { model.path.removeLast() }
                model.show(String(localized: "Deleted the trigger “\(name)”"))
            } catch { model.show(error.localizedDescription) }
            busy = false
        }
    }
}

/// 新建或编辑。
struct TriggerFormPage: View {
    var triggerID: String?

    var body: some View {
        TriggersPlace { chat, _, bot in
            TriggerForm(chat: chat, bot: bot, triggerID: triggerID)
        }
        .navigationTitle(triggerID == nil ? "New Trigger" : "Edit")
        .navigationBarTitleDisplayMode(.inline)
    }
}

private struct TriggerForm: View {
    @Environment(AppModel.self) private var model
    let chat: HerChat
    let bot: HerBot
    let triggerID: String?
    @State private var name = ""
    @State private var prompt = ""
    @State private var script = "exit 1"
    @State private var interval = 60
    @State private var custom = ""
    @State private var mode = "edge"
    @State private var retries = 2
    @State private var bad: String?
    private let presets = [30, 60, 300, 900, 3600]

    var body: some View {
        Form {
            Section {
                TextField("Name", text: $name)
                Picker("Interval", selection: $interval) {
                    ForEach(presets, id: \.self) { secs in Text(intervalText(secs)).tag(secs) }
                }
                TextField("Custom, e.g. 45s / 2m", text: $custom)
                Picker("Trigger Mode", selection: $mode) {
                    Text("Edge Trigger").tag("edge")
                    Text("Direct Trigger").tag("direct")
                }
                .pickerStyle(.segmented)
                Text(mode == "direct" ? String(localized: "Wakes Her every time the check matches.") : String(localized: "Wakes Her only when the check goes from unmatched to matched."))
                    .font(.footnote).foregroundStyle(.secondary)
                Stepper("Error Retries: \(retries)", value: $retries, in: 0...10)
                Text("Extra attempts after a script error. 0 means none.").font(.footnote).foregroundStyle(.secondary)
            }
            Section("Check Script") {
                TextEditor(text: $script).frame(minHeight: 88).font(.system(.footnote, design: .monospaced))
                Text("Exit 0 matches, 1 does not, anything else is an error. Or print {\"triggered\": true}.").font(.footnote).foregroundStyle(.secondary)
            }
            Section("Tell Her when it fires") {
                TextEditor(text: $prompt).frame(minHeight: 72)
            }
            if let bad { Text(bad).foregroundStyle(.orange) }
            Button("Save") { save() }
                .accessibilityIdentifier("trigger-save")
        }
        .task { await load() }
        .accessibilityIdentifier("trigger-form")
    }

    private func load() async {
        guard let triggerID else { return }
        if let d = try? await chat.call("bots/trigger", ["bot_id": .string(bot.id), "trigger_id": .string(triggerID)]),
           let detail = HerTriggerDetail(d["trigger"]) {
            name = detail.summary.name
            prompt = detail.prompt
            script = detail.script
            interval = detail.intervalSecs
            mode = detail.mode
            retries = detail.retries
        }
    }

    private func save() {
        let secs = custom.trimmingCharacters(in: .whitespaces).isEmpty ? interval : parseInterval(custom)
        guard !name.trimmingCharacters(in: .whitespaces).isEmpty, !prompt.trimmingCharacters(in: .whitespaces).isEmpty,
              !script.trimmingCharacters(in: .whitespaces).isEmpty, let secs else {
            bad = String(localized: "Fill in the name, script and prompt. The interval must be at least 5 seconds.")
            return
        }
        bad = nil
        Task {
            do {
                let body: JSON = [
                    "bot_id": .string(bot.id), "name": .string(name.trimmingCharacters(in: .whitespaces)),
                    "prompt": .string(prompt), "script": .string(script), "interval_secs": .number(Double(secs)),
                    "mode": .string(mode), "retries": .number(Double(retries)),
                ]
                let r: JSON
                if let triggerID {
                    var update = body.object ?? [:]
                    update["trigger_id"] = .string(triggerID)
                    r = try await chat.call("bots/trigger_update", .object(update))
                } else {
                    r = try await chat.call("bots/trigger_create", body)
                }
                if let id = r["trigger"]["summary"]["id"].string {
                    if !model.path.isEmpty { model.path.removeLast() }
                    model.path.append(.trigger(id))
                }
            } catch { bad = error.localizedDescription }
        }
    }
}

/// 一次检查。
struct TriggerRunPage: View {
    let triggerID: String
    let runID: String

    var body: some View {
        TriggersPlace { chat, _, bot in
            TriggerRunDetail(chat: chat, bot: bot, triggerID: triggerID, runID: runID)
        }
        .navigationTitle("Check Details")
        .navigationBarTitleDisplayMode(.inline)
    }
}

private struct TriggerRunDetail: View {
    let chat: HerChat
    let bot: HerBot
    let triggerID: String
    let runID: String
    @State private var run: HerRoutineRun?

    var body: some View {
        List {
            if let run {
                LabeledContent("Result", value: run.outcome ?? String(localized: "Running…"))
                if let note = run.note { Section("Note") { Text(note) } }
                if let report = run.report { Section("Report") { Text(report) } }
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .task {
            if let r = try? await chat.call("bots/trigger_run", ["bot_id": .string(bot.id), "trigger_id": .string(triggerID), "run_id": .string(runID)]) {
                run = HerRoutineRun(r["run"])
            }
        }
    }
}

/// 列表行。
struct HerTrigger: Equatable, Identifiable, Sendable {
    var id: String
    var name: String
    var when: String
    var state: String
    var running: Bool

    init?(_ j: JSON) {
        guard let id = j["id"].string else { return nil }
        self.id = id
        name = j["name"].string ?? ""
        when = j["when"].string ?? ""
        state = j["state"].string ?? "active"
        running = j["running"].bool ?? false
    }
}

/// 详情。
struct HerTriggerDetail: Equatable, Sendable {
    var summary: HerTrigger
    var prompt: String
    var script: String
    var intervalSecs: Int
    var mode: String
    var retries: Int

    init?(_ j: JSON) {
        guard let summary = HerTrigger(j["summary"]) else { return nil }
        self.summary = summary
        prompt = j["prompt"].string ?? ""
        script = j["script"].string ?? ""
        intervalSecs = j["interval_secs"].int ?? 60
        mode = j["mode"].string ?? "edge"
        retries = j["retries"].int ?? 0
    }
}

private func intervalText(_ secs: Int) -> String {
    if secs % 3600 == 0 { return "\(secs / 3600)h" }
    if secs % 60 == 0 { return "\(secs / 60)m" }
    return "\(secs)s"
}

private func parseInterval(_ text: String) -> Int? {
    let raw = text.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    let digits = raw.prefix { $0.isNumber }
    guard let n = Int(digits), n > 0 else { return nil }
    let unit = String(raw.dropFirst(digits.count)).trimmingCharacters(in: .whitespaces)
    let secs: Int
    switch unit {
    case "", "s", "sec", "secs", "second", "seconds": secs = n
    case "m", "min", "mins", "minute", "minutes": secs = n * 60
    case "h", "hr", "hrs", "hour", "hours": secs = n * 3600
    default: return nil
    }
    return (5...86_400).contains(secs) ? secs : nil
}
