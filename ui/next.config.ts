import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // Enable standalone output for Docker deployment
  output: "standalone",
  // Environment variables available on the server (API routes)
  // These are read from .env.local or system environment
  env: {
    // Backend API URL for server-side calls
    BACKEND_API_URL: process.env.BACKEND_API_URL,
  },
};

export default nextConfig;
