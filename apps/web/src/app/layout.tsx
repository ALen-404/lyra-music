import type { Metadata } from "next";
import { IBM_Plex_Mono, IBM_Plex_Sans } from "next/font/google";
import { PlayerProvider } from "@/lib/player";
import { StoreProvider } from "@/lib/store";
import { ToastProvider } from "@/components/shell/Toasts";
import { Shell } from "@/components/shell/Shell";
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
  // LYRA_API_URL wins when set — behind a reverse proxy it is the only thing
  // that knows the real address. Otherwise it is composed from the port the
  // API was actually published on, because Compose cannot nest substitutions
  // and a hardcoded 8080 breaks the moment the README's own advice is followed.
  const apiUrl =
    process.env.LYRA_API_URL ||
    process.env.NEXT_PUBLIC_API_URL ||
    `http://localhost:${process.env.LYRA_API_PORT || "8080"}`;

  return (
    <html lang="en" data-motion="system" className={`${plexSans.variable} ${plexMono.variable}`}>
      <head>
        <script
          // JSON.stringify escapes the value, so a hostile env var cannot break
          // out of the string literal.
          dangerouslySetInnerHTML={{
            __html:
              `window.__LYRA_API_URL__=${JSON.stringify(apiUrl)};` +
              // Applied before first paint. Reading the preference in an effect
              // would animate one frame at full travel before settling, which
              // is precisely the frame someone who asked for less motion did
              // not want to see.
              `try{var m=localStorage.getItem("lyra.motion");if(m)document.documentElement.dataset.motion=m}catch(e){}`,
          }}
        />
      </head>
      <body className="antialiased">
        {/*
          Providers and chrome live above the router outlet, so moving between
          Create, a run, a take and the library re-renders only `children`.
          Nothing refetches, and — the reason it is arranged this way — the
          audio element is never unmounted, so playback survives navigation.
        */}
        <StoreProvider>
          <PlayerProvider>
            <ToastProvider>
              <Shell>{children}</Shell>
            </ToastProvider>
          </PlayerProvider>
        </StoreProvider>
      </body>
    </html>
  );
}
