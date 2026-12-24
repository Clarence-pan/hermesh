import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { create } from "@bufbuild/protobuf";
import {
  DispatchIntent,
  InteractionMode,
  SessionProjectionSchema,
  SessionStatus,
  type ProviderInstance,
  type Session,
  type SessionEvent,
  type SessionProjection,
} from "@hermesh/proto/session";
import {
  applySessionEvent,
  displayTitle,
  groupSteps,
  isSessionRunningOrWaiting,
  language,
  readOnlyFirstMessage,
  sessionLiveReplies,
  sessionTranscript,
  turnReplies,
} from "@hermesh/core";
import { sessions as sessionApi } from "../api";
import { Icon } from "../icons";
import { errorText, useStore } from "../store";
import { ChatFrame, Row, rowHeights, rowsOf } from "./Chat";
import { ContentScope } from "./scope";
import { usePanelWidth } from "./files/panelWidth";
import {
  activateSidecarTab,
  closeSidecarTab,
  markSidecarSent,
  setSidecarOpen,
  useSidecar,
  type SidecarTab,
} from "./sidecar";
import "./files/files.css";
import "./sidecar.css";

const conversationRoom = () => 320;
const PAGE_ITEM_LIMIT = 80;
const DELTA_BATCH_MS = 32;

/** 主会话右侧的只读旁路：多 Tab，可调宽度、收起或关掉单个 Tab。 */
export function SidecarPanel({
  parentId,
  providers,
}: {
  parentId: string;
  providers: ProviderInstance[];
}) {
  const { t } = useTranslation("session");
  const p = useSidecar(parentId);
  const tab = p.tabs.find((x) => x.key === p.active) ?? p.tabs[0] ?? null;
  const { panel, width, resizing, style, grip } = usePanelWidth("hermesh.sidecarPanelWidth", conversationRoom, 360);
  const st = useStore();

  const dismiss = (item: SidecarTab) => {
    closeSidecarTab(parentId, item.key);
    // 关掉的旁路归档，避免隐藏会话在后台堆积。
    void sessionApi.updateSession({ sessionId: item.sessionId, hasArchived: true, archived: true }).catch(() => {
      // Tab 已经从旁路拿掉；归档失败时会话仍被隐藏，直到清掉旁路存储。
    });
  };

  if (!p.open || p.tabs.length === 0) return null;
  const baseStyle = style(false);
  return (
    <aside
      ref={panel}
      className={`sfp sidecar ${width !== null ? "sized" : ""} ${resizing ? "resizing" : ""}`}
      style={baseStyle}
      aria-label={t("sidecar.title")}
      data-testid="sidecar-panel"
    >
      <div className="sfp-strip drag">
        <div className="sfp-tabs" role="tablist">
          {p.tabs.map((x) => (
            <div
              key={x.key}
              role="tab"
              aria-selected={x.key === tab?.key}
              className={`sfp-tab no-drag ${x.key === tab?.key ? "on" : ""}`}
              title={x.title}
              data-testid={`sidecar-tab-${x.sessionId}`}
              onClick={() => activateSidecarTab(parentId, x.key)}
            >
              <Icon name={x.kind === "progress" ? "clock" : "branch"} />
              <span className="sfp-tab-t">{x.title}</span>
              <button
                className="sfp-tab-x"
                aria-label={t("sidecar.closeTab", { name: x.title })}
                title={t("sidecar.closeTab", { name: x.title })}
                onClick={(e) => {
                  e.stopPropagation();
                  dismiss(x);
                }}
              >
                <Icon name="x" />
              </button>
            </div>
          ))}
        </div>
        <span className="sfp-fill" />
        <button
          className="tb on"
          title={t("sidecar.hide")}
          aria-label={t("sidecar.hide")}
          aria-pressed
          data-testid="sidecar-hide"
          onClick={() => setSidecarOpen(parentId, false)}
        >
          <Icon name="panelRight" />
        </button>
      </div>
      {tab && (
        <SidecarThread
          key={tab.sessionId}
          parentId={parentId}
          tab={tab}
          providers={providers}
          onError={(e) => st.show(errorText(e))}
        />
      )}
      <div className="sfp-grip" role="separator" aria-orientation="vertical" aria-label={t("sidecar.resize")} tabIndex={0} {...grip} />
    </aside>
  );
}

function SidecarThread({
  parentId,
  tab,
  providers,
  onError,
}: {
  parentId: string;
  tab: SidecarTab;
  providers: ProviderInstance[];
  onError: (e: unknown) => void;
}) {
  const { t } = useTranslation("session");
  const st = useStore();
  const listed = st.sessions.find((s) => s.sessionId === tab.sessionId);
  const [projection, setProjection] = useState<SessionProjection | null>(null);
  const [draft, setDraft] = useState("");
  const [sending, setSending] = useState(false);
  const projectionRef = useRef<SessionProjection | null>(null);
  projectionRef.current = projection;

  useEffect(() => {
    const ctl = new AbortController();
    void (async () => {
      try {
        const init = await sessionApi.getSession(
          { sessionId: tab.sessionId, compact: true, itemLimit: PAGE_ITEM_LIMIT },
          { signal: ctl.signal },
        );
        if (ctl.signal.aborted) return;
        const incoming = init.projection
          ? init.hasEarlierItems && !init.projection.hasEarlierItems
            ? create(SessionProjectionSchema, { ...init.projection, hasEarlierItems: true })
            : init.projection
          : undefined;
        if (incoming) {
          projectionRef.current = incoming;
          setProjection(incoming);
        }
        const afterSeq = incoming?.session?.progress?.lastEventSeq ?? 0n;
        let batch: SessionEvent[] = [];
        let flushTimer: ReturnType<typeof setTimeout> | undefined;
        const flush = () => {
          clearTimeout(flushTimer);
          flushTimer = undefined;
          const evs = batch;
          batch = [];
          if (evs.length === 0 || ctl.signal.aborted) return;
          setProjection((prev) => {
            const next = evs.reduce<SessionProjection | null>(applySessionEvent, prev);
            projectionRef.current = next;
            return next;
          });
        };
        try {
          for await (const ev of sessionApi.subscribeSession({ sessionId: tab.sessionId, afterSeq }, { signal: ctl.signal })) {
            batch.push(ev);
            if (ev.type === "item.delta") flushTimer ??= setTimeout(flush, DELTA_BATCH_MS);
            else flush();
          }
        } finally {
          flush();
        }
      } catch (e) {
        if (!ctl.signal.aborted) onError(e);
      }
    })();
    return () => ctl.abort();
  }, [tab.sessionId, onError]);

  const session: Session | undefined = projection?.session ?? listed;
  const running = isSessionRunningOrWaiting(session);
  const steps = useMemo(() => groupSteps(sessionTranscript(projection)), [projection]);
  const ends = useMemo(() => turnReplies(steps, running), [steps, running]);
  const writing = useMemo(() => sessionLiveReplies(projection), [projection]);
  const rows = useMemo(
    () => rowsOf(steps, ends, undefined).map((r) => (writing.has(r.it.seq) || (r.it.kind === "thinking" && r.it.streaming) ? { ...r, live: true } : r)),
    [steps, ends, writing],
  );

  const send = useCallback(async () => {
    const text = draft.trim();
    if (!text || sending) return;
    setSending(true);
    setDraft("");
    try {
      const payload = tab.pendingPrompt ? readOnlyFirstMessage(text) : text;
      await sessionApi.dispatchMessage({
        commandId: crypto.randomUUID(),
        sessionId: tab.sessionId,
        text: payload,
        intent: DispatchIntent.AUTO,
        ...(tab.pendingPrompt && tab.plan ? { interactionMode: InteractionMode.PLAN } : {}),
        locale: language(),
      });
      if (tab.pendingPrompt) markSidecarSent(parentId, tab.sessionId);
    } catch (e) {
      setDraft(text);
      onError(e);
    } finally {
      setSending(false);
    }
  }, [draft, sending, tab, parentId, onError]);

  const stop = async () => {
    try {
      await sessionApi.interruptSession({ sessionId: tab.sessionId, force: false });
    } catch (e) {
      onError(e);
    }
  };

  return (
    <div className="sc-thread" data-testid="sidecar-thread">
      <div className="dwrap th">
        <div className="dmain">
          <ContentScope value={tab.sessionId}>
            <ChatFrame
              key={tab.sessionId}
              rows={rows}
              initial={rowHeights}
              label={t("chat.log")}
              follow={session?.status}
              row={(r) => (
                <Row
                  it={r.it}
                  rowKey={r.key}
                  end={r.end}
                  copyText={r.copyText}
                  live={r.live}
                  sessionId={tab.sessionId}
                  machineId={session?.machineId}
                  providers={providers}
                  clients={st.clients}
                  starter={session?.createdBy ?? "owner"}
                  previous={r.previous}
                />
              )}
            />
          </ContentScope>
        </div>
      </div>
      <div className="sc-compose">
        {tab.pendingPrompt && (
          <p className="sc-note" data-testid="sidecar-pending-prompt">
            {t("sidecar.pendingPrompt")}
          </p>
        )}
        {session?.status === SessionStatus.ARCHIVED ? (
          <p className="sc-note">{t("chat.archived")}</p>
        ) : (
          <div className="sc-box">
            <textarea
              className="sc-in"
              data-testid="sidecar-composer"
              value={draft}
              placeholder={running ? t("sidecar.placeholderRunning") : t("sidecar.placeholderIdle")}
              rows={2}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  void send();
                }
              }}
            />
            <div className="sc-actions">
              {running && (
                <button type="button" className="btn" data-testid="sidecar-stop" onClick={() => void stop()}>
                  {t("sidecar.stop")}
                </button>
              )}
              <button type="button" className="btn primary" data-testid="sidecar-send" disabled={!draft.trim() || sending} onClick={() => void send()}>
                {t("sidecar.send")}
              </button>
            </div>
          </div>
        )}
        <span className="sc-title" title={session ? displayTitle(session) : tab.title}>
          {session ? displayTitle(session) : tab.title}
        </span>
      </div>
    </div>
  );
}
