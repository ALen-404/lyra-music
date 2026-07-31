import type { Metadata } from "next";
import { IBM_Plex_Mono, IBM_Plex_Sans } from "next/font/google";
import { PlayerProvider } from "@/lib/player";
import "./globals.css";

// Plex rather than the usual geometric sans: it is a technical family with
// actual humanist detail, and its mono is a real companion rather than an
// afterthought. That matters here because the mono is not decoration — it
// carries the seeds, timecodes and recipes the product exists to keep.
const plexSans = IBM_Plex_Sans({
  subsets: ["latin"],
  weight: ["400", "500", "600"],
  variable: "--font-plex-sans",
  display: "swap",
});

const plexMono = IBM_Plex_Mono({
  subsets: ["latin"],
  weight: ["400", "500"],
  variable: "--font-plex-mono",
  display: "swap",
});

export const metadata: Metadata = {
  title: "Lyra — self-hosted AI music generation",
  description:
    "Your keys, your storage, your takes. The layer that remembers what the model actually did.",
};

// Rendered per request so LYRA_API_URL is read from the environment at runtime.
// Baking it in at build time meant anyone behind a reverse proxy had to rebuild
// the image to change a URL.
export const dynamic = "force-dynamic";

export default function RootLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  const apiUrl =
    process.env.LYRA_API_URL ??
    process.env.NEXT_PUBLIC_API_URL ??
    "http://localhost:8080";

  return (
    <html lang="en" className={`${plexSans.variable} ${plexMono.variable}`}>
      <head>
        <script
          // JSON.stringify escapes the value, so a hostile env var cannot break
          // out of the string literal.
          dangerouslySetInnerHTML={{
            __html: `window.__LYRA_API_URL__=${JSON.stringify(apiUrl)}`,
          }}
        />
      </head>
      <body className="antialiased">
        <PlayerProvider>{children}</PlayerProvider>
      </body>
    </html>
  );
}
