import HermeshHer
import HermeshSessions
import SwiftUI

func herCiteSkills(_ j: JSON) -> [SkillHint] {
    (j["skills"].array ?? []).compactMap { item in
        guard let name = item["name"].string, (item["state"].string ?? "active") == "active" else { return nil }
        let path = item["path"].string ?? ""
        return SkillHint(name: name, description: item["description"].string ?? "", path: path, source: item["scope"].string ?? "user")
    }
}

/// 从 ＋ 或 `/` 打开的可搜索 skills 列表。
struct SkillCiteSheet: View {
    let skills: [SkillHint]
    let onPick: (SkillHint) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""

    var body: some View {
        NavigationStack {
            List(filterSkills(skills, query: query)) { skill in
                Button {
                    onPick(skill)
                    dismiss()
                } label: {
                    HStack(alignment: .firstTextBaseline) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(skill.name).foregroundStyle(.primary)
                            if !skill.description.isEmpty {
                                Text(skill.description).font(.footnote).foregroundStyle(.secondary).lineLimit(2)
                            }
                        }
                        Spacer()
                        if !skill.source.isEmpty {
                            Text(skill.source).font(.caption2).foregroundStyle(.tertiary)
                        }
                    }
                }
                .buttonStyle(.plain)
                .tint(.primary)
                .accessibilityIdentifier("skill-pick-\(skill.name)")
            }
            .overlay {
                if filterSkills(skills, query: query).isEmpty {
                    Text("No matching skills").foregroundStyle(.secondary)
                }
            }
            .searchable(text: $query, prompt: Text("Search skills"))
            .navigationTitle("Reference Skill…")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
            }
        }
        .accessibilityIdentifier("skill-picker")
    }
}

/// `/` 唤起的提示行。
struct SkillSlashList: View {
    let items: [SlashHint]
    let onPick: (SlashHint) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            ForEach(items.prefix(8)) { item in
                Button { onPick(item) } label: {
                    HStack {
                        Text(item.kind == "skill" ? item.mention : item.label).font(.subheadline.weight(.semibold))
                        Spacer()
                        Text(item.desc).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                        if item.kind == "skill", !item.source.isEmpty {
                            Text(item.source).font(.caption2).foregroundStyle(.tertiary)
                        }
                    }
                    .padding(.horizontal, 8)
                    .padding(.vertical, 6)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("skill-suggest-\(item.kind)")
            }
        }
        .accessibilityIdentifier("skill-suggest")
    }
}
