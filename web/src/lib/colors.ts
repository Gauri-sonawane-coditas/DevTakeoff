// Stable per-service colour for log tags, from Sunset's own tokens (never raw hex).
const PALETTE = [
  'var(--sunset-chart-1)',
  'var(--sunset-chart-2)',
  'var(--sunset-chart-3)',
  'var(--sunset-chart-4)',
  'var(--sunset-chart-5)',
  'var(--sunset-status-info)',
  'var(--sunset-status-success)',
  'var(--sunset-status-warning)',
];

export function serviceColor(name: string): string {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) | 0;
  return PALETTE[Math.abs(h) % PALETTE.length];
}
