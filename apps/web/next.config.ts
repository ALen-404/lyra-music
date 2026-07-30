import path from "node:path";
import type { NextConfig } from "next";

const config: NextConfig = {
  reactStrictMode: true,
  // Standalone output keeps the runtime image small; the tracing root has to
  // point at the workspace so pnpm's symlinked deps get traced correctly.
  output: "standalone",
  outputFileTracingRoot: path.join(import.meta.dirname, "../../"),
  // The browser talks to the Go API directly rather than proxying through
  // Next.js — one less hop, and no buffering surprises on the SSE stream.
  env: {
    NEXT_PUBLIC_API_URL: process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080",
  },
};

export default config;
