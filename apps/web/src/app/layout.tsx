import type { Metadata, Viewport } from "next";
import { Suspense } from "react";
import "./globals.css";
import { Providers } from "./providers";
import { Shell } from "../components/shell";

export const metadata: Metadata = {
  title: "Football Coach AI",
  description: "Coaching workspace for football academies: teams, players, training plans, schedule and coaching knowledge.",
};
export const viewport: Viewport = { width: "device-width", initialScale: 1 };

// Applied before paint so a coach who chose dark mode never sees a light flash on the touchline.
const themeScript = `(function(){try{var t=localStorage.getItem("coach.theme");if(!t){t=window.matchMedia("(prefers-color-scheme: dark)").matches?"dark":"light";}document.documentElement.dataset.theme=t;}catch(e){}})();`;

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
