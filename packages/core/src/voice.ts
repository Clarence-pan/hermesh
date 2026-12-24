/** 带上下文的智能语音输入：WAV 编码、上下文裁剪、百炼请求与响应解析。 */

export const VOICE_SAMPLE_RATE = 16000;
export const VOICE_MAX_INPUT_TEXT = 5;
export const VOICE_MAX_ASSISTANT_TEXT = 5;
export const VOICE_MAX_TURN_CHARS = 400;
export const VOICE_MAX_RECENT_TURNS = 3;
export const VOICE_HOTWORD_WEIGHT = 5;
export const VOICE_VOCAB_CAP = 200;
export const VOICE_DEFAULT_MODEL = "qwen-audio-3.1-asr-flash";
export const VOICE_DEFAULT_HINTS = ["zh", "en"] as const;

export type VoiceRegion = "cn-beijing" | "ap-southeast-1";

export type VoiceTurn = { user: string; assistant: string };

export type VoiceContextInput = {
  includeMeta: boolean;
  includeTurns: boolean;
  glossary: string[];
  project?: string;
  branch?: string;
  agent?: string;
  workspace?: string;
  title?: string;
  skills?: string[];
  turns?: VoiceTurn[];
};

export type VoiceContextMessage =
  | { role: "user"; content: [{ type: "input_text"; text: string }] }
  | { role: "assistant"; content: [{ type: "text"; text: string }] };

export type VoiceBuiltContext = {
  messages: VoiceContextMessage[];
  vocabulary: Record<string, number>;
};

export type VoiceTranscribeRequest = {
  wav: Uint8Array;
  context: VoiceBuiltContext;
  keepDialect: boolean;
  languageHints: string[];
  model: string;
};

/** Provider 抽象：以后可接 OpenAI gpt-transcribe 等。 */
export type VoiceProvider = {
  id: string;
  transcribe(req: VoiceTranscribeRequest): Promise<string>;
};

export type BailianConfig = {
  region: VoiceRegion;
  workspaceId: string;
  apiKey: string;
  customEndpoint: string;
  model: string;
};

const LANG_CODE = /^[a-z]{2,3}$/;

/** 把多行或逗号分隔的热词拆开，去掉空项。 */
export function parseGlossary(raw: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of raw.split(/[\n,，]/)) {
    const term = part.trim();
    if (!term || seen.has(term)) continue;
    seen.add(term);
    out.push(term);
  }
  return out;
}

/** 语言提示最多 4 个；空则回落到 zh, en。 */
export function parseLanguageHints(raw: string): string[] {
  const out: string[] = [];
  for (const part of raw.split(/[\s,，]+/)) {
    const code = part.trim().toLowerCase();
    if (!LANG_CODE.test(code) || out.includes(code)) continue;
    out.push(code);
    if (out.length === 4) break;
  }
  return out.length ? out : [...VOICE_DEFAULT_HINTS];
}

export function bailianEndpoint(cfg: Pick<BailianConfig, "region" | "workspaceId" | "customEndpoint">): string {
  const custom = cfg.customEndpoint.trim();
  if (custom) return custom;
  const id = cfg.workspaceId.trim();
  const region = cfg.region === "ap-southeast-1" ? "ap-southeast-1" : "cn-beijing";
  return `https://${id}.${region}.maas.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation`;
}

function clip(text: string, max: number): string {
  return text.length <= max ? text : text.slice(0, max);
}

/** 一轮 user+assistant 合计不超过 400 字；先保住 user，再截 assistant。 */
export function clipTurn(user: string, assistant: string): VoiceTurn {
  const u = user.trim();
  const a = assistant.trim();
  if (u.length + a.length <= VOICE_MAX_TURN_CHARS) return { user: u, assistant: a };
  if (u.length >= VOICE_MAX_TURN_CHARS) return { user: clip(u, VOICE_MAX_TURN_CHARS), assistant: "" };
  return { user: u, assistant: clip(a, VOICE_MAX_TURN_CHARS - u.length) };
}

function domainText(input: VoiceContextInput): string {
  const lines: string[] = [];
  if (input.glossary.length) lines.push(`Glossary: ${input.glossary.join(", ")}`);
  if (input.includeMeta) {
    if (input.project) lines.push(`Project: ${input.project}`);
    if (input.branch) lines.push(`Branch: ${input.branch}`);
    if (input.agent) lines.push(`Agent: ${input.agent}`);
    if (input.workspace) lines.push(`Workspace: ${input.workspace}`);
    if (input.title) lines.push(`Title: ${input.title}`);
    const skills = (input.skills ?? []).map((s) => s.trim()).filter(Boolean);
    if (skills.length) lines.push(`Skills: ${skills.join(", ")}`);
  }
  return clip(lines.join("\n"), VOICE_MAX_TURN_CHARS);
}

function addHotword(vocab: Record<string, number>, term: string) {
  const t = term.trim();
  if (!t || t.length > 64) return;
  if (Object.keys(vocab).length >= VOICE_VOCAB_CAP && vocab[t] === undefined) return;
  vocab[t] = VOICE_HOTWORD_WEIGHT;
}

/** 组装百炼上下文：热词与项目信息在第一条 user，其后是最近几轮，并守住 5/400 限制。 */
export function buildVoiceContext(input: VoiceContextInput): VoiceBuiltContext {
  const vocabulary: Record<string, number> = {};
  for (const term of input.glossary) addHotword(vocabulary, term);
  if (input.includeMeta) {
    if (input.project) addHotword(vocabulary, input.project);
    for (const skill of input.skills ?? []) addHotword(vocabulary, skill);
  }

  const messages: VoiceContextMessage[] = [];
  const domain = domainText(input);
  if (domain) messages.push({ role: "user", content: [{ type: "input_text", text: domain }] });

  if (input.includeTurns) {
    const recent = (input.turns ?? []).slice(-VOICE_MAX_RECENT_TURNS);
    for (const turn of recent) {
      const clipped = clipTurn(turn.user, turn.assistant);
      if (!clipped.user && !clipped.assistant) continue;
      if (clipped.user) messages.push({ role: "user", content: [{ type: "input_text", text: clipped.user }] });
      if (clipped.assistant) messages.push({ role: "assistant", content: [{ type: "text", text: clipped.assistant }] });
    }
  }

  return { messages: capContextMessages(messages), vocabulary };
}

/** 超出时丢掉最旧的上下文，只留最新的 5 条 input_text 与 5 条 text，并保持 user 在对应 assistant 之前。 */
export function capContextMessages(messages: VoiceContextMessage[]): VoiceContextMessage[] {
  let users = messages.filter((m) => m.role === "user").length;
  let assistants = messages.filter((m) => m.role === "assistant").length;
  const kept = [...messages];
  while ((users > VOICE_MAX_INPUT_TEXT || assistants > VOICE_MAX_ASSISTANT_TEXT) && kept.length) {
    const drop = kept.shift()!;
    if (drop.role === "user") users -= 1;
    else assistants -= 1;
    // 丢掉落单的 assistant，避免没有前置 user。
    if (kept[0]?.role === "assistant") {
      kept.shift();
      assistants -= 1;
    }
  }
  while (kept[0]?.role === "assistant") kept.shift();
  return kept;
}

/** 从会话 transcript 抽出 user/agent 轮次。 */
export function turnsFromTranscript(items: readonly { kind: string; text?: string }[]): VoiceTurn[] {
  const turns: VoiceTurn[] = [];
  let pending = "";
  for (const item of items) {
    if (item.kind === "user" && item.text) {
      if (pending) turns.push({ user: pending, assistant: "" });
      pending = item.text;
    } else if ((item.kind === "agent" || item.kind === "bot" || item.kind === "her") && item.text && pending) {
      turns.push({ user: pending, assistant: item.text });
      pending = "";
    }
  }
  if (pending) turns.push({ user: pending, assistant: "" });
  return turns;
}

export function downsampleTo16k(input: Float32Array, fromRate: number): Float32Array {
  if (!input.length) return new Float32Array(0);
  if (fromRate === VOICE_SAMPLE_RATE) return input;
  const ratio = fromRate / VOICE_SAMPLE_RATE;
  const outLen = Math.max(1, Math.floor(input.length / ratio));
  const out = new Float32Array(outLen);
  for (let i = 0; i < outLen; i++) {
    const src = i * ratio;
    const i0 = Math.min(Math.floor(src), input.length - 1);
    const i1 = Math.min(i0 + 1, input.length - 1);
    const f = src - i0;
    out[i] = input[i0]! * (1 - f) + input[i1]! * f;
  }
  return out;
}

function writeString(view: DataView, offset: number, s: string) {
  for (let i = 0; i < s.length; i++) view.setUint8(offset + i, s.charCodeAt(i));
}

/** 16 kHz 单声道 16-bit PCM WAV。 */
export function encodeWavPcm16Mono(samples: Float32Array, sampleRate = VOICE_SAMPLE_RATE): Uint8Array {
  const dataBytes = samples.length * 2;
  const buf = new ArrayBuffer(44 + dataBytes);
  const view = new DataView(buf);
  writeString(view, 0, "RIFF");
  view.setUint32(4, 36 + dataBytes, true);
  writeString(view, 8, "WAVE");
  writeString(view, 12, "fmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, sampleRate, true);
  view.setUint32(28, sampleRate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  writeString(view, 36, "data");
  view.setUint32(40, dataBytes, true);
  let o = 44;
  for (let i = 0; i < samples.length; i++) {
    const x = Math.max(-1, Math.min(1, samples[i]!));
    view.setInt16(o, x < 0 ? Math.round(x * 0x8000) : Math.round(x * 0x7fff), true);
    o += 2;
  }
  return new Uint8Array(buf);
}

export function silentWav(ms = 200): Uint8Array {
  const n = Math.max(1, Math.round((VOICE_SAMPLE_RATE * ms) / 1000));
  return encodeWavPcm16Mono(new Float32Array(n));
}

export function bytesToBase64(bytes: Uint8Array): string {
  let bin = "";
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) {
    bin += String.fromCharCode(...bytes.subarray(i, i + chunk));
  }
  return btoa(bin);
}

export function wavDataUri(wav: Uint8Array): string {
  return `data:audio/wav;base64,${bytesToBase64(wav)}`;
}

export function serializeBailianRequest(req: VoiceTranscribeRequest): object {
  const messages: object[] = [...req.context.messages];
  messages.push({
    role: "user",
    content: [{ type: "input_audio", input_audio: { data: wavDataUri(req.wav) } }],
  });
  const parameters: Record<string, unknown> = {
    format: "wav",
    sample_rate: "16000",
    keep_dialect: req.keepDialect,
  };
  if (req.languageHints.length) parameters.language_hints = req.languageHints.slice(0, 4);
  if (Object.keys(req.context.vocabulary).length) parameters.vocabulary = req.context.vocabulary;
  return { model: req.model || VOICE_DEFAULT_MODEL, input: { messages }, parameters };
}

function asRecord(v: unknown): Record<string, unknown> | undefined {
  return v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : undefined;
}

function asText(v: unknown): string {
  return typeof v === "string" ? v : "";
}

/** 优先 output.text，其次 sentence.text，再拼接 sentences[].text。 */
export function parseBailianResponse(body: unknown): string {
  const root = asRecord(body);
  const output = asRecord(root?.output) ?? root;
  const primary = asText(output?.text).trim();
  if (primary) return primary;
  const sentence = asRecord(output?.sentence);
  const one = asText(sentence?.text).trim();
  if (one) return one;
  const sentences = Array.isArray(output?.sentences) ? output!.sentences : [];
  const joined = sentences.map((s) => asText(asRecord(s)?.text)).join("").trim();
  if (joined) return joined;
  throw new Error("empty transcript");
}

export function parseBailianError(status: number, body: unknown): string {
  const root = asRecord(body);
  const code = asText(root?.code) || asText(asRecord(root?.error)?.code);
  const message = asText(root?.message) || asText(asRecord(root?.error)?.message) || asText(root?.msg);
  if (code || message) return [code, message].filter(Boolean).join(": ");
  return `HTTP ${status}`;
}

export async function transcribeBailian(
  cfg: BailianConfig,
  req: VoiceTranscribeRequest,
  fetchFn: typeof fetch = fetch,
): Promise<string> {
  const endpoint = bailianEndpoint(cfg);
  if (!cfg.customEndpoint.trim() && !cfg.workspaceId.trim()) throw new Error("Workspace ID is required");
  if (!cfg.apiKey.trim()) throw new Error("API key is required");
  const res = await fetchFn(endpoint, {
    method: "POST",
    headers: { Authorization: `Bearer ${cfg.apiKey.trim()}`, "Content-Type": "application/json" },
    body: JSON.stringify(serializeBailianRequest({ ...req, model: req.model || cfg.model || VOICE_DEFAULT_MODEL })),
  });
  let body: unknown = undefined;
  const raw = await res.text();
  try {
    body = raw ? JSON.parse(raw) : undefined;
  } catch {
    body = { message: raw.slice(0, 200) };
  }
  if (!res.ok) throw new Error(parseBailianError(res.status, body));
  const err = asRecord(body);
  if (err && (asText(err.code) || asText(asRecord(err.error)?.code)) && !asRecord(err.output)) {
    throw new Error(parseBailianError(res.status, body));
  }
  return parseBailianResponse(body);
}

export function createBailianProvider(cfg: BailianConfig, fetchFn: typeof fetch = fetch): VoiceProvider {
  return {
    id: "bailian",
    transcribe: (req) => transcribeBailian(cfg, req, fetchFn),
  };
}
