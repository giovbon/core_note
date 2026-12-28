export interface TaskRevealTarget {
  key: string;
  marker: string;
  occurrence: number;
}

export interface MarkerMatch {
  start: number;
  end: number;
}

function isMarkerWordChar(char: string): boolean {
  return /[\p{L}\p{N}_]/u.test(char);
}

/**
 * Finds the requested occurrence of "MARKER:" in plain text using the same
 * boundary rules as the backend task scanner.
 */
export function findMarkerOccurrence(text: string, marker: string, occurrence: number): MarkerMatch | null {
  const needle = `${marker}:`;
  let from = 0;
  let seen = 0;
  let first: MarkerMatch | null = null;
  while (from <= text.length - needle.length) {
    const index = text.indexOf(needle, from);
    if (index < 0) break;
    const before = index > 0 ? text.slice(0, index) : "";
    const previous = before ? Array.from(before).pop() ?? "" : "";
    if (!previous || !isMarkerWordChar(previous)) {
      const match = { start: index, end: index + needle.length };
      if (!first) first = match;
      if (seen === occurrence) return match;
      seen += 1;
    }
    from = index + 1;
  }
  return first;
}

export function normalizeTaskMarker(raw: string): string {
  return raw.trim().replace(/:+$/, "").trim().toUpperCase();
}

export function isValidTaskMarker(marker: string): boolean {
  return /^[\p{L}\p{N}_-]{1,32}$/u.test(marker);
}
