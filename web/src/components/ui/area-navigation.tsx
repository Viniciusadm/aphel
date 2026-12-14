import { useEffect, useRef } from 'react'
import { useNavigate } from 'react-router'
import { NativeSelect } from './native-select'
import { cn } from '@/lib/utils'
import { tabsListVariants, tabsTriggerVariants } from './tabs-variants'
import { NavLink } from 'react-router'

export interface AreaDestination {
  to: string
  label: string
  end?: boolean
}

export function AreaNavigation({ items, label, active }: { items: AreaDestination[]; label: string; active: string }) {
  const navigate = useNavigate()
  const strip = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const node = strip.current
    const current = node?.querySelector<HTMLElement>('[aria-current="page"]')
    if (!node || !current) return
    const start = current.getBoundingClientRect().left - node.getBoundingClientRect().left + node.scrollLeft
    const end = start + current.offsetWidth
    if (start < node.scrollLeft) node.scrollLeft = start
    else if (end > node.scrollLeft + node.clientWidth) node.scrollLeft = end - node.clientWidth
  }, [active])

  if (items.length < 2) return null
  return <nav aria-label={label}>
    <NativeSelect className="w-full sm:hidden" aria-label={label} value={active} onChange={(event) => void navigate(event.target.value)}>
      {items.map((item) => <option key={item.to} value={item.to}>{item.label}</option>)}
    </NativeSelect>
    <div ref={strip} className="hidden overflow-x-auto overscroll-x-contain [scrollbar-width:none] sm:block [&::-webkit-scrollbar]:hidden">
      <div className={cn(tabsListVariants({ variant: 'line' }), 'flex min-w-full w-max flex-nowrap max-md:flex-nowrap')}>
        {items.map((item) => <NavLink key={item.to} to={item.to} end={item.end} className={tabsTriggerVariants({ variant: 'line' })}>{item.label}</NavLink>)}
      </div>
    </div>
  </nav>
}
