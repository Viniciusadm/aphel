import { useSyncExternalStore } from 'react'
import i18n from '@/i18n'

export interface Brand {
  product_name: string
  short_name: string
  organization_name?: string
  primary_color: string | null
  login_tagline: string | null
  login_subline: string | null
  show_powered_by: boolean
  show_docs: boolean
  logo_url: string | null
  logo_dark_url: string | null
  icon_url: string | null
  login_image_url: string | null
  custom: boolean
}

export const DEFAULT_PRODUCT_NAME = 'Aphel'

export const DEFAULT_BRAND: Brand = {
  product_name: DEFAULT_PRODUCT_NAME,
  short_name: DEFAULT_PRODUCT_NAME,
  primary_color: null,
  login_tagline: null,
  login_subline: null,
  show_powered_by: true,
  show_docs: true,
  logo_url: null,
  logo_dark_url: null,
  icon_url: null,
  login_image_url: null,
  custom: false,
}

function readBootBrand(): Brand {
  const content = document.querySelector<HTMLMetaElement>('meta[name="aphel-brand"]')?.content
  if (!content) return DEFAULT_BRAND
  try {
    return { ...DEFAULT_BRAND, ...(JSON.parse(content) as Partial<Brand>) }
  } catch {
    return DEFAULT_BRAND
  }
}

let current: Brand = readBootBrand()
const listeners = new Set<() => void>()

function applyName(name: string, refresh: boolean) {
  const interpolation = i18n.options.interpolation
  if (!interpolation) return
  const previous = interpolation.defaultVariables?.appName
  interpolation.defaultVariables = { ...interpolation.defaultVariables, appName: name }
  if (refresh && previous !== name && i18n.isInitialized) {
    void i18n.changeLanguage(i18n.language)
  }
}

function applyIcon(brand: Brand) {
  const href = brand.icon_url
  if (!href) return
  const small = href.replace('/brand/icon?', '/brand/icon/32?')
  for (const link of document.querySelectorAll<HTMLLinkElement>('link[rel="icon"], link[rel="apple-touch-icon"]')) {
    const size = link.rel === 'apple-touch-icon' ? '180' : link.sizes.value === '192x192' ? '192' : '32'
    const sized = href.replace('/brand/icon?', `/brand/icon/${size}?`)
    if (link.href.endsWith(sized)) continue
    link.type = 'image/png'
    link.href = size === '32' ? small : sized
  }
}

function applyDocument(brand: Brand) {
  if (document.title === DEFAULT_PRODUCT_NAME || document.title === current.product_name) {
    document.title = brand.product_name
  }
  for (const name of ['application-name', 'apple-mobile-web-app-title']) {
    const meta = document.querySelector<HTMLMetaElement>(`meta[name="${name}"]`)
    if (meta) meta.content = brand.product_name
  }
  applyIcon(brand)
}

applyName(current.product_name, false)

export function getBrand(): Brand {
  return current
}

export function setBrand(next: Partial<Brand> | null | undefined) {
  const brand = { ...DEFAULT_BRAND, ...next }
  if (JSON.stringify(brand) === JSON.stringify(current)) return
  applyDocument(brand)
  current = brand
  applyName(brand.product_name, true)
  for (const listener of listeners) listener()
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function useBrand(): Brand {
  return useSyncExternalStore(subscribe, getBrand, getBrand)
}

export function docsUrl(path = ''): string | null {
  return current.show_docs ? `/_aphel/docs${path}` : null
}
