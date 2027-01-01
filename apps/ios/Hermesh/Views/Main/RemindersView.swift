import HermeshHer
import HermeshProto
import HermeshSessions
import SwiftUI
import UserNotifications

/// The menu's reminders (docs/environments.md), over the account: what waits for the owner that no session's row shows,
/// then the guides. One card is in front, the others behind it, so they take one card's height however many there are;
/// with more than one, the line over them lists them all.
struct RemindersView: View {
    /// The menu has little height, which is the sessions': the line stands alone, in the account's row, until it lists them.
    let low: Bool
    /// The account's row is right under them: iPhone Duo closed has it in the system's bar.
    let overAccount: Bool
    @Environment(AppModel.self) private var model
    @Environment(\.scenePhase) private var phase
    @AppStorage(Guide.key) private var guide = ""
    @AppStorage(NotificationPrefs.onlyInUseTold) private var onlyInUseTold = false
    /// Closed on the overview, before the menu had reminders.
    @AppStorage("hideSecondDevice") private var hideSecondDevice = false
    @State private var notificationsOff = false
    @State private var notificationsOn = false
    @State private var opened = false
    @State private var listHeight: CGFloat = 0

    var body: some View {
        let step = guide == Guide.later ? GuideStep.next(model) : nil
        let list = DemoService.noReminders ? [] : reminders(demo: model.isDemo, pairings: model.pairings.map(\.code), machines: model.machines, shareRequests: model.shareRequestsHere.map(\.offerID),
                             pageAsks: model.pageAsks.map(\.id), shareInvites: model.sharing.invitesForMe.map(\.offerID),
                             expiring: model.expiringClients.map { ($0.grantID, $0.expiresAt.date) }, guides: guides(step), putOff: model.putOff)
        let many = list.count > 1, line = many || low && !list.isEmpty, aside = line && low && overAccount && !opened
        VStack(alignment: .leading, spacing: 0) {
            if line && !aside { RemindersLine(count: list.count, opened: $opened) }
            if line && opened {
                all(list, step: step)
            } else if !low, let front = list.first {
                ZStack(alignment: .bottom) {
                    if list.count > 2 { edge(inset: 23, drop: 14, opacity: 0.5) }
                    if many { edge(inset: 11, drop: 7, opacity: 0.8) }
                    ReminderCard(reminder: front, step: step).id(front.id).transition(.card).zIndex(1) // over the edges as it leaves, too
                }
                .padding(.horizontal, 16)
                .padding(.bottom, list.count > 2 ? 26 : many ? 19 : 12)
            }
        }
        .animation(.smooth(duration: 0.3), value: list.map(\.id))
        .animation(.smooth(duration: 0.3), value: low)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .bottomLeading) {
            if aside { // beside the account's picture, clear of the button at the row's end
                RemindersLine(count: list.count, opened: $opened, aside: true)
                    .padding(.leading, 78).padding(.trailing, 76).offset(y: 48)
                    .transition(.opacity)
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("reminders")
        .task(id: phase) {
            guard phase == .active, !model.isDemo else { return }
            let status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
            notificationsOff = status == .denied
            notificationsOn = status == .authorized
        }
        .onChange(of: line && (model.drawerOpen || model.menuInView)) { _, shown in if !shown { opened = false } }
        // The guide's steps were done elsewhere (the Mac, the menus): it is gone for good.
        .onChange(of: guide == Guide.later && step == nil, initial: true) { _, over in
            if over { guide = Guide.done }
        }
    }

    /// Every card, one under the other; past the height of some four, they scroll.
    private func all(_ list: [Reminder], step: GuideStep?) -> some View {
        ScrollView {
            VStack(spacing: 8) {
                ForEach(list) { ReminderCard(reminder: $0, step: step).transition(.card) }
            }
            .padding(.horizontal, 16).padding(.top, 4).padding(.bottom, 20)
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { listHeight = $0 }
        }
        .scrollIndicators(.hidden)
        .scrollBounceBehavior(.basedOnSize)
        .frame(maxHeight: min(listHeight, 318)) // less where the menu is low
        .mask {
            VStack(spacing: 0) {
                LinearGradient(colors: [.clear, .black], startPoint: .top, endPoint: .bottom).frame(height: 4)
                Color.black
                LinearGradient(colors: [.black, .clear], startPoint: .top, endPoint: .bottom).frame(height: 20)
            }
        }
    }

    /// The edge of a card behind the front one.
    private func edge(inset: CGFloat, drop: CGFloat, opacity: Double) -> some View {
        RoundedRectangle(cornerRadius: 20, style: .continuous).fill(Color(.menuBackground))
            .overlay { RoundedRectangle(cornerRadius: 20, style: .continuous).strokeBorder(Color.primary.opacity(0.1), lineWidth: 0.5) }
            .opacity(opacity)
            .frame(height: 40)
            .padding(.horizontal, inset)
            .offset(y: drop)
            .accessibilityHidden(true)
    }

    /// The guides that hold now; each is met once, then found in Settings.
    private func guides(_ step: GuideStep?) -> [Reminder] {
        guard model.hasWorld else { return [] }
        // Worth telling of: a Mac of theirs may notify in this device's place, and they have not been told.
        let canStayQuiet = !model.isDemo && !onlyInUseTold && notificationsOn && model.activity != nil && !NotificationPrefs.current.onlyInUse
            && model.devices.contains { !$0.thisDevice && $0.platform == "macos" }
        // Once the first machine joins, while this phone is the only device that can approve.
        let onlyDevice = !model.isDemo && !hideSecondDevice && !model.machines.isEmpty && model.devices.count == 1 && model.devices[0].thisDevice
        return (step != nil ? [.guide] : []) + (herEnvironments(model.machines).isEmpty ? [.herOff] : []) + (notificationsOff ? [.notificationsOff] : [])
            + (canStayQuiet ? [.onlyInUse] : []) + (onlyDevice ? [.secondDevice] : [])
    }
}

/// How many there are; tapped, it lists them, and stacks them again. In the account's row it is a button, as those there.
private struct RemindersLine: View {
    let count: Int
    @Binding var opened: Bool
    var aside = false

    var body: some View {
        Button { withAnimation(.smooth(duration: 0.3)) { opened.toggle() } } label: {
            let label = HStack(spacing: 5) {
                Text("Reminders")
                Text(verbatim: "\(count)").monospacedDigit()
                Image(systemName: "chevron.up").font(.system(size: 9, weight: .bold)).rotationEffect(.degrees(opened ? 180 : 0))
            }
            .font(.caption.weight(.medium)).foregroundStyle(.secondary)
            if aside {
                label.lineLimit(1).minimumScaleFactor(0.7).dynamicTypeSize(...DynamicTypeSize.xxxLarge)
                    .padding(.horizontal, 14).frame(height: 44)
                    .glassEffect(.regular.interactive(), in: .capsule)
                    .contentShape(.capsule)
            } else {
                label.padding(.horizontal, 26).padding(.top, 14).padding(.bottom, 8).contentShape(.rect)
            }
        }
        .buttonStyle(.plain)
        .accessibilityValue(opened ? Text("Expanded") : Text("Collapsed"))
        .accessibilityIdentifier("reminders-all")
    }
}

private extension AnyTransition {
    /// A card comes up from just under its place, and leaves to the side.
    static let card = AnyTransition.asymmetric(insertion: .offset(y: 8).combined(with: .opacity), removal: .modifier(active: Leaving(gone: true), identity: Leaving(gone: false)))
}

/// A card on its way out takes no taps: they are meant for what comes in its place.
private struct Leaving: ViewModifier {
    let gone: Bool

    func body(content: Content) -> some View {
        content.offset(x: gone ? -24 : 0).opacity(gone ? 0 : 1).allowsHitTesting(!gone)
    }
}

/// A reminder: what it is about; tapped, it opens where that is dealt with. The cross puts it off, and says where to find it.
private struct ReminderCard: View {
    @Environment(AppModel.self) private var model
    @AppStorage(Guide.key) private var guide = ""
    let reminder: Reminder
    let step: GuideStep?

    var body: some View {
        switch reminder {
        case .pairing(let code):
            if let p = model.pairings.first(where: { $0.code == code }) {
                card(p.kind == .device ? "checkmark.shield" : p.kind == .machine ? "desktopcomputer" : "key", title: Text(PairingText.title(p)),
                     detail: Text("Verification code \(Text(p.verificationCode).monospaced())"), go: Text("Verify"), id: "verify-pairing") {
                    model.sheet = .pairing(code)
                } close: {
                    model.dismissedPairings.insert(code)
                    model.show(p.confirmed ? String(localized: "Put off.") : String(localized: "Put off. Don’t approve unless the codes match."))
                }
            }
        case .problem(let machine, let kind):
            if let m = model.machines.first(where: { $0.machineID == machine }), let p = m.status.problems.first(where: { $0.kind == kind }) {
                card("exclamationmark.triangle", p.severe ? .red : .orange, title: Text(p.title(on: m.machineName)),
                     detail: Text(p.kind == .disk ? String(localized: "Only \(byteText(p.used)) left") : p.body), go: Text("View"), id: "reminder-problem",
                     later: String(localized: "You can find it later in Environments")) {
                    putOff() // opened, it is told: the machine's card there goes on saying it
                    model.shownMachine = machine
                    model.open(.machines)
                }
            }
        case .shareRequest(let id):
            if let r = model.shareRequestsHere.first(where: { $0.offerID == id }) {
                card("person.2", title: Text("\(personName(r.requester)) accepted your invite and waits for you to confirm"), detail: title(r.sessionID),
                     go: Text("View"), id: "reminder-share", later: String(localized: "You can confirm later under Invite to Collaborate in that session")) {
                    model.sheet = .share(r.sessionID)
                }
            }
        case .pageAsk(let id):
            if let a = model.pageAsks.first(where: { $0.id == id }) {
                card("globe", title: Text("\(personName(viewerPerson(a.viewer))) asks to view what you shared"), detail: title(a.page.sessionID),
                     go: Text("View"), id: "reminder-page", later: String(localized: "You can answer later under Share in that session")) {
                    model.sheet = .publish(a.page.sessionID)
                }
            }
        case .shareInvite(let id):
            if let i = model.sharing.invitesForMe.first(where: { $0.offerID == id }) {
                card("envelope", title: Text("\(personName(i.sharer)) invited you to collaborate on a session"), detail: Text("They confirm after you accept"),
                     go: Text("View"), id: "reminder-invite", later: String(localized: "The link in the invitation email opens it too")) {
                    model.sheet = .acceptShare(i.link)
                }
            }
        case .expiring(let id, _):
            if let c = model.clients.first(where: { $0.grantID == id }) {
                let days = c.daysLeft(now: model.now)
                card("clock", .orange, title: Text("Access for “\(c.label)”"), detail: days == 0 ? Text("Expires today") : Text("Expires in \(days) days"),
                     go: Text("Renew…"), id: "reminder-grant", later: String(localized: "You can renew it later in Settings › Access")) {
                    model.sheet = .renew(id)
                }
            }
        case .demo:
            card("play", title: Text("Explore Hermesh"), go: Text("Run Demo Task"), id: "run-demo-task") { model.runDemoTask() }
        case .guide:
            if let step {
                card("checklist", title: Text("Get Started"), detail: Text(step.title), go: Text("Continue"), id: "get-started", later: inSettings) {
                    putOff()
                    guide = Guide.on
                }
            }
        case .herOff:
            card(title: Text("Her isn’t on"), detail: Text("She runs on a computer of yours and leads these agents for you"), go: Text("Open"), id: "her-off", later: inSettings) {
                putOff()
                model.open(.her)
            }
        case .notificationsOff:
            card("bell.slash", title: Text("Notifications are off"), detail: Text("You’ll see requests and questions only while Hermesh is open."),
                 go: Text("Turn On…"), id: "notifications-off", later: inSettings) {
                putOff()
                if let url = URL(string: UIApplication.openNotificationSettingsURLString) { UIApplication.shared.open(url) }
            }
        case .onlyInUse:
            card("bell.and.waves.left.and.right", title: Text("\(UIDevice.current.model) can stay quiet while you use your Mac"), detail: Text("It notifies you once you leave the Mac."),
                 go: Text("Take a Look"), id: "only-in-use", later: inSettings) {
                putOff()
                model.accountPresented = true
                model.accountPath = [.notifications]
            }
        case .secondDevice:
            card("iphone.gen3", title: Text("Only this iPhone can approve"), detail: Text("If you lose it, you’ll set up again and pair your machines and agents again."),
                 go: Text("Add Another…"), id: "second-device", later: inSettings) {
                putOff()
                model.sheet = .addDevice
            }
        }
    }

    private var inSettings: String { String(localized: "You can find it later in Settings") }

    private func putOff() { model.putOff[reminder.id] = .now }

    private func title(_ sessionID: String) -> Text? {
        model.session(sessionID).map { Text(verbatim: $0.displayTitle) }
    }

    /// A card's parts: a symbol (none: Her's cat), a title and a line under it, and what tapping it does, in a word.
    private func card(_ symbol: String = "", _ tint: Color = .accentColor, title: Text, detail: Text? = nil, go: Text, id: String, later: String,
                      open: @escaping () -> Void) -> some View {
        card(symbol, tint, title: title, detail: detail, go: go, id: id, open: open) {
            putOff()
            model.show(later)
        }
    }

    private func card(_ symbol: String = "", _ tint: Color = .accentColor, title: Text, detail: Text? = nil, go: Text, id: String,
                      open: @escaping () -> Void, close: (() -> Void)? = nil) -> some View {
        let shape = RoundedRectangle(cornerRadius: 22, style: .continuous)
        return Button(action: open) {
            HStack(spacing: 11) {
                (symbol.isEmpty ? Image(uiImage: herCatUIImage) : Image(systemName: symbol))
                    .font(.system(size: 16, weight: .medium)).foregroundStyle(tint)
                    .frame(width: 32, height: 32)
                    .background(tint.opacity(0.12), in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                VStack(alignment: .leading, spacing: 2) {
                    title.font(.subheadline.weight(.semibold)).lineLimit(2).padding(.trailing, close == nil ? 0 : 22) // clear of the cross
                    let go = go.fontWeight(.medium).foregroundStyle(.tint)
                    // At the end of the line, else under it.
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 10) {
                            if let detail {
                                detail.foregroundStyle(.secondary).lineLimit(1)
                                Spacer(minLength: 0)
                            }
                            go
                        }
                        VStack(alignment: .leading, spacing: 3) {
                            if let detail { detail.foregroundStyle(.secondary).lineLimit(2) }
                            go
                        }
                    }
                    .font(.footnote)
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(12)
            .background(Color(.menuBackground), in: shape)
            .overlay { shape.strokeBorder(Color.primary.opacity(0.1), lineWidth: 0.5) }
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier(id)
        .overlay(alignment: .topTrailing) {
            if let close {
                Button(action: close) {
                    Image(systemName: "xmark").font(.system(size: 10, weight: .semibold)).foregroundStyle(.tertiary)
                        .frame(width: 44, height: 40).contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Close")
                .accessibilityIdentifier("\(id)-close")
            }
        }
        .shadow(color: .black.opacity(0.11), radius: 11, y: 6)
    }
}
