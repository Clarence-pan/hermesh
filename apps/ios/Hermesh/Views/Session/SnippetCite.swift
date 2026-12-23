import HermeshSessions
import SwiftUI

/// 从 ＋ 或设置打开的可搜索常用语列表。
struct SnippetCiteSheet: View {
    let snippets: [Snippet]
    let onPick: (Snippet) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""

    var body: some View {
        NavigationStack {
            List(filterSnippets(snippets, query: query)) { snippet in
                Button {
                    onPick(snippet)
                    dismiss()
                } label: {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("$\(snippet.slug)").foregroundStyle(.primary)
                        Text(snippetPreview(snippet.content)).font(.footnote).foregroundStyle(.secondary).lineLimit(2)
                    }
                }
                .buttonStyle(.plain)
                .tint(.primary)
                .accessibilityIdentifier("snippet-pick-\(snippet.slug)")
            }
            .overlay {
                if filterSnippets(snippets, query: query).isEmpty {
                    Text("No matching snippets").foregroundStyle(.secondary)
                }
            }
            .searchable(text: $query, prompt: Text("Search snippets"))
            .navigationTitle("Insert Snippet…")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
            }
        }
        .accessibilityIdentifier("snippet-picker")
    }
}

/// `$` 有匹配时才画出提示，避免把过滤逻辑堆进超长 composer body。
struct SnippetSlashHost: View {
    let text: String
    let onPick: (Snippet, SnippetHit) -> Void

    private var match: (SnippetHit, [Snippet])? {
        guard let hit = snippetQuery(text) else { return nil }
        let items = filterSnippets(SnippetStore().list(), query: hit.query)
        return items.isEmpty ? nil : (hit, items)
    }

    var body: some View {
        if let match {
            SnippetSlashList(items: match.1) { onPick($0, match.0) }
        }
    }
}

/// `$` 唤起的常用语提示行。
struct SnippetSlashList: View {
    let items: [Snippet]
    let onPick: (Snippet) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            ForEach(items.prefix(8)) { item in
                Button { onPick(item) } label: {
                    HStack {
                        Text("$\(item.slug)").font(.subheadline.weight(.semibold))
                        Spacer()
                        Text(snippetPreview(item.content)).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                    }
                    .padding(.horizontal, 8)
                    .padding(.vertical, 6)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("snippet-suggest-\(item.slug)")
            }
        }
        .accessibilityIdentifier("snippet-suggest")
    }
}
