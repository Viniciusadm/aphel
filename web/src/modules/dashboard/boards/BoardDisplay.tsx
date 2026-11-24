import { useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Maximize2, Pause, Play } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Skeleton } from '@/components/ui/skeleton'
import { ALL_EVENTS, useLiveInvalidation, useWidgetCatalog } from '@/sdk'
import { cn } from '@/lib/utils'
import { widgetRenderer } from '../widgets/registry'
import { boardsKeys, useBoardWidgetData, type Board, type BoardWidget } from './api'

const SIZE_CLASSES: Record<string, string> = {
  small: 'xl:col-span-1',
  medium: 'xl:col-span-2',
  large: 'xl:col-span-4',
}

function Clock() {
  const [now, setNow] = useState(() => new Date())
  useEffect(() => {
    const timer = setInterval(() => setNow(new Date()), 15_000)
    return () => clearInterval(timer)
  }, [])
  return (
    <time className="tabular-nums" dateTime={now.toISOString()}>
      {now.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}
    </time>
  )
}

function BoardWidget({ board, widget, title }: { board: Board; widget: BoardWidget; title: string }) {
  const { t } = useTranslation('dashboard')
  const data = useBoardWidgetData(board.id, widget.id, board.refresh_seconds * 1000)
  const renderer = widgetRenderer(widget.key)
  return (
    <section
      className={cn('flex min-w-0 flex-col gap-3 rounded-xl border bg-card p-4 shadow-xs', SIZE_CLASSES[widget.size])}
      aria-label={title}
    >
      <h2 className="truncate text-base font-semibold">{title}</h2>
      {data.isPending ? (
        <div className="grid gap-2" aria-busy="true">
          <Skeleton className="h-8 w-1/2" />
          <Skeleton className="h-24 w-full" />
        </div>
      ) : data.isError ? (
        <ErrorState onRetry={() => void data.refetch()} />
      ) : !renderer ? (
        <p className="text-sm text-muted-foreground">{t('boards.unavailableWidget')}</p>
      ) : renderer.isEmpty?.(data.data.data) ? (
        <p className="text-sm text-muted-foreground">{t('boards.emptyWidget')}</p>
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
  const pages = board.pages
  const page = pages[Math.min(index, Math.max(pages.length - 1, 0))]

  useEffect(() => {
    if (paused || pages.length < 2) return
    const timer = setInterval(() => setIndex((current) => (current + 1) % pages.length), board.rotation_seconds * 1000)
    return () => clearInterval(timer)
  }, [paused, pages.length, board.rotation_seconds])

  useLiveInvalidation(ALL_EVENTS, () => void queryClient.invalidateQueries({ queryKey: boardsKeys.data(board.id) }), {
    delayMs: 2_000,
  })

  const title = (key: string) => catalog.data?.find((descriptor) => descriptor.key === key)?.title ?? key
  const move = (step: number) => setIndex((current) => (current + step + pages.length) % pages.length)

  return (
    <div className="flex min-h-dvh flex-col gap-4 bg-background p-4 text-foreground lg:p-6">
      <header className="flex flex-wrap items-center gap-3">
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h1 className="truncate text-xl font-semibold lg:text-2xl">{board.name}</h1>
          {page?.title && <p className="truncate text-sm text-muted-foreground">{page.title}</p>}
        </div>
        {pages.length > 1 && (
          <div className="flex items-center gap-1" role="group" aria-label={t('boards.pages')}>
            <Button size="icon" variant="ghost" aria-label={t('boards.previous')} onClick={() => move(-1)}>
              <ChevronLeft />
            </Button>
            {pages.map((item, position) => (
              <span
                key={item.id}
                className={cn('size-2 rounded-full bg-muted-foreground/30', position === index && 'bg-primary')}
                aria-hidden="true"
              />
            ))}
            <Button size="icon" variant="ghost" aria-label={t('boards.next')} onClick={() => move(1)}>
              <ChevronRight />
            </Button>
            <Button
              size="icon"
              variant="ghost"
              aria-label={paused ? t('boards.resume') : t('boards.pause')}
              onClick={() => setPaused((current) => !current)}
            >
              {paused ? <Play /> : <Pause />}
            </Button>
          </div>
        )}
        <span className="text-xl font-semibold lg:text-2xl">
          <Clock />
        </span>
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
      </header>
      {!page || page.widgets.length === 0 ? (
        <EmptyState title={t('boards.emptyPage')} description={t('boards.emptyPageHelp')} />
      ) : (
        <main className="grid flex-1 auto-rows-min grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-4">
          {page.widgets.map((widget) => (
            <BoardWidget key={widget.id} board={board} widget={widget} title={title(widget.key)} />
          ))}
        </main>
      )}
    </div>
  )
}
