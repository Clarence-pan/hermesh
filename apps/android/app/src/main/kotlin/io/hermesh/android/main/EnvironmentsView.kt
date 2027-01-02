package io.hermesh.android.main

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import hermesh.local.v1.Local
import hermesh.machine.v1.Machine.MachineProblemKind
import io.hermesh.android.AppModel
import io.hermesh.android.LocalModel
import io.hermesh.android.Route
import io.hermesh.android.SheetKind
import io.hermesh.android.her.HerSmallCat
import io.hermesh.android.links.TrustedMark
import io.hermesh.android.links.byteText
import io.hermesh.android.links.hasRemoteDesktop
import io.hermesh.android.links.severe
import io.hermesh.android.links.short
import io.hermesh.android.platformText
import io.hermesh.android.ui.AgentLogo
import io.hermesh.android.ui.BadgeSize
import io.hermesh.android.ui.EnvironmentBadge
import io.hermesh.android.ui.Page
import io.hermesh.android.ui.PageLoader
import io.hermesh.android.ui.Rounded
import io.hermesh.android.ui.RunningWaveDots
import io.hermesh.android.ui.Sym
import io.hermesh.android.ui.T
import io.hermesh.android.ui.Type
import io.hermesh.android.ui.colors
import io.hermesh.android.ui.environmentSpokenState
import io.hermesh.android.ui.environmentState
import io.hermesh.android.ui.tap
import io.hermesh.android.ui.weight
import io.hermesh.kit.L
import io.hermesh.sessions.EnvironmentConnectionState
import io.hermesh.sessions.LinkMap
import io.hermesh.sessions.MapEnvironment
import io.hermesh.sessions.MapSender
import io.hermesh.sessions.TeamState
import io.hermesh.sessions.agentTitle
import io.hermesh.sessions.agoText
import io.hermesh.sessions.dateOf
import io.hermesh.sessions.isActive
import io.hermesh.sessions.linkMap
import io.hermesh.sessions.sessionsThrough
import io.hermesh.sessions.teamState
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** The page's items before its cards: the map, and the cards' heading. */
private const val BEFORE_CARDS = 2

/**
 * The environments (docs/environments.md), from the account menu (EnvironmentsView.swift): the link map of who may use
 * which one, with a line for each session that has not finished; under it a card for every environment, or, a node of
 * the map picked, the sessions through it. All of it is what the phone already holds: it asks for nothing. Pairing is
 * in the bar's +.
 */
@Composable
fun EnvironmentsView() {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    val list = rememberLazyListState()
    val resumed = LocalLifecycleOwner.current.lifecycle.currentStateFlow.collectAsState().value.isAtLeast(Lifecycle.State.RESUMED)
    // The node of the map picked.
    var picked by remember { mutableStateOf<String?>(null) }
    // The machine a reminder led here for: its card is ringed for a moment.
    var ringed by remember { mutableStateOf<String?>(null) }
    var onScreen by remember { mutableStateOf(true) }
    DisposableEffect(Unit) {
        onScreen = true
        onDispose {
            onScreen = false
        }
    }
    val awake = onScreen && resumed && model.path.isEmpty() && model.sheet == null && !model.accountPresented && !model.drawerOpen

    val team = teamState(model.sessions, requests = 0)
    val map = linkMap(
        model.clients.filter { !it.revoked }.map { MapSender(it.clientId, model.senderName(it.clientId)) },
        model.machines.map { m ->
            MapEnvironment(m.machineId, m.machineName, local = m.local, online = m.online || m.local, agents = m.status.agentsList.filter { it.available && !it.disabled }.map { it.name })
        },
        team, owner = L("You"),
    )
    val nodes = map.senders + map.environments
    val node = nodes.firstOrNull { it.id == picked }
    // Those online first.
    val machines = model.machines.sortedBy { !it.online }

    // A node that is gone is not picked.
    LaunchedEffect(picked != null && node == null) { if (node == null) picked = null }
    LaunchedEffect(model.shownMachine) {
        val id = model.shownMachine ?: return@LaunchedEffect
        model.shownMachine = null
        picked = null
        scope.launch {
            delay(350) // the menu closes over the page first
            show(list, id, BEFORE_CARDS + machines.indexOfFirst { it.machineId == id })
            ringed = id
            delay(2200)
            ringed = null
        }
    }

    Page(L("Environments"), state = list, leading = { MenuButton() }, trailing = { NewMenu() }, principal = RootPrincipal()) {
        if (!model.hasWorld) { // nothing kept yet: the first launch, or after joining
            item(key = "loading") { PageLoader(L("Reading your environments…")) }
            return@Page
        }
        item(key = "disk") { DiskSpaceNotice() }
        item(key = "map") {
            Box(Modifier.padding(start = 16.dp, end = 16.dp, top = 8.dp)) {
                LinkMapView(map, picked?.let { map.touched(it, team.waiting + team.failed + team.running + team.finished) }, awake, picked) { picked = it }
            }
        }
        if (node != null) {
            item(key = "through") { Through(node, team) { picked = null } }
        } else {
            item(key = "heading") { SectionHeading(L("All Environments"), Modifier.padding(start = 16.dp, end = 16.dp, top = 22.dp)) }
            items(machines, key = { it.machineId }) { EnvironmentCard(it, ringed == it.machineId, awake) }
            if (machines.size < 2) item(key = "add") { Add() }
        }
        item(key = "end") { Spacer(Modifier.height(40.dp)) }
    }
}

/** Scrolls to a card, unless all of it is in view. */
private suspend fun show(list: LazyListState, id: String, index: Int) {
    val view = list.layoutInfo
    val card = view.visibleItemsInfo.firstOrNull { it.key == id }
    val inView = card != null && card.offset >= 0 && card.offset + card.size <= view.viewportEndOffset - view.afterContentPadding
    if (!inView) list.animateScrollToItem(index)
}

/** With one environment or none, the way to add another. */
@Composable
private fun Add() {
    val model = LocalModel.current
    val shape = Rounded(26.dp)
    Column(
        Modifier.padding(start = 16.dp, end = 16.dp, top = 10.dp).fillMaxWidth().clip(shape).border(1.dp, colors.tertiaryLabel, shape)
            .tap(id = "environments-add") { model.sheet = SheetKind.AddMachine }.padding(horizontal = 18.dp, vertical = 16.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
            Sym("plus", 17.dp, color = colors.accent)
            T(L("Add Environment…"), style = Type.callout.weight(FontWeight.SemiBold), color = colors.accent)
        }
        T(L("Agents use Claude Code and Codex on it."), style = Type.footnote, color = colors.secondaryLabel)
    }
}

/** Every session through the node picked, in place of the cards. */
@Composable
private fun Through(node: LinkMap.Node, team: TeamState, showAll: () -> Unit) {
    val model = LocalModel.current
    val list = sessionsThrough(node.id, team)
    Column(Modifier.padding(start = 16.dp, end = 16.dp, top = 22.dp).testTag("through"), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SectionHeading(L("Sessions through %@", node.title)) {
            val m = model.machines.firstOrNull { it.showsScreen && LinkMap.environment(it.machineId) == node.id }
            if (m != null) {
                Row(
                    Modifier.padding(end = 16.dp).tap(id = "through-remote-desktop") { model.openRemoteDesktop(m) },
                    horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically,
                ) {
                    Sym("display", 15.dp, color = colors.accent)
                    T(L("Remote Desktop"), style = Type.footnote, color = colors.accent)
                }
            }
            T(L("Show All"), Modifier.tap(id = "show-all", onClick = showAll), style = Type.footnote, color = colors.accent)
        }
        SectionCard {
            if (list.isEmpty()) {
                Box(Modifier.fillMaxWidth().heightIn(min = 44.dp).padding(horizontal = 16.dp), contentAlignment = Alignment.CenterStart) {
                    T(L("No sessions yet"), style = Type.body, color = colors.secondaryLabel)
                }
            }
            list.forEachIndexed { i, s ->
                if (i > 0) RowDivider()
                SessionRow(s, doing = true) { model.openSession(s.sessionId) }
            }
        }
    }
}

/** Remote Desktop can be opened there now. */
private val Local.Machine.showsScreen: Boolean get() = !local && online && hasRemoteDesktop

/**
 * An environment on the page: what it is and how it stands; under a line, what it runs (its coding agents, and Her
 * where she runs), how this phone reaches it, and what is left on its disk. It opens the environment's page.
 */
@Composable
private fun EnvironmentCard(m: Local.Machine, ringed: Boolean, awake: Boolean) {
    val model = LocalModel.current
    val shape = Rounded(26.dp)
    val ring by animateFloatAsState(if (ringed) 1f else 0f, tween(300), label = "ring")
    Box(
        Modifier.padding(start = 16.dp, end = 16.dp, top = 10.dp).fillMaxWidth().clip(shape).background(colors.secondaryGroupedBackground)
            .then(if (ring > 0) Modifier.border(1.5.dp, colors.accent.copy(alpha = ring), shape) else Modifier),
    ) {
        Column(
            Modifier.fillMaxWidth().tap(id = "machine-${m.machineName}") { model.push(Route.Machine(m.machineId)) }.semantics(mergeDescendants = true) {}
                .padding(start = 16.dp, end = 16.dp, top = 14.dp),
        ) {
            Head(m, awake, Modifier.padding(end = if (m.showsScreen) 49.dp else 0.dp, bottom = 12.dp))
            RowDivider(0)
            Foot(m)
        }
        if (m.showsScreen) {
            Box( // in the middle of the badge
                Modifier.align(Alignment.TopEnd).padding(end = 12.dp, top = 18.dp).size(44.dp)
                    .tap(id = "remote-desktop-${m.machineName}", label = L("Remote Desktop")) { model.openRemoteDesktop(m) },
                contentAlignment = Alignment.Center,
            ) {
                Box(Modifier.size(36.dp).background(colors.tertiaryFill, CircleShape), contentAlignment = Alignment.Center) { Sym("display", 19.dp, color = colors.accent) }
            }
        }
    }
}

@Composable
private fun Head(m: Local.Machine, awake: Boolean, modifier: Modifier) {
    val model = LocalModel.current
    val platform = platformText(model.providerMachine(m).status.platform)
    val problem = if (m.online) m.status.problemsList.firstOrNull() else null
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(13.dp), verticalAlignment = Alignment.CenterVertically) {
        EnvironmentBadge(m, BadgeSize.XL, tiled = true, paused = !awake)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(5.dp), verticalAlignment = Alignment.CenterVertically) {
                T(m.machineName, Modifier.weight(1f, fill = false).alpha(if (m.online) 1f else 0.5f), style = Type.body.weight(FontWeight.SemiBold), maxLines = 1)
                if (model.devices.any { it.machineId == m.machineId }) TrustedMark()
            }
            if (platform.isNotEmpty()) T(platform, style = Type.footnote, color = colors.secondaryLabel)
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                val state = stateText(model, m)
                val style = Type.footnote.copy(fontFeatureSettings = "tnum")
                if (problem != null) {
                    val color = if (problem.severe) colors.red else colors.orange
                    Sym("exclamationmark.triangle", 15.dp, color = color)
                    T(
                        buildAnnotatedString {
                            withStyle(SpanStyle(color = color)) { append(problem.short) }
                            append(" · $state")
                        },
                        style = style, color = colors.secondaryLabel,
                    )
                } else {
                    if (m.online && model.sessions.any { it.machineId == m.machineId && it.isActive }) RunningWaveDots(compact = true, paused = !awake)
                    T(state, style = style, color = colors.secondaryLabel)
                }
            }
        }
    }
}

/** Whether it answers, and how much runs there: what its badge's dot says, in words. */
private fun stateText(model: AppModel, m: Local.Machine): String {
    val running = model.runningTasksCount(m)
    return when (model.environmentState(m)) {
        EnvironmentConnectionState.Online, EnvironmentConnectionState.Slow -> if (running > 0) L("%lld running", running) else L("Online")
        EnvironmentConnectionState.Unreachable -> L("Not responding")
        EnvironmentConnectionState.Offline -> when {
            model.machineUpdatePhase(m) != null -> L("Updating…")
            else -> L("Last online %@", (if (m.hasLastSeen()) dateOf(m.lastSeen) else null)?.let { agoText(it, model.now) } ?: L("a long time ago"))
        }
        EnvironmentConnectionState.Connecting, EnvironmentConnectionState.Paused -> model.environmentSpokenState(m)
    }
}

@Composable
private fun Foot(m: Local.Machine) {
    val style = Type.caption.copy(fontFeatureSettings = "tnum")
    val facts: @Composable () -> Unit = {
        if (m.online) {
            reach(m)?.let { T(it, style = style, color = colors.secondaryLabel, maxLines = 1) }
            if (m.status.diskFreeBytes > 0) {
                val low = m.status.problemsList.any { it.kind == MachineProblemKind.MACHINE_PROBLEM_KIND_DISK }
                T(L("%@ free", byteText(m.status.diskFreeBytes)), style = style, color = if (low) colors.orange else colors.secondaryLabel, maxLines = 1)
            }
        } else {
            T(L("They’ll appear once it reconnects"), style = style, color = colors.secondaryLabel, maxLines = 1)
        }
    }
    // In the largest text sizes its parts go one under the other.
    if (LocalDensity.current.fontScale >= 1.5f) {
        Column(Modifier.fillMaxWidth().padding(vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Agents(m, Modifier)
            facts()
        }
    } else {
        Row(Modifier.fillMaxWidth().padding(vertical = 10.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
            Agents(m, Modifier.weight(1f))
            facts()
        }
    }
}

/** The coding agents it can run, faint while not signed in, as many as fit on the line; then Her, where she runs. */
@Composable
private fun Agents(m: Local.Machine, modifier: Modifier) {
    val list = LocalModel.current.providerMachine(m).status.agentsList.filter { it.available && !it.disabled }
    val her = L("Her runs here")
    Row(modifier.alpha(if (m.online) 1f else 0.5f), horizontalArrangement = Arrangement.spacedBy(5.dp), verticalAlignment = Alignment.CenterVertically) {
        FlowRow(
            Modifier.weight(1f, fill = false).height(18.dp).clipToBounds().clearAndSetSemantics { contentDescription = list.joinToString(", ") { agentTitle(it.name) } },
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) { for (a in list) AgentLogo(a.name, 18.dp, Modifier.alpha(if (a.loggedIn) 1f else 0.35f)) }
        if (m.her.enabled) Box(Modifier.semantics { contentDescription = her }) { HerSmallCat(19.dp) }
    }
}

/** How this phone reaches it: over which path and how fast; nothing until a tunnel is up. */
private fun reach(m: Local.Machine): String? {
    val t = m.tunnel
    if (t.path.isEmpty() || t.path == "local") return null
    val path = herPathLabel(t.path.replace("quic_", "direct_"))
    return if (t.rttMs > 0) "$path · ${t.rttMs} ms" else path
}
