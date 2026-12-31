import type { NextConfig } from "next";

// The browser only talks to this site. Requests to /api/* are passed to the
// Go API, so the session cookie stays first-party.
// API_URL is read at build time (the Docker build sets it to http://api:8081).
const api = process.env.API_URL ?? "http://localhost:8081";

const config: NextConfig = {
  output: "standalone",
  poweredByHeader: false,
  async rewrites() {
    return [{ source: "/api/:path*", destination: `${api}/api/:path*` }];
  },
  async headers() {
    return [
      {
        source: "/:path*",
        headers: [
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
          // No one may put this site in a frame (clickjacking).
          { key: "Content-Security-Policy", value: "frame-ancestors 'none'" },
        ],
      },
    ];
  },
};

export default config;
