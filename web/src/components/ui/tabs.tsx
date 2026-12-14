import { Tabs as TabsPrimitive } from 'radix-ui'
import { Children, createContext, isValidElement, useContext, useState, type ComponentProps, type ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { NativeSelect } from './native-select'
import { optionText } from './option-text'
import { defaultUiLabels } from './default-labels'
import { useUiLabels } from './labels-context'
import { Badge } from './badge'
import { tabsListVariants, tabsTriggerVariants, type TabsSize, type TabsVariant } from './tabs-variants'


const TabsStyleContext = createContext<{ size: TabsSize; variant: TabsVariant }>({ size: 'md', variant: 'line' })

const TabsValueContext = createContext<{ value: string; select: (value: string) => void } | null>(null)

export interface TabsProps extends Omit<ComponentProps<'div'>, 'defaultValue' | 'dir' | 'onChange'> {
  value?: string
  defaultValue?: string
  onValueChange?: (value: string) => void
  orientation?: 'horizontal' | 'vertical'
  activationMode?: 'automatic' | 'manual'
}

export function Tabs({ value, defaultValue, onValueChange, ...props }: TabsProps) {
  const [internal, setInternal] = useState(defaultValue)
  const select = (next: string) => {
    if (value === undefined) setInternal(next)
    onValueChange?.(next)
  }
  return <TabsValueContext.Provider value={{ value: value ?? internal ?? '', select }}>
    <TabsPrimitive.Root {...props} value={value ?? internal} onValueChange={select} />
  </TabsValueContext.Provider>
}

export interface TabsListProps extends ComponentProps<'div'> {
  size?: TabsSize
  variant?: TabsVariant
  loop?: boolean
}

export function TabsList({ className, children, size = 'md', variant = 'line', ...props }: TabsListProps) {
  const context = useContext(TabsValueContext)
  const labels = useUiLabels()
  const sectionLabel = labels.sectionNavigation ?? defaultUiLabels().sectionNavigation
  const options = Children.toArray(children).flatMap((child) => isValidElement<TabsTriggerProps>(child) && child.type === TabsTrigger ? [child.props] : [])
  return (
    <TabsStyleContext.Provider value={{ size, variant }}>
      {context && options.length > 0 && <NativeSelect className="w-full md:hidden" aria-label={props['aria-label'] ?? sectionLabel} value={context.value} onValueChange={context.select}>
        {!options.some((option) => option.value === context.value) && <option value="" disabled>{sectionLabel}</option>}
        {options.map((option) => <option key={option.value} value={option.value} disabled={option.disabled}>{option['aria-label'] ?? (optionText(option.children) || option.value)}{option.count !== undefined ? ` (${option.count})` : ''}</option>)}
      </NativeSelect>}
      <TabsPrimitive.List data-slot="tabs-list" className={cn(tabsListVariants({ size, variant }), className, context && options.length > 0 && 'hidden md:inline-flex')} {...props}>{children}</TabsPrimitive.List>
    </TabsStyleContext.Provider>
  )
}

export interface TabsTriggerProps extends Omit<ComponentProps<'button'>, 'value'> {
  value: string
  asChild?: boolean
  icon?: ReactNode
  count?: number
}

export function TabsTrigger({ className, icon, count, children, ...props }: TabsTriggerProps) {
  const { size, variant } = useContext(TabsStyleContext)
  return (
    <TabsPrimitive.Trigger data-slot="tabs-trigger" className={cn(tabsTriggerVariants({ size, variant }), className)} {...props}>
      {icon}
      {children}
      {count !== undefined && (
        <Badge tone="neutral" size="sm" count>
          {count}
        </Badge>
      )}
    </TabsPrimitive.Trigger>
  )
}

export interface TabsContentProps extends ComponentProps<'div'> {
  value: string
  forceMount?: true
}

export function TabsContent({ className, ...props }: TabsContentProps) {
  return <TabsPrimitive.Content data-slot="tabs-content" className={cn('outline-none', className)} {...props} />
}


