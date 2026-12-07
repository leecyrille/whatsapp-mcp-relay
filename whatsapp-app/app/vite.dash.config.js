// The dashboards as a web page of their own, served by the relay at /dash/ for phones and browsers.
import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";

export default defineConfig({
  plugins: [svelte()],
  base: "/dash/",
  clearScreen: false,
  build: {
    target: "es2022",
    outDir: "dist-dash",
    sourcemap: false,
    rollupOptions: { input: { index: "dash.html" } },
  },
});
