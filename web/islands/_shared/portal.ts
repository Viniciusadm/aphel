const STYLE_ID = 'aphel-portal-styles'
const API_BASE = '/_aphel/site/api/customer_portal'

export interface PortalSectionProps {
  company_id: string
  role: string
  locale: string
  section: string
}

export class PortalError extends Error {
  status: number
  code?: string
  constructor(message: string, status: number, code?: string) {
    super(message)
    this.status = status
    this.code = code
  }
}

export async function portalFetch(path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers || {})
  headers.set('X-Aphel-Site', '1')
  let body = init.body
  if (body !== undefined && body !== null && typeof body !== 'string' && !(body instanceof FormData)) {
    headers.set('Content-Type', 'application/json')
    body = JSON.stringify(body)
  }
  const response = await fetch(`${API_BASE}${path.startsWith('/') ? path : `/${path}`}`, {
    ...init,
    body,
    headers,
    credentials: 'same-origin',
  })
  if (!response.ok) {
    const text = await response.text()
    let data: { error?: { message?: string; code?: string } } | null = null
    try {
      data = text ? JSON.parse(text) : null
    } catch {
      data = null
    }
    throw new PortalError(data?.error?.message || `HTTP ${response.status}`, response.status, data?.error?.code)
  }
  return response
}

export async function portalJson<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await portalFetch(path, init)
  const text = await response.text()
  return (text ? JSON.parse(text) : null) as T
}

export function sectionPath(props: PortalSectionProps, path = ''): string {
  return `/sections/${props.section}/${props.company_id}${path ? `/${path.replace(/^\//, '')}` : ''}`
}

export function pick<T extends Record<string, unknown>>(dictionaries: { 'pt-BR': T; en: T }, locale: string): T {
  return locale.toLowerCase().startsWith('pt') ? dictionaries['pt-BR'] : dictionaries.en
}

export function format(text: string, values: Record<string, string | number> = {}): string {
  return text.replace(/\{\{(\w+)\}\}/g, (_, key: string) => String(values[key] ?? ''))
}

export function label(map: Record<string, string> | undefined, locale: string, fallback = ''): string {
  if (!map) return fallback
  return map[locale] ?? map[locale.split('-')[0]] ?? map['pt-BR'] ?? map.en ?? Object.values(map)[0] ?? fallback
}

export function formatDate(value: string | null | undefined, locale: string): string {
  if (!value) return ''
  const date = new Date(value.length === 10 ? `${value}T12:00:00` : value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleDateString(locale)
}

const CSS = `
.ap-portal{--ap-accent:var(--site-color-accent,#1d4ed8);--ap-on-accent:var(--site-color-on-accent,#fff);--ap-border:var(--site-color-border,#d4d4d8);--ap-muted:var(--site-color-muted,#71717a);--ap-surface:var(--site-color-surface,#fafafa);--ap-radius:var(--site-radius,8px);display:grid;gap:1.25rem;margin:2rem 0}
.ap-portal h1,.ap-portal h2,.ap-portal h3{margin:0}
.ap-row{display:flex;flex-wrap:wrap;gap:.75rem;align-items:center;justify-content:space-between}
.ap-muted{color:var(--ap-muted);font-size:.9rem}
.ap-tabs{display:flex;flex-wrap:wrap;gap:.25rem;border-bottom:1px solid var(--ap-border)}
.ap-tab{appearance:none;background:none;border:0;border-bottom:2px solid transparent;padding:.6rem .9rem;font:inherit;cursor:pointer;color:inherit}
.ap-tab[aria-selected=true]{border-bottom-color:var(--ap-accent);font-weight:600}
.ap-tab:focus-visible,.ap-button:focus-visible,.ap-select:focus-visible,.ap-input:focus-visible{outline:2px solid var(--ap-accent);outline-offset:2px}
.ap-select,.ap-input,.ap-textarea{font:inherit;padding:.45rem .6rem;border:1px solid var(--ap-border);border-radius:var(--ap-radius);background:var(--bg,#fff);color:inherit;max-width:100%}
.ap-textarea{width:100%;min-height:5rem}
.ap-button{appearance:none;font:inherit;cursor:pointer;padding:.45rem .9rem;border-radius:var(--site-button-radius,var(--ap-radius));border:1px solid var(--ap-accent);background:var(--ap-accent);color:var(--ap-on-accent)}
.ap-button[data-variant=outline]{background:transparent;color:var(--fg,inherit)}
.ap-button:disabled{opacity:.6;cursor:default}
.ap-card{border:1px solid var(--ap-border);border-radius:var(--ap-radius);padding:1rem;background:var(--ap-surface)}
.ap-list{list-style:none;margin:0;padding:0;display:grid;gap:.5rem}
.ap-item{border:1px solid var(--ap-border);border-radius:var(--ap-radius);padding:.75rem 1rem;display:flex;flex-wrap:wrap;gap:.5rem 1rem;align-items:center;justify-content:space-between;background:var(--ap-surface)}
.ap-badge{display:inline-block;font-size:.8rem;padding:.1rem .5rem;border-radius:999px;background:var(--ap-surface);border:1px solid var(--ap-border)}
.ap-badge[data-tone=warning]{border-color:var(--site-color-warning,#d97706)}
.ap-badge[data-tone=success]{border-color:var(--site-color-success,#16a34a)}
.ap-notice{border:1px solid var(--ap-border);border-radius:var(--ap-radius);padding:1rem;background:var(--ap-surface)}
.ap-error{border-color:var(--site-color-warning,#d97706)}
.ap-field{display:grid;gap:.35rem}
.ap-field label{font-weight:600;font-size:.95rem}
.ap-group{display:grid;gap:.5rem}
.ap-reply{white-space:pre-wrap;overflow-wrap:anywhere}
`

export function ensureStyles(): void {
  if (document.getElementById(STYLE_ID)) return
  const style = document.createElement('style')
  style.id = STYLE_ID
  style.textContent = CSS
  document.head.appendChild(style)
}
