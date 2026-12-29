import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  experimental: {
    goRoutes: true,
  },
  // Keep Next.js inside this folder, away from the go.mod at the repo root.
  turbopack: {
    root: __dirname,
  },
};

export default nextConfig;
