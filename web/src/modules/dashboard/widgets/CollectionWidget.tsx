import { Slot } from '@/kernel/modules/Slot'
export interface CollectionData { sections: { key: string; data: unknown }[] }
export function CollectionWidget({ collection, data, className }: { collection: string; data: CollectionData; className?: string }) {
  return <div className={className ?? (data.sections.length > 1 ? 'grid gap-4 sm:grid-cols-2' : 'grid gap-4')}>{data.sections.map((section) => <Slot key={section.key} name="dashboard.source" props={{ collection, source: section.key, data: section.data }} />)}</div>
}
