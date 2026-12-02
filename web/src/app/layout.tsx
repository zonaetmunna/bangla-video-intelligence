import type { Metadata } from "next";
import localFont from "next/font/local";
import Link from "next/link";
import "./globals.css";

// Noto Sans Bengali is bundled in ./fonts (SIL OFL 1.1, see fonts/OFL.txt), so the build
// needs no network. It covers Bangla and Latin, so code-switched lines look even.
const bengali = localFont({
  src: [
    { path: "./fonts/NotoSansBengali-Regular.ttf", weight: "400", style: "normal" },
    { path: "./fonts/NotoSansBengali-Bold.ttf", weight: "700", style: "normal" },
  ],
  variable: "--font-bengali",
  display: "swap",
  fallback: ["system-ui", "sans-serif"],
});

export const metadata: Metadata = {
  title: "Bangla Video Intelligence",
  description: "Bangla lecture subtitles, chapters, search and cited answers.",
};

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html lang="en" className={`${bengali.variable} h-full antialiased`}>
      <body className="flex min-h-full flex-col">
        <a
          href="#main"
          className="sr-only focus:not-sr-only focus:absolute focus:left-2 focus:top-2 focus:z-50 focus:rounded focus:bg-accent focus:px-3 focus:py-2 focus:text-on-accent"
        >
          Skip to main content
        </a>
        <header className="border-b border-line">
          <div className="mx-auto flex w-full max-w-6xl items-center justify-between gap-4 px-4 py-3">
            <Link href="/" className="font-semibold">
              Bangla Video Intelligence
            </Link>
            <nav aria-label="Main">
              <ul className="flex gap-4 text-sm">
                <li>
                  <Link href="/" className="hover:underline">
                    Home
                  </Link>
                </li>
                <li>
                  <Link href="/video/demo-sample/" className="hover:underline">
                    Sample lecture
                  </Link>
                </li>
              </ul>
            </nav>
          </div>
        </header>
        <main id="main" tabIndex={-1} className="mx-auto flex w-full max-w-6xl flex-1 flex-col gap-8 px-4 py-8">
          {children}
        </main>
        <footer className="border-t border-line">
          <div className="mx-auto w-full max-w-6xl px-4 py-4 text-xs text-muted">
            Open source (Apache-2.0). Static demo: all data is precomputed, no account needed.
          </div>
        </footer>
      </body>
    </html>
  );
}
