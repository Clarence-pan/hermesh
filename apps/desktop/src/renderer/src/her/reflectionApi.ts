import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { HerReflectionTimeMode } from "@hermesh/proto/local";
import { local } from "../api";

export type ReflectionEnv = {
  machineId: string;
  machineName: string;
  local: boolean;
  online: boolean;
  herEnabled: boolean;
  lastScanAt?: Date;
  lastSessionCount: number;
};

export type ReflectionEvent = {
  runId: string;
  kind: string;
  text: string;
  toolName: string;
  toolStatus: string;
  reportMarkdown: string;
  watermarkUpdated: boolean;
};

export type ReflectionStart = {
  machineIds: string[];
  timeMode: "sinceLast" | "sinceDate";
  since?: Date;
  extra?: string;
};

/** 反思页用的后端；预览页可换成假实现。 */
export type ReflectionAPI = {
  scope: () => Promise<ReflectionEnv[]>;
  start: (req: ReflectionStart) => Promise<string>;
  watch: (runId: string, signal: AbortSignal, onEvent: (ev: ReflectionEvent) => void) => Promise<void>;
  send: (runId: string, text: string) => Promise<void>;
  stop: (runId: string) => Promise<void>;
};

function asDate(ts?: { seconds?: bigint | number; nanos?: number } | null): Date | undefined {
  if (!ts) return undefined;
  const sec = typeof ts.seconds === "bigint" ? Number(ts.seconds) : Number(ts.seconds ?? 0);
  if (!sec) return undefined;
  return new Date(sec * 1000 + Math.floor((ts.nanos ?? 0) / 1e6));
}

export const liveReflectionAPI: ReflectionAPI = {
  async scope() {
    const res = await local.getHerReflectionScope({});
    return res.environments.map((e) => ({
      machineId: e.machineId,
      machineName: e.machineName,
      local: e.local,
      online: e.online,
      herEnabled: e.herEnabled,
      lastScanAt: asDate(e.lastScanAt),
      lastSessionCount: e.lastSessionCount,
    }));
  },
  async start(req) {
    const res = await local.startHerReflection({
      machineIds: req.machineIds,
      timeMode: req.timeMode === "sinceDate" ? HerReflectionTimeMode.SINCE_DATE : HerReflectionTimeMode.SINCE_LAST_SCAN,
      since: req.since ? timestampFromDate(req.since) : undefined,
      extraInstructions: req.extra ?? "",
    });
    return res.runId;
  },
  async watch(runId, signal, onEvent) {
    for await (const ev of local.watchHerReflection({ runId }, { signal })) {
      onEvent({
        runId: ev.runId,
        kind: ev.kind,
        text: ev.text,
        toolName: ev.toolName,
        toolStatus: ev.toolStatus,
        reportMarkdown: ev.reportMarkdown,
        watermarkUpdated: ev.watermarkUpdated,
      });
    }
  },
  async send(runId, text) {
    await local.sendHerReflection({ runId, text });
  },
  async stop(runId) {
    await local.stopHerReflection({ runId });
  },
};
