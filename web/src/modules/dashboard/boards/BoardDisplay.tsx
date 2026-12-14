import { useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Maximize2, Pause, Play } from 'lucide-react'
import { useEffect, useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Skeleton } from '@/components/ui/skeleton'
import { ALL_EVENTS, useLiveInvalidation, useWidgetCatalog } from '@/sdk'
import { cn } from '@/lib/utils'
import { widgetRenderer } from '../widgets/registry'
import { boardsKeys, useBoardWidgetData, type Board, type BoardWidget } from './api'
import { UnstyledButton } from '@/components/ui/unstyled-button'

const SIZE_SPAN: Record<string, number> = { small: 1, medium: 2, large: 4 }
const SPAN_CLASSES = ['', 'xl:col-span-1', 'xl:col-span-2', 'xl:col-span-3', 'xl:col-span-4']

function layout(widgets: BoardWidget[]): { spans: Map<string, string>; rows: string } {
  const rows: BoardWidget[][] = []
  let used = 4
  for (const widget of widgets) {
    const span = SIZE_SPAN[widget.size] ?? 4
    if (used + span > 4) {
      rows.push([])
      used = 0
    }
    rows[rows.length - 1].push(widget)
    used += span
  }
  const spans = new Map<string, string>()
  for (const row of rows) {
    const total = row.reduce((sum, widget) => sum + (SIZE_SPAN[widget.size] ?? 4), 0)
    row.forEach((widget, position) => {
      const span = (SIZE_SPAN[widget.size] ?? 4) + (position === row.length - 1 ? 4 - total : 0)
      spans.set(widget.id, SPAN_CLASSES[span])
    })
  }
  return { spans, rows: rows.map((_, row) => (row === rows.length - 1 ? 'minmax(0, 1fr)' : 'auto')).join(' ') }
}

const WALL_FONT_SIZE = 'clamp(16px, min(1.1vw, 1.95vh), 34px)'
const IDLE_CURSOR_MS = 3_000

function useWallScale() {
  useEffect(() => {
    const root = document.documentElement
    const previous = root.style.fontSize
    root.style.fontSize = WALL_FONT_SIZE
    return () => {
      root.style.fontSize = previous
    }
  }, [])
}

function useIdleCursor(): boolean {
  const [idle, setIdle] = useState(false)
  useEffect(() => {
    let timer = setTimeout(() => setIdle(true), IDLE_CURSOR_MS)
    const wake = () => {
      setIdle(false)
      clearTimeout(timer)
      timer = setTimeout(() => setIdle(true), IDLE_CURSOR_MS)
    }
    window.addEventListener('pointermove', wake)
    window.addEventListener('keydown', wake)
    return () => {
      clearTimeout(timer)
      window.removeEventListener('pointermove', wake)
      window.removeEventListener('keydown', wake)
    }
  }, [])
  return idle
}

function Clock() {
  const [now, setNow] = useState(() => new Date())
  useEffect(() => {
    const timer = setInterval(() => setNow(new Date()), 15_000)
    return () => clearInterval(timer)
  }, [])
  return (
    <div className="grid justify-items-end leading-none">
      <time className="text-4xl font-bold tabular-nums" dateTime={now.toISOString()}>
        {now.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}
      </time>
      <span className="mt-1 text-sm text-muted-foreground first-letter:uppercase">
        {now.toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long' })}
      </span>
    </div>
  )
}

function BoardWidget({ board, widget, title, span }: { board: Board; widget: BoardWidget; title: string; span: string | undefined }) {
  const { t } = useTranslation('dashboard')
  const data = useBoardWidgetData(board.id, widget.id, board.refresh_seconds * 1000)
  const renderer = widgetRenderer(widget.key)
  return (
    <section
      className={cn('flex min-h-0 min-w-0 flex-col gap-4 overflow-hidden rounded-2xl border border-border/60 bg-card p-5', span)}
      aria-label={title}
    >
      <h2 className="shrink-0 truncate text-sm leading-normal font-semibold tracking-wider text-muted-foreground uppercase">{title}</h2>
      {data.isPending ? (
        (renderer?.skeleton?.(widget.settings ?? {}) ?? (
          <div className="grid gap-3" aria-busy="true">
            <Skeleton className="h-12 w-1/2" />
            <Skeleton className="h-32 w-full" />
          </div>
        ))
      ) : data.isError ? (
        <ErrorState onRetry={() => void data.refetch()} />
      ) : !renderer ? (
        <p className="text-lg text-muted-foreground">{t('boards.unavailableWidget')}</p>
      ) : renderer.isEmpty?.(data.data.data) ? (
        <p className="text-lg text-muted-foreground">{t('boards.emptyWidget')}</p>
      ) : (
        renderer.render(data.data.data)
      )}
    </section>
  )
}

export interface BoardDisplayProps {
  board: Board
  onExit?: () => void
}

export function BoardDisplay({ board, onExit }: BoardDisplayProps) {
  const { t } = useTranslation('dashboard')
  const queryClient = useQueryClient()
  const catalog = useWidgetCatalog()
  const [index, setIndex] = useState(0)
  const [paused, setPaused] = useState(false)
  const idle = useIdleCursor()
  useWallScale()
  const pages = board.pages
  const current = Math.min(index, Math.max(pages.length - 1, 0))
  const page = pages[current]
  const rotating = !paused && pages.length > 1
  const arrangement = page ? layout(page.widgets) : null

  useEffect(() => {
    if (!rotating) return
    const timer = setInterval(() => setIndex((value) => (value + 1) % pages.length), board.rotation_seconds * 1000)
    return () => clearInterval(timer)
  }, [rotating, pages.length, board.rotation_seconds])

  useLiveInvalidation(ALL_EVENTS, () => void queryClient.invalidateQueries({ queryKey: boardsKeys.data(board.id) }), {
    delayMs: 2_000,
  })

  const title = (key: string) => catalog.data?.find((descriptor) => descriptor.key === key)?.title ?? key
  const move = (step: number) => setIndex((value) => (value + step + pages.length) % pages.length)

  return (
    <div data-theme="dark" className={cn('flex h-dvh flex-col gap-5 overflow-hidden bg-background p-5 text-foreground', idle && 'cursor-none')}>
      <header className="flex items-center gap-6">
        <h1 className="min-w-0 truncate text-3xl font-bold">{board.name}</h1>
        {pages.length > 1 && (
          <nav className="flex min-w-0 flex-1 items-center gap-2" aria-label={t('boards.pages')}>
            {pages.map((item, position) => (
              <UnstyledButton
                key={item.id}
                onClick={() => setIndex(position)}
                aria-current={position === current ? 'page' : undefined}
                className={cn(
                  'relative overflow-hidden rounded-full px-4 py-1.5 text-lg font-medium text-muted-foreground transition-colors',
                  position === current && 'bg-muted text-foreground',
                )}
              >
                {item.title || t('boards.pageNumber', { number: position + 1 })}
                {position === current && rotating && (
                  <span
                    key={`${current}-${board.rotation_seconds}`}
                    aria-hidden="true"
                    className="absolute bottom-0 left-0 h-0.5 bg-primary"
                    style={{ animation: `board-page-progress ${board.rotation_seconds}s linear forwards` }}
                  />
                )}
              </UnstyledButton>
            ))}
          </nav>
        )}
        {pages.length <= 1 && <div className="flex-1" />}
        <div className={cn('flex items-center gap-1 transition-opacity', idle ? 'opacity-0' : 'opacity-70')}>
          {pages.length > 1 && (
            <>
              <Button size="icon" variant="ghost" aria-label={t('boards.previous')} onClick={() => move(-1)}>
                <ChevronLeft />
              </Button>
              <Button size="icon" variant="ghost" aria-label={paused ? t('boards.resume') : t('boards.pause')} onClick={() => setPaused((value) => !value)}>
                {paused ? <Play /> : <Pause />}
              </Button>
              <Button size="icon" variant="ghost" aria-label={t('boards.next')} onClick={() => move(1)}>
                <ChevronRight />
              </Button>
            </>
          )}
          <Button
            size="icon"
            variant="ghost"
            aria-label={t('boards.fullscreen')}
            onClick={() => void document.documentElement.requestFullscreen?.().catch(() => undefined)}
          >
            <Maximize2 />
          </Button>
          {onExit && (
            <Button size="sm" variant="outline" onClick={onExit}>
              {t('boards.exit')}
            </Button>
          )}
        </div>
        <Clock />
      </header>
      {!page || page.widgets.length === 0 ? (
        <EmptyState title={t('boards.emptyPage')} description={t('boards.emptyPageHelp')} />
      ) : (
        <main className="grid min-h-0 flex-1 grid-cols-1 gap-5 md:grid-cols-2 xl:grid-cols-4 xl:[grid-template-rows:var(--board-rows)]" style={{ '--board-rows': arrangement?.rows } as CSSProperties}>
          {page.widgets.map((widget) => (
            <BoardWidget key={widget.id} board={board} widget={widget} title={title(widget.key)} span={arrangement?.spans.get(widget.id)} />
          ))}
        </main>
      )}
      <style>{'@keyframes board-page-progress { from { width: 0 } to { width: 100% } }'}</style>
    </div>
  )
}
