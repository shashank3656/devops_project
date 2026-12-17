/** Stat-tile display: "—" while loading; "Unknown" only after load when data is missing. */
export function statTileValue(
  loading: boolean,
  value: string | number | null | undefined,
  options?: { error?: boolean | string | null; missing?: string },
): string {
  if (loading) return '—';
  if (options?.error) return options.missing || 'Unknown';
  if (value === null || value === undefined || value === '') {
    return options?.missing || 'Unknown';
  }
  return String(value);
}
