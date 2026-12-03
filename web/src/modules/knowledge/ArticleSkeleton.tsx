import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'

function FieldSkeleton({ control, description }: { control: string; description?: string }) {
  return (
    <div className="grid content-start gap-2">
      <SkeletonLine line="h-3.5" className="h-3.5 w-20" />
      <Skeleton className={control} />
      {description && <SkeletonLine line={description} className="h-3 w-3/4" />}
    </div>
  )
}

export function RichTextSkeleton() {
  return (
    <div className="grid overflow-hidden rounded-(--input-radius) border bg-background" aria-busy="true">
      <div className="flex h-9.25 items-center gap-2 border-b px-2">
        {Array.from({ length: 10 }, (_, index) => (
          <Skeleton key={index} className="size-4 rounded-sm" />
        ))}
      </div>
      <div className="grid min-h-40 content-start gap-2 p-3">
        <SkeletonLine line="h-5" className="h-3.5 w-3/4" />
        <SkeletonLine line="h-5" className="h-3.5 w-2/3" />
        <SkeletonLine line="h-5" className="h-3.5 w-1/2" />
      </div>
    </div>
  )
}

export function ArticleEditorSkeleton({ canPublish }: { canPublish: boolean }) {
  return (
    <div className="grid gap-4" aria-busy="true">
      <div className="flex items-center gap-2">
        <Skeleton className="h-5.5 w-18" />
        <span className="flex-1" />
        <Skeleton className="h-(--control-height-sm) w-23" />
        <Skeleton className="h-(--control-height-sm) w-34" />
        {canPublish && <Skeleton className="h-(--control-height-sm) w-23" />}
      </div>
      <div className="grid gap-3 sm:grid-cols-[1fr_16rem]">
        <FieldSkeleton control="h-(--control-height-md) rounded-(--input-radius)" />
        <FieldSkeleton control="h-(--control-height-md) rounded-(--input-radius)" description="h-10" />
      </div>
      <FieldSkeleton control="h-20 rounded-(--input-radius)" description="h-5" />
      <div className="grid content-start gap-2">
        <SkeletonLine line="h-3.5" className="h-3.5 w-20" />
        <RichTextSkeleton />
      </div>
    </div>
  )
}

export function ArticleReaderSkeleton() {
  return (
    <div className="grid max-w-prose gap-3" aria-busy="true">
      <SkeletonLine line="h-6" className="h-4 w-3/4" />
      {['w-full', 'w-11/12', 'w-2/3', 'w-full', 'w-1/2'].map((width, index) => (
        <SkeletonLine key={index} line="h-6" className={`h-4 ${width}`} />
      ))}
    </div>
  )
}
