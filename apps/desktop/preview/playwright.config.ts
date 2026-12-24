import { defineConfig } from "@playwright/test";
import path from "node:path";

export default defineConfig({
  testDir: ".",
  timeout: 60_000,
  use: { viewport: { width: 1100, height: 800 }, baseURL: "http://127.0.0.1:4177" },
  webServer: {
    command: "pnpm exec vite --config preview/vite.config.ts --host 127.0.0.1 --port 4177 --strictPort",
    url: "http://127.0.0.1:4177/reflection.html",
    reuseExistingServer: true,
    cwd: path.join(import.meta.dirname, ".."),
    timeout: 60_000,
  },
});
