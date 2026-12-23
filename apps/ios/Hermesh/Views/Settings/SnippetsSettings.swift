import HermeshSessions
import SwiftUI

/// 本机常用语：列表、多行编辑、删除。
struct SnippetsSettingsView: View {
    @State private var list = SnippetStore().list()
    @State private var editing: Snippet?
    @State private var slug = ""
    @State private var content = ""
    @State private var error = ""
    private let store = SnippetStore()

    var body: some View {
        Form {
            if !error.isEmpty {
                Text(verbatim: error).foregroundStyle(.red)
            }
            Section {
                if list.isEmpty {
                    Text("No snippets yet.")
                }
                ForEach(list) { item in
                    Button {
                        editing = item
                        slug = item.slug
                        content = item.content
                        error = ""
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("$\(item.slug)").foregroundStyle(.primary)
                            Text(snippetPreview(item.content)).font(.footnote).foregroundStyle(.secondary).lineLimit(2)
                        }
                    }
                    .buttonStyle(.plain)
                    .tint(.primary)
                    .accessibilityIdentifier("snippet-row-\(item.slug)")
                }
                .onDelete { idx in
                    list = store.save(list.enumerated().filter { !idx.contains($0.offset) }.map(\.element))
                }
            } footer: {
                Text("Short reusable instructions that are too small for a skill. Type $slug in a composer, or insert one from +.")
            }
            Section {
                TextField("Slug", text: $slug)
                    .accessibilityIdentifier("snippet-slug")
                TextField("Content", text: $content, axis: .vertical)
                    .lineLimit(4 ... 12)
                    .accessibilityIdentifier("snippet-content")
                Button(editing == nil ? "Add Snippet" : "Save") { commit() }
                    .accessibilityIdentifier("snippet-save")
            }
        }
        .navigationTitle("Snippets")
        .onAppear { list = store.list() }
    }

    private func commit() {
        let clean = normalizeSlug(slug)
        guard validSlug(clean) else {
            error = String(localized: "Use letters, numbers, hyphens or underscores, and keep the slug unique.")
            return
        }
        guard !content.isEmpty else {
            error = String(localized: "Enter the snippet text.")
            return
        }
        if list.contains(where: { $0.slug == clean && $0.slug != editing?.slug }) {
            error = String(localized: "That slug is already used.")
            return
        }
        let item = Snippet(slug: clean, content: content)
        let next: [Snippet]
        if let editing, let at = list.firstIndex(where: { $0.slug == editing.slug }) {
            var copy = list
            copy[at] = item
            next = copy.filter { $0.slug == clean || $0.slug != editing.slug }
        } else {
            next = list.filter { $0.slug != clean } + [item]
        }
        list = store.save(next)
        editing = nil
        slug = ""
        content = ""
        error = ""
    }
}
