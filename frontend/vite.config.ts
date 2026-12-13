import react from "@vitejs/plugin-react";
import { readFileSync } from "node:fs";
import { defineConfig } from "vite";
import wails from "@wailsio/runtime/plugins/vite";

/** The version under `info:` in build/config.yml, the one packaged builds carry. */
function appVersion(): string {
    try {
        const config = readFileSync(new URL("../build/config.yml", import.meta.url), "utf8");
        return /^info:[\s\S]*?^\s+version:\s*"([^"]+)"/m.exec(config)?.[1] ?? "";
    } catch {
        return "";
    }
}

// https://vitejs.dev/config/
export default defineConfig({
    define: { __APP_VERSION__: JSON.stringify(appVersion()) },
    server: {
        host: "127.0.0.1",
        port: Number(process.env.WAILS_VITE_PORT) || 9245,
        strictPort: true,
    },
    plugins: [react(), wails("./bindings")],
});
