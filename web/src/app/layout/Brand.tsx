import { Orbit } from 'lucide-react'
import { useBrand } from '@/app/branding/brand'
import { cn } from '@/lib/utils'

interface BrandProps {
  compact?: boolean
  tone?: 'default' | 'inverted'
  label?: string
}

export function Brand({ compact = false, tone = 'default', label }: BrandProps) {
  const brand = useBrand()
  const name = label ?? brand.product_name
  const wordmark = tone === 'inverted' ? brand.logo_dark_url : null

  if (wordmark && !compact && !label) {
    return (
      <div className="flex items-center">
        <img src={wordmark} alt={name} className="h-9 max-w-56 object-contain object-left" />
      </div>
    )
  }

  return (
    <div className={cn('flex min-w-0 items-center gap-2 font-semibold', compact && 'justify-center')}>
      {brand.icon_url ? (
        <img
          src={brand.icon_url}
          alt={compact ? name : ''}
          className={cn('size-8 shrink-0 rounded-md object-cover', tone === 'inverted' && 'shadow-sm')}
        />
      ) : (
        <span
          className={cn(
            'flex size-8 shrink-0 items-center justify-center rounded-md',
            tone === 'inverted' ? 'bg-primary-foreground text-primary-solid shadow-sm' : 'bg-primary-solid text-primary-foreground',
          )}
        >
          <Orbit className="size-5" aria-hidden />
        </span>
      )}
      {!compact && <span className="truncate text-base tracking-tight">{name}</span>}
    </div>
  )
}
