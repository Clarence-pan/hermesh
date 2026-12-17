import HermeshHer
import SwiftUI

/// The log tab: filters, search, pause, copy and export. The connection lives only while this view's task runs.
struct HerLogs: View {
    let chat: HerChat
    @State private var types: Set<String> = []
    @State private var query = ""
    @State private var open: Set<String> = []
    @State private var picked: Set<String> = []
    @State private var paused = false
    @State private var exporting = false
    // 只有手指在拖的时候离开底部才暂停。内容变长时的自动滚动不算。
    @State private var phase = ScrollPhase.idle

    private var rows: [LogRow] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return chat.logs.rows.filter { row in
            if !types.isEmpty && !types.contains(row.type) { return false }
            if q.isEmpty { return true }
            return "\(row.type)\n\(row.sessionId)\n\(row.summary)\n\(row.body)".lowercased().contains(q)
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                TextField(text: $query, prompt: Text("Search the log")) { Text("") }
                    .textFieldStyle(.roundedBorder)
                    .accessibilityLabel("Search the log")
                Button { paused.toggle() } label: {
                    Text(paused ? String(localized: "Resume") : String(localized: "Pause log"))
                }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                Button("Copy rows") { UIPasteboard.general.string = LogBook.format(rows.filter { picked.contains($0.id) }, warning: nil) }
                    .disabled(picked.isEmpty)
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                Button("Export log") { exporting = true }
                    .disabled(chat.logs.rows.isEmpty)
                    .buttonStyle(.bordered)
                    .controlSize(.small)
            }
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    typeChip(String(localized: "All"), nil)
                    ForEach(LogBook.types, id: \.self) { typeChip(title(for: $0), $0) }
                }
            }
            if let err = chat.logsError {
                Text(err).font(.footnote).foregroundStyle(.orange)
            }
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        if rows.isEmpty {
                            Text("Nothing in the log yet.")
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                                .padding(.vertical, 8)
                        }
                        ForEach(rows) { row in
                            rowView(row)
                        }
                        Color.clear.frame(height: 1).id("log-end")
                    }
                }
                .onScrollPhaseChange { _, next in phase = next }
                .onScrollGeometryChange(for: Bool.self) { geo in
                    geo.contentOffset.y + geo.containerSize.height < geo.contentSize.height - 32
                } action: { _, away in
                    let hand = phase == .interacting || phase == .tracking || phase == .decelerating
                    if away && hand { paused = true }
                }
                .onChange(of: rows.count) { _, _ in if !paused { proxy.scrollTo("log-end", anchor: .bottom) } }
                .onChange(of: paused) { _, now in if !now { proxy.scrollTo("log-end", anchor: .bottom) } }
            }
            if paused {
                Button("Back to bottom") { paused = false }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    .frame(maxWidth: .infinity)
            }
        }
        .alert("Export log", isPresented: $exporting) {
            Button("Export anyway") {
                UIPasteboard.general.string = LogBook.format(chat.logs.rows, warning: String(localized: "This export may contain commands, file contents and secrets."))
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("This export may contain commands, file contents and secrets.")
        }
    }

    private func typeChip(_ name: String, _ type: String?) -> some View {
        let on = type == nil ? types.isEmpty : types.contains(type!)
        return Button(name) {
            if let type {
                if types.contains(type) { types.remove(type) } else { types.insert(type) }
            } else {
                types = []
            }
        }
        .buttonStyle(.bordered)
        .controlSize(.small)
        .tint(on ? .accentColor : .secondary)
    }

    private func rowView(_ row: LogRow) -> some View {
        HStack(alignment: .top, spacing: 8) {
            if row.parentCallId != nil { Spacer().frame(width: 12) }
            Button {
                if picked.contains(row.id) { picked.remove(row.id) } else { picked.insert(row.id) }
            } label: {
                Image(systemName: picked.contains(row.id) ? "checkmark.circle.fill" : "circle")
            }
            .buttonStyle(.plain)
            .accessibilityLabel(row.summary)
            Button {
                if open.contains(row.id) { open.remove(row.id) } else { open.insert(row.id) }
            } label: {
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(row.seq > 0 ? "\(row.seq)" : "—").monospacedDigit()
                        Text(time(row.ts))
                        Text(title(for: row.type)).foregroundStyle(row.live ? Color.accentColor : .secondary)
                        Text(row.sessionId).lineLimit(1)
                    }
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    Text(row.summary.isEmpty ? "…" : row.summary)
                        .font(.footnote)
                        .foregroundStyle(.primary)
                        .multilineTextAlignment(.leading)
                    if open.contains(row.id), !row.body.isEmpty {
                        Text(row.body)
                            .font(.caption.monospaced())
                            .foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .buttonStyle(.plain)
        }
        .padding(.vertical, 6)
    }

    private func title(for type: String) -> String {
        switch type {
        case "thinking": String(localized: "Thoughts")
        case "tool": String(localized: "Tool calls")
        case "progress": String(localized: "Tool output")
        case "task": String(localized: "Tasks")
        case "error": String(localized: "Errors")
        case "approval": String(localized: "Approvals")
        case "compaction": String(localized: "Compactions")
        case "agent": String(localized: "Sub-agents")
        case "mcp": "MCP"
        default: type
        }
    }

    private func time(_ ts: Double) -> String {
        guard ts > 0 else { return "—" }
        return Date(timeIntervalSince1970: ts / 1000).formatted(date: .omitted, time: .standard)
    }
}
