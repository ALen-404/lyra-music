"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import {
  cancelRun,
  cancelTakes,
  createGeneration,
  deleteTakes,
  getCatalog,
  getLibrary,
  getPresets,
  getStyles,
  getBatch,
  getGeneration,
  importAudio,
  getUsage,
  isTerminal,
  listGenerations,
  PAGE_SIZE,
  pruneUnfavourited,
  setFavourite as apiFavourite,
  setName as apiSetName,
  streamGeneration,
  UnauthorizedError,
  type CatalogEntry,
  type CreateGenerationInput,
  type Generation,
  type Library,
  type Model,
  type Preset,
  type StyleGroup,
  type Usage,
} from "./api";

/**
 * One fetch of the library, shared by every route.
 *
 * It lives in the root layout rather than in a page so navigating between
 * Create, Library and a take does not refetch, does not lose scroll state and
 * — the part that matters — does not unmount the audio element.
 */
interface Store {
  loading: boolean;
  locked: boolean;
  error: string | null;

  catalog: CatalogEntry[];
  takes: Generation[];
  runs: Run[];
  presets: Preset[];
  styles: StyleGroup[];
  usage: Usage | null;
  library: Library | null;

  takeById: (id: string) => Generation | undefined;
  runById: (id: string) => Run | undefined;
  /** True while more history exists past what has been loaded. */
  hasMore: boolean;
  loadingMore: boolean;
  loadMore: () => void;
  /**
   * Fetches one take that is not in the loaded window and adds it, so a link
   * to something older than the current page resolves instead of reading as
   * deleted. Resolves to undefined when the take genuinely does not exist.
   */
  fetchTake: (id: string) => Promise<Generation | undefined>;
  /** The same, for a run, whose id is its batch id rather than any take's. */
  fetchRun: (batchId: string) => Promise<boolean>;
  modelOf: (g: Pick<Generation, "provider" | "model">) => Model | null;
  childrenOf: (id: string) => Generation[];

  queue: (input: CreateGenerationInput) => Promise<Generation[]>;
  toggleFavourite: (id: string) => Promise<void>;
  /** Deletes one take and its audio. Irreversible; callers confirm. */
  remove: (id: string) => Promise<void>;
  /** Renames a take. An empty name clears it. */
  rename: (id: string, name: string) => Promise<void>;
  /** Records a file the user brought as a take, and returns it. */
  importFile: (file: File, name?: string) => Promise<Generation>;
  /** Stops unfinished takes. Pass a run's id to stop the whole run. */
  stop: (what: { ids?: string[]; runId?: string }) => Promise<number>;
  prune: () => Promise<void>;
  reload: () => void;
  unlock: () => void;
}

/**
 * One press of Generate.
 *
 * The API groups takes by batchId; anything older than batching, or queued one
 * at a time, is a run of one. Naming it a run rather than a batch is not
 * cosmetic — a run has a page, a cost and a record of what was asked, and
 * "batch" implies the takes are the point when the recipe is.
 */
export interface Run {
  id: string;
  takes: Generation[];
  prompt: string;
  provider: string;
  model: string;
  createdAt: string;
}

export function toRuns(takes: Generation[]): Run[] {
  const order: string[] = [];
  const byKey = new Map<string, Generation[]>();
  for (const t of takes) {
    const key = t.batchId ?? t.id;
    if (!byKey.has(key)) {
      byKey.set(key, []);
      order.push(key);
    }
    byKey.get(key)!.push(t);
  }
  return order.map((id) => {
    // Oldest first inside a run, so "take 2" keeps meaning the same take as
    // its siblings land.
    const group = byKey.get(id)!.slice().reverse();
    const first = group[0];
    return {
      id,
      takes: group,
      prompt: first.prompt,
      provider: first.provider,
      model: first.model,
      createdAt: first.createdAt,
    };
  });
}

/*
 * How many progress streams may be open at once.
 *
 * Three, not eight. The default install serves the API over plain HTTP on its
 * own origin, so the browser allows six connections to it and an SSE stream
 * holds one for the whole generation — leaving room for the requests the rest
 * of the app needs to make while a batch runs.
 */
const maxStreams = 3;

/** How often unfinished takes are re-read when a stream is not carrying them. */
const pollInterval = 4000;

const Ctx = createContext<Store | null>(null);

export function useStore(): Store {
  const ctx = useContext(Ctx);
  if (!ctx) throw new Error("useStore must be used inside StoreProvider");
  return ctx;
}

export function StoreProvider({ children }: { children: React.ReactNode }) {
  const [loading, setLoading] = useState(true);
  const [locked, setLocked] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [catalog, setCatalog] = useState<CatalogEntry[]>([]);
  const [takes, setTakes] = useState<Generation[]>([]);
  const [presets, setPresets] = useState<Preset[]>([]);
  const [styles, setStyles] = useState<StyleGroup[]>([]);
  const [usage, setUsage] = useState<Usage | null>(null);
  const [library, setLibrary] = useState<Library | null>(null);
  const [nonce, setNonce] = useState(0);
  const [hasMore, setHasMore] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const [c, t, p, st, u, l] = await Promise.all([
          getCatalog(),
          listGenerations(PAGE_SIZE),
          getPresets(),
          // A palette is a convenience, and an instance with no styles
          // directory must still boot: a rejection here would take the whole
          // first paint down with it.
          getStyles().catch(() => [] as StyleGroup[]),
          getUsage(),
          getLibrary(),
        ]);
        if (cancelled) return;
        setCatalog(c);
        setTakes(t);
        setHasMore(t.length === PAGE_SIZE);
        setPresets(p);
        setStyles(st);
        setUsage(u);
        setLibrary(l);
        setLocked(false);
        setError(null);
      } catch (err) {
        if (cancelled) return;
        if (err instanceof UnauthorizedError) setLocked(true);
        else setError(err instanceof Error ? err.message : "could not reach the API");
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [nonce]);

  /*
   * One SSE subscription per unfinished take, opened here rather than in a
   * card.
   *
   * Progress used to belong to the row that showed it, which meant navigating
   * away from a running take stopped watching it and you came back to a stale
   * "queued". Owning the streams at the store means a take finishes whether or
   * not anything is currently rendering it, and every screen sees the same
   * frame at the same time.
   */
  const streams = useRef(new Map<string, () => void>());
  useEffect(() => {
    const live = streams.current;

    // Newest first, and capped. The API is served over plain HTTP on its own
    // origin in the default install, so the browser is on HTTP/1.1 with six
    // connections per origin — and an SSE stream holds one open for the whole
    // generation. Eight takes therefore pinned every slot: the last two never
    // connected, and every other request to that origin queued behind a stream
    // that would not close for minutes. Counters froze, starring hung, and
    // pressing play produced silence. It looked like the instance had locked up.
    //
    // Whatever is not streamed is covered by the poll below, which is slower
    // and always correct.
    const unfinished = takes.filter((t) => !isTerminal(t.status));
    for (const take of unfinished.slice(0, maxStreams)) {
      if (live.has(take.id)) continue;

      const close = streamGeneration(
        take.id,
        (e) => {
          setTakes((prev) =>
            prev.map((t) => (t.id === e.id ? { ...t, ...e } : t)),
          );
          if (isTerminal(e.status)) {
            live.delete(e.id);
            // The row now needs fields the progress frame does not carry —
            // seed, meta, the provider's own report — so re-read the take
            // itself rather than the whole list, which would throw away any
            // older pages that have been loaded.
            void getGeneration(e.id)
              .then((fresh) =>
                setTakes((prev) => prev.map((t) => (t.id === fresh.id ? fresh : t))),
              )
              .catch(() => {});
            void getLibrary().then(setLibrary).catch(() => {});
          }
        },
        () => {
          // EventSource retries a dropped connection but not a failed
          // handshake: a 502 from a restarting API, or a 401 from an expired
          // session, closes it for good. Dropping the entry lets the effect
          // above open it again on the next change, and the poll below covers
          // the gap if the API is still down.
          live.delete(take.id);
        },
      );
      live.set(take.id, close);
    }
  }, [takes]);

  /*
   * A slow poll while anything is unfinished.
   *
   * The streams are the fast path and this is the one that cannot fail. Before
   * it existed, a browser that lost its streams — an API restart, an OOM kill,
   * two seconds of 502 from a proxy — showed every take stuck at "queued · 0%"
   * forever, on every route, with no error and nothing to click. Only a hard
   * refresh recovered, and nothing told the user to try one.
   */
  useEffect(() => {
    const unfinished = takes.filter((t) => !isTerminal(t.status));
    if (unfinished.length === 0) return;

    const id = setInterval(() => {
      for (const take of unfinished) {
        void getGeneration(take.id)
          .then((fresh) =>
            setTakes((prev) =>
              prev.map((t) =>
                // Only if something moved, so a poll that changes nothing does
                // not re-render every screen every ten seconds.
                t.id === fresh.id && (t.status !== fresh.status || t.progress !== fresh.progress)
                  ? fresh
                  : t,
              ),
            ),
          )
          .catch(() => {});
      }
    }, pollInterval);
    return () => clearInterval(id);
  }, [takes]);

  useEffect(() => {
    const live = streams.current;
    return () => {
      for (const close of live.values()) close();
      live.clear();
    };
  }, []);

  const loadMore = useCallback(() => {
    setLoadingMore(true);
    setTakes((current) => {
      const oldest = current[current.length - 1];
      void listGenerations(PAGE_SIZE, oldest)
        .then((older) => {
          setHasMore(older.length === PAGE_SIZE);
          setTakes((prev) => {
            // Merged by id: a take can arrive twice if one landed between the
            // request and the response.
            const seen = new Set(prev.map((t) => t.id));
            return [...prev, ...older.filter((t) => !seen.has(t.id))];
          });
        })
        .catch(() => setHasMore(false))
        .finally(() => setLoadingMore(false));
      return current;
    });
  }, []);

  const fetchTake = useCallback(async (id: string) => {
    try {
      const take = await getGeneration(id);
      setTakes((prev) =>
        prev.some((t) => t.id === take.id)
          ? prev
          : // Kept in created order so runs and lineage still group correctly.
            [...prev, take].sort((a, b) => b.createdAt.localeCompare(a.createdAt)),
      );
      return take;
    } catch {
      return undefined;
    }
  }, []);

  const fetchRun = useCallback(async (batchId: string) => {
    try {
      const batch = await getBatch(batchId);
      if (batch.length === 0) return false;
      setTakes((prev) => {
        const seen = new Set(prev.map((t) => t.id));
        const fresh = batch.filter((t) => !seen.has(t.id));
        if (fresh.length === 0) return prev;
        return [...prev, ...fresh].sort((a, b) => b.createdAt.localeCompare(a.createdAt));
      });
      return true;
    } catch {
      return false;
    }
  }, []);

  // Counters move the moment something is queued, not when it finishes — the
  // money is already spent by then.
  const refreshCounts = useCallback(() => {
    void getUsage().then(setUsage).catch(() => {});
    void getLibrary().then(setLibrary).catch(() => {});
  }, []);

  const queue = useCallback(
    async (input: CreateGenerationInput) => {
      const created = await createGeneration(input);
      setTakes((prev) => [...created, ...prev]);
      refreshCounts();
      return created;
    },
    [refreshCounts],
  );

  const toggleFavourite = useCallback(async (id: string) => {
    let next = false;
    // Optimistic: a star should feel instant, and the worst case is one stale
    // icon that the next load corrects.
    setTakes((prev) =>
      prev.map((t) => (t.id === id ? ((next = !t.favourite), { ...t, favourite: next }) : t)),
    );
    try {
      await apiFavourite(id, next);
      void getLibrary().then(setLibrary).catch(() => {});
    } catch (err) {
      setTakes((prev) => prev.map((t) => (t.id === id ? { ...t, favourite: !next } : t)));
      // Put the star back, then let the caller say so. Reverting silently
      // looks like the click never landed.
      throw err;
    }
  }, []);

  const stop = useCallback(async ({ ids, runId }: { ids?: string[]; runId?: string }) => {
    const { canceled } = runId ? await cancelRun(runId) : await cancelTakes(ids ?? []);
    // Optimistic on the rows we asked about: the server has already changed
    // them, and waiting for the SSE frame would leave a stop button that looks
    // like it did nothing.
    const touched = new Set(ids ?? []);
    setTakes((prev) =>
      prev.map((t) =>
        (runId ? (t.batchId ?? t.id) === runId : touched.has(t.id)) &&
        (t.status === "queued" || t.status === "running")
          ? { ...t, status: "canceled" as const, message: "stopped" }
          : t,
      ),
    );
    return canceled;
  }, []);

  const importFile = useCallback(async (file: File, name?: string) => {
    const take = await importAudio(file, name);
    setTakes((prev) => [take, ...prev]);
    void getLibrary().then(setLibrary).catch(() => {});
    return take;
  }, []);

  const rename = useCallback(async (id: string, name: string) => {
    const updated = await apiSetName(id, name);
    setTakes((prev) => prev.map((t) => (t.id === updated.id ? updated : t)));
  }, []);

  const remove = useCallback(async (id: string) => {
    await deleteTakes([id]);
    setTakes((prev) => prev.filter((t) => t.id !== id));
    void getLibrary().then(setLibrary).catch(() => {});
  }, []);

  const prune = useCallback(async () => {
    await pruneUnfavourited();
    const [t, l] = await Promise.all([listGenerations(PAGE_SIZE), getLibrary()]);
    setTakes(t);
    setHasMore(t.length === PAGE_SIZE);
    setLibrary(l);
  }, []);

  const value = useMemo<Store>(() => {
    const byId = new Map(takes.map((t) => [t.id, t]));
    const runs = toRuns(takes);
    const runById = new Map(runs.map((r) => [r.id, r]));
    return {
      loading, locked, error, catalog, takes, runs, presets, styles, usage, library,
      hasMore, loadingMore, loadMore, fetchTake, fetchRun,
      takeById: (id) => byId.get(id),
      runById: (id) => runById.get(id),
      modelOf: (g) => {
        const entry = catalog.find((c) => c.provider === g.provider);
        return entry?.models.find((m) => m.id === g.model) ?? null;
      },
      childrenOf: (id) => takes.filter((t) => t.parentId === id || t.sourceId === id),
      queue,
      toggleFavourite,
      remove,
      rename,
      importFile,
      stop,
      prune,
      reload: () => setNonce((n) => n + 1),
      unlock: () => { setLocked(false); setLoading(true); setNonce((n) => n + 1); },
    };
  }, [loading, locked, error, catalog, takes, presets, styles, usage, library,
    hasMore, loadingMore, loadMore, fetchTake, fetchRun, queue, toggleFavourite, remove, rename, importFile, stop, prune]);

  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}
