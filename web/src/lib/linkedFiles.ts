/** Move item `index` one step up (-1) or down (+1). Returns a new array; out-of-range moves are no-ops. */
export function moveItem<T>(list: T[], index: number, dir: -1 | 1): T[] {
  const j = index + dir;
  if (index < 0 || index >= list.length || j < 0 || j >= list.length) return list.slice();
  const next = list.slice();
  [next[index], next[j]] = [next[j], next[index]];
  return next;
}

export function unlinkFile(list: string[], file: string): string[] {
  return list.filter((f) => f !== file);
}

/** Append a file (later files win), ignoring duplicates. */
export function linkFile(list: string[], file: string): string[] {
  return list.includes(file) ? list.slice() : [...list, file];
}

/** Body for PUT .../linked-files: the ordered list, low → high precedence. */
export function linkedFilesPayload(list: string[]): { files: string[] } {
  return { files: list.map((f) => f.trim()).filter(Boolean) };
}
