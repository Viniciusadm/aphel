import { useIsMobile } from '@/lib/use-media-query'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { EllipsisVertical } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '@/api'
import { notifyError } from '@/components/feedback'
import { Board, BoardCard, BoardColumn } from '@/components/ui/board'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Skeleton } from '@/components/ui/skeleton'
import { recordsKeys } from '@/features/records/api'

import { getFieldValue, toRecordPayload } from '@/features/records/fields'
import { recordPath, recordTitle, requireRecordResource, type RecordResource } from '@/features/records/resources'
import { RecordName } from '@/features/records/display/RecordName'
import { recordCode, useTitleCodeField } from '@/features/records/display/record-name'
import { RecordContext } from '@/features/records/display/RecordContext'
import { recordListParams } from '@/features/records/table/query'
import type { FieldDefinition, FilterNode, Page, RecordItem } from '@/features/records/types'
import { cn } from '@/lib/utils'

const COLUMN_PAGE_SIZE = 20
const MAX_COLUMN_SIZE = 100
const EMPTY_COLUMN_ID = '__empty__'

interface KanbanColumnDefinition {
  id: string
  value: string | null
  label: string
  color?: string | null
}

export interface KanbanBoardProps {
  recordType: string
  field: FieldDefinition
  search: string
  canEdit: boolean
  columnOptions?: { value: string; label: string; color?: string | null }[]
}

function columnFilter(field: FieldDefinition, value: string | null): FilterNode {
  return value === null
    ? { field: field.key, operator: 'is_empty' }
    : { field: field.key, operator: 'eq', value }
}

function columnIdOf(value: unknown): string {
  return typeof value === 'string' && value ? value : EMPTY_COLUMN_ID
}

export function KanbanBoard({ recordType, field, search, canEdit, columnOptions }: KanbanBoardProps) {
  const { t } = useTranslation('objects')
  const resource = requireRecordResource(recordType)
  const queryClient = useQueryClient()
  const columns = useMemo<KanbanColumnDefinition[]>(
    () => [
      ...(columnOptions
        ? columnOptions.map((option) => ({ id: option.value, value: option.value, label: option.label, color: option.color }))
        : field.options
            .filter((option) => option.is_active)
            .sort((left, right) => left.position - right.position)
            .map((option) => ({ id: option.value, value: option.value, label: option.label, color: option.color }))),
      { id: EMPTY_COLUMN_ID, value: null, label: t('kanban.empty') },
    ],
    [field.options, columnOptions, t],
  )

  const move = useMutation({
    mutationFn: ({ record, value }: { record: RecordItem; value: string | null }) =>
      api.patch<RecordItem>(recordPath(resource, record.id), toRecordPayload([field], { [field.key]: value })),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: recordsKeys.list(recordType) })
    },
    onError: (error) => notifyError(error),
  })

  const moveRecord = (record: RecordItem, value: string | null) => {
    if (columnIdOf(getFieldValue(record, field)) === columnIdOf(value)) return
    move.mutate({ record, value })
  }

  return (
    <Board
      busy={move.isPending}
      className="grid overflow-visible md:flex md:overflow-x-auto"
      onMove={(_, columnId, data) => {
        const target = columns.find((column) => column.id === columnId)
        if (target && data) moveRecord(data as RecordItem, target.value)
      }}
      renderOverlay={(_, data) => (data ? <KanbanCardContent resource={resource} record={data as RecordItem} overlay /> : null)}
    >
      {columns.map((column) => (
        <KanbanColumn
          key={column.id}
          recordType={recordType}
          resource={resource}
          field={field}
          column={column}
          columns={columns}
          search={search}
          canEdit={canEdit}
          onMove={moveRecord}
        />
      ))}
    </Board>
  )
}

interface KanbanColumnProps {
  recordType: string
  resource: RecordResource
  field: FieldDefinition
  column: KanbanColumnDefinition
  columns: KanbanColumnDefinition[]
  search: string
  canEdit: boolean
  onMove: (record: RecordItem, value: string | null) => void
}

function KanbanColumn({ recordType, resource, field, column, columns, search, canEdit, onMove }: KanbanColumnProps) {
  const { t } = useTranslation('objects')
  const [limit, setLimit] = useState(COLUMN_PAGE_SIZE)
  const params = recordListParams({
    page: 1,
    perPage: Math.min(limit, MAX_COLUMN_SIZE),
    filter: columnFilter(field, column.value),
    search,
  })
  const records = useQuery({
    queryKey: [...recordsKeys.list(recordType), 'kanban', params],
    queryFn: ({ signal }) => api.get<Page<RecordItem>>(resource.basePath, { query: params, signal }),
    placeholderData: keepPreviousData,
  })
  const items = records.data?.data ?? []
  const total = records.data?.meta.total ?? 0
  const targets = columns.filter((candidate) => candidate.id !== column.id)

  return (
    <BoardColumn
      id={column.id}
      title={column.label}
      count={total}
      countLabel={t('kanban.count', { count: total })}
      accentColor={column.color}
      footer={
        items.length < total && limit < MAX_COLUMN_SIZE ? (
          <Button
            variant="ghost"
            size="sm"
            className="w-full"
            disabled={records.isFetching}
            onClick={() => setLimit((current) => current + COLUMN_PAGE_SIZE)}
          >
            {t('kanban.loadMore')}
          </Button>
        ) : undefined
      }
    >
      {records.isPending ? (
        <>
          <Skeleton className="h-14 w-full" />
          <Skeleton className="h-14 w-full" />
        </>
      ) : records.isError ? (
        <li className="list-none text-xs text-destructive">{t('kanban.loadError')}</li>
      ) : (
        items.map((record) => (
          <KanbanCard key={record.id} resource={resource} record={record} targets={targets} canEdit={canEdit} onMove={onMove} />
        ))
      )}
    </BoardColumn>
  )
}

interface KanbanCardProps {
  resource: RecordResource
  record: RecordItem
  targets: KanbanColumnDefinition[]
  canEdit: boolean
  onMove: (record: RecordItem, value: string | null) => void
}

function KanbanCard({ resource, record, targets, canEdit, onMove }: KanbanCardProps) {
  const mobile = useIsMobile()
  return (
    <BoardCard id={record.id} label={recordTitle(resource, record)} data={record} disabled={!canEdit || mobile}>
      <KanbanCardContent
        resource={resource}
        record={record}
        targets={canEdit ? targets : undefined}
        onMove={canEdit ? onMove : undefined}
      />
    </BoardCard>
  )
}

interface KanbanCardContentProps {
  resource: RecordResource
  record: RecordItem
  targets?: KanbanColumnDefinition[]
  onMove?: (record: RecordItem, value: string | null) => void
  overlay?: boolean
}

function KanbanCardContent({ resource, record, targets, onMove, overlay = false }: KanbanCardContentProps) {
  const { t } = useTranslation('objects')
  const title = recordTitle(resource, record)
  const codeKey = useTitleCodeField(resource.recordType)
  const href = resource.detailPath?.(record.id)

  return (
    <div
      className={cn(
        'flex items-start justify-between gap-2 rounded-md border bg-card p-3 text-sm shadow-xs',
        overlay && 'rotate-1 shadow-lg ring-2 ring-primary/40',
      )}
    >
      <div className="grid min-w-0 gap-1">
        {href ? (
          <Link
            to={href}
            className="min-w-0 font-medium break-words hover:underline"
            onPointerDown={(event) => event.stopPropagation()}
          >
            <RecordName title={title} code={recordCode(record, codeKey)} className="whitespace-normal" />
          </Link>
        ) : (
          <RecordName title={title} code={recordCode(record, codeKey)} className="font-medium" />
        )}
        <span onPointerDown={(event) => event.stopPropagation()} className="min-w-0">
          <RecordContext resource={resource} record={record} />
        </span>
      </div>
      {onMove && targets && targets.length > 0 && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              className="-mt-1 -mr-1 size-7 shrink-0"
              aria-label={t('kanban.moveMenu', { title })}
              onPointerDown={(event) => event.stopPropagation()}
            >
              <EllipsisVertical aria-hidden="true" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuLabel>{t('kanban.moveTo')}</DropdownMenuLabel>
            {targets.map((target) => (
              <DropdownMenuItem key={target.id} onSelect={() => onMove(record, target.value)}>
                {target.label}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  )
}
