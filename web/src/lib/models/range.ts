// Time ranges for a model's charts, on the Speed tab and the model page.

export interface Range {
  key: string
  label: string
  /** Length in ms; 0 for all. */
  ms: number
}

export const ranges: Range[] = [
  { key: '1d', label: '24 hours', ms: 86_400_000 },
  { key: '7d', label: '7 days', ms: 7 * 86_400_000 },
  { key: '30d', label: '30 days', ms: 30 * 86_400_000 },
  { key: '90d', label: '90 days', ms: 90 * 86_400_000 },
  { key: 'all', label: 'All', ms: 0 },
]

/** A range's length in ms, or 0 for all. */
export const rangeMs = (key: string) => ranges.find((r) => r.key === key)?.ms ?? 0
