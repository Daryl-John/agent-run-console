import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

// In development, /api requests go to the Go API on 127.0.0.1:8080.
export default defineConfig({
  plugins: [react()],
  test: { environment: "jsdom" },
  server: { proxy: { "/api": "http://127.0.0.1:8080" } },
});
