import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

// In development, /api requests go to the Go API on 127.0.0.1:8080. Launch
// requests also carry CONSOLE_LAUNCH_TOKEN, read here so it never reaches client code.
const launchToken = process.env.CONSOLE_LAUNCH_TOKEN?.trim();
export default defineConfig({
  plugins: [react()],
  test: { environment: "jsdom" },
  server: {
    proxy: {
      "/api/launch": {
        target: "http://127.0.0.1:8080",
        headers: launchToken ? { "X-Launch-Token": launchToken } : {},
      },
      "/api": "http://127.0.0.1:8080",
    },
  },
});
