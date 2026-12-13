import HermeshKit
import HermeshProto
import HermeshSessions
import SwiftUI
import UIKit

/// Concentric squircle workspace capsule docked left-aligned directly above the composer
/// on settled coding sessions: `[ branch / #PR | +insertions −deletions ]`.
struct SessionGitCapsule: View {
    @Environment(AppModel.self) private var model
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.openURL) private var openURL
    let session: Session
    let projectPath: String
    let files: SessionFilesModel

    @State private var showingCard = false
    @State private var probedBranch: String?

    private var knownBranch: String { session.effectiveBranch }
    private var branch: String { !knownBranch.isEmpty ? knownBranch : (probedBranch ?? "") }

    private var gs: GitStatus { session.gitStatus }
    private var gitState: GitState { session.hasGitStatus ? gs.state : .unspecified }
    private var prNum: Int { Int(gs.prNumber) }

    private var diff: Hermesh_Session_V1_DiffStat { session.progress.diffStat }
    private var filesChanged: Int { Int(diff.filesChanged) }
    private var ins: Int { Int(diff.insertions) }
    private var del: Int { Int(diff.deletions) }
    private var hasChanges: Bool { filesChanged > 0 || ins > 0 || del > 0 }

    private var changesActive: Bool {
        if model.wide != nil {
            guard files.panelOpen, let active = files.activeTab else { return false }
            return files.tabs.first(where: { $0.id == active })?.kind == .changes
        }
        if case .sessionChanges(let sid, _) = model.sheet {
            return sid == session.sessionID
        }
        return false
    }

    var body: some View {
        if !branch.isEmpty || prNum > 0 || hasChanges {
            capsuleRow
                .task(id: "\(session.sessionID):\(knownBranch):\(projectPath):\(session.status.rawValue)") {
                    probedBranch = nil
                    guard knownBranch.isEmpty, !projectPath.isEmpty, let api = model.api else { return }
                    if let res = try? await api.folders(machine: session.machineID, path: projectPath) {
                        probedBranch = res.repo ? res.branch : ""
                    }
                }
        }
    }

    private var capsuleRow: some View {
        let outerShape = RoundedRectangle(cornerRadius: 11, style: .continuous)
        let innerShape = RoundedRectangle(cornerRadius: 9, style: .continuous)
        let leftActive = showingCard
        let rightActive = changesActive
        let hideDivider = leftActive || rightActive

        return HStack(spacing: 0) {
            HStack(spacing: 0) {
                Button {
                    hideKeyboard()
                    model.inspectSessionsGit([session.sessionID])
                    showingCard.toggle()
                } label: {
                    leftSegmentLabel
                        .padding(.horizontal, 9)
                        .frame(height: 26)
                        .background {
                            if leftActive {
                                innerShape
                                    .fill(Palette.settledAnswer)
                                    .overlay { innerShape.strokeBorder(Palette.settledAnswerBorder, lineWidth: 0.5) }
                            }
                        }
                        .contentShape(innerShape)
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(leftActive ? .isSelected : [])
                .accessibilityIdentifier("session-git-capsule-branch")
                .popover(isPresented: Binding(
                    get: { showingCard && model.wide != nil },
                    set: { if !$0 && model.wide != nil { showingCard = false } }
                ), arrowEdge: .bottom) {
                    SessionGitPopoverCard(
                        session: model.session(session.sessionID) ?? session,
                        branch: branch,
                        onOpenGitHub: { url in
                            showingCard = false
                            openURL(url)
                        },
                        onCopyBranch: { copyBranch() },
                        onOpenProjectFiles: { openProjectFiles() }
                    )
                    .frame(width: 316)
                    .presentationCompactAdaptation(.popover)
                }

                if hasChanges {
                    Rectangle()
                        .fill(Palette.separator)
                        .frame(width: 0.5, height: 11)
                        .padding(.horizontal, 1)
                        .opacity(hideDivider ? 0 : 1)
                        .accessibilityHidden(true)

                    Button {
                        hideKeyboard()
                        showingCard = false
                        toggleChanges()
                    } label: {
                        rightSegmentLabel
                            .padding(.horizontal, 9)
                            .frame(height: 26)
                            .background {
                                if rightActive {
                                    innerShape
                                        .fill(Palette.settledAnswer)
                                        .overlay { innerShape.strokeBorder(Palette.settledAnswerBorder, lineWidth: 0.5) }
                                }
                            }
                            .contentShape(innerShape)
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(rightActive ? .isSelected : [])
                    .accessibilityIdentifier("session-git-capsule-changes")
                }
            }
            .padding(2)
            .glassEffect(.regular, in: outerShape)
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("session-git-capsule")

            Spacer(minLength: 0)
        }
        .padding(.horizontal, 16)
        .sheet(isPresented: Binding(
            get: { showingCard && model.wide == nil },
            set: { if !$0 && model.wide == nil { showingCard = false } }
        )) {
            NavigationStack {
                SessionGitPopoverCard(
                    session: model.session(session.sessionID) ?? session,
                    branch: branch,
                    onOpenGitHub: { url in
                        showingCard = false
                        openURL(url)
                    },
                    onCopyBranch: { copyBranch() },
                    onOpenProjectFiles: { openProjectFiles() }
                )
                .navigationTitle("Branch")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar { CloseButton() }
            }
            .presentationDetents([.medium])
            .presentationDragIndicator(.visible)
        }
    }

    @ViewBuilder private var leftSegmentLabel: some View {
        let stroke = StrokeStyle(lineWidth: 1.45, lineCap: .round, lineJoin: .round)
        HStack(spacing: 5.5) {
            if prNum > 0 {
                if gs.prState == .merged || gitState == .merged {
                    GitMergedIcon()
                        .stroke(GitPalette.merged(colorScheme), style: stroke)
                        .frame(width: 13.5, height: 13.5)
                        .accessibilityHidden(true)
                } else {
                    let tone: Color = (gs.prState == .draft || gs.prState == .closed) ? .secondary : GitPalette.pushed(colorScheme)
                    GitPushedIcon()
                        .stroke(tone, style: stroke)
                        .frame(width: 13.5, height: 13.5)
                        .accessibilityHidden(true)
                }
                Text(verbatim: "#\(prNum)")
                    .font(.system(size: 12, weight: .medium, design: .monospaced))
                    .foregroundStyle(.primary)
                    .monospacedDigit()
                if gitState == .dirty || gitState == .unpushed {
                    Circle()
                        .fill(gitState == .dirty ? GitPalette.dirty(colorScheme) : GitPalette.unpushed(colorScheme))
                        .frame(width: 5.5, height: 5.5)
                        .accessibilityHidden(true)
                }
            } else if !branch.isEmpty {
                GitBranchIcon()
                    .stroke(branchIconColor, style: stroke)
                    .frame(width: 13.5, height: 13.5)
                    .accessibilityHidden(true)
                Text(verbatim: branch)
                    .font(.system(size: 11.5, design: .monospaced))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .frame(maxWidth: 176, alignment: .leading)
            } else {
                Image(systemName: "folder")
                    .font(.system(size: 11.5, weight: .medium))
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                Text("Project Files")
                    .font(.system(size: 12))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
            }
        }
    }

    private var branchIconColor: Color {
        switch gitState {
        case .pushed: GitPalette.pushed(colorScheme)
        case .merged: GitPalette.merged(colorScheme)
        case .unpushed: GitPalette.unpushed(colorScheme)
        case .dirty: GitPalette.dirty(colorScheme)
        default: .secondary
        }
    }

    @ViewBuilder private var rightSegmentLabel: some View {
        if ins > 0 || del > 0 {
            HStack(spacing: 4.5) {
                if ins > 0 || del == 0 {
                    Text(verbatim: "+\(ins.formatted())")
                        .foregroundStyle(GitPalette.pushed(colorScheme))
                }
                if del > 0 {
                    Text(verbatim: "−\(del.formatted())")
                        .foregroundStyle(GitPalette.deletion(colorScheme))
                }
            }
            .font(.system(size: 12, weight: .medium, design: .monospaced))
            .monospacedDigit()
        } else {
            Text(filesChanged == 1 ? String(localized: "Changed 1 file") : String(localized: "Changed \(filesChanged) files"))
                .font(.system(size: 11.5))
                .foregroundStyle(.secondary)
                .lineLimit(1)
        }
    }

    private func toggleChanges() {
        if model.wide != nil {
            if changesActive {
                files.panelOpen = false
                files.panelMax = false
                files.panelDrawer = false
            } else {
                files.openChanges(turn: 0)
            }
        } else {
            model.sheet = .sessionChanges(session.sessionID, 0)
        }
    }

    private func copyBranch() {
        guard !branch.isEmpty else { return }
        UIPasteboard.general.string = branch
        showingCard = false
        model.show(String(localized: "Copied \(branch)"))
    }

    private func openProjectFiles() {
        showingCard = false
        if model.wide != nil {
            files.showProjectFiles()
        } else {
            model.path.append(.sessionFolder(session.sessionID, ""))
        }
    }
}

private struct SessionGitPopoverCard: View {
    let session: Session
    let branch: String
    let onOpenGitHub: (URL) -> Void
    let onCopyBranch: () -> Void
    let onOpenProjectFiles: () -> Void

    private var resolvedAction: (label: String, url: URL)? {
        let gs = session.gitStatus
        let state = session.hasGitStatus ? gs.state : .unspecified
        let prNum = Int(gs.prNumber)
        let prURL = Self.httpsURL(gs.prURL)
        if let prURL, prNum > 0 {
            return (String(localized: "Open PR #\(prNum) on GitHub"), prURL)
        }
        guard let repoBase = Self.httpsRepoBase(repoURL: gs.repoURL, prURL: gs.prURL) else { return nil }
        let effective = !branch.isEmpty ? branch : gs.branch
        guard !effective.isEmpty else { return nil }
        let encoded = Self.encodeGitRefPath(effective)
        if state == .pushed, prNum == 0, effective != "main", effective != "master",
           let url = URL(string: "\(repoBase)/compare/\(encoded)?expand=1") {
            return (String(localized: "Create Pull Request on GitHub"), url)
        }
        if state == .pushed || (prNum > 0 && (gs.prState == .open || gs.prState == .draft)),
           let url = URL(string: "\(repoBase)/tree/\(encoded)") {
            return (String(localized: "Open Branch on GitHub"), url)
        }
        return nil
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            SessionGitDeliveryBox(session: session, fallbackBranch: branch)

            VStack(alignment: .leading, spacing: 2) {
                if let action = resolvedAction {
                    actionRow(
                        title: action.label,
                        systemImage: "arrow.up.right",
                        id: "session-git-open-github"
                    ) {
                        onOpenGitHub(action.url)
                    }
                }
                if !branch.isEmpty {
                    actionRow(
                        title: String(localized: "Copy Branch Name"),
                        systemImage: "doc.on.doc",
                        id: "session-git-copy-branch",
                        action: onCopyBranch
                    )
                }
                actionRow(
                    title: String(localized: "Project Files"),
                    systemImage: "folder",
                    id: "session-git-open-files",
                    action: onOpenProjectFiles
                )
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("session-git-popover")
    }

    private func actionRow(title: String, systemImage: String, id: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 10) {
                Image(systemName: systemImage)
                    .font(.system(size: 13.5, weight: .medium))
                    .foregroundStyle(.secondary)
                    .frame(width: 18)
                Text(verbatim: title)
                    .font(.subheadline)
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 10)
            .frame(height: 38)
            .background(Palette.fill, in: RoundedRectangle(cornerRadius: 9, style: .continuous))
            .contentShape(RoundedRectangle(cornerRadius: 9, style: .continuous))
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier(id)
    }

    private static func httpsURL(_ raw: String) -> URL? {
        let s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard s.hasPrefix("https://"), let url = URL(string: s), url.host != nil else { return nil }
        return url
    }

    private static func httpsRepoBase(repoURL: String, prURL: String) -> String? {
        if let url = httpsURL(repoURL) {
            var s = url.absoluteString
            while s.hasSuffix("/") { s.removeLast() }
            return s
        }
        guard let url = httpsURL(prURL), let host = url.host else { return nil }
        let parts = url.pathComponents.filter { $0 != "/" }
        guard parts.count >= 4, parts[2] == "pull" else { return nil }
        return "https://\(host)/\(parts[0])/\(parts[1])"
    }

    private static func encodeGitRefPath(_ ref: String) -> String {
        var allowed = CharacterSet.urlPathAllowed
        allowed.remove(charactersIn: "/")
        return ref
            .split(separator: "/", omittingEmptySubsequences: false)
            .map { String($0).addingPercentEncoding(withAllowedCharacters: allowed) ?? String($0) }
            .joined(separator: "/")
    }
}
