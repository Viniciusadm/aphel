export type ChartTone = 'primary' | 'muted' | 'success' | 'warning' | 'destructive' | number

const SERIES_PALETTE = 8

export function chartColor(tone: ChartTone | undefined, index = 0): string {
  if (typeof tone === 'number') return `var(--chart-${(tone % SERIES_PALETTE) + 1})`
  switch (tone) {
    case 'primary':
      return 'var(--primary)'
    case 'muted':
      return 'var(--muted-foreground)'
    case 'success':
      return 'var(--success)'
    case 'warning':
      return 'var(--warning)'
    case 'destructive':
      return 'var(--destructive)'
    default:
      return `var(--chart-${(index % SERIES_PALETTE) + 1})`
  }
}
