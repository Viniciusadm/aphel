import { PackagePlus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Combobox, type ComboboxOption } from '@/components/ui/combobox'
import { formatCurrency, useRecordFormatting } from '@/sdk'
import { useProductPicker, type Product } from './api'

export interface ProductPickerProps {
  currency: string
  disabled?: boolean
  onSelect: (product: Product) => void
}

export function ProductPicker({ currency, disabled, onSelect }: ProductPickerProps) {
  const { t } = useTranslation('catalog_items')
  const formatting = useRecordFormatting()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const products = useProductPicker(search, open)
  const items = products.data?.data ?? []
  const options: ComboboxOption[] = items.map((product) => {
    const otherCurrency = product.currency !== currency
    return {
      value: product.id,
      label: product.name,
      disabled: otherCurrency,
      content: (
        <span className="flex min-w-0 items-center justify-between gap-3">
          <span className="grid min-w-0 gap-0.5">
            <span className="truncate font-medium">{product.name}</span>
            <span className="truncate text-xs text-muted-foreground">
              {otherCurrency
                ? t('items.otherCurrency', { currency: product.currency })
                : [product.code, product.unit].filter(Boolean).join(' · ')}
            </span>
          </span>
          <span className="shrink-0 tabular-nums text-muted-foreground">
            {formatCurrency(product.price, formatting, product.currency)}
          </span>
        </span>
      ),
    }
  })

  return (
    <Combobox
      options={options}
      selected={[]}
      onSelect={(id) => {
        const product = items.find((item) => item.id === id)
        if (product) onSelect(product)
      }}
      search={search}
      onSearchChange={setSearch}
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setSearch('')
      }}
      loading={products.isPending}
      errorMessage={products.isError ? t('items.catalogError') : undefined}
      emptyMessage={t('items.catalogEmpty')}
      searchPlaceholder={t('items.searchPlaceholder')}
      listLabel={t('items.catalog')}
      contentClassName="w-80"
      trigger={
        <Button size="sm" disabled={disabled}>
          <PackagePlus aria-hidden="true" />
          {t('items.addProduct')}
        </Button>
      }
    />
  )
}
