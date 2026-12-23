import type { LogLine, LogStream } from '../api/types';

export const LOG_CAP = 2000;

export interface LogFilter {
  /** Empty = all services. */
  services: string[];
  /** Empty = all streams. */
  streams: LogStream[];
  query: string;
}

export function filterLogs(lines: LogLine[], f: LogFilter): LogLine[] {
  const q = f.query.trim().toLowerCase();
  return lines.filter(
    (l) =>
      (f.services.length === 0 || f.services.includes(l.service)) &&
      (f.streams.length === 0 || f.streams.includes(l.stream)) &&
      (!q || l.text.toLowerCase().includes(q) || l.service.toLowerCase().includes(q)),
  );
}

/** Merge new lines in by seq (deduplicated, ordered) and keep only the last `cap`. */
export function mergeLogs(existing: LogLine[], incoming: LogLine[], cap = LOG_CAP): LogLine[] {
  if (!incoming.length) return existing;
  const lastSeq = existing.length ? existing[existing.length - 1].seq : -Infinity;
  let merged: LogLine[];
  if (incoming.every((l) => l.seq > lastSeq) && isSorted(incoming)) {
    merged = existing.concat(incoming);
  } else {
    const bySeq = new Map<number, LogLine>();
    for (const l of existing) bySeq.set(l.seq, l);
    for (const l of incoming) bySeq.set(l.seq, l);
    merged = Array.from(bySeq.values()).sort((a, b) => a.seq - b.seq);
  }
  return merged.length > cap ? merged.slice(merged.length - cap) : merged;
}

function isSorted(l: LogLine[]): boolean {
  for (let i = 1; i < l.length; i++) if (l[i].seq <= l[i - 1].seq) return false;
  return true;
}

/** Split text into parts for highlighting matches of `query` (case-insensitive). */
export function highlightParts(text: string, query: string): { text: string; match: boolean }[] {
  const q = query.trim();
  if (!q) return [{ text, match: false }];
  const lower = text.toLowerCase();
  const ql = q.toLowerCase();
  const parts: { text: string; match: boolean }[] = [];
  let i = 0;
  while (i < text.length) {
    const j = lower.indexOf(ql, i);
    if (j === -1) {
      parts.push({ text: text.slice(i), match: false });
      break;
    }
    if (j > i) parts.push({ text: text.slice(i, j), match: false });
    parts.push({ text: text.slice(j, j + q.length), match: true });
    i = j + q.length;
  }
  return parts.length ? parts : [{ text, match: false }];
}
