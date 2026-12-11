import { setBrand } from '@/app/branding/brand'
import { applyOrganizationColor } from '@/features/settings/organization/lib/apply-color'
import type { ConsoleBrand } from './api'

export function applyConsoleBrand(brand: Pick<ConsoleBrand, 'product_name' | 'primary_color' | 'logo_url'>) {
  setBrand({
    product_name: brand.product_name,
    short_name: brand.product_name,
    primary_color: brand.primary_color ?? null,
    icon_url: brand.logo_url ?? null,
    logo_url: null,
  })
  applyOrganizationColor(brand.primary_color ?? null)
}
