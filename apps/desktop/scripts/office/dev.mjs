import { createRequire } from "node:module";
import { join, resolve } from "node:path";
import { createReadStream } from "node:fs";
import { createServer } from "vite";
import react from "@vitejs/plugin-react";
import { files } from "./fixtures.mjs";

const repo = resolve(process.argv[2]);
const local = createRequire(join(repo, "package.json"));
const server = await createServer({
  root: import.meta.dirname,
  configFile: false,
  server: { host: "127.0.0.1", fs: { allow: [resolve(import.meta.dirname, "../../../.."), join(repo, "packages")] } },
  resolve: { dedupe: ["react", "react-dom"] },
  plugins: [react(), {
    name: "local-office",
    enforce: "pre",
    resolveId(name) {
      if (name.startsWith("@betteroffice/")) return local.resolve(name);
    },
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const name = req.url.slice(1);
        if (!Object.hasOwn(files, name)) return next();
        createReadStream(join(repo, files[name])).on("error", next).pipe(res);
      });
    },
  }],
});
await server.listen();
for (const name of Object.keys(files)) console.log(server.resolvedUrls.local[0] + "?" + name);
