// Whether to show "a newer Beluga is out", and its notes as plain lines. Pure functions: Vitest tests them directly.

export interface Update {
  current: string;
  latest: string;
  newer: boolean;
  url: string; // the release page
  download: string; // the release's files: download + name
  notes: string; // what changed, Markdown from CHANGELOG.md; "" when the release has none
}

/** How often a running app asks again: once a day. */
export const updateEvery = 24 * 60 * 60 * 1000;

/** The notice shows for a newer release, unless checks are off or this version was answered "Not now". */
export function showUpdate(u: Update | null, s: { updates_off: boolean; update_dismissed: string }): boolean {
  return !!u && u.newer && !s.updates_off && u.latest !== s.update_dismissed;
}

/**
 * The notes as lines to show as text (never as HTML): headings and bullets kept as words, Markdown emphasis and
 * links reduced to their text, blank lines dropped.
 */
export function noteLines(notes: string): string[] {
  return notes
    .split("\n")
    .map((l) =>
      l
        .replace(/^#{1,6}\s+/, "")
        .replace(/\*\*([^*]+)\*\*/g, "$1")
        .replace(/`([^`]+)`/g, "$1")
        .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
        .replace(/^\s*[-*]\s+/, "• ")
        .trimEnd(),
    )
    .filter((l) => l.trim() !== "");
}
