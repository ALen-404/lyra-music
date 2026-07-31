/**
 * Typed client for the Lyra control plane.
 *
 * These types mirror the Go structs in apps/api/internal/store and
 * internal/provider. Until there is a generated contract, changing one side
 * means changing the other.
 */

export const API_URL =
  process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080";

export type GenerationStatus =
  | "queued"
  | "running"
  | "succeeded"
  | "failed"
  | "canceled";

export interface Generation {
  id: string;
  projectId?: string;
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
  createdAt: string;
  updatedAt: string;
}

export interface Model {
  id: string;
  label: string;
  description: string;
  maxSec: number;
  supportsLyrics: boolean;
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
    headers: { "Content-Type": "application/json", ...init?.headers },
  });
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

export const listGenerations = (limit = 30) =>
  request<Generation[]>(`/api/generations?limit=${limit}`);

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
}

export const createGeneration = (input: CreateGenerationInput) =>
  request<Generation>("/api/generations", {
    method: "POST",
    body: JSON.stringify(input),
  });

export const audioUrl = (id: string) => `${API_URL}/api/generations/${id}/audio`;

/**
 * Subscribes to a generation's progress. The stream closes itself once the
 * generation reaches a terminal state; the returned function cancels early.
 */
export function streamGeneration(
  id: string,
  onEvent: (e: ProgressEvent) => void,
  onError?: (err: Error) => void,
): () => void {
  const source = new EventSource(`${API_URL}/api/generations/${id}/events`);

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
