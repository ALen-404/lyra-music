import { describe, expect, it } from "vitest";
import { estimateLyricsSeconds, formatBytes, recipeOf, type Generation } from "../api";
import { rng, barHeights, identity } from "../signature";
import { toggleStyle } from "@/components/Styles";
import { toRuns } from "../store";

/*
 * Most of this UI is JSX over a context and is not worth unit testing; four
 * things are.
 *
 * They are the ones with real logic, and three of them are the product's own
 * claims expressed in code: how takes group into a run, that a seed always
 * produces the same mark, and that an unmeasurable size is never rendered as a
 * number.
 */

function take(over: Partial<Generation>): Generation {
  return {
    id: "t", prompt: "p", lyrics: "", provider: "mock", model: "sine",
    status: "succeeded", progress: 1, message: "", attempt: 1, meta: {},
    params: {}, qualityRetries: 0, favourite: false, task: "generate",
    createdAt: "2026-01-01T00:00:00Z", updatedAt: "2026-01-01T00:00:00Z",
    ...over,
  };
}

describe("toRuns", () => {
  it("numbers takes within a run oldest first, so a number keeps meaning one take", () => {
    // The API returns newest first. If a run were rendered in that order, take
    // numbering would shift under the user as siblings landed.
    const run = toRuns([
      take({ id: "third", batchId: "b", createdAt: "2026-01-01T00:00:03Z" }),
      take({ id: "second", batchId: "b", createdAt: "2026-01-01T00:00:02Z" }),
      take({ id: "first", batchId: "b", createdAt: "2026-01-01T00:00:01Z" }),
    ]);
    expect(run).toHaveLength(1);
    expect(run[0].takes.map((t) => t.id)).toEqual(["first", "second", "third"]);
  });

  it("keeps runs in the order they were returned, newest first", () => {
    const runs = toRuns([
      take({ id: "b", batchId: "newer" }),
      take({ id: "a", batchId: "older" }),
    ]);
    expect(runs.map((r) => r.id)).toEqual(["newer", "older"]);
  });

  it("treats a take with no batch as a run of one", () => {
    // Anything queued before batching existed still has to render.
    const runs = toRuns([take({ id: "lonely" })]);
    expect(runs).toHaveLength(1);
    expect(runs[0].id).toBe("lonely");
  });

  it("takes a run's prompt from its first take, not whichever came back first", () => {
    const runs = toRuns([
      take({ id: "b", batchId: "r", prompt: "later", createdAt: "2026-01-01T00:00:02Z" }),
      take({ id: "a", batchId: "r", prompt: "the one that was asked", createdAt: "2026-01-01T00:00:01Z" }),
    ]);
    expect(runs[0].prompt).toBe("the one that was asked");
  });
});

describe("the seed", () => {
  it("always produces the same mark", () => {
    // "Same recipe, same mark" is a claim the UI makes visually. Golden values
    // so a refactor of the xorshift cannot quietly break it.
    const first = rng(4242);
    expect([first(), first(), first()].map((n) => n.toFixed(9))).toEqual([
      "0.067690187", "0.174841808", "0.258931587",
    ]);
    expect(barHeights(4242, 5)).toEqual(barHeights(4242, 5));
  });

  it("produces a different shape for a different seed", () => {
    expect(barHeights(1, 24)).not.toEqual(barHeights(2, 24));
  });

  it("draws bars that always fit their box", () => {
    for (const h of barHeights(99, 200)) {
      expect(h).toBeGreaterThanOrEqual(8);
      expect(h).toBeLessThanOrEqual(100);
    }
  });
});

describe("formatBytes", () => {
  it("says unknown rather than zero when the size could not be measured", () => {
    // -1 is what the storage backend returns when it cannot measure, and
    // rendering that as "0 B" would claim an empty library.
    expect(formatBytes(-1)).toBe("unknown");
  });

  it("scales", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(1023)).toBe("1023 B");
    expect(formatBytes(1024)).toBe("1.0 KB");
    expect(formatBytes(1024 * 1024 * 3.5)).toBe("3.5 MB");
    expect(formatBytes(1024 ** 3 * 12)).toBe("12 GB");
  });
});

describe("estimateLyricsSeconds", () => {
  it("ignores section tags, which are not sung", () => {
    expect(estimateLyricsSeconds("[verse]\n[chorus]")).toBe(0);
  });

  it("counts sung lines at roughly three and a half seconds each", () => {
    expect(estimateLyricsSeconds("[verse]\none\ntwo\n\nthree")).toBe(10.5);
  });
});

describe("recipeOf", () => {
  it("asks again for what was requested, not for what came out", () => {
    // A repaint returns only the span it replaced, and a model that hit its own
    // ceiling returns less than it was asked for. Reading the produced length
    // back into the form would quietly change the recipe.
    const r = recipeOf(
      take({
        params: { durationSec: 30, bpm: 92 },
        durationSec: 8,
        task: "repaint",
      }),
    );
    expect(r.durationSec).toBe(30);
  });

  it("carries the provider knobs and drops Lyra's own bookkeeping key", () => {
    const r = recipeOf(take({ params: { durationSec: 15, bpm: 92, key_scale: "A minor" } }));
    expect(r.params).toEqual({ bpm: 92, key_scale: "A minor" });
  });

  it("falls back to the produced length when the request was not recorded", () => {
    // Takes queued before params carried the requested length.
    expect(recipeOf(take({ params: {}, durationSec: 12 })).durationSec).toBe(12);
    expect(recipeOf(take({ params: {}, durationSec: undefined })).durationSec).toBe(15);
  });
});

describe("identity", () => {
  it("gives a stable mark to something that has no seed", () => {
    // An imported take was never rolled. An empty grey square in a column of
    // marks reads as a broken take rather than a brought-in one.
    const id = "e8962088-33d5-4ae0-8af8-8c20c7c7a74f";
    expect(identity(id)).toBe(identity(id));
    expect(identity(id)).not.toBe(identity("a-different-take"));
  });

  it("stays inside the range a seed occupies", () => {
    // The mark is drawn by the same code paths as a seed's, so the number has
    // to look like one even though it is deliberately never called one.
    for (const id of ["a", "", "e8962088-33d5-4ae0-8af8-8c20c7c7a74f", "x".repeat(200)]) {
      const n = identity(id);
      expect(Number.isInteger(n)).toBe(true);
      expect(n).toBeGreaterThanOrEqual(0);
      expect(n).toBeLessThan(2 ** 31);
    }
  });
});

describe("toggleStyle", () => {
  it("adds a phrase to the end, comma-joined", () => {
    expect(toggleStyle("lo-fi hip hop", "Rhodes piano")).toBe("lo-fi hip hop, Rhodes piano");
  });

  it("starts a prompt from nothing", () => {
    expect(toggleStyle("", "Jazz")).toBe("Jazz");
    expect(toggleStyle("   ", "Jazz")).toBe("Jazz");
  });

  it("takes a phrase back out when it is already there", () => {
    expect(toggleStyle("lo-fi hip hop, Rhodes piano, warm", "Rhodes piano"))
      .toBe("lo-fi hip hop, warm");
  });

  it("matches without caring about case or padding", () => {
    expect(toggleStyle("Jazz,  rhodes PIANO ", "Rhodes piano")).toBe("Jazz");
  });

  /*
   * The case that makes this more than a string join: a preset already says
   * "warm rhodes piano", so the Rhodes chip is lit — and clicking nothing
   * should not append a second, narrower way of asking for the same thing.
   */
  it("does not add a phrase the prompt already contains inside a longer one", () => {
    const prompt = "lo-fi hip hop, warm rhodes piano, soft vinyl crackle";
    expect(toggleStyle(prompt, "Rhodes piano")).toBe(prompt);
  });

  it("leaves everything else alone", () => {
    const before = "a, b, c";
    expect(toggleStyle(toggleStyle(before, "d"), "d")).toBe(before);
  });
});
