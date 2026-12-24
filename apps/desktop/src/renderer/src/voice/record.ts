import { downsampleTo16k, encodeWavPcm16Mono } from "@hermesh/core";

const MAX_MS = 60_000;

export type VoiceRecorder = {
  stop: () => Promise<Uint8Array>;
  cancel: () => void;
};

/** 用 Web Audio 录 16 kHz 单声道 WAV，不依赖 ffmpeg。 */
export async function startVoiceRecord(): Promise<VoiceRecorder> {
  const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
  const ctx = new AudioContext();
  const sampleRate = ctx.sampleRate || 48000;
  const source = ctx.createMediaStreamSource(stream);
  const chunks: Float32Array[] = [];
  const proc = ctx.createScriptProcessor(4096, 1, 1);
  const mute = ctx.createGain();
  mute.gain.value = 0;
  let collected = 0;
  const maxSamples = sampleRate * 60;
  proc.onaudioprocess = (e) => {
    if (collected >= maxSamples) return;
    const data = new Float32Array(e.inputBuffer.getChannelData(0));
    chunks.push(data);
    collected += data.length;
  };
  source.connect(proc);
  proc.connect(mute);
  mute.connect(ctx.destination);
  let timer = window.setTimeout(() => undefined, MAX_MS);

  const teardown = () => {
    window.clearTimeout(timer);
    proc.disconnect();
    source.disconnect();
    mute.disconnect();
    stream.getTracks().forEach((t) => t.stop());
    void ctx.close();
  };

  return {
    async stop() {
      teardown();
      const total = chunks.reduce((n, c) => n + c.length, 0);
      const merged = new Float32Array(total);
      let o = 0;
      for (const c of chunks) {
        merged.set(c, o);
        o += c.length;
      }
      const capped = merged.length > sampleRate * 60 ? merged.subarray(0, sampleRate * 60) : merged;
      const samples = downsampleTo16k(capped, sampleRate);
      return encodeWavPcm16Mono(samples);
    },
    cancel() {
      teardown();
    },
  };
}

export function formatElapsed(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}
