/** Human file sizes in binary units, as file managers on Linux show them. */
export function formatSize(bytes: number): string {
  if (!(bytes >= 0)) return "? B"; // not a size
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let v = bytes / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v < 10 ? v.toFixed(1) : Math.round(v)} ${units[i]}`;
}

/** Whole percent, never 100 before the transfer is done. */
export function percent(done: number, total: number): number {
  if (!(total > 0) || !(done > 0)) return 0;
  return Math.min(99, Math.floor((done / total) * 100) || 0); // NaN would break the progress bar
}
