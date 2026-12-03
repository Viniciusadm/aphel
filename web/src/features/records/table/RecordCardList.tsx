import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { useRecordFormatting } from '../formatting'
import type { RecordResource } from '../resources'
import type { RecordItem, SortSpec } from '../types'

interface RecordCardListProps {
  resource: RecordResource
  records: RecordItem[]
  isLoading: boolean
  sort: SortSpec[]
  loadingRows?: number
}


export function RecordCardList({ resource, records, isLoading, sort, loadingRows = 8 }: RecordCardListProps) {
  const formatting = useRecordFormatting()
  const Item = resource.listItem
  if (!Item) return null

  if (isLoading && records.length === 0) {
    const ItemSkeleton = resource.listItemSkeleton
    return (
      <div className="grid gap-6" aria-busy="true">
        <section className="grid gap-2">
          {resource.listGroups && <SkeletonLine line="h-5" className="h-4 w-28" />}
          <ul className="grid gap-2">
            {Array.from({ length: loadingRows }, (_, index) =>
              ItemSkeleton ? <ItemSkeleton key={index} /> : <Skeleton key={index} className="h-14 w-full" />,
            )}
          </ul>
        </section>
      </div>
    )
  }

  const groups = resource.listGroups
    ? resource.listGroups(records, { timezone: formatting.timezone, sort })
    : [{ key: 'all', title: '', items: records }]

  return (
    <div className="grid gap-6">
      {groups.map((group) => (
        <section key={group.key} className="grid gap-2" aria-label={group.title || undefined}>
          {group.title && (
            <h2 className="text-sm font-semibold text-muted-foreground">
              {group.title} <span className="font-normal">({group.items.length})</span>
            </h2>
          )}
          <ul className="grid gap-2">
            {group.items.map((record) => (
              <Item key={record.id} record={record} />
            ))}
          </ul>
        </section>
      ))}
    </div>
  )
}
