package io.hermesh.android.main

import android.content.Context
import android.content.Intent
import android.provider.Settings
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import hermesh.identity.v1.Identity
import hermesh.machine.v1.Machine.MachineProblemKind
import io.hermesh.android.AppModel
import io.hermesh.android.AppPrefs
import io.hermesh.android.Guide
import io.hermesh.android.LocalModel
import io.hermesh.android.Notifications
import io.hermesh.android.Root
import io.hermesh.android.SheetKind
import io.hermesh.android.links.body
import io.hermesh.android.links.byteText
import io.hermesh.android.links.severe
import io.hermesh.android.links.title
import io.hermesh.android.pageAsks
import io.hermesh.android.personName
import io.hermesh.android.shareRequestsHere
import io.hermesh.android.sheets.PairingText
import io.hermesh.android.ui.Palette
import io.hermesh.android.ui.Rounded
import io.hermesh.android.ui.Sym
import io.hermesh.android.ui.T
import io.hermesh.android.ui.Type
import io.hermesh.android.ui.colors
import io.hermesh.android.ui.glass
import io.hermesh.android.ui.tap
import io.hermesh.android.ui.weight
import io.hermesh.android.viewerPerson
import io.hermesh.her.herEnvironments
import io.hermesh.kit.L
import io.hermesh.sessions.Reminder
import io.hermesh.sessions.dateOf
import io.hermesh.sessions.displayTitle
import io.hermesh.sessions.reminders
import java.time.Instant

/**
 * The menu's reminders (docs/environments.md), over the account (RemindersView.swift): what waits for the owner that no
 * session's row shows, then the guides. One card is in front, the others behind it, so they take one card's height
 * however many there are; with more than one, the line over them lists them all. Under them, the account's row.
 */
@Composable
fun RemindersView(modifier: Modifier = Modifier, onHeight: (Int) -> Unit = {}, account: @Composable () -> Unit = {}) {
    val model = LocalModel.current
    val context = LocalContext.current
    val palette = colors
    val resumed = LocalLifecycleOwner.current.lifecycle.currentStateFlow.collectAsState().value.isAtLeast(Lifecycle.State.RESUMED)
    var notificationsOff by remember { mutableStateOf(false) }
    var opened by remember { mutableStateOf(false) }
    val step = if (guideLater()) GuideStep.next(model) else null
    val list = reminders(
        model.pairings.map { it.code }, model.machines, model.shareRequestsHere.map { it.offerId }, model.pageAsks.map { it.viewer.viewerId },
        model.sharing.invitesForMeList.map { it.offerId }, model.expiringClients.map { it.grantId to (dateOf(it.expiresAt) ?: Instant.EPOCH) },
        guides(model, step, notificationsOff), model.putOff, demo = model.isDemo,
    )
    val cards = list.mapNotNull { card(it, step, model, context, palette) }
    // A phone on its side has too little height for a card and some sessions both: it is the sessions', and the line
    // stands alone, in the account's row, until it lists them.
    val low = LocalConfiguration.current.screenHeightDp < 500
    val line = cards.size > 1 || low && cards.isNotEmpty()
    val aside = line && low && !opened

    LaunchedEffect(resumed) { if (resumed && !model.isDemo) notificationsOff = !Notifications.allowed() }
    val listable = line && (model.drawerOpen || model.menuInView)
    LaunchedEffect(listable) { if (!listable) opened = false }
    // The guide's steps were done elsewhere (the Mac, the menus): it is gone for good.
    val over = guideLater() && step == null
    LaunchedEffect(over) { if (over) AppPrefs.set(Guide.KEY, Guide.DONE) }

    Column(modifier.fillMaxWidth()) {
        Column(Modifier.weight(1f, fill = false).onSizeChanged { onHeight(it.height) }.testTag("reminders")) {
            if (line && !aside) Line(cards.size, opened) { opened = !opened }
            AnimatedContent(
                line && opened,
                transitionSpec = { fadeIn(tween(200)) togetherWith fadeOut(tween(120)) using SizeTransform(clip = false) },
                contentAlignment = Alignment.BottomCenter, label = "reminders",
            ) { all -> if (all) All(cards) else if (!low) Stack(cards) }
        }
        Row(Modifier.padding(start = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
            account()
            if (aside) Line(cards.size, opened, aside = true) { opened = true }
        }
    }
}

/** How many there are; tapped, it lists them, and stacks them again. In the account's row it is a button, as the one there. */
@Composable
private fun Line(count: Int, opened: Boolean, aside: Boolean = false, toggle: () -> Unit) {
    val turn by animateFloatAsState(if (opened) 180f else 0f, tween(300), label = "chevron")
    Row(
        (if (aside) Modifier.height(44.dp).glass() else Modifier).tap(id = "reminders-all", onClick = toggle)
            .semantics { stateDescription = if (opened) L("Expanded") else L("Collapsed") }
            .padding(if (aside) PaddingValues(horizontal = 14.dp) else PaddingValues(start = 26.dp, end = 26.dp, top = 14.dp, bottom = 8.dp)),
        horizontalArrangement = Arrangement.spacedBy(5.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        val style = Type.caption.weight(FontWeight.Medium)
        T(L("Reminders"), style = style, color = colors.secondaryLabel)
        T("$count", style = style.copy(fontFeatureSettings = "tnum"), color = colors.secondaryLabel)
        Sym("chevron.up", 14.dp, Modifier.rotate(turn), color = colors.secondaryLabel)
    }
}

/** The card in front, and the edges of the ones behind it. */
@Composable
private fun Stack(cards: List<Card>) {
    val front = cards.firstOrNull() ?: return
    val shown = remember { mutableMapOf<String, Card>() } // what the one that leaves goes on saying
    shown[front.key] = front
    val drop = with(LocalDensity.current) { 8.dp.roundToPx() to 24.dp.roundToPx() }
    // Around each card, not around them all: one that fades is cut off at its own bounds, its shadow with it.
    val room = Modifier.padding(start = 16.dp, end = 16.dp, bottom = if (cards.size > 2) 26.dp else if (cards.size > 1) 19.dp else 12.dp)
    Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.BottomCenter) {
        if (cards.size > 2) Edge(23.dp, 14.dp, 0.5f, room)
        if (cards.size > 1) Edge(11.dp, 7.dp, 0.8f, room)
        // A card comes up from just under its place, and leaves to the side. Told apart by their ids: by the cards, made
        // anew each time, one would be moving to itself, in the background without end (its clock stands still there).
        AnimatedContent(
            front.key,
            transitionSpec = {
                slideInVertically(tween(300)) { drop.first } + fadeIn(tween(300)) togetherWith
                    slideOutHorizontally(tween(300)) { -drop.second } + fadeOut(tween(300)) using SizeTransform(clip = false)
            },
            contentAlignment = Alignment.BottomCenter, label = "reminder",
        ) { key -> Box(room) { if (key == front.key) ReminderCard(front) else ReminderCard(shown.getValue(key), leaving = true) } }
    }
}

/** Every card, one under the other; past the height of some four, they scroll. */
@Composable
private fun All(cards: List<Card>) {
    LazyColumn(
        // Faded at its ends.
        Modifier.fillMaxWidth().heightIn(max = 318.dp).graphicsLayer(compositingStrategy = CompositingStrategy.Offscreen).drawWithContent {
            drawContent()
            val top = 4.dp.toPx()
            val bottom = 20.dp.toPx()
            drawRect(Brush.verticalGradient(0f to Color.Transparent, 1f to Color.Black, endY = top), blendMode = BlendMode.DstIn)
            drawRect(Brush.verticalGradient(0f to Color.Black, 1f to Color.Transparent, startY = size.height - bottom, endY = size.height), blendMode = BlendMode.DstIn)
        },
        contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 4.dp, bottom = 20.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        items(cards, key = { it.key }) { Box(Modifier.animateItem()) { ReminderCard(it) } }
    }
}

/** The edge of a card behind the front one. */
@Composable
private fun Edge(inset: Dp, drop: Dp, opacity: Float, room: Modifier) {
    val shape = Rounded(20.dp)
    Box(
        room.padding(horizontal = inset).fillMaxWidth().height(40.dp).offset(y = drop).alpha(opacity)
            .background(menuBackground(), shape).border(0.5.dp, colors.label.copy(alpha = 0.1f), shape),
    )
}

/** The guides that hold now; each is met once, then found in Settings. */
private fun guides(model: AppModel, step: GuideStep?, notificationsOff: Boolean): List<Reminder> {
    if (!model.hasWorld) return emptyList()
    // Once the first machine joins, while this phone is the only device that can approve (closed on the overview, before
    // the menu had reminders: hideSecondDevice).
    val onlyDevice = !model.isDemo && !AppPrefs.bool("hideSecondDevice") && model.machines.isNotEmpty() && model.devices.size == 1 && model.devices[0].thisDevice
    return listOfNotNull(
        Reminder.Guide.takeIf { step != null }, Reminder.HerOff.takeIf { herEnvironments(model.machines).isEmpty() },
        Reminder.NotificationsOff.takeIf { notificationsOff }, Reminder.SecondDevice.takeIf { onlyDevice },
    )
}

/**
 * A reminder's card, as it was when last listed (so one that leaves keeps what it says): a symbol, a title and a line
 * under it, and what tapping it does, in a word. The cross puts it off, and says where to find it.
 */
private class Card(
    /** The reminder's id. */
    val key: String,
    /** The card's own, for tests. */
    val id: String,
    val symbol: String,
    val tint: Color,
    val title: String,
    val detail: AnnotatedString?,
    val go: String,
    val open: () -> Unit,
    val close: (() -> Unit)?,
)

/** The card of a reminder; null when what it is about is gone. */
private fun card(r: Reminder, step: GuideStep?, model: AppModel, context: Context, p: Palette): Card? {
    fun putOff() {
        model.putOff += r.id to Instant.now()
    }
    fun card(id: String, symbol: String, title: String, detail: String?, go: String, later: String, tint: Color = p.accent, open: () -> Unit) =
        Card(r.id, id, symbol, tint, title, detail?.let(::AnnotatedString), go, open) {
            putOff()
            model.show(later)
        }
    val inSettings = L("You can find it later in Settings")
    return when (r) {
        is Reminder.Pairing -> model.pairings.firstOrNull { it.code == r.code }?.let { pairing ->
            val symbol = when (pairing.kind) {
                Identity.PairingKind.PAIRING_KIND_DEVICE -> "checkmark.shield"
                Identity.PairingKind.PAIRING_KIND_MACHINE -> "desktopcomputer"
                else -> "key"
            }
            val code = buildAnnotatedString {
                val parts = L("Verification code %@", "\u0000").split("\u0000")
                append(parts[0])
                withStyle(SpanStyle(fontFamily = FontFamily.Monospace)) { append(pairing.verificationCode) }
                append(parts.getOrElse(1) { "" })
            }
            Card(r.id, "verify-pairing", symbol, p.accent, PairingText.title(pairing), code, L("Verify"), { model.sheet = SheetKind.Pairing(r.code) }) {
                model.dismissedPairings += r.code
                model.show(if (pairing.confirmed) L("Put off.") else L("Put off. Don’t approve unless the codes match."))
            }
        }
        is Reminder.Problem -> model.machines.firstOrNull { it.machineId == r.machineId }?.let { m ->
            m.status.problemsList.firstOrNull { it.kind == r.kind }?.let { problem ->
                card(
                    "reminder-problem", "exclamationmark.triangle", problem.title(m.machineName),
                    if (problem.kind == MachineProblemKind.MACHINE_PROBLEM_KIND_DISK) L("Only %@ left", byteText(problem.used)) else problem.body, L("View"),
                    later = L("You can find it later in Environments"), tint = if (problem.severe) p.red else p.orange,
                ) {
                    putOff() // opened, it is told: the machine's card there goes on saying it
                    model.shownMachine = r.machineId
                    model.open(Root.Machines)
                }
            }
        }
        is Reminder.ShareRequest -> model.shareRequestsHere.firstOrNull { it.offerId == r.offerId }?.let { request ->
            card(
                "reminder-share", "person.2", L("%@ accepted your invite and waits for you to confirm", personName(request.requester)),
                model.session(request.sessionId)?.displayTitle, L("View"), later = L("You can confirm later under Invite to Collaborate in that session"),
            ) { model.sheet = SheetKind.Share(request.sessionId) }
        }
        is Reminder.PageAsk -> model.pageAsks.firstOrNull { it.viewer.viewerId == r.viewerId }?.let { ask ->
            card(
                "reminder-page", "globe", L("%@ asks to view what you shared", personName(viewerPerson(ask.viewer))),
                model.session(ask.page.sessionId)?.displayTitle, L("View"), later = L("You can answer later under Share in that session"),
            ) { model.sheet = SheetKind.Publish(ask.page.sessionId) }
        }
        is Reminder.ShareInvite -> model.sharing.invitesForMeList.firstOrNull { it.offerId == r.offerId }?.let { invite ->
            card(
                "reminder-invite", "envelope", L("%@ invited you to collaborate on a session", personName(invite.sharer)), L("They confirm after you accept"),
                L("View"), later = L("The link in the invitation email opens it too"),
            ) { model.sheet = SheetKind.AcceptShare(invite.link) }
        }
        is Reminder.Expiring -> model.clients.firstOrNull { it.grantId == r.grantId }?.let { c ->
            val days = c.daysLeft(model.now)
            card(
                "reminder-grant", "clock", L("Access for “%@”", c.label), if (days == 0) L("Expires today") else L("Expires in %lld days", days), L("Renew…"),
                later = L("You can renew it later in Settings › Access"), tint = p.orange,
            ) { model.sheet = SheetKind.Renew(r.grantId) }
        }
        Reminder.Demo -> Card(r.id, "run-demo-task", "play", p.accent, L("Explore Hermesh"), null, L("Run Demo Task"), { model.runDemoTask() }, close = null)
        Reminder.Guide -> step?.let {
            card("get-started", "checklist", L("Get Started"), it.title, L("Continue"), later = inSettings) {
                putOff()
                AppPrefs.set(Guide.KEY, Guide.ON)
            }
        }
        Reminder.HerOff -> card("her-off", "hermesh.cat", L("Her isn’t on"), L("She runs on a computer of yours and leads these agents for you"), L("Open"), later = inSettings) {
            putOff()
            model.open(Root.Her)
        }
        Reminder.NotificationsOff -> card(
            "notifications-off", "bell.slash", L("Notifications are off"), L("You’ll see requests and questions only while Hermesh is open."), L("Turn On…"), later = inSettings,
        ) {
            putOff()
            context.startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        }
        Reminder.SecondDevice -> card(
            "second-device", "iphone.gen3", L("Only this iPhone can approve"), L("If you lose it, you’ll set up again and pair your machines and agents again."), L("Add Another…"), later = inSettings,
        ) {
            putOff()
            model.sheet = SheetKind.AddDevice
        }
    }
}

/** One that is leaving takes no taps: they are meant for what comes in its place. */
@Composable
private fun ReminderCard(c: Card, leaving: Boolean = false) {
    val shape = Rounded(22.dp)
    val shade = Color.Black.copy(alpha = 0.3f)
    Box(
        Modifier.fillMaxWidth().shadow(8.dp, shape, ambientColor = shade, spotColor = shade)
            .background(menuBackground(), shape).border(0.5.dp, colors.label.copy(alpha = 0.1f), shape),
    ) {
        Row(
            Modifier.fillMaxWidth().tap(!leaving, c.id, onClick = c.open).semantics(mergeDescendants = true) {}.padding(12.dp),
            horizontalArrangement = Arrangement.spacedBy(11.dp), verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.size(32.dp).background(c.tint.copy(alpha = 0.12f), Rounded(9.dp)), contentAlignment = Alignment.Center) { Sym(c.symbol, 19.dp, color = c.tint) }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                T(c.title, Modifier.padding(end = if (c.close == null) 0.dp else 22.dp), style = Type.subheadline.weight(FontWeight.SemiBold), maxLines = 2) // clear of the cross
                Line(c.detail, c.go)
            }
        }
        if (c.close != null) {
            Box(Modifier.align(Alignment.TopEnd).size(44.dp, 40.dp).tap(!leaving, "${c.id}-close", L("Close"), onClick = c.close), contentAlignment = Alignment.Center) {
                Sym("xmark", 14.dp, color = colors.tertiaryLabel)
            }
        }
    }
}

/** The line under a card's title, and what a tap does: at the line's end, else under it. */
@Composable
private fun Line(detail: AnnotatedString?, go: String) {
    Layout({
        T(go, style = Type.footnote.weight(FontWeight.Medium), color = colors.accent, maxLines = 1)
        if (detail != null) T(detail, style = Type.footnote, color = colors.secondaryLabel, maxLines = 2)
    }) { parts, c ->
        val action = parts[0].measure(c.copy(minWidth = 0))
        val line = parts.getOrNull(1) ?: return@Layout layout(action.width, action.height) { action.place(0, 0) }
        val room = c.maxWidth - action.width - 10.dp.roundToPx()
        val beside = line.maxIntrinsicWidth(Constraints.Infinity) <= room
        val text = line.measure(Constraints(maxWidth = if (beside) room else c.maxWidth))
        val under = text.height + 3.dp.roundToPx()
        layout(c.maxWidth, if (beside) maxOf(text.height, action.height) else under + action.height) {
            text.place(0, 0)
            if (beside) action.place(c.maxWidth - action.width, 0) else action.place(0, under)
        }
    }
}
