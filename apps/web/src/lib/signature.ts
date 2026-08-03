/**
 * A take's signature mark.
 *
 * The seed already decides the audio, so it decides this too: two arcs over a
 * gradient field, drawn from the seed's own bits. Same recipe, same mark.
 *
 * That makes it a visualisation of the record rather than decoration — which
 * is why it is not generated cover art. Cover art would cost a model call, a
 * wait and a bill, and it would be a picture *about* the take rather than a
 * picture *of* its recipe. This is free, instant, and true: a take that is
 * still queued can already show the mark it will have, because Lyra mints the
 * seed before dispatch.
 */

/** Deterministic. Never Math.random — the whole point is reproducibility. */
export function rng(seed: number): () => number {
  let s = (seed ^ 0x9e3779b9) >>> 0;
  return () => {
    s ^= s << 13;
    s >>>= 0;
    s ^= s >> 17;
    s ^= s << 5;
    s >>>= 0;
    return s / 4294967296;
  };
}

// Drawn once per (seed, size) and kept as a data URI, so a library of a
// hundred takes puts zero canvases in the document.
const cache = new Map<string, string>();

export function signature(seed: number, size: number): string {
  const key = `${seed}@${size}`;
  const hit = cache.get(key);
  if (hit) return hit;

  // Server render has no canvas; callers fall back to a plain surface until
  // hydration, which is one frame and never a layout shift.
  if (typeof document === "undefined") return "";

  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = size * dpr;
  const ctx = canvas.getContext("2d");
  if (!ctx) return "";
  ctx.scale(dpr, dpr);

  const rand = rng(seed);
  // Hue kept in a narrow band relative to its partner, so a column of forty
  // reads as one family rather than a bag of sweets.
  const base = seed % 360;
  const second = (base + 40 + rand() * 60) % 360;

  const field = ctx.createLinearGradient(0, 0, size, size);
  field.addColorStop(0, `hsl(${base} 58% 44%)`);
  field.addColorStop(1, `hsl(${second} 54% 19%)`);
  ctx.fillStyle = field;
  ctx.fillRect(0, 0, size, size);

  const arcs = 3 + Math.floor(rand() * 4);
  for (let i = 0; i < arcs; i++) {
    ctx.beginPath();
    ctx.arc(
      (0.2 + rand() * 0.6) * size,
      (0.2 + rand() * 0.6) * size,
      (0.18 + rand() * 0.6) * size,
      rand() * Math.PI * 2,
      rand() * Math.PI * 2 + 0.7 + rand() * 2.4,
    );
    ctx.strokeStyle = `hsl(${(base + i * 26) % 360} 84% ${70 + rand() * 22}% / ${0.26 + rand() * 0.38})`;
    // Scaled with the mark so a 32px row and a 320px hero read the same.
    ctx.lineWidth = (1 + rand() * 3.5) * (size / 56);
    ctx.stroke();
  }

  const url = canvas.toDataURL();
  cache.set(key, url);
  return url;
}

/**
 * A stable number for something that has no seed.
 *
 * An imported take was never rolled, so it has nothing to draw a mark from —
 * and an empty grey square in a column of marks reads as a broken take rather
 * than a brought-in one. Its id is stable and unique, so it can stand in for
 * the seed as an *identity*. It is deliberately not called a seed anywhere the
 * user can see: the mark says "this is that file", not "this is reproducible".
 */
export function identity(id: string): number {
  let h = 2166136261;
  for (let i = 0; i < id.length; i++) {
    h ^= id.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return Math.abs(h) % (1 << 31);
}

/**
 * Waveform bar heights, also from the seed, so a take's shape and its mark
 * agree with each other and with its audio.
 */
export function barHeights(seed: number, count: number): number[] {
  const rand = rng(seed + 77);
  return Array.from({ length: count }, (_, i) => {
    const envelope = 0.32 + Math.abs(Math.sin((i / count) * Math.PI * 2.3)) * 0.58;
    return Math.max(8, Math.round((0.25 + rand() * 0.75) * envelope * 100));
  });
}
