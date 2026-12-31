import type { Metadata, Viewport } from "next";
import Link from "next/link";
import { Nav } from "@/components/Nav";
import "./globals.css";

export const metadata: Metadata = {
  title: { default: "Zare (ዛሬ): what happened today, for you", template: "%s · Zare" },
  description:
    "One short Telegram message a day with new internships, jobs, scholarships and events from channels that agreed to take part.",
};

export const viewport: Viewport = {
  width: "device-width",
  initialScale: 1,
  themeColor: [
    { media: "(prefers-color-scheme: light)", color: "#fbf8f3" },
    { media: "(prefers-color-scheme: dark)", color: "#14161a" },
  ],
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body>
        <header className="site-header">
          <div className="wrap header-row">
            <Link href="/" className="brand" aria-label="Zare home">
              <span className="brand-mark" lang="am">
                ዛሬ
              </span>
              <span className="brand-name">Zare</span>
            </Link>
            <Nav />
          </div>
        </header>
        <main className="wrap main">{children}</main>
        <footer className="site-footer">
          <div className="wrap footer-row">
            <span>Zare only reads channels whose owners agreed.</span>
            <Link href="/privacy">Privacy</Link>
          </div>
        </footer>
      </body>
    </html>
  );
}
