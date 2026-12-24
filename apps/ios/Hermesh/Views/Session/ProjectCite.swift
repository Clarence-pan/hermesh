import HermeshSessions
import SwiftUI

func citeProjects(_ model: AppModel) -> [ProjectRef] {
    projectRefsOf(
        projects: model.projects.map { ($0.machineID, $0.projectID, $0.description_p) },
        machines: model.machines.map { ($0.machineID, $0.machineName) }
    )
}

/// 从 ＋ 或 `@` 打开的可搜索项目列表，每行标明环境。
struct ProjectCiteSheet: View {
    let projects: [ProjectRef]
    let onPick: (ProjectRef) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""

    var body: some View {
        NavigationStack {
            List(filterProjectMentions(projects, query: query)) { project in
                Button {
                    onPick(project)
                    dismiss()
                } label: {
                    HStack(alignment: .firstTextBaseline) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(projectMention(project, projects: projects)).foregroundStyle(.primary)
                            Text(project.machineName.isEmpty ? project.machineId : project.machineName)
                                .font(.footnote).foregroundStyle(.secondary)
                        }
                        Spacer()
                    }
                }
                .buttonStyle(.plain)
                .tint(.primary)
                .accessibilityIdentifier("project-pick-\(project.machineId)-\(project.projectId)")
            }
            .overlay {
                if filterProjectMentions(projects, query: query).isEmpty {
                    Text("No matching projects").foregroundStyle(.secondary)
                }
            }
            .searchable(text: $query, prompt: Text("Search projects"))
            .navigationTitle("Reference Project…")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
            }
        }
        .accessibilityIdentifier("project-picker")
    }
}

/// `@` 唤起的提示行。
struct ProjectSlashList: View {
    let items: [ProjectRef]
    let all: [ProjectRef]
    let onPick: (ProjectRef) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            ForEach(items.prefix(8)) { item in
                Button { onPick(item) } label: {
                    HStack {
                        Text(projectMention(item, projects: all)).font(.subheadline.weight(.semibold))
                        Spacer()
                        Text(item.machineName.isEmpty ? item.machineId : item.machineName)
                            .font(.caption).foregroundStyle(.secondary).lineLimit(1)
                    }
                    .padding(.horizontal, 8)
                    .padding(.vertical, 6)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("project-suggest-\(item.machineId)-\(item.projectId)")
            }
        }
        .accessibilityIdentifier("project-suggest")
    }
}
