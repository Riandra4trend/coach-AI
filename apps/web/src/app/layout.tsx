import type { Metadata, Viewport } from "next";
import { Suspense } from "react";
import "./globals.css";
import { Providers } from "./providers";
import { Shell } from "../components/shell";
import { THEME_STORAGE_KEY } from "../lib/theme";

export const metadata: Metadata = {
  title: "Football Coach AI",
  description: "Coaching workspace for football academies: teams, players, training plans, schedule and coaching knowledge.",
  robots: { index: false, follow: false },
};
export const viewport: Viewport = { width: "device-width", initialScale: 1 };

// Applied before paint so a coach who chose dark mode never sees a light flash on the touchline.
const themeScript = `(function(){try{var t=localStorage.getItem(${JSON.stringify(THEME_STORAGE_KEY)});if(!t){t=window.matchMedia("(prefers-color-scheme: dark)").matches?"dark":"light";}document.documentElement.dataset.theme=t;}catch(e){}})();`;

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning>
      <head><script dangerouslySetInnerHTML={{ __html: themeScript }} /></head>
      <body>
        <Providers>
          <Suspense fallback={<main className="signin"><p className="loading">Loading workspace…</p></main>}>
            <Shell>{children}</Shell>
          </Suspense>
        </Providers>
      </body>
    </html>
  );
}
