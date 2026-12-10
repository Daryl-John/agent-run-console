import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In development, /api requests go to the Go API on :8080.
export default defineConfig({
  plugins: [react()],
  server: { proxy: { "/api": "http://localhost:8080" } },
});
