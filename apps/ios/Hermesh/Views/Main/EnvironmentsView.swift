import HermeshHer
import HermeshProto
import HermeshSessions
import SwiftUI

/// The environments (docs/environments.md), from the account menu: the link map of who may use which one, with a line
/// for each session that has not finished; under it a card for every environment, or, a node of the map picked, the
/// sessions through it. All of it is what the device already holds: it asks for nothing. Pairing is in the bar's `+`.
struct EnvironmentsView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.scenePhase) private var phase
    @Environment(\.menuCoversPage) private var menuCoversPage
    /// The node of the map picked.
    @State private var picked: String?
    /// The machine a reminder led here for: its card is ringed for a moment.
    @State private var ringed: String?
    @State private var onScreen = true

    private var liveAwake: Bool {
        onScreen && phase == .active && model.path.isEmpty && model.sheet == nil && !model.accountPresented && (!model.drawerOpen || model.menuBeside)
    }

    var body: some View {
        let team = teamState(model.sessions, requests: 0)
        let map = linkMap(senders: model.clients.filter { !$0.revoked }.map { MapSender(clientID: $0.clientID, title: model.senderName($0.clientID)) },
                          environments: model.machines.map { m in
                              MapEnvironment(machineID: m.machineID, title: m.machineName, local: m.local, online: m.online || m.local,
                                             agents: m.status.agents.filter { $0.available && !$0.disabled }.map(\.name))
                          },
                          team: team, owner: String(localized: "You"))
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 22) {
                    if model.hasWorld {
                        DiskSpaceNotice()
                        LinkMapView(map: map, lit: picked.map { map.touched(by: $0, sessions: team.waiting + team.failed + team.running + team.finished) },
                                    awake: liveAwake, picked: $picked)
                        if let picked, let node = (map.senders + map.environments).first(where: { $0.id == picked }) {
                            through(node, team: team)
                        } else {
                            environments
                        }
                    } else { // nothing kept yet: the first launch, or after joining
                        PageLoader(text: "Reading your environments…")
                    }
                }
                .padding(.horizontal, 16).padding(.top, 8).padding(.bottom, 40)
            }
            .onChange(of: model.shownMachine, initial: true) { _, id in
                guard let id else { return }
                model.shownMachine = nil
                picked = nil
                Task {
                    try? await Task.sleep(for: .milliseconds(350)) // the menu closes over the page first
                    withAnimation(.smooth) {
                        proxy.scrollTo(id)
                        ringed = id
                    }
                    try? await Task.sleep(for: .seconds(2.2))
                    withAnimation(.smooth) { ringed = nil }
                }
            }
        }
        .background(Color(.systemGroupedBackground))
        .navigationTitle("Environments")
        .navigationBarTitleDisplayMode(.inline)
        .rootToolbar()
        .toolbar {
            // On iPhone Duo closed too: pairing has no other place there.
            if !menuCoversPage {
                ToolbarItem(placement: .topBarTrailing) { NewMenu() }
            }
        }
        .onAppear { onScreen = true }
        .onDisappear { onScreen = false }
        // A node that is gone is not picked.
        .onChange(of: (map.senders + map.environments).map(\.id)) { _, ids in
            if let picked, !ids.contains(picked) { self.picked = nil }
        }
    }

    /// A card for every environment, those online first; with one or none, the way to add another.
    private var environments: some View {
        VStack(alignment: .leading, spacing: 8) {
            SectionHeading(title: Text("All Environments"))
            CardColumns {
                ForEach(model.machines.filter(\.online) + model.machines.filter { !$0.online }, id: \.machineID) { m in
                    EnvironmentCard(machine: m, ringed: ringed == m.machineID, awake: liveAwake).id(m.machineID)
                }
                if model.machines.count < 2 { add }
            }
        }
    }

    private var add: some View {
        Button { model.sheet = .addMachine } label: {
            VStack(alignment: .leading, spacing: 2) {
                Label("Add Environment…", systemImage: "plus").font(.callout.weight(.semibold)).foregroundStyle(.tint)
                Text("Agents use Claude Code and Codex on it.").font(.footnote).foregroundStyle(.secondary)
                    .multilineTextAlignment(.leading)
            }
            .padding(.horizontal, 18).padding(.vertical, 16)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
            .overlay { RoundedRectangle(cornerRadius: 26, style: .continuous).strokeBorder(Color(.tertiaryLabel)) }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("environments-add")
    }

    /// Every session through the node picked, in place of the cards.
    private func through(_ node: LinkMap.Node, team: TeamState) -> some View {
        let list = sessions(through: node.id, team: team)
        return VStack(alignment: .leading, spacing: 8) {
            SectionHeading(title: Text("Sessions through \(node.title)")) {
                if let m = model.machines.first(where: { $0.canShowRemoteDesktopInMenu && LinkMap.environment($0.machineID) == node.id }) {
                    Button("Remote Desktop", systemImage: "display") { model.openRemoteDesktop(m) }
                        .font(.footnote).padding(.trailing, 10)
                        .accessibilityIdentifier("through-remote-desktop")
                }
                Button("Show All") { withAnimation(.smooth) { picked = nil } }.font(.footnote).accessibilityIdentifier("show-all")
            }
            SectionCard {
                if list.isEmpty {
                    Text("No sessions yet").foregroundStyle(.secondary)
                        .padding(.horizontal, 16).frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                }
                ForEach(Array(list.enumerated()), id: \.element.sessionID) { i, s in
                    if i > 0 { Divider().padding(.leading, 16) }
                    Button { model.openSession(s.sessionID) } label: { SessionRow(session: s, doing: true) }.buttonStyle(.plain)
                }
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("through")
    }
}

/// Cards in columns as wide as each other, those of a row as tall as its tallest: one column on an iPhone, two where
/// there is room.
private struct CardColumns: Layout {
    private let spacing: CGFloat = 10

    private func measure(_ subviews: Subviews, width: CGFloat) -> (columns: Int, width: CGFloat, rows: [CGFloat]) {
        let columns = width >= 640 ? 2 : 1
        let card = (width - spacing * CGFloat(columns - 1)) / CGFloat(columns)
        let rows = stride(from: 0, to: subviews.count, by: columns).map { first in
            subviews[first ..< min(first + columns, subviews.count)].map { $0.sizeThatFits(ProposedViewSize(width: card, height: nil)).height }.max() ?? 0
        }
        return (columns, card, rows)
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.replacingUnspecifiedDimensions().width
        let rows = measure(subviews, width: width).rows
        return CGSize(width: width, height: rows.reduce(0, +) + spacing * CGFloat(max(0, rows.count - 1)))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let m = measure(subviews, width: bounds.width)
        var y = bounds.minY
        for (row, height) in m.rows.enumerated() {
            for column in 0 ..< m.columns where row * m.columns + column < subviews.count {
                subviews[row * m.columns + column].place(at: CGPoint(x: bounds.minX + CGFloat(column) * (m.width + spacing), y: y),
                                                         proposal: ProposedViewSize(width: m.width, height: height))
            }
            y += height + spacing
        }
    }
}

/// An environment on the page: what it is and how it stands; under a line, what it runs (its coding agents, and Her
/// where she runs), how this device reaches it, and what is left on its disk. It opens the environment's page.
private struct EnvironmentCard: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dynamicTypeSize) private var size
    let machine: Machine
    let ringed: Bool
    let awake: Bool

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 26, style: .continuous)
        let screen = machine.canShowRemoteDesktopInMenu
        NavigationLink(value: Route.machine(machine.machineID)) {
            VStack(alignment: .leading, spacing: 12) {
                head.padding(.trailing, screen ? 49 : 0)
                foot
            }
            .padding(.horizontal, 16).padding(.top, 14)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background(Color(.secondarySystemGroupedBackground), in: shape)
            .overlay { if ringed { shape.strokeBorder(.tint, lineWidth: 1.5) } }
            .contentShape(shape)
            .contentShape(.contextMenuPreview, shape)
        }
        .buttonStyle(.plain)
        .contextMenu { MachineMenuItems(machine: machine, settings: false) }
        .accessibilityIdentifier("machine-\(machine.machineName)")
        .overlay(alignment: .topTrailing) {
            if screen {
                Button { model.openRemoteDesktop(machine) } label: {
                    Image(systemName: "display").font(.system(size: 16, weight: .medium)).foregroundStyle(.tint)
                        .frame(width: 36, height: 36).background(Color(.tertiarySystemFill), in: .circle)
                        .frame(width: 44, height: 44).contentShape(.circle)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Remote Desktop")
                .accessibilityIdentifier("remote-desktop-\(machine.machineName)")
                .padding(.trailing, 12).padding(.top, 18) // in the middle of the badge
            }
        }
    }

    private var head: some View {
        let platform = platformText(model.providerMachine(machine).status.platform)
        return HStack(spacing: 13) {
            EnvironmentBadge(machine: machine, size: .xl, tiled: true, animationsPaused: !awake)
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 5) {
                    Text(machine.machineName).fontWeight(.semibold).lineLimit(1).opacity(machine.online ? 1 : 0.5)
                    if model.devices.contains(where: { $0.machineID == machine.machineID }) { TrustedMark() }
                }
                if !platform.isEmpty { Text(platform).font(.footnote).foregroundStyle(.secondary) }
                HStack(spacing: 6) {
                    if problem == nil, atWork { RunningWaveDots(compact: true, paused: !awake) }
                    state.multilineTextAlignment(.leading)
                }
                .font(.footnote).foregroundStyle(.secondary).monospacedDigit()
            }
        }
    }

    private var problem: Hermesh_Machine_V1_MachineProblem? { machine.online ? machine.status.problems.first : nil }

    private var atWork: Bool { machine.online && model.sessions.contains { $0.machineID == machine.machineID && $0.isActive } }

    /// Whether it answers, and how much runs there: what its badge's dot says, in words. What keeps it from working is first.
    private var state: Text {
        let running = model.runningTasksCount(on: machine)
        let how: Text = switch model.environmentState(machine) {
        case .online, .slow: running > 0 ? Text("\(running) running") : Text("Online")
        case .unreachable: Text("Not responding")
        case .offline:
            model.machineUpdatePhase(machine) != nil ? Text("Updating…")
                : Text("Last online \(machine.hasLastSeen ? agoText(machine.lastSeen.date, now: model.now) : String(localized: "a long time ago"))")
        case .connecting, .paused: Text(verbatim: model.environmentSpokenState(machine))
        }
        guard let problem else { return how }
        let what = Text("\(Image(systemName: "exclamationmark.triangle")) \(problem.short)").foregroundStyle(problem.severe ? .red : .orange)
        return Text("\(what) · \(how)")
    }

    private var foot: some View {
        // In the largest text sizes its parts go one under the other.
        let layout = size.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 6)) : AnyLayout(HStackLayout(spacing: 12))
        return layout {
            agents
            if machine.online {
                if let reach { Text(verbatim: reach).layoutPriority(1) }
                if machine.status.diskFreeBytes > 0 {
                    Text("\(byteText(machine.status.diskFreeBytes)) free").layoutPriority(1)
                        .foregroundStyle(machine.status.problems.contains { $0.kind == .disk } ? .orange : .secondary)
                }
            } else {
                Text("They’ll appear once it reconnects").layoutPriority(1)
            }
        }
        .font(.caption).foregroundStyle(.secondary).monospacedDigit().lineLimit(1)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .top) { Divider() }
    }

    /// The coding agents it can run, faint while not signed in, as many as fit on the line; then Her, where she runs.
    private var agents: some View {
        let list = model.providerMachine(machine).status.agents.filter { $0.available && !$0.disabled }
        return HStack(spacing: 5) {
            HerWrap(spacing: 5) {
                ForEach(list, id: \.name) { a in AgentLogo(id: a.name, size: 18).opacity(a.loggedIn ? 1 : 0.35) }
            }
            .frame(height: 18, alignment: .top).clipped()
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: list.map { agentTitle($0.name) }.joined(separator: ", ")))
            if machine.her.enabled {
                HerSmallCat(size: 19).accessibilityElement().accessibilityLabel("Her runs here").layoutPriority(1)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .opacity(machine.online ? 1 : 0.5)
    }

    /// How this device reaches it: over which path and how fast; nothing until a tunnel is up.
    private var reach: String? {
        let t = machine.tunnel
        guard !t.path.isEmpty, t.path != "local" else { return nil }
        let path = herPathLabel(t.path.replacingOccurrences(of: "quic_", with: "direct_"))
        return t.rttMs > 0 ? "\(path) · \(t.rttMs) ms" : path
    }
}

/// A section's name over it, and what stands at its end.
struct SectionHeading<Trailing: View>: View {
    let title: Text
    @ViewBuilder var trailing: Trailing

    var body: some View {
        HStack {
            title.fontWeight(.semibold).foregroundStyle(.secondary)
            Spacer()
            trailing
        }
        .font(.footnote)
        .padding(.horizontal, 4)
    }
}

extension SectionHeading where Trailing == EmptyView {
    init(title: Text) {
        self.init(title: title) { EmptyView() }
    }
}

/// The ground of a group of rows.
struct SectionCard<Content: View>: View {
    @ViewBuilder var content: Content

    var body: some View {
        VStack(spacing: 0) { content }
            .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 26, style: .continuous))
    }
}

extension Color {
    /// What is at work: the map's lines and dots.
    static let live = Color(UIColor.live)
}

extension UIColor {
    static let live = UIColor { $0.userInterfaceStyle == .dark ? UIColor(red: 0.655, green: 0.694, blue: 0.78, alpha: 1) : UIColor(red: 0.373, green: 0.42, blue: 0.522, alpha: 1) }
}
