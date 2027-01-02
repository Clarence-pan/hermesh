// The environments (docs/environments.md), from the account menu, mirroring iOS EnvironmentsView.swift: the link map of
// who may use which one, with a line for each session that has not finished; under it a card for every environment, or,
// a node of the map picked, the sessions through it. Pairing is in the bar's +.

import {
  AgentLogoView,
  EnvironmentBadgeView,
  HermeshMarkView,
  HermeshPalette,
  HermeshSymbol,
  HerSmallCatView,
  hexWithAlpha,
  LIGHT_PALETTE,
  MovingMarkView,
  RunningWaveDotsView,
  triggerLightHaptic,
  TrustedShieldGlyphView,
} from '../design/Theme';
import {
  EnvironmentAgentDto,
  EnvironmentCardDto,
  L,
  LinkMapBezierDto,
  LinkMapDto,
  LinkMapEdgeDto,
  LinkMapNodeDto,
  MachineDto,
  SCRATCH_PROJECT,
  SessionCardDto,
  sessionsL,
  WorldSnapshotDto,
} from '../gen/hermesh_sdk';
import { AppStore, createRouteEntry, createSheetEntry } from '../model/AppModel';
import {
  formatPlatformLabel,
  launchRemoteDesktopForMachine,
  machineSupportsRemoteDesktop,
} from './EnvironmentsGrantsAccountView';

interface BezierPoint2D {
  x: number;
  y: number;
}

/** A row of the page's cards: one of them, or two side by side on a wide page. */
interface CardRowSpec {
  key: string;
  cells: Array<string>;
}

/** The cell with the way to add an environment, among the machines' ids. */
const ADD_CELL: string = '+';

/** Wide enough for two cards side by side. */
const TWO_COLUMNS_VP: number = 640;

const EMPTY_MAP: LinkMapDto = {
  widthVp: 340,
  heightVp: 132,
  hubX: 170,
  hubY: 56,
  hubRadius: 25,
  anyAtWork: false,
  pickedNodeId: '',
  pickedNodeTitle: '',
  senders: [],
  environments: [],
  nodes: [],
  edges: [],
  filteredSessionIds: [],
};

const EMPTY_CARD: EnvironmentCardDto = {
  machineId: '',
  name: '',
  platform: '',
  online: false,
  trusted: false,
  atWork: false,
  state: '',
  problem: '',
  problemSevere: false,
  agents: [],
  agentNames: '',
  her: false,
  reach: '',
  diskFree: '',
  diskLow: false,
};

function formatSessionPlaceLine(projectId: string, machineName: string): string {
  const projLabel: string =
    projectId === SCRATCH_PROJECT ? L('Temporary Workspace') : projectId.trim();
  if (projLabel.length > 0 && machineName.trim().length > 0) {
    return `${projLabel} · ${machineName}`;
  }
  if (projLabel.length > 0) {
    return projLabel;
  }
  return machineName;
}

function formatTimerClock(totalSeconds: number): string {
  const safe: number = Math.max(0, Math.floor(totalSeconds));
  const hrs: number = Math.floor(safe / 3600);
  const mins: number = Math.floor((safe % 3600) / 60);
  const secs: number = safe % 60;
  const secStr: string = secs < 10 ? `0${secs}` : `${secs}`;
  if (hrs > 0) {
    const minStr: string = mins < 10 ? `0${mins}` : `${mins}`;
    return `${hrs}:${minStr}:${secStr}`;
  }
  return `${mins}:${secStr}`;
}

function evalCubicBezier(curve: LinkMapBezierDto, t: number): BezierPoint2D {
  const u: number = 1 - t;
  const tt: number = t * t;
  const uu: number = u * u;
  const uuu: number = uu * u;
  const ttt: number = tt * t;
  const x: number =
    uuu * curve.fromX + 3 * uu * t * curve.c1X + 3 * u * tt * curve.c2X + ttt * curve.toX;
  const y: number =
    uuu * curve.fromY + 3 * uu * t * curve.c1Y + 3 * u * tt * curve.c2Y + ttt * curve.toY;
  const pt: BezierPoint2D = { x: x, y: y };
  return pt;
}

function evalWayPoint(toHub: LinkMapBezierDto, fromHub: LinkMapBezierDto, phase: number): BezierPoint2D {
  const clamped: number = Math.max(0, Math.min(1, phase));
  if (clamped < 0.46) {
    return evalCubicBezier(toHub, clamped / 0.46);
  }
  if (clamped <= 0.54) {
    const k: number = (clamped - 0.46) / 0.08;
    const pt: BezierPoint2D = {
      x: toHub.toX + (fromHub.fromX - toHub.toX) * k,
      y: toHub.toY + (fromHub.fromY - toHub.toY) * k,
    };
    return pt;
  }
  return evalCubicBezier(fromHub, (clamped - 0.54) / 0.46);
}

function findMachine(machineId: string): MachineDto | null {
  const machines: Array<MachineDto> = AppStore.instance.world.machines;
  for (let i: number = 0; i < machines.length; i++) {
    if (machines[i].machineId === machineId) {
      return machines[i];
    }
  }
  return null;
}

/** Remote Desktop can be opened there now. */
function showsScreen(m: MachineDto | null): boolean {
  return m !== null && m.online && machineSupportsRemoteDesktop(m);
}

function openRemoteDesktop(machineId: string): void {
  const m: MachineDto | null = findMachine(machineId);
  if (m !== null) {
    triggerLightHaptic();
    launchRemoteDesktopForMachine(m);
  }
}

@Component
export struct EnvironmentsPane {
  @Prop @Watch('refresh') world: WorldSnapshotDto = AppStore.instance.world;
  @Prop @Watch('drawLinkMapCanvas') palette: HermeshPalette = LIGHT_PALETTE;

  @State syncText: string = AppStore.instance.syncText;
  @State syncOffline: boolean = AppStore.instance.syncOffline;
  @State hideMenuButton: boolean =
    AppStore.instance.isSidebarExpanded() || AppStore.instance.isRailVisible();
  @State attentionCount: number = AppStore.instance.attentionCount();
  @State plusMenuOpen: boolean = false;

  @State map: LinkMapDto = EMPTY_MAP;
  @State pickedNodeId: string = '';
  @State linkMapWidthVp: number = EMPTY_MAP.widthVp;
  @State cards: Array<EnvironmentCardDto> = [];
  /** The machine a reminder led here for: its card is ringed for a moment. */
  @State ringedMachineId: string = '';
  @State nowEpochSec: number = Math.floor(Date.now() / 1000);

  private linkCanvasSettings: RenderingContextSettings = new RenderingContextSettings(true);
  private linkCanvasCtx: CanvasRenderingContext2D = new CanvasRenderingContext2D(this.linkCanvasSettings);
  private linkCanvasReady: boolean = false;
  private pageScroller: Scroller = new Scroller();
  private cometClockSec: number = 0;
  private cometIntervalId: number = -1;
  private clockIntervalId: number = -1;
  private ringTimerId: number = -1;
  private unsubscribeStore: (() => void) | null = null;

  aboutToAppear(): void {
    this.refresh();
    this.unsubscribeStore = AppStore.instance.subscribe(() => {
      this.refresh();
    });
    this.cometIntervalId = setInterval(() => {
      if (this.map.anyAtWork) {
        this.cometClockSec += 0.04;
        this.drawLinkMapCanvas();
      }
    }, 40);
    this.clockIntervalId = setInterval(() => {
      if (this.map.pickedNodeId.length > 0) {
        this.nowEpochSec = Math.floor(Date.now() / 1000);
      }
    }, 1000);
  }

  aboutToDisappear(): void {
    if (this.unsubscribeStore !== null) {
      this.unsubscribeStore();
      this.unsubscribeStore = null;
    }
    clearInterval(this.cometIntervalId);
    clearInterval(this.clockIntervalId);
    clearTimeout(this.ringTimerId);
  }

  refresh(): void {
    const s: AppStore = AppStore.instance;
    this.syncText = s.syncText;
    this.syncOffline = s.syncOffline;
    this.hideMenuButton = s.isSidebarExpanded() || s.isRailVisible();
    this.attentionCount = s.attentionCount();
    const eng = s.getEngine();
    const cards: Array<EnvironmentCardDto> = eng !== null ? eng.getEnvironmentCards() : [];
    if (JSON.stringify(cards) !== JSON.stringify(this.cards)) {
      this.cards = cards;
    }
    this.refreshMap();
    this.ringShownMachine();
  }

  private refreshMap(): void {
    const eng = AppStore.instance.getEngine();
    let map: LinkMapDto = eng !== null ? eng.getLinkMap(this.linkMapWidthVp, this.pickedNodeId) : EMPTY_MAP;
    // A node that is gone is not picked.
    if (eng !== null && this.pickedNodeId.length > 0 && map.pickedNodeId.length === 0) {
      this.pickedNodeId = '';
      map = eng.getLinkMap(this.linkMapWidthVp, '');
    }
    if (JSON.stringify(map) !== JSON.stringify(this.map)) {
      this.map = map;
    }
    this.drawLinkMapCanvas();
  }

  private pick(nodeId: string): void {
    this.pickedNodeId = nodeId;
    this.nowEpochSec = Math.floor(Date.now() / 1000);
    this.refreshMap();
  }

  /** Once the menu has closed over the page, the card a reminder led here for is in view, and ringed for a moment. */
  private ringShownMachine(): void {
    const id: string = AppStore.instance.takeShownMachine();
    if (id.length === 0) {
      return;
    }
    if (this.pickedNodeId.length > 0) {
      this.pick('');
    }
    clearTimeout(this.ringTimerId);
    this.ringTimerId = setTimeout(() => {
      this.scrollToCard(id);
      this.ringedMachineId = id;
      this.ringTimerId = setTimeout(() => {
        this.ringedMachineId = '';
      }, 2200);
    }, 350);
  }

  /** Scrolls to a card, unless all of it is in view. */
  private scrollToCard(machineId: string): void {
    try {
      const ui = this.getUIContext();
      const card = ui.getComponentUtils().getRectangleById(`environment-${machineId}`);
      const page = ui.getComponentUtils().getRectangleById('environments-page');
      const top: number = ui.px2vp(card.windowOffset.y - page.windowOffset.y);
      const bottom: number = top + ui.px2vp(card.size.height);
      if (top < 0 || bottom > ui.px2vp(page.size.height)) {
        this.pageScroller.scrollTo({
          xOffset: 0,
          yOffset: this.pageScroller.currentOffset().yOffset + top - 12,
          animation: true,
        });
      }
    } catch {
      // Not laid out: the page stays where it is.
    }
  }

  private cardById(machineId: string): EnvironmentCardDto {
    for (let i: number = 0; i < this.cards.length; i++) {
      if (this.cards[i].machineId === machineId) {
        return this.cards[i];
      }
    }
    return EMPTY_CARD;
  }

  private cardRows(): Array<CardRowSpec> {
    const cells: Array<string> = this.cards.map((c: EnvironmentCardDto) => c.machineId);
    // With one environment or none, the way to add another.
    if (cells.length < 2) {
      cells.push(ADD_CELL);
    }
    const perRow: number = this.linkMapWidthVp + 24 >= TWO_COLUMNS_VP ? 2 : 1;
    const rows: Array<CardRowSpec> = [];
    for (let i: number = 0; i < cells.length; i += perRow) {
      const row: Array<string> = cells.slice(i, i + perRow);
      while (row.length < perRow) {
        row.push('');
      }
      const spec: CardRowSpec = { key: row.join('|'), cells: row };
      rows.push(spec);
    }
    return rows;
  }

  private sessionsThroughPickedNode(): Array<SessionCardDto> {
    const out: Array<SessionCardDto> = [];
    for (let i: number = 0; i < this.map.filteredSessionIds.length; i++) {
      for (let j: number = 0; j < this.world.sessions.length; j++) {
        if (this.world.sessions[j].sessionId === this.map.filteredSessionIds[i]) {
          out.push(this.world.sessions[j]);
          break;
        }
      }
    }
    return out;
  }

  /** The machine of the node picked, when Remote Desktop can be opened there now; else "". */
  private pickedScreenMachineId(): string {
    for (let i: number = 0; i < this.map.environments.length; i++) {
      const node: LinkMapNodeDto = this.map.environments[i];
      if (node.id === this.map.pickedNodeId && showsScreen(findMachine(node.rawId))) {
        return node.rawId;
      }
    }
    return '';
  }

  private sessionStateText(s: SessionCardDto): string {
    if (s.status === 'waiting') return sessionsL('Waiting for you');
    if (s.status === 'failed') return L('Failed');
    if (s.status === 'preparing') return sessionsL('Preparing');
    if (s.status === 'queued') return sessionsL('Queued');
    if (s.status === 'crashed') return sessionsL('Crashed');
    return '';
  }

  private runningElapsedLabel(s: SessionCardDto): string {
    if (s.turnStartedAtSec <= 0) {
      return '';
    }
    return formatTimerClock(Math.max(0, this.nowEpochSec - s.turnStartedAtSec));
  }

  private hubCaptionWidthVp(map: LinkMapDto): number {
    let maxSender: number = 0;
    for (let i: number = 0; i < map.senders.length; i++) {
      if (map.senders[i].width > maxSender) maxSender = map.senders[i].width;
    }
    let maxEnv: number = 0;
    for (let i: number = 0; i < map.environments.length; i++) {
      if (map.environments[i].width > maxEnv) maxEnv = map.environments[i].width;
    }
    return Math.max(72, map.widthVp - maxSender - maxEnv - 12);
  }

  private liveMapStrokeHex(): string {
    return this.palette.isDark ? '#A7B1C7' : '#5F6B85';
  }

  private drawLinkMapCanvas(): void {
    if (!this.linkCanvasReady) {
      return;
    }
    const map: LinkMapDto = this.map;
    const ctx: CanvasRenderingContext2D = this.linkCanvasCtx;
    ctx.clearRect(0, 0, map.widthVp + 20, map.heightVp + 20);

    const liveHex: string = this.liveMapStrokeHex();

    // Radial hub glow when any edge is actively working (matching LinkMapView.swift:36-40)
    if (map.anyAtWork) {
      ctx.save();
      const glow = ctx.createRadialGradient(map.hubX, map.hubY, 4, map.hubX, map.hubY, 52);
      glow.addColorStop(0, hexWithAlpha(liveHex, 0.22));
      glow.addColorStop(1, hexWithAlpha(liveHex, 0.0));
      ctx.beginPath();
      ctx.arc(map.hubX, map.hubY, 52, 0, Math.PI * 2);
      ctx.fillStyle = glow;
      ctx.fill();
      ctx.restore();
    }

    // Cubic Bezier lines between Senders -> Hub and Hub -> Environments
    for (let i: number = 0; i < map.nodes.length; i++) {
      const n: LinkMapNodeDto = map.nodes[i];
      const c: LinkMapBezierDto = n.hubCurve;
      const baseAlpha: number = 0.13 * (n.lit ? 1.0 : 0.14);

      ctx.save();
      ctx.beginPath();
      if (n.kind === 'more') {
        ctx.setLineDash([2, 5]);
      } else {
        ctx.setLineDash([]);
      }
      ctx.strokeStyle = hexWithAlpha(this.palette.ink, baseAlpha);
      ctx.lineWidth = 1;
      ctx.moveTo(c.fromX, c.fromY);
      ctx.bezierCurveTo(c.c1X, c.c1Y, c.c2X, c.c2Y, c.toX, c.toY);
      ctx.stroke();
      ctx.restore();

      // Weighted active session curve (checks n.activeLit for focused segment opacity matching LinkMapView.swift:114)
      if (n.activeStrokeWidth > 0) {
        const segOpacity: number = n.activeLit ? 1.0 : 0.14;
        const segAlpha: number = Math.min(0.8, 0.58 + 0.06 * Math.max(0, n.activeCount - 1));
        ctx.save();
        ctx.beginPath();
        ctx.setLineDash([]);
        ctx.lineCap = 'round';
        ctx.strokeStyle = hexWithAlpha(liveHex, segOpacity * segAlpha);
        ctx.lineWidth = n.activeStrokeWidth;
        ctx.moveTo(c.fromX, c.fromY);
        ctx.bezierCurveTo(c.c1X, c.c1Y, c.c2X, c.c2Y, c.toX, c.toY);
        ctx.stroke();
        ctx.restore();
      }
    }

    // Animated comet dots along atWork & lit edges
    let atWorkIdx: number = 0;
    for (let i: number = 0; i < map.edges.length; i++) {
      const edge: LinkMapEdgeDto = map.edges[i];
      if (!edge.atWork || !edge.lit) {
        continue;
      }
      const lap: number = 4.2 + atWorkIdx * 0.6;
      atWorkIdx += 1;
      for (let comet: number = 0; comet < 2; comet++) {
        for (let tail: number = 0; tail < 4; tail++) {
          const radius: number = 2.6 - 0.32 * tail;
          const baseOp: number = tail === 0 ? 1.0 : 0.45 - 0.1 * tail;
          const rawPhase: number =
            ((((this.cometClockSec - tail * 0.05 + (comet * lap) / 2) % lap) + lap) % lap) / lap;
          let fadeOp: number = baseOp;
          if (rawPhase < 0.1) {
            fadeOp = baseOp * (rawPhase / 0.1);
          } else if (rawPhase > 0.9) {
            fadeOp = baseOp * ((1 - rawPhase) / 0.1);
          }
          const pt: BezierPoint2D = evalWayPoint(edge.toHub, edge.fromHub, rawPhase);
          ctx.save();
          ctx.beginPath();
          ctx.arc(pt.x, pt.y, radius, 0, Math.PI * 2);
          ctx.fillStyle = hexWithAlpha(liveHex, fadeOp);
          ctx.fill();
          ctx.restore();
        }
      }
    }
  }

  private isOwnerSenderNode(node: LinkMapNodeDto): boolean {
    if (node.rawId === 'owner') {
      return true;
    }
    if (node.rawId.length > 0) {
      for (let i: number = 0; i < this.world.clients.length; i++) {
        if (this.world.clients[i].clientId === node.rawId) {
          return false;
        }
      }
    }
    return node.title === L('You') || node.title === 'You';
  }

  private senderAgentId(node: LinkMapNodeDto): string {
    if (this.isSenderHerNode(node)) {
      return 'her';
    }
    if (node.rawId.length > 0 && node.rawId !== 'owner') {
      for (let i: number = 0; i < this.world.clients.length; i++) {
        const cl = this.world.clients[i];
        if (cl.clientId === node.rawId) {
          return cl.label.trim().length > 0 ? cl.label.trim() : node.title;
        }
      }
    }
    return node.title;
  }

  private isSenderHerNode(node: LinkMapNodeDto): boolean {
    if (node.rawId === 'her' || node.title === 'Her') {
      return true;
    }
    for (let i: number = 0; i < this.world.clients.length; i++) {
      if (
        this.world.clients[i].clientId === node.rawId &&
        this.world.clients[i].herMachineId.length > 0
      ) {
        return true;
      }
    }
    return false;
  }

  private machinePlatformForNode(node: LinkMapNodeDto): string {
    for (let i: number = 0; i < this.world.machines.length; i++) {
      const m: MachineDto = this.world.machines[i];
      if (m.machineId === node.rawId || m.name === node.title) {
        return m.platform.length > 0 ? m.platform : 'macos';
      }
    }
    return 'macos';
  }

  private openPlusMenuSheet(sheetKind: string): void {
    this.plusMenuOpen = false;
    AppStore.instance.openSheet(createSheetEntry(sheetKind));
  }

  private handleLinkMapAreaChange(newArea: Area): void {
    const measuredW: number = Number(newArea.width);
    if (measuredW >= 200 && Math.abs(measuredW - this.linkMapWidthVp) > 1) {
      this.linkMapWidthVp = measuredW;
      this.refreshMap();
    }
  }

  @Builder
  renderDiskAlerts() {
    Column({ space: 8 }) {
      ForEach(this.diskAlertMachines(), (m: MachineDto) => {
        Column({ space: 2 }) {
          Text(this.diskAlertTitle(m))
            .fontSize(14)
            .fontWeight(FontWeight.Medium)
            .fontColor(m.diskSeverity === 'critical' ? this.palette.danger : this.palette.warning)
          Text(m.diskSeverity === 'critical'
            ? L('New worktree creation is blocked until disk space is freed.')
            : L('Clean up old worktrees or free disk space.'))
            .fontSize(12.5)
            .fontColor(m.diskSeverity === 'critical' ? this.palette.danger : this.palette.warning)
        }
        .width('100%')
        .alignItems(HorizontalAlign.Start)
        .padding({ left: 4, right: 4, top: 4, bottom: 4 })
      }, (m: MachineDto) => m.machineId)
    }
    .width('100%')
  }

  diskAlertMachines(): MachineDto[] {
    const out: MachineDto[] = [];
    for (let i = 0; i < this.world.machines.length; i++) {
      const m = this.world.machines[i];
      if (m.diskSeverity === 'warning' || m.diskSeverity === 'critical') {
        out.push(m);
      }
    }
    return out;
  }

  diskAlertTitle(m: MachineDto): string {
    const name = m.local ? L('This computer') : m.name;
    const free = `${(m.diskFreeBytes / (1024 * 1024 * 1024)).toFixed(1)} GB`;
    const pct = `${m.diskFreePercent.toFixed(1)}%`;
    if (m.diskSeverity === 'critical') {
      return L('%@ is critically low on disk space: %@ (%@) left', name, free, pct);
    }
    return L('%@ is low on disk space: %@ (%@) left', name, free, pct);
  }

  build() {
    Stack({ alignContent: Alignment.TopEnd }) {
      Column() {
        this.renderNavigationBar()

        if (!this.world.loaded) {
          // Nothing kept yet: the first launch, or after joining.
          Column({ space: 12 }) {
            MovingMarkView({
              sizeVp: 34,
              motion: 'pulse',
              isDark: this.palette.isDark,
            })
            Text(L('Reading your environments…'))
              .fontSize(13.5)
              .fontColor(this.palette.inkSecondary)
          }
          .width('100%')
          .layoutWeight(1)
          .justifyContent(FlexAlign.Center)
        } else {
          Scroll(this.pageScroller) {
            Column({ space: 22 }) {
              // 磁盘剩余空间告警：警告与临界两级
              this.renderDiskAlerts()

              this.renderLinkMapCard()

              if (this.map.pickedNodeId.length > 0) {
                this.renderThroughNodeSection()
              } else {
                this.renderEnvironmentCards()
              }
            }
            .width('100%')
            .padding({ left: 16, right: 16, top: 6, bottom: 38 })
          }
          .id('environments-page')
          .width('100%')
          .layoutWeight(1)
          .align(Alignment.Top)
        }
      }
      .width('100%')
      .height('100%')

      // Trailing '+' Popover Menu with full-screen transparent outside-tap backdrop
      if (this.plusMenuOpen) {
        Stack({ alignContent: Alignment.TopEnd }) {
          Column()
            .width('100%')
            .height('100%')
            .onClick(() => {
              this.plusMenuOpen = false;
            })

          this.renderPlusDropdownMenu()
        }
        .width('100%')
        .height('100%')
      }
    }
    .width('100%')
    .height('100%')
    .backgroundColor(this.palette.bg)
  }

  @Builder
  renderNavigationBar() {
    Row() {
      // Leading 44x44 Menu button (hidden when sidebar expanded or rail visible)
      if (!this.hideMenuButton) {
        Stack({ alignContent: Alignment.TopEnd }) {
          Row() {
            HermeshSymbol({
              name: 'sidebar.left',
              sizeVp: 18,
              color: this.palette.ink,
            })
          }
          .width(44)
          .height(44)
          .borderRadius(22)
          .backgroundColor(this.palette.surface)
          .justifyContent(FlexAlign.Center)

          if (this.attentionCount > 0) {
            Row()
              .width(9)
              .height(9)
              .borderRadius(4.5)
              .backgroundColor(this.palette.indicatorOrange)
              .margin({ top: 2, right: 2 })
          }
        }
        .width(44)
        .height(44)
        .onClick(() => {
          triggerLightHaptic();
          AppStore.instance.setDrawerOpen(true);
        })
      } else {
        Row().width(44).height(44)
      }

      // Centered SyncLine (MovingMarkView / HermeshMarkView + text) when syncing/offline, else the title
      if (this.syncText.length > 0) {
        Row({ space: 7 }) {
          if (this.syncOffline) {
            Row() {
              HermeshMarkView({
                sizeVp: 15,
                mono: true,
                monoHex: this.palette.inkSecondary,
                isDark: this.palette.isDark,
              })
            }
            .opacity(0.45)
          } else {
            MovingMarkView({
              sizeVp: 15,
              motion: 'seq',
              mono: true,
              monoHex: this.palette.inkSecondary,
              isDark: this.palette.isDark,
            })
          }

          Text(this.syncText)
            .fontSize(13.5)
            .fontWeight(FontWeight.Regular)
            .fontColor(this.palette.inkSecondary)
            .maxLines(1)
            .textOverflow({ overflow: TextOverflow.Ellipsis })
        }
        .layoutWeight(1)
        .justifyContent(FlexAlign.Center)
        .padding({ left: 8, right: 8 })
      } else {
        Text(L('Environments'))
          .fontSize(18)
          .fontWeight(FontWeight.Bold)
          .fontColor(this.palette.ink)
          .textAlign(TextAlign.Center)
          .maxLines(1)
          .textOverflow({ overflow: TextOverflow.Ellipsis })
          .layoutWeight(1)
      }

      // Trailing 44x44 '+' menu button
      Row() {
        HermeshSymbol({
          name: 'plus',
          sizeVp: 19,
          color: this.palette.ink,
          strokeWidth: 2.0,
        })
      }
      .width(44)
      .height(44)
      .borderRadius(22)
      .backgroundColor(this.palette.surface)
      .justifyContent(FlexAlign.Center)
      .onClick(() => {
        triggerLightHaptic();
        this.plusMenuOpen = !this.plusMenuOpen;
      })
    }
    .width('100%')
    .padding({ left: 16, right: 16, top: 8, bottom: 8 })
  }

  @Builder
  renderPlusDropdownMenu() {
    Column({ space: 2 }) {
      this.renderPlusMenuItem('link', L('Connect an Agent…'), () => {
        this.openPlusMenuSheet('ConnectAgent');
      })
      Row().width('100%').height(0.5).backgroundColor(this.palette.border)
      this.renderPlusMenuItem('desktopcomputer', L('Add Environment…'), () => {
        this.openPlusMenuSheet('AddMachine');
      })
      Row().width('100%').height(0.5).backgroundColor(this.palette.border)
      this.renderPlusMenuItem('qrcode.viewfinder', L('Scan a Code…'), () => {
        this.openPlusMenuSheet('Scan');
      })
      Row().width('100%').height(0.5).backgroundColor(this.palette.border)
      this.renderPlusMenuItem('number', L('Enter a Pairing Code…'), () => {
        this.openPlusMenuSheet('EnterCode');
      })
    }
    .width(240)
    .margin({ top: 58, right: 16 })
    .backgroundColor(this.palette.isDark ? '#242429' : '#FFFFFF')
    .borderRadius(16)
    .border({ width: 0.5, color: this.palette.border })
    .shadow({ radius: 20, color: 'rgba(0, 0, 0, 0.20)', offsetX: 0, offsetY: 6 })
  }

  @Builder
  renderPlusMenuItem(symbolName: string, title: string, onTap: () => void) {
    Row({ space: 10 }) {
      Row() {
        HermeshSymbol({
          name: symbolName,
          sizeVp: 17,
          color: this.palette.inkSecondary,
        })
      }
      .width(20)
      .justifyContent(FlexAlign.Center)

      Text(title)
        .fontSize(14)
        .fontWeight(FontWeight.Medium)
        .fontColor(this.palette.ink)
        .layoutWeight(1)
    }
    .width('100%')
    .padding({ left: 14, right: 14, top: 11, bottom: 11 })
    .onClick(() => {
      triggerLightHaptic();
      onTap();
    })
  }

  @Builder
  renderLinkMapCard() {
    Column() {
      Stack({ alignContent: Alignment.TopStart }) {
        // Bezier Curves + Radial Glow + Animated Comets Canvas (exact heightVp without dead +24 bottom space)
        Canvas(this.linkCanvasCtx)
          .width('100%')
          .height(this.map.heightVp)
          .onReady(() => {
            this.linkCanvasReady = true;
            this.drawLinkMapCanvas();
          })

        // Center 50x50 Hermesh Hub Circle with HermeshMarkView + soft drop shadow
        Row() {
          HermeshMarkView({
            sizeVp: 28,
            isDark: this.palette.isDark,
          })
        }
        .width(50)
        .height(50)
        .borderRadius(25)
        .backgroundColor(this.palette.isDark ? this.palette.surfaceElevated : '#FFFFFF')
        .border({ width: 0.8, color: hexWithAlpha(this.palette.ink, 0.1) })
        .shadow({ radius: 14, color: 'rgba(0, 0, 0, 0.14)', offsetX: 0, offsetY: 2 })
        .justifyContent(FlexAlign.Center)
        .offset({ x: this.map.hubX - 25, y: this.map.hubY - 25 })
        .onClick(() => {
          triggerLightHaptic();
          this.pick('');
        })

        // Center Hub caption: Hermesh / End-to-end encrypted
        Column({ space: 1.5 }) {
          Text('Hermesh')
            .fontSize(11.5)
            .fontWeight(FontWeight.Bold)
            .fontColor(this.palette.ink)
            .maxLines(1)
          Text(L('End-to-end encrypted'))
            .fontSize(10)
            .fontColor(this.palette.inkSecondary)
            .textAlign(TextAlign.Center)
            .maxLines(1)
            .textOverflow({ overflow: TextOverflow.Ellipsis })
        }
        .width(this.hubCaptionWidthVp(this.map))
        .alignItems(HorizontalAlign.Center)
        .offset({
          x: this.map.hubX - this.hubCaptionWidthVp(this.map) / 2,
          y: this.map.hubY + this.map.hubRadius + 5,
        })

        // Left Senders & Right Environments interactive nodes
        ForEach(
          this.map.nodes,
          (node: LinkMapNodeDto) => {
            this.renderLinkMapNodeOverlay(node)
          },
          (node: LinkMapNodeDto) =>
            `lm-node-${node.id}-${node.selected}-${node.lit}-${node.activeLit}-${node.offline}-${node.x}-${node.y}-${node.width}-${node.agents.length}-${this.palette.isDark}`
        )
      }
      .width('100%')
      .height(this.map.heightVp)
      .onAreaChange((_oldArea: Area, newArea: Area) => {
        this.handleLinkMapAreaChange(newArea);
      })
    }
    .width('100%')
    .padding(12)
    .backgroundColor(this.palette.surface)
    .borderRadius(26)
  }

  @Builder
  renderLinkMapNodeOverlay(node: LinkMapNodeDto) {
    Stack({ alignContent: Alignment.Center }) {
      if (node.kind === 'more') {
        Row() {
          Text(node.title)
            .fontSize(11.5)
            .fontFeature('"tnum" 1')
            .fontColor(this.palette.inkSecondary)
        }
        .width('100%')
        .height('100%')
        .justifyContent(FlexAlign.Center)
      } else if (node.kind === 'sender') {
        Row({ space: 7 }) {
          if (this.isOwnerSenderNode(node)) {
            Row() {
              HermeshSymbol({
                name: 'person.fill',
                sizeVp: 13,
                color: this.palette.inkSecondary,
              })
            }
            .width(24)
            .height(24)
            .borderRadius(6.5)
            .backgroundColor(this.palette.isDark ? '#2E2E35' : '#E9EAF1')
            .justifyContent(FlexAlign.Center)
          } else {
            AgentLogoView({
              agentId: this.senderAgentId(node),
              sizeVp: 24,
              isDark: this.palette.isDark,
            })
          }

          Text(node.title)
            .fontSize(13)
            .fontWeight(FontWeight.Medium)
            .fontColor(this.palette.ink)
            .maxLines(1)
            .textOverflow({ overflow: TextOverflow.Ellipsis })
            .layoutWeight(1)
        }
        .width('100%')
        .height('100%')
        .padding({ left: 9, right: 9 })
        .backgroundColor(
          node.selected
            ? this.palette.brandAccentSoft
            : this.palette.isDark
              ? this.palette.surfaceElevated
              : '#F5F6FA'
        )
        .borderRadius(14)
        .border({
          width: node.selected ? 1.5 : 0.8,
          color: node.selected ? this.palette.brandAccent : hexWithAlpha(this.palette.ink, 0.08),
        })
        .onClick(() => {
          triggerLightHaptic();
          this.pick(this.pickedNodeId === node.id ? '' : node.id);
        })
      } else {
        Column({ space: 4 }) {
          Row({ space: 6 }) {
            EnvironmentBadgeView({
              platform: this.machinePlatformForNode(node),
              machineName: node.title,
              online: !node.offline,
              sizeVp: 18,
              tiled: false,
              showDot: true,
              isDark: this.palette.isDark,
            })

            Text(node.title)
              .fontSize(13)
              .fontWeight(FontWeight.Medium)
              .fontColor(node.offline ? this.palette.inkSecondary : this.palette.ink)
              .maxLines(1)
              .textOverflow({ overflow: TextOverflow.Ellipsis })
              .layoutWeight(1)
          }
          .width('100%')

          if (node.agents.length > 0) {
            Row({ space: 3.5 }) {
              ForEach(
                node.agents.slice(0, 5),
                (ag: string) => {
                  AgentLogoView({
                    agentId: ag,
                    sizeVp: 15,
                    isDark: this.palette.isDark,
                  })
                },
                (ag: string) => `env-ag-${node.id}-${ag}-${this.palette.isDark}`
              )
            }
            .height(15)
          }
        }
        .width('100%')
        .height('100%')
        .padding({ left: 9, right: 9 })
        .justifyContent(FlexAlign.Center)
        .alignItems(HorizontalAlign.Start)
        .backgroundColor(
          node.selected
            ? this.palette.brandAccentSoft
            : this.palette.isDark
              ? this.palette.surfaceElevated
              : '#F5F6FA'
        )
        .borderRadius(14)
        .border({
          width: node.selected ? 1.5 : 0.8,
          color: node.selected ? this.palette.brandAccent : hexWithAlpha(this.palette.ink, 0.08),
        })
        .onClick(() => {
          triggerLightHaptic();
          this.pick(this.pickedNodeId === node.id ? '' : node.id);
        })
      }
    }
    .width(node.width)
    .height(node.height)
    .opacity(node.lit ? 1.0 : 0.14)
    .offset({ x: node.x, y: node.y })
  }

  @Builder
  renderEnvironmentCards() {
    Column({ space: 10 }) {
      Text(L('All Environments'))
        .fontSize(13)
        .fontWeight(FontWeight.Medium)
        .fontColor(this.palette.inkSecondary)
        .width('100%')
        .padding({ left: 4, right: 4 })

      ForEach(
        this.cardRows(),
        (row: CardRowSpec) => {
          Row({ space: 10 }) {
            ForEach(
              row.cells,
              (id: string) => {
                Column() {
                  if (id === ADD_CELL) {
                    this.renderAddCard()
                  } else if (id.length > 0) {
                    EnvironmentCardView({
                      card: this.cardById(id),
                      ringed: this.ringedMachineId === id,
                      remoteDesktop: this.world.loaded && showsScreen(findMachine(id)),
                      palette: this.palette,
                    })
                  }
                }
                .id(`environment-${id}`)
                .layoutWeight(1)
              },
              (id: string) => `cell-${id}`
            )
          }
          .width('100%')
          .alignItems(VerticalAlign.Top)
        },
        (row: CardRowSpec) => row.key
      )
    }
    .width('100%')
  }

  @Builder
  renderAddCard() {
    Column({ space: 2 }) {
      Row({ space: 6 }) {
        HermeshSymbol({
          name: 'plus',
          sizeVp: 16,
          color: this.palette.brandAccent,
          strokeWidth: 2.0,
        })
        Text(L('Add Environment…'))
          .fontSize(16)
          .fontWeight(FontWeight.Medium)
          .fontColor(this.palette.brandAccent)
      }

      Text(L('Agents use Claude Code and Codex on it.'))
        .fontSize(13)
        .fontColor(this.palette.inkSecondary)
    }
    .width('100%')
    .padding({ left: 18, right: 18, top: 16, bottom: 16 })
    .alignItems(HorizontalAlign.Start)
    .borderRadius(26)
    .border({ width: 1, color: this.palette.inkTertiary })
    .onClick(() => {
      triggerLightHaptic();
      AppStore.instance.openSheet(createSheetEntry('AddMachine'));
    })
  }

  @Builder
  renderThroughNodeSection() {
    Column({ space: 8 }) {
      Row({ space: 16 }) {
        Text(L('Sessions through %@', this.map.pickedNodeTitle))
          .fontSize(13)
          .fontWeight(FontWeight.Medium)
          .fontColor(this.palette.inkSecondary)
          .maxLines(1)
          .textOverflow({ overflow: TextOverflow.Ellipsis })
          .layoutWeight(1)

        if (this.pickedScreenMachineId().length > 0) {
          Row({ space: 4 }) {
            HermeshSymbol({
              name: 'display',
              sizeVp: 14,
              color: this.palette.brandAccent,
            })
            Text(L('Remote Desktop'))
              .fontSize(13)
              .fontWeight(FontWeight.Medium)
              .fontColor(this.palette.brandAccent)
          }
          .onClick(() => {
            openRemoteDesktop(this.pickedScreenMachineId());
          })
        }

        Text(L('Show All'))
          .fontSize(13)
          .fontWeight(FontWeight.Medium)
          .fontColor(this.palette.brandAccent)
          .onClick(() => {
            triggerLightHaptic();
            this.pick('');
          })
      }
      .width('100%')
      .padding({ left: 4, right: 4 })

      Column() {
        if (this.sessionsThroughPickedNode().length === 0) {
          Text(L('No sessions yet'))
            .fontSize(14)
            .fontColor(this.palette.inkSecondary)
            .padding(16)
            .width('100%')
        } else {
          ForEach(
            this.sessionsThroughPickedNode(),
            (s: SessionCardDto, idx: number) => {
              Column() {
                if (idx > 0) {
                  Row()
                    .width('100%')
                    .height(0.5)
                    .backgroundColor(this.palette.separator)
                    .margin({ left: 16 })
                }
                this.renderSessionRow(s)
              }
            },
            (s: SessionCardDto) => `thru-${s.sessionId}-${s.status}-${s.updatedAtSec}-${s.currentTool}`
          )
        }
      }
      .width('100%')
      .backgroundColor(this.palette.surface)
      .borderRadius(26)
      .clip(true)
    }
    .width('100%')
  }

  @Builder
  renderSessionRow(s: SessionCardDto) {
    Column({ space: 3 }) {
      Row({ space: 8 }) {
        Text(s.title)
          .fontSize(15)
          .fontWeight(FontWeight.Medium)
          .fontColor(this.palette.ink)
          .maxLines(1)
          .textOverflow({ overflow: TextOverflow.Ellipsis })
          .layoutWeight(1)

        if (this.sessionStateText(s).length > 0) {
          Row({ space: 6 }) {
            if (s.needsAttention || s.status === 'failed') {
              Row()
                .width(8)
                .height(8)
                .borderRadius(4)
                .backgroundColor(
                  s.status === 'waiting' ? this.palette.indicatorOrange : this.palette.danger
                )
            }
            Text(this.sessionStateText(s))
              .fontSize(12.5)
              .fontColor(this.palette.inkSecondary)
          }
        }
      }
      .width('100%')

      Row({ space: 8 }) {
        Text(formatSessionPlaceLine(s.projectId, s.machineName))
          .fontSize(12.5)
          .fontColor(this.palette.inkSecondary)
          .maxLines(1)
          .textOverflow({ overflow: TextOverflow.Ellipsis })
          .layoutWeight(1)

        Text(
          s.status === 'running' && this.runningElapsedLabel(s).length > 0
            ? this.runningElapsedLabel(s)
            : s.updatedText
        )
          .fontSize(12.5)
          .fontFeature('"tnum" 1')
          .fontColor(this.palette.inkSecondary)
      }
      .width('100%')

      if (s.status === 'running' && s.currentTool.length > 0) {
        Text(s.currentTool)
          .fontSize(11.5)
          .fontFeature('"tnum" 1')
          .fontColor(this.palette.inkSecondary)
          .maxLines(1)
          .textOverflow({ overflow: TextOverflow.Ellipsis })
      }
    }
    .width('100%')
    .padding({ left: 16, right: 16, top: 10, bottom: 10 })
    .alignItems(HorizontalAlign.Start)
    .onClick(() => {
      triggerLightHaptic();
      AppStore.instance.openSession(s);
    })
  }
}

/**
 * An environment on the page: what it is and how it stands; under a line, what it runs (its coding agents, and Her
 * where she runs), how this phone reaches it, and what is left on its disk. It opens the environment's page.
 */
@Component
struct EnvironmentCardView {
  @Prop card: EnvironmentCardDto = EMPTY_CARD;
  @Prop ringed: boolean = false;
  /** Remote Desktop can be opened there now. */
  @Prop remoteDesktop: boolean = false;
  @Prop palette: HermeshPalette = LIGHT_PALETTE;

  /** What the agents' logos have for themselves on their line. */
  @State agentsWidthVp: number = 0;

  /** As many logos as fit on the line, with room for Her's. */
  private shownAgents(): Array<EnvironmentAgentDto> {
    const room: number = this.agentsWidthVp - (this.card.her ? 24 : 0);
    return this.card.agents.slice(0, Math.max(0, Math.floor((room + 5) / 23)));
  }

  private problemColor(): string {
    return this.card.problemSevere ? this.palette.danger : this.palette.indicatorOrange;
  }

  @Builder
  renderContextMenu() {
    Menu() {
      if (this.remoteDesktop) {
        MenuItem({ content: L('Remote Desktop') })
          .onClick(() => {
            openRemoteDesktop(this.card.machineId);
          })
      } else if (!this.card.online) {
        MenuItem({ content: L('Remote Desktop'), labelInfo: L('Offline') })
          .enabled(false)
      }

      MenuItem({ content: L('New Session on %@', this.card.name) })
        .onClick(() => {
          triggerLightHaptic();
          AppStore.instance.openRoot('NewSession', this.card.machineId);
        })
    }
  }

  build() {
    Stack({ alignContent: Alignment.TopEnd }) {
      Column() {
        this.renderHead()

        Row()
          .width('100%')
          .height(0.5)
          .backgroundColor(this.palette.separator)

        this.renderFoot()
      }
      .width('100%')
      .padding({ left: 16, right: 16, top: 14 })
      .backgroundColor(this.palette.surface)
      .borderRadius(26)
      .onClick(() => {
        triggerLightHaptic();
        AppStore.instance.pushRoute(createRouteEntry('Machine', this.card.machineId, this.card.machineId));
      })
      .bindContextMenu(this.renderContextMenu(), ResponseType.LongPress)

      if (this.remoteDesktop) {
        // In the middle of the badge's height.
        Stack({ alignContent: Alignment.Center }) {
          Row() {
            HermeshSymbol({
              name: 'display',
              sizeVp: 18,
              color: this.palette.brandAccent,
            })
          }
          .width(36)
          .height(36)
          .borderRadius(18)
          .backgroundColor(this.palette.surfaceElevated)
          .justifyContent(FlexAlign.Center)
        }
        .width(44)
        .height(44)
        .margin({ top: 18, right: 12 })
        .accessibilityDescription(L('Remote Desktop'))
        .onClick(() => {
          openRemoteDesktop(this.card.machineId);
        })
      }
    }
    .width('100%')
    .borderRadius(26)
    .outline({ width: 1.5, color: hexWithAlpha(this.palette.brandAccent, this.ringed ? 1 : 0), radius: 27.5 })
    .animation({ duration: 300 })
  }

  @Builder
  renderHead() {
    Row({ space: 13 }) {
      EnvironmentBadgeView({
        platform: this.card.platform,
        machineName: this.card.name,
        online: this.card.online,
        sizeVp: 52,
        tiled: true,
        showDot: true,
        isDark: this.palette.isDark,
      })

      Column({ space: 1 }) {
        Flex({ alignItems: ItemAlign.Center }) {
          Text(this.card.name)
            .fontSize(17)
            .fontWeight(FontWeight.Medium)
            .fontColor(this.palette.ink)
            .opacity(this.card.online ? 1 : 0.5)
            .maxLines(1)
            .textOverflow({ overflow: TextOverflow.Ellipsis })
            .flexShrink(1)
          if (this.card.trusted) {
            Row() {
              TrustedShieldGlyphView({
                sizeVp: 16,
                color: this.palette.success,
              })
            }
            .margin({ left: 5 })
            .flexShrink(0)
          }
        }
        .width('100%')

        if (formatPlatformLabel(this.card.platform).length > 0) {
          Text(formatPlatformLabel(this.card.platform))
            .fontSize(13)
            .fontColor(this.palette.inkSecondary)
        }

        Row({ space: 6 }) {
          if (this.card.problem.length > 0) {
            HermeshSymbol({
              name: 'exclamationmark.triangle',
              sizeVp: 14,
              color: this.problemColor(),
            })
            Text() {
              Span(this.card.problem)
                .fontColor(this.problemColor())
              Span(` · ${this.card.state}`)
            }
            .fontSize(13)
            .fontColor(this.palette.inkSecondary)
            .fontFeature('"tnum" 1')
            .layoutWeight(1)
          } else {
            if (this.card.atWork) {
              RunningWaveDotsView({
                widthVp: 15,
                heightVp: 11,
                dotSizeVp: 3.2,
                color: this.palette.brandAccent,
              })
            }
            Text(this.card.state)
              .fontSize(13)
              .fontColor(this.palette.inkSecondary)
              .fontFeature('"tnum" 1')
              .layoutWeight(1)
          }
        }
        .width('100%')
      }
      .layoutWeight(1)
      .alignItems(HorizontalAlign.Start)
    }
    .width('100%')
    .padding({ right: this.remoteDesktop ? 49 : 0, bottom: 12 })
  }

  @Builder
  renderFoot() {
    Row({ space: 12 }) {
      Row({ space: 5 }) {
        ForEach(
          this.shownAgents(),
          (a: EnvironmentAgentDto) => {
            // Faint while not signed in.
            Row() {
              AgentLogoView({
                agentId: a.id,
                sizeVp: 18,
                isDark: this.palette.isDark,
              })
            }
            .opacity(a.loggedIn ? 1 : 0.35)
          },
          (a: EnvironmentAgentDto) => `agent-${a.id}-${a.loggedIn}-${this.palette.isDark}`
        )
        if (this.card.her && this.agentsWidthVp > 0) {
          Row() {
            HerSmallCatView({ sizeVp: 19, strokeHex: this.palette.ink })
          }
          .accessibilityText(L('Her runs here'))
        }
      }
      .height(20)
      .layoutWeight(1)
      .opacity(this.card.online ? 1 : 0.5)
      .accessibilityText(this.card.agentNames)
      .onAreaChange((_oldArea: Area, newArea: Area) => {
        this.agentsWidthVp = Number(newArea.width);
      })

      if (this.card.online) {
        if (this.card.reach.length > 0) {
          Text(this.card.reach)
            .fontSize(12)
            .fontColor(this.palette.inkSecondary)
            .fontFeature('"tnum" 1')
            .maxLines(1)
        }
        if (this.card.diskFree.length > 0) {
          Text(this.card.diskFree)
            .fontSize(12)
            .fontColor(this.card.diskLow ? this.palette.indicatorOrange : this.palette.inkSecondary)
            .fontFeature('"tnum" 1')
            .maxLines(1)
        }
      } else {
        Text(L('They’ll appear once it reconnects'))
          .fontSize(12)
          .fontColor(this.palette.inkSecondary)
          .maxLines(1)
      }
    }
    .width('100%')
    .padding({ top: 10, bottom: 10 })
  }
}
