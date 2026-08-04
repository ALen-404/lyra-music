/**
 * Typed client for the Lyra control plane.
 *
 * These types mirror the Go structs in apps/api/internal/store and
 * internal/provider. Until there is a generated contract, changing one side
 * means changing the other.
 */

declare global {
  interface Window {
    __LYRA_API_URL__?: string;
  }
}

/**
 * Where the API lives. Injected per request by the root layout, so the same
 * build works behind any reverse proxy; the build-time value is only a fallback
 * for `next dev` and for anyone still setting NEXT_PUBLIC_API_URL.
 */
export const API_URL =
  (typeof window !== "undefined" && window.__LYRA_API_URL__) ||
  process.env.NEXT_PUBLIC_API_URL ||
  "http://localhost:8080";

/** Thrown when the server has a password set and this browser has not used it. */
export class UnauthorizedError extends Error {
  constructor() {
    super("this Lyra requires a password");
    this.name = "UnauthorizedError";
  }
}

export type GenerationStatus =
  | "queued"
  | "running"
  | "succeeded"
  | "failed"
  | "canceled";

export interface Generation {
  id: string;
  projectId?: string;
  /**
   * What a person called this take. Absent until they do.
   *
   * One press of Generate makes up to eight takes sharing a prompt exactly, so
   * the prompt titles a run and not a take — which is why a library of a
   * hundred reads as one string repeated.
   */
  name?: string;
  prompt: string;
  lyrics: string;
  provider: string;
  model: string;
  status: GenerationStatus;
  progress: number;
  message: string;
  error?: string;
  audioKey?: string;
  durationSec?: number;
  attempt: number;
  /** Minted by Lyra before dispatch. Present on every take. */
  seed?: number;
  /** The take this one was rolled from. */
  parentId?: string;
  /** Groups takes requested together. */
  batchId?: string;
  /** What the provider reported about the run. Shape varies by provider. */
  meta: Record<string, unknown>;
  /** What was asked for, including provider-specific knobs. */
  params: Record<string, unknown> & { durationSec?: number };
  /** Rolls spent because the audio failed its checks. */
  qualityRetries: number;
  /**
   * The catalogue price at the moment this take was queued, not now.
   *
   * Absent means the price was unknown then — never render it as zero. It is
   * stored per take precisely so a later catalogue change cannot rewrite what
   * last month cost; deriving it from the live catalogue does exactly that.
   */
  costEstimateUsd?: number;
  /** Starred, and therefore kept when pruning. */
  favourite: boolean;
  /** What this run was asked to do. */
  task: Task;
  /** The take whose audio this was made out of. */
  sourceId?: string;
  rangeStartSec?: number;
  rangeEndSec?: number;
  /**
   * How far from the source this take was allowed to travel, 0 to 1. Absent
   * means the model's own default was left alone, which is not the same as 0.
   */
  strength?: number;
  /** What it was asked not to contain. */
  avoid?: string;
  /** True when no singing was asked for. */
  instrumental?: boolean;
  /** The language the singing was asked for in, as a short code. */
  vocalLanguage?: string;
  /** One sentence on what to do about `error`. Derived by the server on read. */
  errorHint?: string;
  createdAt: string;
  updatedAt: string;
}

export interface Model {
  id: string;
  label: string;
  description: string;
  maxSec: number;
  supportsLyrics: boolean;
  /** Expected cost of one run. Absent means unknown — never render it as 0. */
  costPerRunUsd?: number;
  /** Verbs beyond plain generation. Absent means generate-only. */
  tasks?: Task[];
  /**
   * Controls this model reads beyond the prompt and the seed. Absent means
   * there are none — and a control that does nothing is worse than one that is
   * absent, because the user believes they said something.
   */
  knobs?: Knob[];
}

export type Task = "generate" | "extend" | "repaint" | "cover";

/** A control beyond the prompt and the seed. */
export type Knob = "strength" | "avoid";

/**
 * Plain names for the verbs. The user does not need the word "repaint" — they
 * need to know what the button does to the thing they just listened to.
 */
export const TASK_LABELS: Record<Exclude<Task, "generate">, string> = {
  extend: "Make it longer",
  repaint: "Redo a part",
  cover: "Same song, new style",
};

export const TASK_HINTS: Record<Exclude<Task, "generate">, string> = {
  extend: "Continues past the end of this track.",
  repaint: "Replaces a stretch of this track, keeping the rest.",
  cover: "Performs this track again from a new description.",
};

/**
 * How a derived track describes where it came from, in the past tense.
 *
 * The stored value is `repaint`, which is a word about diffusion rather than a
 * word about music. Nobody has ever said "I repainted the second verse".
 */
export const VERB_PAST: Record<Exclude<Task, "generate">, string> = {
  extend: "made longer",
  repaint: "part redone",
  cover: "new style",
};

export function modelSupports(model: Model | null | undefined, task: Task): boolean {
  if (!model) return false;
  if (task === "generate") return true;
  return (model.tasks ?? []).includes(task);
}

export function modelHonours(model: Model | null | undefined, knob: Knob): boolean {
  return (model?.knobs ?? []).includes(knob);
}

/**
 * Whether the distance dial means anything for a verb.
 *
 * Only where there is a span to hold on to. A continuation has nothing to stay
 * near, and generating from scratch has no source at all — the server refuses
 * both, so offering the control would be offering a request that bounces.
 */
export function takesStrength(task: Task): boolean {
  return task === "repaint" || task === "cover";
}

/**
 * One phrase you can add to a prompt with a click.
 *
 * `phrase` is what joins the prompt when it differs from what the chip says —
 * "1980s" is a good chip and a poor prompt.
 */
export interface Style {
  label: string;
  phrase?: string;
}

export interface StyleGroup {
  id: string;
  label: string;
  order?: number;
  styles: Style[];
}

/** What a chip actually contributes to the prompt. */
export const styleText = (s: Style) => (s.phrase?.trim() || s.label.trim());

/**
 * The languages the model sings in, for a picker.
 *
 * Only the ones worth offering by name — the full list upstream is fifty codes
 * long, most of which nobody will reach for, and a fifty-item dropdown above a
 * prompt field is a worse control than a short one plus "leave it to the model".
 */
export const VOCAL_LANGUAGES: { code: string; label: string }[] = [
  { code: "", label: "Whatever fits" },
  { code: "en", label: "English" },
  { code: "zh", label: "Mandarin" },
  { code: "yue", label: "Cantonese" },
  { code: "ja", label: "Japanese" },
  { code: "ko", label: "Korean" },
  { code: "es", label: "Spanish" },
  { code: "fr", label: "French" },
  { code: "de", label: "German" },
  { code: "pt", label: "Portuguese" },
  { code: "it", label: "Italian" },
  { code: "ru", label: "Russian" },
];

export const getStyles = () => request<StyleGroup[]>("/api/styles");

export interface Preset {
  id: string;
  label: string;
  description: string;
  prompt: string;
  lyrics?: string;
  durationSec: number;
  default?: boolean;
  params?: Record<string, unknown>;
}

export interface Usage {
  since: string;
  takes: number;
  failedTakes: number;
  estimatedUsd: number;
  /** Runs with no known price; without this the total reads as complete. */
  unpricedTakes: number;
}

export const getPresets = () => request<Preset[]>("/api/presets");

/**
 * What the model said it actually did, when it says anything. ACE-Step reports
 * this on every call; hosted wrappers mostly do not.
 */
export interface Detected {
  bpm?: number;
  keyScale?: string;
  timeSignature?: string;
  durationSec?: number;
  genres?: string;
}

/**
 * Keys in `meta` that Lyra puts there itself, or that it renders specially.
 * Everything else is the provider's own report and belongs on screen verbatim.
 */
const HOUSEKEEPING_META = new Set(["detected", "bytes", "format", "provider"]);

/** What the provider said, minus what Lyra says about itself. */
export function reportedOf(g: Generation): [string, unknown][] {
  return Object.entries(g.meta ?? {}).filter(([k]) => !HOUSEKEEPING_META.has(k));
}

/**
 * A meta key as a human phrase. Deliberately a small map rather than a
 * camelCase splitter: these are the fields the product exists to show, and
 * "Resolved Prompt" is not what any of them mean.
 */
export const META_LABELS: Record<string, string> = {
  seedUsed: "seed it actually used",
  resolvedPrompt: "prompt it actually used",
  ditModel: "diffusion model",
  lmModel: "language model",
  predictionId: "prediction",
  modelSlug: "model",
  modelVersion: "version",
  requestedSeed: "seed we asked for",
  predictTimeSec: "compute time",
  sourceUrl: "downloaded from",
  unusedOutputs: "other outputs it returned",
  measured: "what Lyra measured",
};

export function detectedOf(g: Generation): Detected | null {
  const d = g.meta?.detected;
  if (!d || typeof d !== "object") return null;
  const out = d as Detected;
  return Object.keys(out).length > 0 ? out : null;
}

/**
 * Turns detected values into the provider params that would ask for them next
 * time. The key names are ACE-Step's, which is also the only provider that
 * reports them.
 */
export function detectedToParams(d: Detected): Record<string, unknown> {
  const params: Record<string, unknown> = {};
  if (d.bpm !== undefined) params.bpm = d.bpm;
  if (d.keyScale) params.key_scale = d.keyScale;
  if (d.timeSignature) params.time_signature = d.timeSignature;
  return params;
}
export const getUsage = () => request<Usage>("/api/usage");

export interface Library {
  takes: number;
  favourites: number;
  prunable: number;
  /** -1 when storage could not be measured; never render that as zero. */
  storageBytes: number;
}

export const getLibrary = () => request<Library>("/api/library");

/** Renames a take. An empty name clears it. */
export const setName = (id: string, name: string) =>
  request<Generation>(`/api/generations/${id}/name`, {
    method: "POST",
    body: JSON.stringify({ name }),
  });

/** What to call a take on screen: its name if it has one, else its prompt. */
export const titleOf = (g: Generation) => g.name?.trim() || g.prompt || "untitled";

/**
 * The one line under a track's title, in what a listener can actually hear.
 *
 * This used to be `seed 481203 · acestep`, on every row of every screen. Both
 * of those are facts about the machine. They are still exact, still one click
 * away in the recipe — but a library reads as a library only when its rows say
 * what the music is.
 *
 * Order is deliberate: what it sounds like, then how long, then where it came
 * from. Whatever is known goes in; a track the model said nothing about still
 * gets its length, which is never nothing.
 */
export function subtitleOf(g: Generation, sourceName?: string): string {
  if (g.provider === "import") {
    return g.durationSec ? `You brought this · ${Math.round(g.durationSec)}s` : "You brought this";
  }

  const parts: string[] = [];
  const d = detectedOf(g);
  if (d?.genres) parts.push(String(d.genres).split(",")[0].trim());
  if (d?.bpm !== undefined) parts.push(`${d.bpm} BPM`);
  if (d?.keyScale) parts.push(String(d.keyScale));
  if (g.durationSec) parts.push(`${Math.round(g.durationSec)}s`);

  if (g.task !== "generate") {
    parts.push(sourceName ? `${VERB_PAST[g.task]} from “${sourceName}”` : VERB_PAST[g.task]);
  }
  return parts.join(" · ");
}

export const setFavourite = (id: string, favourite: boolean) =>
  request<Generation>(`/api/generations/${id}/favourite`, {
    method: "POST",
    body: JSON.stringify({ favourite }),
  });

export const pruneUnfavourited = () =>
  request<{ deleted: number; orphaned: number }>("/api/generations/delete", {
    method: "POST",
    body: JSON.stringify({ unfavouritedOnly: true }),
  });

/**
 * Stops takes that have not finished. Returns how many were still stoppable —
 * a queued take stops immediately, a running one at its next heartbeat, and one
 * that already landed is left alone.
 */
export const cancelTakes = (ids: string[]) =>
  request<{ canceled: number }>("/api/generations/cancel", {
    method: "POST",
    body: JSON.stringify({ ids }),
  });

/** The same, for every unfinished take of one run. */
export const cancelRun = (batchId: string) =>
  request<{ canceled: number }>("/api/generations/cancel", {
    method: "POST",
    body: JSON.stringify({ batchId }),
  });

export const deleteTakes = (ids: string[]) =>
  request<{ deleted: number; orphaned: number }>("/api/generations/delete", {
    method: "POST",
    body: JSON.stringify({ ids }),
  });

/**
 * Downloads a ZIP of takes: the audio plus a sidecar carrying the full recipe
 * and what the provider reported. No tier, no cap, no watermark.
 */
export async function exportTakes(ids: string[]): Promise<void> {
  const res = await fetch(`${API_URL}/api/export`, {
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ ids }),
  });
  if (res.status === 401) throw new UnauthorizedError();
  if (!res.ok) throw new Error(`export failed: ${res.status}`);

  const url = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = "lyra-export.zip";
  a.click();
  URL.revokeObjectURL(url);
}

export function formatBytes(bytes: number): string {
  if (bytes < 0) return "unknown";
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value.toFixed(value < 10 ? 1 : 0)} ${units[unit]}`;
}

/**
 * Roughly how long these lyrics take to sing.
 *
 * A deliberately crude heuristic — about three and a half seconds per sung
 * line, ignoring [section] tags — because the point is catching "your lyrics
 * are twice your duration", not predicting a performance. Being visibly
 * approximate is better than a precise-looking number that is also wrong.
 */
export function estimateLyricsSeconds(lyrics: string): number {
  const lines = lyrics
    .split("\n")
    .map((l) => l.trim())
    .filter((l) => l.length > 0 && !/^\[.*\]$/.test(l));
  return lines.length * 3.5;
}

export interface CatalogEntry {
  provider: string;
  models: Model[];
}

/** One frame from the SSE progress stream. */
export interface ProgressEvent {
  id: string;
  status: GenerationStatus;
  progress: number;
  message: string;
  error?: string;
  audioKey?: string;
  durationSec?: number;
}

export const isTerminal = (s: GenerationStatus) =>
  s === "succeeded" || s === "failed" || s === "canceled";

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${API_URL}${path}`, {
    ...init,
    // The session cookie is set by a different origin from the page, so it only
    // travels when credentials are explicitly included.
    credentials: "include",
    headers: { "Content-Type": "application/json", ...init?.headers },
  });
  if (res.status === 401) throw new UnauthorizedError();
  if (!res.ok) {
    // The API always answers errors as {"error": "..."}, but a proxy or a crash
    // can produce something else — fall back to the status line.
    const detail = await res
      .json()
      .then((b: { error?: string }) => b.error)
      .catch(() => null);
    throw new Error(detail ?? `${res.status} ${res.statusText}`);
  }
  return res.json() as Promise<T>;
}

export const getCatalog = () => request<CatalogEntry[]>("/api/providers");

export const PAGE_SIZE = 200;

/**
 * Takes, newest first. `before` pages backwards: pass the oldest take you
 * already have and you get the ones before it.
 *
 * The cursor is a timestamp *and* an id because a batch is inserted in one
 * transaction and its rows share a timestamp to the microsecond — ordering on
 * time alone drops or repeats takes at a page boundary.
 */
export const listGenerations = (limit = PAGE_SIZE, before?: Generation) =>
  request<Generation[]>(
    `/api/generations?limit=${limit}` +
      (before
        ? `&before=${encodeURIComponent(before.createdAt)}&beforeId=${before.id}`
        : ""),
  );

/**
 * One take by id, for a link to something outside the loaded window.
 *
 * Every take and every run has a URL and the app hands them out — pressing
 * Generate routes to /sessions/<id> specifically because "it has a URL you can send
 * someone". Without this, every one of those links rotted as soon as 200 newer
 * takes existed, and rendered the same "not in this library" as a deleted one.
 */
export const getGeneration = (id: string) =>
  request<Generation>(`/api/generations/${id}`);

/**
 * Every take queued together, by the batch id a run's URL uses.
 *
 * A run of one still has a batch id, so its URL is not any take's id — fetching
 * by take id cannot resolve a run outside the loaded window, which is what this
 * is for.
 */
/**
 * Records a file the user brought as a take.
 *
 * A take rather than a new kind of object, so every verb that already works on
 * one works on this: extend it, redo a part of it, cover it, compare it against
 * something generated, export it with its measurements. The record says
 * provider "import" and carries no seed, because nothing was rolled.
 */
export async function importAudio(file: File, name?: string): Promise<Generation> {
  const form = new FormData();
  form.append("file", file);
  if (name) form.append("name", name);

  const res = await fetch(`${API_URL}/api/generations/import`, {
    method: "POST",
    credentials: "include",
    // No Content-Type: the browser has to set the multipart boundary itself.
    body: form,
  });
  if (res.status === 401) throw new UnauthorizedError();
  if (!res.ok) {
    const detail = await res
      .json()
      .then((b: { error?: string }) => b.error)
      .catch(() => null);
    throw new Error(detail ?? `${res.status} ${res.statusText}`);
  }
  return res.json() as Promise<Generation>;
}

export const getBatch = (batchId: string) =>
  request<Generation[]>(`/api/generations?batchId=${encodeURIComponent(batchId)}`);

export interface CreateGenerationInput {
  prompt: string;
  lyrics?: string;
  provider: string;
  model: string;
  durationSec: number;
  /** Re-run a stored recipe. Omit and the server mints one. */
  seed?: number;
  /** Records which take this was rolled from. */
  parentId?: string;
  /** Provider-specific knobs, passed through to the input mapper untouched. */
  params?: Record<string, unknown>;
  /** How many takes of this recipe to queue. Defaults to 1, capped at 8. */
  count?: number;
  /** Defaults to "generate". Anything else acts on sourceId's audio. */
  task?: Task;
  sourceId?: string;
  rangeStartSec?: number;
  rangeEndSec?: number;
  /**
   * How far from the source the result may travel, 0 to 1.
   *
   * Omit for "no opinion" — sending 0 instead asks the model to stay as close
   * to the source as it can, which is a different request and is recorded as
   * one. Valid on repaint and cover only.
   */
  strength?: number;
  /** What the result should not contain. */
  avoid?: string;
  /**
   * Ask for no singing.
   *
   * A flag, not marker text in `lyrics` — how a backend says "no vocals" is
   * its business, and putting its convention in the caller is how a client
   * ends up shipping a marker the model was never trained on.
   */
  instrumental?: boolean;
  /**
   * What the singing should be in — "en", "ja", "yue". Omit to leave it to the
   * model. An unrecognised code is refused rather than ignored, because
   * upstream tokenises it verbatim and a typo just poisons the header.
   */
  vocalLanguage?: string;
}

/** Always returns an array — one entry per take, even when count is 1. */
export const createGeneration = (input: CreateGenerationInput) =>
  request<Generation[]>("/api/generations", {
    method: "POST",
    body: JSON.stringify(input),
  });

/**
 * Everything the create form needs to re-issue this take's request.
 *
 * The requested length lives in `params`; the stored `durationSec` is what the
 * provider actually produced, which differs for a repaint and for any model
 * that hit its own ceiling. Asking again for what came out rather than what was
 * asked for would quietly change the recipe.
 */
export interface Recipe {
  prompt: string;
  lyrics: string;
  provider: string;
  model: string;
  durationSec: number;
  params: Record<string, unknown>;
}

export function recipeOf(g: Generation): Recipe {
  const { durationSec: _requested, ...rest } = g.params ?? {};
  return {
    prompt: g.prompt,
    lyrics: g.lyrics,
    provider: g.provider,
    model: g.model,
    durationSec:
      typeof g.params?.durationSec === "number"
        ? g.params.durationSec
        : (g.durationSec ?? 15),
    // Lyra's own bookkeeping key is dropped; the provider knobs — bpm,
    // key_scale, time_signature — are the part worth carrying over.
    params: rest,
  };
}

export const audioUrl = (id: string) => `${API_URL}/api/generations/${id}/audio`;

export interface SessionState {
  required: boolean;
  authenticated: boolean;
}

export const getSession = () => request<SessionState>("/api/session");

export interface ProviderCheck {
  provider: string;
  ok: boolean;
  checked?: boolean;
  error?: string;
  hint?: string;
}

/** Asks the server whether a provider's credentials actually work. */
export const checkProvider = (name: string) =>
  request<ProviderCheck>(`/api/providers/${name}/check`);

export const logIn = (password: string) =>
  request<{ authenticated: boolean }>("/api/session", {
    method: "POST",
    body: JSON.stringify({ password }),
  });

/**
 * Subscribes to a generation's progress. The stream closes itself once the
 * generation reaches a terminal state; the returned function cancels early.
 */
export function streamGeneration(
  id: string,
  onEvent: (e: ProgressEvent) => void,
  onError?: (err: Error) => void,
): () => void {
  const source = new EventSource(`${API_URL}/api/generations/${id}/events`, {
    withCredentials: true,
  });

  source.addEventListener("progress", (ev) => {
    try {
      const parsed = JSON.parse((ev as MessageEvent<string>).data) as ProgressEvent;
      onEvent(parsed);
      if (isTerminal(parsed.status)) source.close();
    } catch {
      // A frame we cannot parse is not worth tearing the stream down for.
    }
  });

  source.onerror = () => {
    // EventSource retries on its own; only report once it has actually given up.
    if (source.readyState === EventSource.CLOSED) {
      onError?.(new Error("progress stream disconnected"));
    }
  };

  return () => source.close();
}
