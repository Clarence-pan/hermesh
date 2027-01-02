// The menu's reminders (docs/environments.md), over the account, mirroring iOS RemindersView.swift: what waits for the
// owner that no session's row shows, then the guides. One card is in front, the others behind it, so they take one
// card's height however many there are; with more than one, the line over them lists them all.

import { LengthMetrics } from '@kit.ArkUI';
import { notificationManager } from '@kit.NotificationKit';
import {
  HermeshPalette,
  HermeshSymbol,
  HerSmallCatView,
  hexWithAlpha,
  LIGHT_PALETTE,
  triggerLightHaptic,
} from '../design/Theme';
import { L, ReminderDto, ReminderOptionsDto } from '../gen/hermesh_sdk';
import {
  AppSheetEntry,
  AppStore,
  createRouteEntry,
  createSheetEntry,
} from '../model/AppModel';

const NO_REMINDER: ReminderDto = {
  id: '',
  kind: '',
  symbol: '',
  tone: 'accent',
  title: '',
  detail: '',
  code: '',
  action: '',
  later: '',
  sessionId: '',
  machineId: '',
  pairingCode: '',
  grantId: '',
  shareLink: '',
};

@Component
export struct RemindersView {
  @Prop palette: HermeshPalette = LIGHT_PALETTE;

  @State reminders: Array<ReminderDto> = [];
  @State opened: boolean = false;

  private notificationsAllowed: boolean = true;
  private backgroundEpoch: number = AppStore.instance.backgroundEpoch;
  /** The cards shown so far: one that leaves keeps what it says. */
  private known: Map<string, ReminderDto> = new Map<string, ReminderDto>();
  private unsubscribeStore: (() => void) | null = null;

  aboutToAppear(): void {
    this.refresh();
    this.readNotificationStatus();
    this.unsubscribeStore = AppStore.instance.subscribe(() => {
      // Back from the system's settings, maybe.
      if (this.backgroundEpoch !== AppStore.instance.backgroundEpoch) {
        this.backgroundEpoch = AppStore.instance.backgroundEpoch;
        this.readNotificationStatus();
      }
      this.refresh();
    });
  }

  aboutToDisappear(): void {
    if (this.unsubscribeStore !== null) {
      this.unsubscribeStore();
      this.unsubscribeStore = null;
    }
  }

  private readNotificationStatus(): void {
    if (AppStore.instance.isDemo) {
      return;
    }
    notificationManager
      .isNotificationEnabled()
      .then((allowed: boolean) => {
        this.notificationsAllowed = allowed;
        this.refresh();
      })
      .catch(() => {
        // Not known: nothing to remind of.
      });
  }

  private refresh(): void {
    const s: AppStore = AppStore.instance;
    const eng = s.getEngine();
    let list: Array<ReminderDto> = [];
    if (eng !== null && s.world.loaded) {
      const opts: ReminderOptionsDto = {
        isDemo: s.isDemo,
        guideState: s.guideState,
        notificationsAllowed: this.notificationsAllowed,
        hideSecondDevice: s.getBoolPref('hideSecondDevice', false),
        putOff: s.putOffReminders,
      };
      list = eng
        .getReminders(opts)
        .filter((r: ReminderDto) => r.kind !== 'pairing' || !s.isPairingDismissed(r.pairingCode));
    }
    if (JSON.stringify(list) === JSON.stringify(this.reminders)) {
      return;
    }
    list.forEach((r: ReminderDto) => {
      this.known.set(r.id, r);
    });
    this.reminders = list;
    if (list.length < 2) {
      this.opened = false;
    }
  }

  private reminderById(id: string): ReminderDto {
    for (let i: number = 0; i < this.reminders.length; i++) {
      if (this.reminders[i].id === id) {
        return this.reminders[i];
      }
    }
    return this.known.get(id) ?? NO_REMINDER;
  }

  private idsShown(): Array<string> {
    const list: Array<ReminderDto> = this.opened ? this.reminders : this.reminders.slice(0, 1);
    return list.map((r: ReminderDto) => r.id);
  }

  private edgeBg(): string {
    return this.palette.isDark ? '#121212' : '#FFFFFF';
  }

  build() {
    Column() {
      if (this.reminders.length > 1) {
        Row({ space: 5 }) {
          Text(L('Reminders'))
            .fontSize(12.5)
            .fontWeight(FontWeight.Medium)
            .fontColor(this.palette.inkSecondary)
          Text(`${this.reminders.length}`)
            .fontSize(12.5)
            .fontWeight(FontWeight.Medium)
            .fontFeature('"tnum" 1')
            .fontColor(this.palette.inkSecondary)
          Row() {
            HermeshSymbol({
              name: 'chevron.up',
              sizeVp: 13,
              color: this.palette.inkSecondary,
            })
          }
          .rotate({ angle: this.opened ? 180 : 0 })
          .animation({ duration: 300, curve: Curve.EaseInOut })
        }
        .padding({ left: 26, right: 26, top: 14, bottom: 8 })
        .accessibilityGroup(true)
        .accessibilityDescription(this.opened ? L('Expanded') : L('Collapsed'))
        .onClick(() => {
          triggerLightHaptic();
          this.getUIContext().animateTo({ duration: 300, curve: Curve.EaseInOut }, () => {
            this.opened = !this.opened;
          });
        })
      }

      if (this.opened) {
        this.renderList()
      } else if (this.reminders.length > 0) {
        this.renderStack()
      }
    }
    .width('100%')
    .alignItems(HorizontalAlign.Start)
  }

  /** The card in front, and the edges of the ones behind it. */
  @Builder
  renderStack() {
    Stack({ alignContent: Alignment.Bottom }) {
      if (this.reminders.length > 2) {
        this.renderEdge(23, 14, 0.5)
      }
      if (this.reminders.length > 1) {
        this.renderEdge(11, 7, 0.8)
      }
      ForEach(
        this.idsShown(),
        (id: string) => {
          ReminderCardView({ reminder: this.reminderById(id), palette: this.palette })
            // A card comes up from just under its place, and leaves to the side.
            .transition(
              TransitionEffect.asymmetric(
                TransitionEffect.OPACITY.combine(TransitionEffect.translate({ y: 8 })).animation({ duration: 300 }),
                TransitionEffect.OPACITY.combine(TransitionEffect.translate({ x: -24 })).animation({ duration: 300 })
              )
            )
        },
        (id: string) => id
      )
    }
    .width('100%')
    .padding({ left: 16, right: 16 })
    .margin({ bottom: this.reminders.length > 2 ? 26 : this.reminders.length > 1 ? 19 : 12 })
  }

  /** The edge of a card behind the front one. */
  @Builder
  renderEdge(insetVp: number, dropVp: number, opacity: number) {
    Row() {
      Row()
        .width('100%')
        .height(40)
        .borderRadius(20)
        .backgroundColor(this.edgeBg())
        .border({ width: 0.5, color: hexWithAlpha(this.palette.ink, 0.1) })
    }
    .width('100%')
    .padding({ left: insetVp, right: insetVp })
    .opacity(opacity)
    .offset({ x: 0, y: dropVp })
  }

  /** Every card, one under the other; past the height of some four, they scroll. */
  @Builder
  renderList() {
    Scroll() {
      Column({ space: 8 }) {
        ForEach(
          this.idsShown(),
          (id: string) => {
            ReminderCardView({ reminder: this.reminderById(id), palette: this.palette })
          },
          (id: string) => id
        )
      }
      .width('100%')
      .padding({ left: 16, right: 16, top: 4, bottom: 20 })
    }
    .width('100%')
    .constraintSize({ maxHeight: 318 })
    .scrollBar(BarState.Off)
    .fadingEdge(true, { fadingEdgeLength: LengthMetrics.vp(16) })
  }
}

/**
 * A reminder's card: a symbol, a title and a line under it, and what tapping it does, in a word. The cross puts it
 * off, and says where to find it.
 */
@Component
struct ReminderCardView {
  @Prop reminder: ReminderDto = NO_REMINDER;
  @Prop palette: HermeshPalette = LIGHT_PALETTE;

  private tint(): string {
    if (this.reminder.tone === 'orange') return this.palette.indicatorOrange;
    if (this.reminder.tone === 'red') return this.palette.danger;
    return this.palette.brandAccent;
  }

  /** The detail before its code, and after it. */
  private detailPart(after: boolean): string {
    const at: number = this.reminder.code.length > 0 ? this.reminder.detail.indexOf(this.reminder.code) : -1;
    if (at < 0) {
      return after ? '' : this.reminder.detail;
    }
    return after ? this.reminder.detail.slice(at + this.reminder.code.length) : this.reminder.detail.slice(0, at);
  }

  private close(): void {
    const s: AppStore = AppStore.instance;
    triggerLightHaptic();
    if (this.reminder.kind === 'pairing') {
      s.dismissPairingCode(this.reminder.pairingCode);
    } else {
      s.putOffReminder(this.reminder.id);
    }
    s.showToast(this.reminder.later);
  }

  private openSessionSheet(kind: string): void {
    const sheet: AppSheetEntry = createSheetEntry(kind, this.reminder.sessionId, this.reminder.machineId);
    sheet.sessionId = this.reminder.sessionId;
    AppStore.instance.openSheet(sheet);
  }

  private open(): void {
    const s: AppStore = AppStore.instance;
    const r: ReminderDto = this.reminder;
    triggerLightHaptic();
    if (r.kind === 'demo') {
      const eng = s.getEngine();
      const sessionId: string = eng !== null ? eng.runDemoTask() : '';
      if (sessionId.length > 0) {
        s.openSessionById(sessionId, 'demo-mac', false);
      }
    } else if (r.kind === 'pairing') {
      s.openSheet(createSheetEntry('Pairing', r.pairingCode));
    } else if (r.kind === 'problem') {
      s.putOffReminder(r.id); // opened, it is told: the machine's card there goes on saying it
      s.showMachine(r.machineId);
    } else if (r.kind === 'shareRequest') {
      this.openSessionSheet('Share');
    } else if (r.kind === 'pageAsk') {
      this.openSessionSheet('Publish');
    } else if (r.kind === 'shareInvite') {
      const sheet: AppSheetEntry = createSheetEntry('AcceptShare', r.shareLink);
      sheet.extra = r.shareLink;
      s.openSheet(sheet);
    } else if (r.kind === 'expiring') {
      s.openSheet(createSheetEntry('Renew', r.grantId));
    } else if (r.kind === 'guide') {
      s.putOffReminder(r.id);
      s.setGuideState('on', s.guideStep);
    } else if (r.kind === 'herOff') {
      s.putOffReminder(r.id);
      s.openRoot('Her');
    } else if (r.kind === 'notificationsOff') {
      s.putOffReminder(r.id);
      this.turnOnNotifications();
    } else if (r.kind === 'secondDevice') {
      s.putOffReminder(r.id);
      s.openSheet(createSheetEntry('AddDevice'));
    }
  }

  private turnOnNotifications(): void {
    const ctx = AppStore.instance.getAbilityContext();
    if (ctx === null) {
      this.openNotificationSettings();
      return;
    }
    notificationManager.requestEnableNotification(ctx).catch(() => {
      // Refused before: the system asks no more.
      this.openNotificationSettings();
    });
  }

  private openNotificationSettings(): void {
    AppStore.instance.openAccountSettings();
    AppStore.instance.pushRoute(createRouteEntry('Notifications'));
  }

  build() {
    Stack({ alignContent: Alignment.TopEnd }) {
      Row({ space: 11 }) {
        Row() {
          if (this.reminder.symbol === 'hermesh.cat') {
            HerSmallCatView({ sizeVp: 19, strokeHex: this.tint() })
          } else {
            HermeshSymbol({
              name: this.reminder.symbol,
              sizeVp: 18,
              color: this.tint(),
            })
          }
        }
        .width(32)
        .height(32)
        .borderRadius(9)
        .backgroundColor(hexWithAlpha(this.tint(), 0.12))
        .justifyContent(FlexAlign.Center)

        Column({ space: 2 }) {
          Text(this.reminder.title)
            .fontSize(14.5)
            .fontWeight(FontWeight.Medium)
            .fontColor(this.palette.ink)
            .maxLines(2)
            .textOverflow({ overflow: TextOverflow.Ellipsis })
            .padding({ right: this.reminder.later.length > 0 ? 22 : 0 }) // clear of the cross

          // What a tap does stands at the line's end, or under it where it does not fit.
          Flex({
            wrap: FlexWrap.Wrap,
            justifyContent: FlexAlign.SpaceBetween,
            space: { main: LengthMetrics.vp(10), cross: LengthMetrics.vp(3) },
          }) {
            if (this.reminder.detail.length > 0) {
              Text() {
                Span(this.detailPart(false))
                Span(this.reminder.code)
                  .fontFamily('monospace')
                Span(this.detailPart(true))
              }
              .fontSize(13)
              .fontColor(this.palette.inkSecondary)
              .maxLines(2)
              .textOverflow({ overflow: TextOverflow.Ellipsis })
            }
            Text(this.reminder.action)
              .fontSize(13)
              .fontWeight(FontWeight.Medium)
              .fontColor(this.palette.brandAccent)
              .maxLines(1)
          }
          .width('100%')
        }
        .layoutWeight(1)
        .alignItems(HorizontalAlign.Start)
      }
      .width('100%')
      .padding(12)
      .accessibilityGroup(true)
      .onClick(() => {
        this.open();
      })

      if (this.reminder.later.length > 0) {
        Row() {
          HermeshSymbol({
            name: 'xmark',
            sizeVp: 13,
            color: this.palette.inkTertiary,
          })
        }
        .width(44)
        .height(40)
        .justifyContent(FlexAlign.Center)
        .accessibilityDescription(L('Close'))
        .onClick(() => {
          this.close();
        })
      }
    }
    .width('100%')
    .backgroundColor(this.palette.isDark ? '#121212' : '#FFFFFF')
    .borderRadius(22)
    .border({ width: 0.5, color: hexWithAlpha(this.palette.ink, 0.1) })
    .shadow({ radius: 22, color: 'rgba(0, 0, 0, 0.11)', offsetX: 0, offsetY: 6 })
  }
}
