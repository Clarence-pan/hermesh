import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import path from "node:path";

export default defineConfig({
  plugins: [react()],
  root: path.join(import.meta.dirname),
  server: { host: "127.0.0.1", port: 4177, strictPort: true },
});
