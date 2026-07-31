import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "Lyra — open-source AI music workstation",
  description:
    "Self-hosted AI music generation. Bring your own model provider and keep every take.",
};

export default function RootLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="en">
      <body className="antialiased">{children}</body>
    </html>
  );
}
