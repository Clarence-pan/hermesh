import { contextBridge, ipcRenderer } from "electron";

const listen = <T>(channel: string, cb: (v: T) => void) => {
  const h = (_: unknown, v: T) => cb(v);
  ipcRenderer.on(channel, h);
  return () => ipcRenderer.removeListener(channel, h);
};

contextBridge.exposeInMainWorld("annotateOverlay", {
  send: (msg: unknown) => ipcRenderer.send("html-annotate-overlay", msg),
  onState: (cb: (v: unknown) => void) => listen("html-annotate-overlay-state", cb),
});
