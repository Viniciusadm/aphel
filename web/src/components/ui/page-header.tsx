import { PageTitle } from './page-title'
import { ArrowLeft, MoreHorizontal } from 'lucide-react'
import { useRef, type ReactNode } from 'react'
import { Link } from 'react-router'
import { cn } from '@/lib/utils'
import { Button } from './button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from './dropdown-menu'
import { useUiLabels } from './labels-context'
import { PageAction } from './page-action'
import { usePageTitle, useReturnLink } from '@/lib/navigation-trail'

export interface PageHeaderBack {
  to: string
  label?: string
}

export interface PageHeaderOverflowAction {
  key: string
  icon: ReactNode
  label: string
  onClick?: () => void
  to?: string
  disabled?: boolean
}

function OverflowMenu({ items, label }: { items: PageHeaderOverflowAction[]; label: string }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" size="icon" variant="outline" aria-label={label} title={label} className="md:hidden">
          <MoreHorizontal aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {items.map((item) =>
          item.to && !item.disabled ? (
            <DropdownMenuItem key={item.key} asChild>
              <Link to={item.to}>
                {item.icon}
                {item.label}
              </Link>
            </DropdownMenuItem>
          ) : (
            <DropdownMenuItem key={item.key} disabled={item.disabled} onSelect={() => item.onClick?.()}>
              {item.icon}
              {item.label}
            </DropdownMenuItem>
          ),
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export interface PageHeaderProps {
  title: ReactNode
  description?: ReactNode
  actions?: ReactNode
  overflow?: PageHeaderOverflowAction[]
  back?: PageHeaderBack
  badges?: ReactNode
  icon?: ReactNode
  level?: 'page' | 'section'
  className?: string
}

export function PageHeader({ title, description, actions, overflow = [], back, badges, icon, level = 'page', className }: PageHeaderProps) {
  const labels = useUiLabels()
  const Heading = level === 'page' ? PageTitle : 'h2'
  const titleRef = useRef<HTMLDivElement>(null)
  usePageTitle(titleRef, level === 'page')
  const returnTo = useReturnLink(back, labels.backTo ?? ((page) => `${labels.back} · ${page}`))
  return (
    <header data-slot="page-header" className={cn('flex flex-col gap-2', className)}>
      {returnTo && (
        <Link
          to={returnTo.to}
          className="inline-flex w-fit items-center gap-1 text-sm text-muted-foreground hover:text-foreground"
        >
          <ArrowLeft className="size-4" aria-hidden />
          {returnTo.label ?? labels.back}
        </Link>
      )}
      <div className="flex flex-row flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 flex-[1_1_16rem] items-start gap-3 max-md:flex-[1_1_8rem]">
          {icon}
          <div className="grid min-w-0 gap-1">
          <div ref={titleRef} className="flex flex-wrap items-center gap-2">
            <Heading
              className={cn(
                'min-w-0 break-words font-semibold tracking-tight [font-family:var(--font-family-heading)]',
                level === 'page' ? 'text-xl max-md:text-lg' : 'text-lg',
              )}
            >
              {title}
            </Heading>
            {badges}
          </div>
          {description && <div className={cn('grid gap-1 text-sm text-muted-foreground', level === 'page' && 'max-md:hidden')}>{description}</div>}
          </div>
        </div>
        {(actions || overflow.length > 0) && (
          <div className="flex max-w-full flex-wrap items-center gap-2">
            {overflow.map((item) => (
              <PageAction
                key={item.key}
                icon={item.icon}
                label={item.label}
                onClick={item.onClick}
                to={item.to}
                disabled={item.disabled}
                variant="outline"
                className="max-md:hidden"
              />
            ))}
            {overflow.length > 0 && <OverflowMenu items={overflow} label={labels.moreActions ?? ''} />}
            {actions}
          </div>
        )}
      </div>
    </header>
  )
}
