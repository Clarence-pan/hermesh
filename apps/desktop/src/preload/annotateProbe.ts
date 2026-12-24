import { contextBridge, ipcRenderer } from "electron";

// 预览页的隔离世界 1000：只把回报通道交给探针，页面主世界看不到。
contextBridge.exposeInIsolatedWorld(1000, "hermeshAnnotateHost", {
  report: (payload: unknown) => ipcRenderer.send("html-annotate-probe", payload),
});
