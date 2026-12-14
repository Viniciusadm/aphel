import { Spinner } from '@/components/ui/spinner'

export function InlineLoader({ label }: { label: string }) {
  return (
    <div role="status" className="flex items-center justify-center gap-2 py-6 text-sm text-muted-foreground">
      <Spinner className="size-5" />
      <span>{label}</span>
    </div>
  )
}
