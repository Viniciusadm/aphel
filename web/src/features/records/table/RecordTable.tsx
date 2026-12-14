import {
  functionalUpdate,
  rowSelectionFeature,
  rowSortingFeature,
  tableFeatures,
  useTable,
  type ColumnDef,
  type Header,
  type RowSelectionState,
  type SortingState,
  type Updater,
} from '@tanstack/react-table'
import { ArrowDown, ArrowUp, ArrowUpDown } from 'lucide-react'
import { useEffect, useMemo, useRef, type MouseEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate } from 'react-router'
import { useIsMobile } from '@/lib/use-media-query'
import { Checkbox } from '@/components/ui/checkbox'
import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { readCachedColumnWidths, writeCachedColumnWidths } from '../schema-cache'
import { FieldValueDisplay } from '../display/FieldValueDisplay'
import { DisplayRecordProvider } from '../display/display-record'
import { getFieldValue } from '../fields'
import { recordTitle, type RecordResource } from '../resources'
import { RecordName } from '../display/RecordName'
import { recordCode, useTitleCodeField } from '../display/record-name'
import { RecordContext } from '../display/RecordContext'
import type { FieldDefinition, FieldSchema, RecordItem, SortSpec, TableDensity } from '../types'
import { useFilters } from '@/kernel/modules/filters'
import { useSlotEntries } from '@/kernel/modules/slots'
import { resolveColumnFields } from './columns'
import { MAX_SORTS } from './query'
import { Label } from '@/components/ui/label'
import { UnstyledButton } from '@/components/ui/unstyled-button'
import { Table } from '@/components/ui/table'

const features = tableFeatures({ rowSortingFeature, rowSelectionFeature })
type Features = typeof features
type RecordColumn = ColumnDef<Features, RecordItem, unknown>

export const SELECT_COLUMN_ID = '__select'
export const ACTIONS_COLUMN_ID = '__actions'
const EMPTY_IDS: string[] = []
const INTERACTIVE_SELECTOR = 'a, button, input, select, textarea, label, [role="checkbox"], [data-row-click="ignore"]'

export interface RecordTableProps {
  schema: FieldSchema
  records: RecordItem[]
  columns: string[]
  resource?: RecordResource
  sort?: SortSpec[]
  onSortChange?: (sort: SortSpec[]) => void
  mobileSorting?: boolean
  density?: TableDensity
  isLoading?: boolean
  isFetching?: boolean
  loadingRows?: number
  selectedIds?: string[]
  onSelectionChange?: (ids: string[]) => void
  onRowClick?: (record: RecordItem) => void
  rowClassName?: (record: RecordItem) => string | undefined
  titleAddon?: (record: RecordItem) => ReactNode
  caption?: string
  className?: string
}

function toSorting(sort: SortSpec[]): SortingState {
  return sort.map((spec) => ({ id: spec.field, desc: spec.direction === 'desc' }))
}

function fromSorting(sorting: SortingState): SortSpec[] {
  return sorting.slice(0, MAX_SORTS).map((item) => ({ field: item.id, direction: item.desc ? 'desc' : 'asc' }))
}

const cellPadding: Record<TableDensity, string> = {
  compact: 'px-3 py-1.5',
  comfortable: 'px-4 py-3',
}

const ROW_HEIGHT_KEY = '__row'

export function RecordTable({
  schema,
  records,
  columns,
  resource,
  sort = [],
  onSortChange,
  density = 'comfortable',
  mobileSorting = true,
  isLoading = false,
  isFetching = false,
  loadingRows = 8,
  selectedIds = EMPTY_IDS,
  onSelectionChange,
  onRowClick,
  rowClassName,
  titleAddon,
  caption,
  className,
}: RecordTableProps) {
  const { t } = useTranslation('records-table')
  const navigate = useNavigate()
  const location = useLocation()
  const mobile = useIsMobile()
  const selectable = Boolean(onSelectionChange)
  const recordType = schema.record_type
  const resolvedFields = useMemo(
    () => resolveColumnFields(schema, columns, resource?.titleField),
    [schema, columns, resource?.titleField],
  )
  const filterContext = useMemo(() => ({ recordType }), [recordType])
  const fields = useFilters('records.columns', resolvedFields, filterContext)
  const rowActions = useSlotEntries('record.list.rowActions', recordType)
  const hasRowActions = rowActions.length > 0
  const titleKey = resource?.titleField ?? fields[0]?.key
  const codeKey = useTitleCodeField(recordType)
  const bodyRef = useRef<HTMLTableSectionElement>(null)
  const cachedWidths = useMemo(() => (isLoading ? readCachedColumnWidths(recordType) : {}), [isLoading, recordType])

  const columnDefs = useMemo<RecordColumn[]>(() => {
    const dataColumns: RecordColumn[] = fields.map((field) => ({
      id: field.key,
      header: field.label,
      accessorFn: (record: RecordItem) => getFieldValue(record, field),
      enableSorting: field.is_sortable && Boolean(onSortChange),
      cell: ({ row }) => (
        <RecordCell
          field={field}
          record={row.original}
          resource={resource}
          isTitle={field.key === titleKey}
          code={field.key === titleKey ? recordCode(row.original, codeKey) : undefined}
          addon={field.key === titleKey ? titleAddon?.(row.original) : undefined}
        />
      ),
    }))
    const withActions: RecordColumn[] = hasRowActions
      ? [...dataColumns, { id: ACTIONS_COLUMN_ID, header: '', enableSorting: false }]
      : dataColumns
    if (!selectable) return withActions
    return [{ id: SELECT_COLUMN_ID, header: '', enableSorting: false }, ...withActions]
  }, [fields, onSortChange, resource, selectable, titleKey, codeKey, titleAddon, hasRowActions])

  const sorting = useMemo(() => toSorting(sort), [sort])
  const rowSelection = useMemo<RowSelectionState>(
    () => Object.fromEntries(selectedIds.map((id) => [id, true as const])),
    [selectedIds],
  )

  const table = useTable({
    features,
    columns: columnDefs,
    data: records,
    getRowId: (record) => record.id,
    state: { sorting, rowSelection },
    manualSorting: true,
    enableMultiSort: true,
    maxMultiSortColCount: MAX_SORTS,
    sortDescFirst: false,
    enableRowSelection: selectable,
    onSortingChange: (updater: Updater<SortingState>) => onSortChange?.(fromSorting(functionalUpdate(updater, sorting))),
    onRowSelectionChange: (updater: Updater<RowSelectionState>) =>
      onSelectionChange?.(Object.keys(functionalUpdate(updater, rowSelection))),
  })

  const openRecord = (record: RecordItem) => {
    if (onRowClick) onRowClick(record)
    else if (resource?.detailPath) void navigate(resource.detailPath(record.id), { state: { returnTo: `${location.pathname}${location.search}` } })
  }
  const clickable = Boolean(onRowClick || resource?.detailPath)

  const handleRowClick = (event: MouseEvent<HTMLTableRowElement>, record: RecordItem) => {
    if (!clickable) return
    if ((event.target as HTMLElement).closest(INTERACTIVE_SELECTOR)) return
    if (window.getSelection()?.toString()) return
    openRecord(record)
  }

  const padding = cellPadding[density]
  const headerGroups = table.getHeaderGroups()
  const rows = table.getRowModel().rows
  useEffect(() => {
    const first = bodyRef.current?.rows[0]
    if (isLoading || mobile || !first || rows.length === 0) return
    const widths: Record<string, number> = { [ROW_HEIGHT_KEY]: (bodyRef.current?.getBoundingClientRect().height ?? 0) / Math.max(bodyRef.current?.rows.length ?? 1, 1) }
    columnDefs.forEach((column, index) => {
      const cell = first.cells[index]
      if (!cell || !column.id || column.id === SELECT_COLUMN_ID) return
      widths[column.id] = Math.round(cell.getBoundingClientRect().width)
    })
    writeCachedColumnWidths(recordType, widths)
  }, [isLoading, mobile, rows, columnDefs, recordType])

  if (mobile) return <div className={cn('grid min-w-0 gap-3', className)} aria-busy={isLoading || isFetching}>
    {mobileSorting && onSortChange && <details className="rounded-lg border p-3">
      <summary className="min-h-8 cursor-pointer text-sm font-medium">{t('table.sortOptions')}</summary>
      <div className="grid gap-2 pt-3">{fields.filter((field) => field.is_sortable).map((field) => {
        const current = sort.find((item) => item.field === field.key)
        return <UnstyledButton key={field.key} className="flex min-h-11 items-center justify-between gap-2 rounded-md px-2 text-left text-sm hover:bg-muted" onClick={() => {
          const others = sort.filter((item) => item.field !== field.key)
          onSortChange(current?.direction === 'desc' ? others : [{ field: field.key, direction: current ? 'desc' as const : 'asc' as const }, ...others].slice(0, MAX_SORTS))
        }}>{field.label}{current && <span>{current.direction === 'asc' ? '↑' : '↓'} {sort.findIndex((item) => item.field === field.key) + 1}</span>}</UnstyledButton>
      })}</div>
    </details>}
    {selectable && (table.getIsSomePageRowsSelected() || table.getIsAllPageRowsSelected()) && <Label className="min-h-11 gap-3 font-normal"><Checkbox checked={table.getIsAllPageRowsSelected() ? true : table.getIsSomePageRowsSelected() ? 'indeterminate' : false} disabled={isLoading || !rows.length} onCheckedChange={(value) => table.toggleAllPageRowsSelected(value === true)} />{t('table.selectPage')}</Label>}
    {isLoading ? Array.from({ length: 3 }, (_, index) => <Skeleton key={index} className="h-40 w-full" />) : rows.map((row) => <DisplayRecordProvider key={row.id} value={{ recordType, recordId: row.original.id, title: resource ? recordTitle(resource, row.original) : row.original.id }}><article className={cn('grid min-w-0 gap-2 border-b bg-card px-3 py-3', row.getIsSelected() && 'border-primary bg-accent/40', rowClassName?.(row.original))}>
      <div className="flex min-w-0 items-start gap-3">
        {selectable && <Checkbox aria-label={t('table.selectRow', { title: resource ? recordTitle(resource, row.original) : row.original.id })} checked={row.getIsSelected()} onCheckedChange={(value) => row.toggleSelected(value === true)} />}
        <div className="min-w-0 flex-1">{resource?.detailPath ? <Link state={{ returnTo: `${location.pathname}${location.search}` }} to={resource.detailPath(row.original.id)} className="block min-h-6 text-sm font-semibold break-words"><RecordName title={recordTitle(resource, row.original)} code={recordCode(row.original, codeKey)} className="whitespace-normal" /></Link> : <UnstyledButton className="text-left text-sm font-semibold" onClick={() => openRecord(row.original)}><RecordName title={resource ? recordTitle(resource, row.original) : row.original.id} code={recordCode(row.original, codeKey)} /></UnstyledButton>}{resource && <RecordContext resource={resource} record={row.original} />}{titleAddon?.(row.original)}</div>
      </div>
      <dl className="grid grid-cols-2 gap-x-4 gap-y-2">{fields.filter((field) => field.key !== titleKey).slice(0, 3).map((field) => <div key={field.key} className="grid min-w-0 gap-1"><dt className="text-xs text-muted-foreground">{field.label}</dt><dd className="min-w-0 text-sm break-words [&_a]:inline-block [&_a]:max-w-full [&_a]:align-bottom"><FieldValueDisplay field={field} value={getFieldValue(row.original, field)} /></dd></div>)}</dl>
      {fields.filter((field) => field.key !== titleKey).length > 3 && <details><summary className="min-h-11 cursor-pointer text-sm font-medium text-primary">{t('table.moreFields')}</summary><dl className="grid gap-3 pt-2">{fields.filter((field) => field.key !== titleKey).slice(3).map((field) => <div key={field.key} className="grid gap-1"><dt className="text-xs text-muted-foreground">{field.label}</dt><dd className="min-w-0 text-sm break-words"><FieldValueDisplay field={field} value={getFieldValue(row.original, field)} /></dd></div>)}</dl></details>}
      {hasRowActions && <div className="flex flex-wrap gap-2 border-t pt-3">{rowActions.map(({ key, Component }) => <Component key={key} recordType={recordType} record={row.original} />)}</div>}
    </article></DisplayRecordProvider>)}
  </div>

  return (
    <div
      className={cn('relative min-w-0 overflow-x-auto rounded-lg border', className)}
      data-density={density}
      aria-busy={isLoading || isFetching}
    >
      <Table bare>
        <caption className="sr-only">{caption ?? t('table.caption')}</caption>
        <thead className="bg-muted/50 text-left text-muted-foreground">
          {headerGroups.map((group) => (
            <tr key={group.id}>
              {group.headers.map((header) =>
                header.column.id === SELECT_COLUMN_ID ? (
                  <th key={header.id} scope="col" className={cn('w-10', padding)}>
                    <Checkbox
                      aria-label={t('table.selectPage')}
                      disabled={isLoading || rows.length === 0}
                      checked={
                        table.getIsAllPageRowsSelected() ? true : table.getIsSomePageRowsSelected() ? 'indeterminate' : false
                      }
                      onCheckedChange={(checked) => table.toggleAllPageRowsSelected(checked === true)}
                    />
                  </th>
                ) : (
                  <SortableHeader key={header.id} header={header} padding={padding} multiSorted={sort.length > 1} />
                ),
              )}
            </tr>
          ))}
        </thead>
        <tbody ref={bodyRef} className={cn(isFetching && !isLoading && 'opacity-60 transition-opacity')}>
          {isLoading
            ? Array.from({ length: loadingRows }, (_, index) => (
                <tr
                  key={`loading-${index}`}
                  className="border-t"
                  data-testid="record-table-skeleton"
                  style={cachedWidths[ROW_HEIGHT_KEY] ? { height: cachedWidths[ROW_HEIGHT_KEY] } : undefined}
                >
                  {columnDefs.map((column) =>
                    column.id === SELECT_COLUMN_ID ? (
                      <td key={column.id} className={cn('w-10', padding)}>
                        <Skeleton className="size-4 rounded-sm" />
                      </td>
                    ) : (
                      <td
                        key={column.id}
                        className={cn('max-w-80 align-middle', column.id === titleKey && 'min-w-56', padding)}
                        style={column.id && cachedWidths[column.id] ? { width: cachedWidths[column.id], maxWidth: cachedWidths[column.id] } : undefined}
                      >
                        <div className="overflow-hidden">
                          <CellSkeleton field={fields.find((field) => field.key === column.id)} isTitle={column.id === titleKey} />
                        </div>
                      </td>
                    ),
                  )}
                </tr>
              ))
            : rows.map((row) => (
                <tr
                  key={row.id}
                  data-state={row.getIsSelected() ? 'selected' : undefined}
                  className={cn(
                    'border-t transition-colors data-[state=selected]:bg-accent/60',
                    clickable && 'cursor-pointer hover:bg-muted/40',
                    rowClassName?.(row.original),
                  )}
                  onClick={(event) => handleRowClick(event, row.original)}
                >
                  {row.getAllCells().map((cell) =>
                    cell.column.id === SELECT_COLUMN_ID ? (
                      <td key={cell.id} className={cn('w-10', padding)}>
                        <Checkbox
                          aria-label={t('table.selectRow', {
                            title: resource ? recordTitle(resource, row.original) : row.original.id,
                          })}
                          checked={row.getIsSelected()}
                          onCheckedChange={(checked) => row.toggleSelected(checked === true)}
                        />
                      </td>
                    ) : cell.column.id === ACTIONS_COLUMN_ID ? (
                      <td key={cell.id} className={cn('w-px align-middle whitespace-nowrap', padding)}>
                        <div className="flex items-center justify-end gap-1">
                          {rowActions.map(({ key, Component }) => (
                            <Component key={key} recordType={recordType} record={row.original} />
                          ))}
                        </div>
                      </td>
                    ) : (
                      <td key={cell.id} className={cn('max-w-80 align-middle', cell.column.id === titleKey && 'min-w-56', padding)}>
                        <table.FlexRender cell={cell} />
                      </td>
                    ),
                  )}
                </tr>
              ))}
        </tbody>
      </Table>
      {isLoading && <span className="sr-only">{t('table.loading')}</span>}
    </div>
  )
}

const CHIP_FIELD_TYPES = new Set(['select', 'multiselect'])
const WIDE_FIELD_TYPES = new Set(['date', 'datetime', 'email', 'url'])
const NARROW_FIELD_TYPES = new Set(['number', 'currency', 'percent', 'checkbox', 'boolean'])

function CellSkeleton({ field, isTitle }: { field: FieldDefinition | undefined; isTitle: boolean }) {
  const type = field?.field_type ?? 'text'
  if (CHIP_FIELD_TYPES.has(type)) return <SkeletonLine line="h-5.5" className="h-5.5 w-16" />
  if (type === 'user') {
    return (
      <span className="flex items-center gap-2">
        <Skeleton className="size-6 shrink-0 rounded-full" />
        <SkeletonLine line="h-5" className="h-4 w-12" />
      </span>
    )
  }
  if (type === 'team') {
    return (
      <span className="flex items-center gap-2">
        <Skeleton className="size-4 shrink-0 rounded-sm" />
        <SkeletonLine line="h-5" className="h-4 w-24" />
      </span>
    )
  }
  if (type === 'record') return <SkeletonLine line="h-5" className="h-4 w-28" />
  const width = isTitle ? 'w-60' : WIDE_FIELD_TYPES.has(type) ? 'w-28' : NARROW_FIELD_TYPES.has(type) ? 'w-12' : 'w-20'
  return <SkeletonLine line="h-5" className={cn('h-4', width)} />
}

interface SortableHeaderProps {
  header: Header<Features, RecordItem, unknown>
  padding: string
  multiSorted: boolean
}

function SortableHeader({ header, padding, multiSorted }: SortableHeaderProps) {
  const { t } = useTranslation('records-table')
  const column = header.column
  const label = typeof column.columnDef.header === 'string' ? column.columnDef.header : column.id
  const direction = column.getIsSorted()
  const sortIndex = column.getSortIndex()
  const ariaSort = direction === 'asc' ? 'ascending' : direction === 'desc' ? 'descending' : undefined

  if (!column.getCanSort()) {
    return (
      <th scope="col" className={cn('font-medium whitespace-nowrap', padding)}>
        {label}
      </th>
    )
  }

  const Icon = direction === 'asc' ? ArrowUp : direction === 'desc' ? ArrowDown : ArrowUpDown
  return (
    <th scope="col" aria-sort={ariaSort} className={cn('font-medium whitespace-nowrap', padding)}>
      <UnstyledButton
        className="-mx-1 inline-flex items-center gap-1 rounded-sm px-1 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
        title={t('table.sortHint', { max: MAX_SORTS })}
        aria-label={t('table.sortBy', { label })}
        onClick={column.getToggleSortingHandler()}
      >
        <span>{label}</span>
        <Icon className={cn('size-3.5', !direction && 'opacity-40')} aria-hidden />
        {direction && multiSorted && sortIndex >= 0 && (
          <span className="text-[0.625rem] tabular-nums" aria-hidden>
            {sortIndex + 1}
          </span>
        )}
        {direction && (
          <span className="sr-only">{direction === 'asc' ? t('table.sortAscending') : t('table.sortDescending')}</span>
        )}
      </UnstyledButton>
    </th>
  )
}

interface RecordCellProps {
  field: FieldDefinition
  record: RecordItem
  resource?: RecordResource
  isTitle: boolean
  code?: string
  addon?: ReactNode
}

function RecordCell({ field, record, resource, isTitle, code, addon }: RecordCellProps): ReactNode {
  const value = getFieldValue(record, field)
  const location = useLocation()
  if (isTitle && resource) {
    const title = recordTitle(resource, record)
    const href = resource.detailPath?.(record.id)
    const label = href ? (
      <Link to={href} state={{ returnTo: `${location.pathname}${location.search}` }} className="block truncate font-medium text-foreground underline-offset-4 hover:underline">
        <RecordName title={title} code={code} />
      </Link>
    ) : (
      <RecordName title={title} code={code} className="font-medium" />
    )
    if (!addon) return label
    return (
      <div className="grid min-w-0 gap-1">
        {label}
        {addon}
      </div>
    )
  }
  const display = <FieldValueDisplay field={field} value={value} className="block truncate" />
  if (field.field_type !== 'phone' || !resource) return display
  return (
    <DisplayRecordProvider value={{ recordType: resource.recordType, recordId: record.id, title: recordTitle(resource, record) }}>
      {display}
    </DisplayRecordProvider>
  )
}
