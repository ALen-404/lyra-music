/**
 * Set once someone has chosen where the music comes from, so the first-run
 * screen never appears twice.
 *
 * localStorage rather than the server: this is a fact about this browser
 * having been shown something, not about the instance. A second person
 * opening the same self-hosted Lyra should get the explanation too.
 */
export const FIRST_RUN_SEEN = "lyra.connected";

export function markFirstRunSeen() {
  try {
    localStorage.setItem(FIRST_RUN_SEEN, "1");
  } catch {
    // Private browsing with storage denied. Seeing the screen twice is a much
    // smaller problem than failing to leave it.
  }
}

export function firstRunSeen(): boolean {
  try {
    return localStorage.getItem(FIRST_RUN_SEEN) !== null;
  } catch {
    return false;
  }
}
