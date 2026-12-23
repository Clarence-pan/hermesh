import { describe, expect, test } from "vitest";
import {
  VOICE_MAX_TURN_CHARS,
  bailianEndpoint,
  buildVoiceContext,
  capContextMessages,
  clipTurn,
  createBailianProvider,
  downsampleTo16k,
  encodeWavPcm16Mono,
  parseBailianError,
  parseBailianResponse,
  parseGlossary,
  parseLanguageHints,
  serializeBailianRequest,
  silentWav,
  turnsFromTranscript,
  wavDataUri,
} from "./voice";

describe("wav encoder", () => {
  test("writes a 16 kHz mono PCM header and sample bytes", () => {
    const samples = new Float32Array([0, 0.5, -0.5, 1, -1]);
    const wav = encodeWavPcm16Mono(samples);
    const view = new DataView(wav.buffer, wav.byteOffset, wav.byteLength);
    expect(String.fromCharCode(...wav.subarray(0, 4))).toBe("RIFF");
    expect(String.fromCharCode(...wav.subarray(8, 12))).toBe("WAVE");
    expect(view.getUint16(22, true)).toBe(1);
    expect(view.getUint32(24, true)).toBe(16000);
    expect(view.getUint16(34, true)).toBe(16);
    expect(view.getUint32(40, true)).toBe(samples.length * 2);
    expect(wav.byteLength).toBe(44 + samples.length * 2);
    expect(view.getInt16(44, true)).toBe(0);
    expect(view.getInt16(46, true)).toBe(Math.round(0.5 * 0x7fff));
  });

  test("downsamples 48 kHz to 16 kHz", () => {
    const input = new Float32Array(48);
    for (let i = 0; i < input.length; i++) input[i] = i / 48;
    const out = downsampleTo16k(input, 48000);
    expect(out.length).toBe(16);
  });

  test("silent wav is a short valid clip", () => {
    const wav = silentWav(200);
    expect(wav.byteLength).toBe(44 + 16000 * 0.2 * 2);
  });
});

describe("context builder", () => {
  test("puts glossary and project identifiers first, then recent turns", () => {
    const built = buildVoiceContext({
      includeMeta: true,
      includeTurns: true,
      glossary: ["Hermesh", "hermeshd"],
      project: "hermesh",
      branch: "main",
      agent: "claude",
      workspace: "/repo",
      title: "voice",
      skills: ["review"],
      turns: [
        { user: "old", assistant: "older" },
        { user: "please open Composer.tsx", assistant: "opened" },
        { user: "add a mic", assistant: "done" },
      ],
    });
    expect(built.messages[0]).toEqual({
      role: "user",
      content: [{ type: "input_text", text: expect.stringContaining("Glossary: Hermesh, hermeshd") }],
    });
    expect(built.messages[0]?.content[0]).toMatchObject({ text: expect.stringContaining("Project: hermesh") });
    expect(built.messages.map((m) => m.role)).toEqual(["user", "user", "assistant", "user", "assistant", "user", "assistant"]);
    expect(built.vocabulary).toMatchObject({ Hermesh: 5, hermeshd: 5, hermesh: 5, review: 5 });
  });

  test("keeps at most 5 input_text and 5 text messages, newest turns", () => {
    const turns = Array.from({ length: 8 }, (_, i) => ({ user: `u${i}`, assistant: `a${i}` }));
    const built = buildVoiceContext({
      includeMeta: true,
      includeTurns: true,
      glossary: ["hot"],
      project: "p",
      turns,
    });
    const users = built.messages.filter((m) => m.role === "user");
    const assistants = built.messages.filter((m) => m.role === "assistant");
    expect(users.length).toBeLessThanOrEqual(5);
    expect(assistants.length).toBeLessThanOrEqual(5);
    expect(built.messages.at(-2)).toMatchObject({ role: "user", content: [{ text: "u7" }] });
    expect(built.messages.at(-1)).toMatchObject({ role: "assistant", content: [{ text: "a7" }] });
  });

  test("clips each turn to 400 characters", () => {
    const user = "u".repeat(300);
    const assistant = "a".repeat(300);
    const clipped = clipTurn(user, assistant);
    expect(clipped.user.length + clipped.assistant.length).toBe(VOICE_MAX_TURN_CHARS);
    expect(clipped.user).toBe(user);
    expect(clipped.assistant.length).toBe(100);
  });

  test("drops a leading assistant after capping", () => {
    const messages = capContextMessages([
      { role: "assistant", content: [{ type: "text", text: "orphan" }] },
      { role: "user", content: [{ type: "input_text", text: "u" }] },
    ]);
    expect(messages[0]?.role).toBe("user");
  });

  test("pairs transcript user and agent rows", () => {
    expect(turnsFromTranscript([
      { kind: "user", text: "hi" },
      { kind: "thinking", text: "..." },
      { kind: "agent", text: "hello" },
    ])).toEqual([{ user: "hi", assistant: "hello" }]);
  });
});

describe("bailian request and response", () => {
  test("builds the regional workspace URL unless a custom endpoint is set", () => {
    expect(bailianEndpoint({ region: "cn-beijing", workspaceId: "ws1", customEndpoint: "" }))
      .toBe("https://ws1.cn-beijing.maas.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation");
    expect(bailianEndpoint({ region: "ap-southeast-1", workspaceId: "ws1", customEndpoint: "" }))
      .toBe("https://ws1.ap-southeast-1.maas.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation");
    expect(bailianEndpoint({ region: "cn-beijing", workspaceId: "ws1", customEndpoint: "https://example.test/asr" }))
      .toBe("https://example.test/asr");
  });

  test("serializes wav, context, dialect, hints and vocabulary", () => {
    const wav = silentWav(20);
    const body = serializeBailianRequest({
      wav,
      context: buildVoiceContext({ includeMeta: false, includeTurns: false, glossary: ["Kelira"] }),
      keepDialect: false,
      languageHints: ["zh", "en"],
      model: "qwen-audio-3.1-asr-flash",
    }) as {
      model: string;
      input: { messages: { role: string; content: { type: string }[] }[] };
      parameters: Record<string, unknown>;
    };
    expect(body.model).toBe("qwen-audio-3.1-asr-flash");
    expect(body.parameters).toMatchObject({ format: "wav", sample_rate: "16000", keep_dialect: false, language_hints: ["zh", "en"], vocabulary: { Kelira: 5 } });
    const last = body.input.messages.at(-1)!;
    expect(last.role).toBe("user");
    expect(last.content[0]?.type).toBe("input_audio");
    expect(wavDataUri(wav).startsWith("data:audio/wav;base64,")).toBe(true);
  });

  test("parses output.text, sentence.text, and sentences", () => {
    expect(parseBailianResponse({ output: { text: " hello " } })).toBe("hello");
    expect(parseBailianResponse({ output: { sentence: { text: "world" } } })).toBe("world");
    expect(parseBailianResponse({ output: { sentences: [{ text: "a" }, { text: "b" }] } })).toBe("ab");
  });

  test("surfaces API error payloads", () => {
    expect(parseBailianError(401, { code: "InvalidApiKey", message: "bad key" })).toBe("InvalidApiKey: bad key");
  });

  test("transcribes through a mocked fetch", async () => {
    const fetchFn: typeof fetch = async (url, init) => {
      expect(String(url)).toContain("ws1.cn-beijing.maas.aliyuncs.com");
      expect((init?.headers as Record<string, string>).Authorization).toBe("Bearer sk-test");
      const sent = JSON.parse(String(init?.body));
      expect(sent.parameters.format).toBe("wav");
      return new Response(JSON.stringify({ output: { text: "打开设置" } }), { status: 200 });
    };
    const provider = createBailianProvider({
      region: "cn-beijing",
      workspaceId: "ws1",
      apiKey: "sk-test",
      customEndpoint: "",
      model: "qwen-audio-3.1-asr-flash",
    }, fetchFn);
    const text = await provider.transcribe({
      wav: silentWav(20),
      context: { messages: [], vocabulary: {} },
      keepDialect: false,
      languageHints: ["zh", "en"],
      model: "qwen-audio-3.1-asr-flash",
    });
    expect(text).toBe("打开设置");
  });

  test("throws on non-2xx", async () => {
    const fetchFn: typeof fetch = async () => new Response(JSON.stringify({ code: "InvalidApiKey", message: "nope" }), { status: 401 });
    await expect(createBailianProvider({
      region: "cn-beijing", workspaceId: "ws1", apiKey: "bad", customEndpoint: "", model: "qwen-audio-3.1-asr-flash",
    }, fetchFn).transcribe({
      wav: silentWav(20), context: { messages: [], vocabulary: {} }, keepDialect: false, languageHints: ["zh"], model: "",
    })).rejects.toThrow("InvalidApiKey: nope");
  });
});

describe("glossary and language hints", () => {
  test("splits commas and newlines", () => {
    expect(parseGlossary("Kelira, hermeshd\nQwen")).toEqual(["Kelira", "hermeshd", "Qwen"]);
  });
  test("keeps at most 4 language codes", () => {
    expect(parseLanguageHints("zh, en, ja, ko, de")).toEqual(["zh", "en", "ja", "ko"]);
    expect(parseLanguageHints("")).toEqual(["zh", "en"]);
  });
});
