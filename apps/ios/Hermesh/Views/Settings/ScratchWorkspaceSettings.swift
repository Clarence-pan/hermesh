import HermeshProto
import SwiftUI

/// 临时工作区：独立目录开关和前缀。保存时写 hermeshd 的配置文件。
struct ScratchWorkspaceSettingsView: View {
    @Environment(AppModel.self) private var model
    @State private var uniqueDirs = true
    @State private var prefix = "~/.her/workspace"
    @State private var expanded = ""
    @State private var loaded = false
    @State private var error = ""

    var body: some View {
        Form {
            if !error.isEmpty {
                Text(verbatim: error).foregroundStyle(.red)
            }
            Section {
                Toggle("Unique folder per session", isOn: $uniqueDirs)
                    .accessibilityIdentifier("scratch-workspace-unique-dirs")
                    .disabled(!loaded)
                    .onChange(of: uniqueDirs) { _, _ in
                        Task { await save() }
                    }
                TextField("Folder prefix", text: $prefix)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .disabled(!uniqueDirs)
                    .accessibilityIdentifier("scratch-workspace-prefix")
                    .onSubmit { Task { await save() } }
                Button("Save") { Task { await save() } }
                    .disabled(!loaded)
            } footer: {
                Text(uniqueDirs
                     ? "Default on. Default prefix ~/.her/workspace. Accepts ~, $HOME, or an absolute path. Leave empty and save to restore the default."
                     : "New temporary workspaces share the original scratch folder.")
            }
            if uniqueDirs && !expanded.isEmpty {
                Text(verbatim: expanded).font(.footnote).foregroundStyle(.secondary)
            }
        }
        .navigationTitle("Temporary Workspace")
        .task { await load() }
    }

    private func load() async {
        guard !model.isDemo, let api = model.api else { loaded = true; return }
        do {
            let got = try await api.getScratchWorkspace(machineID: model.devices.first?.machineID ?? "")
            uniqueDirs = got.uniqueDirs
            prefix = got.prefix.isEmpty ? "~/.her/workspace" : got.prefix
            expanded = got.expandedPath
            loaded = true
            error = ""
        } catch {
            self.error = String(localized: "Could not load temporary workspace settings.")
            loaded = true
        }
    }

    private func save() async {
        guard loaded, !model.isDemo, let api = model.api else { return }
        var next = Hermesh_Session_V1_ScratchWorkspaceSettings()
        next.prefix = prefix.trimmingCharacters(in: .whitespacesAndNewlines)
        next.uniqueDirs = uniqueDirs
        do {
            let saved = try await api.setScratchWorkspace(machineID: model.devices.first?.machineID ?? "", settings: next)
            uniqueDirs = saved.uniqueDirs
            prefix = saved.prefix.isEmpty ? "~/.her/workspace" : saved.prefix
            expanded = saved.expandedPath
            error = ""
        } catch {
            self.error = String(localized: "Could not save temporary workspace settings.")
        }
    }
}
