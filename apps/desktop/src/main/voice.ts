import { app, safeStorage, systemPreferences } from "electron";
import fs from "node:fs";
import path from "node:path";
import {
  VOICE_DEFAULT_MODEL,
  buildVoiceContext,
  createBailianProvider,
  parseGlossary,
  parseLanguageHints,
  silentWav,
  type VoiceContextInput,
  type VoiceRegion,
} from "@hermesh/core";

/** 存在本机的语音输入设置；API Key 单独用 safeStorage 加密。 */
export type VoiceSettings = {
  enabled: boolean;
  provider: "bailian";
  region: VoiceRegion;
  workspaceId: string;
  customEndpoint: string;
  model: string;
  languageHints: string;
  keepDialect: boolean;
  includeMeta: boolean;
  includeTurns: boolean;
  glossary: string;
  hasApiKey: boolean;
};

export type VoiceSettingsPatch = Partial<Omit<VoiceSettings, "hasApiKey" | "provider">> & {
  apiKey?: string;
  clearApiKey?: boolean;
};

const defaults: Omit<VoiceSettings, "hasApiKey"> = {
  enabled: false,
  provider: "bailian",
  region: "cn-beijing",
  workspaceId: "",
  customEndpoint: "",
  model: VOICE_DEFAULT_MODEL,
  languageHints: "zh, en",
  keepDialect: false,
  includeMeta: true,
  includeTurns: true,
  glossary: "",
};

const settingsFile = () => path.join(app.getPath("userData"), "voice-input.json");
const keyFile = () => path.join(app.getPath("userData"), "voice-input.key");

function readStored(): Omit<VoiceSettings, "hasApiKey"> {
  try {
    const raw = JSON.parse(fs.readFileSync(settingsFile(), "utf8")) as Record<string, unknown>;
    return {
      ...defaults,
      enabled: raw.enabled === true,
      region: raw.region === "ap-southeast-1" ? "ap-southeast-1" : "cn-beijing",
      workspaceId: typeof raw.workspaceId === "string" ? raw.workspaceId : "",
      customEndpoint: typeof raw.customEndpoint === "string" ? raw.customEndpoint : "",
      model: typeof raw.model === "string" && raw.model.trim() ? raw.model : VOICE_DEFAULT_MODEL,
      languageHints: typeof raw.languageHints === "string" ? raw.languageHints : defaults.languageHints,
      keepDialect: raw.keepDialect === true,
      includeMeta: raw.includeMeta !== false,
      includeTurns: raw.includeTurns !== false,
      glossary: typeof raw.glossary === "string" ? raw.glossary : "",
    };
  } catch {
    return { ...defaults };
  }
}

function writeStored(next: Omit<VoiceSettings, "hasApiKey">) {
  fs.mkdirSync(path.dirname(settingsFile()), { recursive: true });
  fs.writeFileSync(settingsFile(), JSON.stringify(next));
}

function readApiKey(): string {
  try {
    const buf = fs.readFileSync(keyFile());
    if (safeStorage.isEncryptionAvailable()) return safeStorage.decryptString(buf);
    return buf.toString("utf8");
  } catch {
    return "";
  }
}

function writeApiKey(key: string) {
  fs.mkdirSync(path.dirname(keyFile()), { recursive: true });
  if (!key) {
    fs.rmSync(keyFile(), { force: true });
    return;
  }
  const buf = safeStorage.isEncryptionAvailable() ? safeStorage.encryptString(key) : Buffer.from(key, "utf8");
  fs.writeFileSync(keyFile(), buf, { mode: 0o600 });
}

export function getVoiceSettings(): VoiceSettings {
  return { ...readStored(), hasApiKey: Boolean(readApiKey()) };
}

export function setVoiceSettings(patch: VoiceSettingsPatch): VoiceSettings {
  const cur = readStored();
  const next = { ...cur };
  if (typeof patch.enabled === "boolean") next.enabled = patch.enabled;
  if (patch.region === "cn-beijing" || patch.region === "ap-southeast-1") next.region = patch.region;
  if (typeof patch.workspaceId === "string") next.workspaceId = patch.workspaceId.trim();
  if (typeof patch.customEndpoint === "string") next.customEndpoint = patch.customEndpoint.trim();
  if (typeof patch.model === "string") next.model = patch.model.trim() || VOICE_DEFAULT_MODEL;
  if (typeof patch.languageHints === "string") next.languageHints = patch.languageHints;
  if (typeof patch.keepDialect === "boolean") next.keepDialect = patch.keepDialect;
  if (typeof patch.includeMeta === "boolean") next.includeMeta = patch.includeMeta;
  if (typeof patch.includeTurns === "boolean") next.includeTurns = patch.includeTurns;
  if (typeof patch.glossary === "string") next.glossary = patch.glossary;
  writeStored(next);
  if (patch.clearApiKey) writeApiKey("");
  else if (typeof patch.apiKey === "string" && patch.apiKey.trim()) writeApiKey(patch.apiKey.trim());
  return getVoiceSettings();
}

function bailianFromDisk() {
  const s = readStored();
  return {
    region: s.region,
    workspaceId: s.workspaceId,
    apiKey: readApiKey(),
    customEndpoint: s.customEndpoint,
    model: s.model,
  };
}

function missingConfig(): string | undefined {
  const s = readStored();
  if (!s.customEndpoint && !s.workspaceId) return "Workspace ID is required";
  if (!readApiKey()) return "API key is required";
  return undefined;
}

/** 主进程发 HTTP，避开渲染进程 CSP 与 CORS。 */
export async function transcribeVoice(wav: Uint8Array, context: VoiceContextInput): Promise<string> {
  const miss = missingConfig();
  if (miss) throw new Error(miss);
  const s = readStored();
  const built = buildVoiceContext({
    ...context,
    glossary: parseGlossary(s.glossary),
    includeMeta: s.includeMeta,
    includeTurns: s.includeTurns,
  });
  const provider = createBailianProvider(bailianFromDisk());
  return provider.transcribe({
    wav,
    context: built,
    keepDialect: s.keepDialect,
    languageHints: parseLanguageHints(s.languageHints),
    model: s.model,
  });
}

export async function testVoiceConnection(): Promise<string> {
  const miss = missingConfig();
  if (miss) throw new Error(miss);
  const s = readStored();
  const provider = createBailianProvider(bailianFromDisk());
  try {
    await provider.transcribe({
      wav: silentWav(250),
      context: { messages: [], vocabulary: {} },
      keepDialect: false,
      languageHints: parseLanguageHints(s.languageHints),
      model: s.model,
    });
    return "ok";
  } catch (e) {
    // 静音片段可能识别为空，但鉴权已通过。
    const msg = e instanceof Error ? e.message : String(e);
    if (msg === "empty transcript") return "ok";
    throw e;
  }
}

export async function ensureMicAccess(): Promise<boolean> {
  if (typeof systemPreferences.askForMediaAccess !== "function") return true;
  const status = systemPreferences.getMediaAccessStatus("microphone");
  if (status === "granted") return true;
  if (status === "denied" || status === "restricted") return false;
  return systemPreferences.askForMediaAccess("microphone");
}
