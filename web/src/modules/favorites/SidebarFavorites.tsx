import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, MoreHorizontal, StarOff } from 'lucide-react'
import { createElement, useId, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { NavLink } from 'react-router'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { SortableList } from '@/components/ui/sortable-list'
import { moveItem } from '@/components/ui/move-item'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { readStorage, writeStorage } from '@/lib/storage'
import { cn } from '@/lib/utils'
import { useFavoriteMutations, useFavorites, type Favorite } from './api'
import { favoriteHref, favoriteIcon } from './links'
import { UnstyledButton } from '@/components/ui/unstyled-button'
import { Button } from '@/components/ui/button'

const SECTION_OPEN_KEY = 'aphel.sidebar.favorites.open'

const linkClasses =
  'flex h-8 min-w-0 flex-1 items-center gap-3 rounded-md px-2 text-sm text-sidebar-foreground transition-colors hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none'

export interface SidebarFavoritesProps {
  collapsed?: boolean
  onNavigate?: () => void
}

function useFavoriteLabel() {
  const { t } = useTranslation('favorites')
  return (favorite: Favorite) => (favorite.available && favorite.title ? favorite.title : t('sidebar.unavailable'))
}

function CollapsedFavorites({ favorites, onNavigate }: { favorites: Favorite[]; onNavigate?: () => void }) {
  const { t } = useTranslation('favorites')
  const labelOf = useFavoriteLabel()
  const available = favorites.filter((favorite) => favoriteHref(favorite))
  if (available.length === 0) return null

  return (
    <nav aria-label={t('sidebar.label')} className="mb-3 flex flex-col gap-1 border-b border-sidebar-border px-2 pb-3">
      {available.map((favorite) => {
        const Icon = favoriteIcon(favorite)
        const label = labelOf(favorite)
        return (
          <Tooltip key={favorite.id}>
            <TooltipTrigger asChild>
              <NavLink
                to={favoriteHref(favorite) ?? '#'}
                onClick={onNavigate}
                aria-label={label}
                className={cn(linkClasses, 'h-9 flex-none justify-center px-0 aria-[current=page]:bg-sidebar-accent')}
              >
                <Icon className="size-4 shrink-0" aria-hidden />
              </NavLink>
            </TooltipTrigger>
            <TooltipContent side="right">{label}</TooltipContent>
          </Tooltip>
        )
      })}
    </nav>
  )
}

interface FavoriteRowProps {
  favorite: Favorite
  handle: ReactNode
  index: number
  total: number
  onMove: (from: number, to: number) => void
  onRemove: (favorite: Favorite) => void
  onNavigate?: () => void
}

function FavoriteRow({ favorite, handle, index, total, onMove, onRemove, onNavigate }: FavoriteRowProps) {
  const { t } = useTranslation('favorites')
  const labelOf = useFavoriteLabel()
  const label = labelOf(favorite)
  const href = favoriteHref(favorite)

  const content: ReactNode = (
    <>
      {createElement(favoriteIcon(favorite), { className: 'size-4 shrink-0', 'aria-hidden': true })}
      <span className="truncate">{label}</span>
    </>
  )

  return (
    <>
      {handle}
      {href ? (
        <NavLink
          to={href}
          end
          onClick={onNavigate}
          className={({ isActive }) =>
            cn(
              linkClasses,
              isActive &&
                favorite.favorite_type === 'record' &&
                'bg-sidebar-accent font-medium text-sidebar-accent-foreground',
            )
          }
        >
          {content}
        </NavLink>
      ) : (
        <span className={cn(linkClasses, 'text-muted-foreground italic hover:bg-transparent')} title={t('sidebar.unavailableHint')}>
          {content}
        </span>
      )}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm"
            className="flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground opacity-0 transition-opacity outline-none group-focus-within/favorite:opacity-100 group-hover/favorite:opacity-100 hover:bg-sidebar-accent focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring data-[state=open]:opacity-100 max-md:opacity-100"
            aria-label={t('sidebar.actions', { label })}
          >
            <MoreHorizontal className="size-4" aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" side="right" className="min-w-48">
          <DropdownMenuItem disabled={index === 0} onSelect={() => onMove(index, index - 1)}>
            <ArrowUp aria-hidden />
            {t('sidebar.moveUp')}
          </DropdownMenuItem>
          <DropdownMenuItem disabled={index === total - 1} onSelect={() => onMove(index, index + 1)}>
            <ArrowDown aria-hidden />
            {t('sidebar.moveDown')}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem onSelect={() => onRemove(favorite)}>
            <StarOff aria-hidden />
            {t('sidebar.remove')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  )
}

export function SidebarFavorites({ collapsed = false, onNavigate }: SidebarFavoritesProps) {
  const { t } = useTranslation('favorites')
  const favorites = useFavorites()
  const { remove, reorder } = useFavoriteMutations()
  const [open, setOpen] = useState(() => readStorage(SECTION_OPEN_KEY) !== 'false')
  const labelOf = useFavoriteLabel()
  const listId = useId()

  const items = favorites.data ?? []
  if (collapsed) return <CollapsedFavorites favorites={items} onNavigate={onNavigate} />
  if (!favorites.isSuccess || items.length === 0) return null

  const ids = items.map((favorite) => favorite.id)
  const move = (from: number, to: number) => {
    if (from === to || to < 0 || to >= ids.length) return
    reorder.mutate(moveItem(ids, from, to))
  }

  const toggleOpen = () => {
    setOpen((current) => {
      writeStorage(SECTION_OPEN_KEY, String(!current))
      return !current
    })
  }

  const ToggleIcon = open ? ChevronDown : ChevronRight

  return (
    <section aria-label={t('sidebar.label')} className="mb-3 border-b border-sidebar-border px-2 pb-3">
      <UnstyledButton
        onClick={toggleOpen}
        aria-expanded={open}
        aria-controls={listId}
        className="flex h-7 w-full items-center gap-1 rounded-md px-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      >
        <ToggleIcon className="size-3.5" aria-hidden />
        <span>{t('sidebar.title')}</span>
        <span className="ml-auto font-normal tabular-nums">{items.length}</span>
      </UnstyledButton>
      {open && (
        <div id={listId} className="mt-1">
          <SortableList
            items={items}
            getId={(favorite) => favorite.id}
            getLabel={labelOf}
            onReorder={(order) => reorder.mutate(order)}
            className="flex flex-col gap-0.5"
            itemClassName="group/favorite flex items-center gap-0.5"
            draggingClassName="rounded-md bg-sidebar"
            handleClassName="h-8 w-4 rounded opacity-0 transition-opacity group-focus-within/favorite:opacity-100 group-hover/favorite:opacity-100 focus-visible:opacity-100 hover:bg-transparent max-md:opacity-100 [&_svg]:size-3.5"
            renderItem={(favorite, handle, index) => (
              <FavoriteRow
                favorite={favorite}
                handle={handle}
                index={index}
                total={items.length}
                onMove={move}
                onRemove={(item) => remove.mutate(item)}
                onNavigate={onNavigate}
              />
            )}
          />
        </div>
      )}
    </section>
  )
}
