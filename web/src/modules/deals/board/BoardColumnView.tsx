import { memo } from 'react'
import { useTranslation } from 'react-i18next'
import { BoardColumn as ColumnView } from '@/components/ui/board'
import { Button } from '@/components/ui/button'
import { type PipelineStage, type RecordFormatting, formatCurrency } from '@/sdk'
import type { BoardColumn } from '../types'
import { DealCard } from './DealCard'

const KIND_ACCENT: Record<string, string> = {
  open: 'bg-primary',
  won: 'bg-success',
  lost: 'bg-destructive',
}

export interface BoardColumnViewProps {
  column: BoardColumn
  stages: PipelineStage[]
  formatting: RecordFormatting
  compact?: boolean
  disableDrag?: boolean
  draggable: boolean
  loadingMore: boolean
  onMove: (dealId: string, stageId: string) => void
  onMovePipeline?: (dealId: string) => void
  onLoadMore: (stageId: string) => void
}

export const BoardColumnView = memo(function BoardColumnView({
  column,
  stages,
  formatting,
  draggable,
  disableDrag,
  compact,
  loadingMore,
  onMove,
  onMovePipeline,
  onLoadMore,
}: BoardColumnViewProps) {
  const { t } = useTranslation('deals')
  return (
    <ColumnView
      id={column.stage.id}
      title={column.stage.name}
      count={column.count}
      countLabel={t('board.count', { count: column.count })}
      accent={KIND_ACCENT[column.stage.kind]}
      compact={compact}
      className={compact ? undefined : 'w-72 md:w-72'}
      summary={
        column.total_amount != null && column.total_amount !== '' ? (
          <p className="text-xs text-muted-foreground tabular-nums" aria-label={t('board.totalLabel')}>
            {formatCurrency(column.total_amount, formatting)}
          </p>
        ) : null
      }
      footer={
        column.has_more ? (
          <Button
            variant="ghost"
            size="sm"
            className="w-full"
            disabled={loadingMore}
            onClick={() => onLoadMore(column.stage.id)}
          >
            {t('board.loadMore', { count: column.count - column.items.length })}
          </Button>
        ) : undefined
      }
    >
      {column.items.map((deal) => (
        <DealCard
          key={deal.id}
          deal={deal}
          formatting={formatting}
          stages={stages}
          draggable={draggable}
          disableDrag={disableDrag}
          compact={compact}
          onMove={onMove}
          onMovePipeline={onMovePipeline}
        />
      ))}
      {column.items.length === 0 && (
        <li className="list-none rounded-md border border-dashed p-4 text-center text-xs text-muted-foreground">
          {t('board.emptyColumn')}
        </li>
      )}
    </ColumnView>
  )
})
