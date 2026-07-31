import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "Lyra — open-source AI music workstation",
  description:
    "Self-hosted AI music generation. Bring your own model provider and keep every take.",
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
    <html lang="en">
      <head>
        <script
          // JSON.stringify escapes the value, so a hostile env var cannot break
          // out of the string literal.
          dangerouslySetInnerHTML={{
            __html: `window.__LYRA_API_URL__=${JSON.stringify(apiUrl)}`,
          }}
        />
      </head>
      <body className="antialiased">{children}</body>
    </html>
  );
}
