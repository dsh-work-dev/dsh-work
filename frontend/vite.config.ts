import {defineConfig} from "vite";
import {readFileSync} from "node:fs";
import {resolve} from "node:path";
import solid from "@solidjs/vite-plugin";
import wails from "@wailsio/runtime/plugins/vite";

const version =
  readFileSync(new URL("../build/config.yml", import.meta.url), "utf8").match(/version: "([^"]+)"/)?.[1] ??
  "development";

export default defineConfig({
  define: {__APP_VERSION__: JSON.stringify(version)},
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  build: {
    rollupOptions: {
      input: {
        main: resolve(__dirname, "index.html"),
        pet: resolve(__dirname, "pet.html"),
        permission: resolve(__dirname, "permission.html"),
        computerControl: resolve(__dirname, "computer-control.html"),
        computerPointer: resolve(__dirname, "computer-pointer.html"),
      },
    },
  },
  plugins: [solid(), wails("./bindings")],
});
