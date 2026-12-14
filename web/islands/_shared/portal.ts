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
.ap-portal{--ap-accent:var(--site-color-accent,#3847a1);--ap-on-accent:var(--site-color-on-accent,#fff);--ap-fg:var(--site-color-contrast,#1d1d24);--ap-bg:var(--site-color-base,#fbfbfd);--ap-surface:var(--site-color-surface,#fff);--ap-border:var(--site-color-border,#e4e4ea);--ap-muted:var(--site-color-muted,#5d5d6b);--ap-soft:color-mix(in srgb,var(--ap-fg) 4%,var(--ap-surface));--ap-hover:color-mix(in srgb,var(--ap-fg) 6%,var(--ap-surface));--ap-accent-soft:color-mix(in srgb,var(--ap-accent) 12%,var(--ap-surface));--ap-accent-ink:color-mix(in srgb,var(--ap-accent) 80%,var(--ap-fg));--ap-success:var(--site-color-success,#16a34a);--ap-warning:var(--site-color-warning,#d97706);--ap-danger:var(--site-color-danger,#dc2626);--ap-radius:var(--site-radius-lg,12px);--ap-radius-sm:var(--site-radius-md,8px);--ap-shadow:var(--site-shadow-card,none);--ap-shadow-lg:var(--site-shadow-lg,0 12px 32px -8px rgb(16 24 40/.25));display:grid;gap:1.25rem;margin:1.5rem 0 3rem;color:var(--ap-fg);font-size:.95rem;line-height:1.5}
.ap-portal *,.ap-portal *::before,.ap-portal *::after{box-sizing:border-box}
.ap-portal h1,.ap-portal h2,.ap-portal h3,.ap-portal p{margin:0}
.ap-portal h1{font-size:1.6rem;line-height:1.2;letter-spacing:-.02em}
.ap-portal h2{font-size:1.15rem;line-height:1.3;letter-spacing:-.01em}
.ap-portal h3{font-size:1rem}
.ap-portal a{color:var(--ap-accent-ink)}
.ap-icon{width:1.15em;height:1.15em;flex:none;stroke:currentColor;fill:none;stroke-width:1.8;stroke-linecap:round;stroke-linejoin:round}
.ap-row{display:flex;flex-wrap:wrap;gap:.75rem;align-items:center;justify-content:space-between}
.ap-inline{display:flex;flex-wrap:wrap;gap:.5rem;align-items:center}
.ap-group{display:grid;grid-template-columns:minmax(0,1fr);gap:1rem}
.ap-stack{display:grid;gap:.25rem;min-width:0}
.ap-muted{color:var(--ap-muted);font-size:.875rem}
.ap-eyebrow{color:var(--ap-muted);font-size:.75rem;font-weight:600;letter-spacing:.06em;text-transform:uppercase}
.ap-hero{display:flex;flex-wrap:wrap;gap:1rem 1.5rem;align-items:center;justify-content:space-between;padding:1.25rem 1.5rem;border:1px solid var(--ap-border);border-radius:var(--ap-radius);background:linear-gradient(135deg,var(--ap-accent-soft),var(--ap-surface) 70%);box-shadow:var(--ap-shadow)}
.ap-hero-main{display:flex;gap:1rem;align-items:center;min-width:0}
.ap-avatar{display:grid;place-items:center;width:3rem;height:3rem;flex:none;border-radius:var(--ap-radius-sm);background:var(--ap-accent);color:var(--ap-on-accent);font-weight:700;font-size:1.05rem;letter-spacing:.02em}
.ap-layout{display:grid;gap:1.25rem;align-items:start;grid-template-columns:minmax(0,1fr)}
@media (min-width:880px){.ap-layout{grid-template-columns:15rem minmax(0,1fr)}.ap-nav{position:sticky;top:1rem;flex-direction:column;overflow:visible}.ap-nav-item{width:100%}}
.ap-nav{display:flex;gap:.25rem;overflow-x:auto;padding:.35rem;border:1px solid var(--ap-border);border-radius:var(--ap-radius);background:var(--ap-surface);box-shadow:var(--ap-shadow);scrollbar-width:none}
.ap-nav-item{appearance:none;display:flex;gap:.65rem;align-items:center;white-space:nowrap;padding:.6rem .8rem;border:0;border-radius:var(--ap-radius-sm);background:none;color:var(--ap-muted);font:inherit;font-weight:500;cursor:pointer;text-align:left}
.ap-nav-item:hover{background:var(--ap-hover);color:var(--ap-fg)}
.ap-nav-item[aria-current=page]{background:var(--ap-accent-soft);color:var(--ap-accent-ink);font-weight:600}
.ap-main{display:grid;gap:1rem;min-width:0}
.ap-panel{border:1px solid var(--ap-border);border-radius:var(--ap-radius);background:var(--ap-surface);box-shadow:var(--ap-shadow);padding:1.25rem 1.5rem;display:grid;grid-template-columns:minmax(0,1fr);gap:1rem;min-width:0}
.ap-panel-head{display:flex;flex-wrap:wrap;gap:.75rem;align-items:center;justify-content:space-between}
.ap-tabs{display:flex;gap:.25rem;overflow-x:auto;border-bottom:1px solid var(--ap-border);scrollbar-width:none}
.ap-tab{appearance:none;background:none;border:0;border-bottom:2px solid transparent;margin-bottom:-1px;padding:.6rem .85rem;font:inherit;font-weight:500;color:var(--ap-muted);cursor:pointer;white-space:nowrap}
.ap-tab:hover{color:var(--ap-fg)}
.ap-tab[aria-selected=true]{border-bottom-color:var(--ap-accent);color:var(--ap-fg);font-weight:600}
.ap-chips{display:flex;flex-wrap:wrap;gap:.4rem;flex:1 1 20rem;min-width:0}
.ap-search{flex:0 1 16rem;min-width:min(100%,12rem)}
@media (max-width:640px){.ap-chips{flex-wrap:nowrap;overflow-x:auto;scrollbar-width:none}}
.ap-chip{appearance:none;display:inline-flex;gap:.4rem;align-items:center;white-space:nowrap;padding:.35rem .8rem;border:1px solid var(--ap-border);border-radius:999px;background:var(--ap-surface);color:var(--ap-muted);font:inherit;font-size:.85rem;font-weight:500;cursor:pointer}
.ap-chip:hover{color:var(--ap-fg);background:var(--ap-hover)}
.ap-chip[aria-pressed=true]{border-color:var(--ap-accent);background:var(--ap-accent-soft);color:var(--ap-accent-ink)}
.ap-chip-count{font-size:.75rem;opacity:.75}
.ap-portal :is(.ap-tab,.ap-button,.ap-select,.ap-input,.ap-textarea,.ap-nav-item,.ap-chip,.ap-icon-button,.ap-check):focus-visible{outline:2px solid var(--ap-accent);outline-offset:2px}
.ap-select,.ap-input,.ap-textarea{font:inherit;font-size:.95rem;min-height:2.5rem;padding:.5rem .75rem;border:1px solid var(--ap-border);border-radius:var(--ap-radius-sm);background:var(--ap-surface);color:inherit;max-width:100%}
.ap-select:hover,.ap-input:hover,.ap-textarea:hover{border-color:color-mix(in srgb,var(--ap-fg) 25%,var(--ap-border))}
.ap-textarea{width:100%;min-height:6rem;resize:vertical}
.ap-input{width:100%}
.ap-button{appearance:none;display:inline-flex;gap:.45rem;align-items:center;justify-content:center;min-height:2.375rem;font:inherit;font-size:.9rem;font-weight:600;cursor:pointer;padding:.45rem 1rem;border-radius:var(--site-button-radius,var(--ap-radius-sm));border:1px solid var(--ap-accent);background:var(--ap-accent);color:var(--ap-on-accent);text-decoration:none;white-space:nowrap;transition:filter .15s,background .15s}
.ap-portal a.ap-button{color:var(--ap-on-accent)}
.ap-button:hover{filter:brightness(1.08)}
.ap-button[data-variant=outline]{background:var(--ap-surface);border-color:var(--ap-border);color:var(--ap-fg)}
.ap-portal a.ap-button[data-variant=outline]{color:var(--ap-fg)}
.ap-button[data-variant=outline]:hover{background:var(--ap-hover);filter:none}
.ap-button[data-variant=ghost]{background:none;border-color:transparent;color:var(--ap-accent-ink)}
.ap-button[data-variant=ghost]:hover{background:var(--ap-accent-soft);filter:none}
.ap-button[data-size=sm]{min-height:2rem;padding:.3rem .7rem;font-size:.85rem}
.ap-button:disabled{opacity:.55;cursor:default;filter:none}
.ap-icon-button{appearance:none;display:inline-grid;place-items:center;width:2.25rem;height:2.25rem;border:1px solid transparent;border-radius:var(--ap-radius-sm);background:none;color:var(--ap-muted);cursor:pointer;text-decoration:none}
.ap-icon-button:hover{background:var(--ap-hover);color:var(--ap-fg)}
.ap-card{border:1px solid var(--ap-border);border-radius:var(--ap-radius);padding:1.25rem;background:var(--ap-surface);box-shadow:var(--ap-shadow)}
.ap-stats{display:grid;gap:.75rem;grid-template-columns:repeat(auto-fit,minmax(min(100%,8.5rem),1fr))}
.ap-stat{border:1px solid var(--ap-border);border-radius:var(--ap-radius);padding:.9rem 1rem;background:var(--ap-surface);display:grid;gap:.15rem}
.ap-stat-value{font-size:1.35rem;font-weight:700;letter-spacing:-.02em;font-variant-numeric:tabular-nums;white-space:nowrap}
.ap-stat[data-tone=warning] .ap-stat-value{color:color-mix(in srgb,var(--ap-warning) 85%,var(--ap-fg))}
.ap-stat[data-tone=danger] .ap-stat-value{color:color-mix(in srgb,var(--ap-danger) 85%,var(--ap-fg))}
.ap-stat[data-tone=success] .ap-stat-value{color:color-mix(in srgb,var(--ap-success) 85%,var(--ap-fg))}
.ap-list{list-style:none;margin:0;padding:0;border:1px solid var(--ap-border);border-radius:var(--ap-radius);background:var(--ap-surface);overflow:hidden}
.ap-list>li+li{border-top:1px solid var(--ap-border)}
.ap-item{padding:.8rem 1rem;display:flex;flex-wrap:wrap;gap:.5rem 1rem;align-items:center;justify-content:space-between;min-height:3.5rem}
.ap-item:hover{background:var(--ap-soft)}
.ap-item-main{display:flex;gap:.85rem;align-items:center;min-width:0;flex:1 1 16rem}
.ap-item-title{font-weight:600;overflow-wrap:anywhere}
.ap-item-meta{color:var(--ap-muted);font-size:.85rem;display:flex;flex-wrap:wrap;gap:.25rem .5rem;align-items:center}
.ap-item-actions{display:flex;gap:.5rem;align-items:center;flex-wrap:wrap;margin-left:auto}
.ap-tile{display:grid;place-items:center;width:2.5rem;height:2.5rem;flex:none;border-radius:var(--ap-radius-sm);background:var(--ap-soft);color:var(--ap-muted)}
.ap-tile[data-tone=accent]{background:var(--ap-accent-soft);color:var(--ap-accent-ink)}
.ap-tile[data-tone=success]{background:color-mix(in srgb,var(--ap-success) 12%,var(--ap-surface));color:color-mix(in srgb,var(--ap-success) 80%,var(--ap-fg))}
.ap-tile[data-tone=warning]{background:color-mix(in srgb,var(--ap-warning) 14%,var(--ap-surface));color:color-mix(in srgb,var(--ap-warning) 80%,var(--ap-fg))}
.ap-tile[data-tone=danger]{background:color-mix(in srgb,var(--ap-danger) 12%,var(--ap-surface));color:color-mix(in srgb,var(--ap-danger) 80%,var(--ap-fg))}
.ap-badge{display:inline-flex;gap:.35rem;align-items:center;font-size:.75rem;font-weight:600;line-height:1.4;padding:.15rem .55rem;border-radius:999px;background:var(--ap-soft);color:var(--ap-muted);white-space:nowrap}
.ap-badge::before{content:"";width:.4rem;height:.4rem;border-radius:50%;background:currentColor;opacity:.8}
.ap-badge[data-tone=success]{background:color-mix(in srgb,var(--ap-success) 13%,var(--ap-surface));color:color-mix(in srgb,var(--ap-success) 75%,var(--ap-fg))}
.ap-badge[data-tone=warning]{background:color-mix(in srgb,var(--ap-warning) 15%,var(--ap-surface));color:color-mix(in srgb,var(--ap-warning) 75%,var(--ap-fg))}
.ap-badge[data-tone=danger]{background:color-mix(in srgb,var(--ap-danger) 13%,var(--ap-surface));color:color-mix(in srgb,var(--ap-danger) 75%,var(--ap-fg))}
.ap-badge[data-tone=accent]{background:var(--ap-accent-soft);color:var(--ap-accent-ink)}
.ap-notice{display:flex;gap:.75rem;align-items:flex-start;border:1px solid var(--ap-border);border-radius:var(--ap-radius);padding:.85rem 1rem;background:var(--ap-soft)}
.ap-notice[data-tone=success]{border-color:color-mix(in srgb,var(--ap-success) 35%,var(--ap-border));background:color-mix(in srgb,var(--ap-success) 8%,var(--ap-surface))}
.ap-error,.ap-notice[data-tone=warning]{border-color:color-mix(in srgb,var(--ap-warning) 40%,var(--ap-border));background:color-mix(in srgb,var(--ap-warning) 9%,var(--ap-surface))}
.ap-empty{display:grid;justify-items:center;gap:.5rem;text-align:center;padding:2.5rem 1rem;border:1px dashed var(--ap-border);border-radius:var(--ap-radius);color:var(--ap-muted)}
.ap-empty .ap-tile{width:3rem;height:3rem}
.ap-empty strong{color:var(--ap-fg)}
.ap-field{display:grid;gap:.35rem}
.ap-field-error{color:var(--ap-danger);font-size:.8rem}
.ap-checkbox{display:inline-flex;gap:.5rem;align-items:center;cursor:pointer}
.ap-notice[data-tone=danger]{border-color:color-mix(in srgb,var(--ap-danger) 40%,var(--ap-border));background:color-mix(in srgb,var(--ap-danger) 8%,var(--ap-surface))}
.ap-field>span:first-child,.ap-field label{font-weight:600;font-size:.875rem}
.ap-check{width:1.05rem;height:1.05rem;accent-color:var(--ap-accent);flex:none;margin:0;cursor:pointer}
.ap-reply{white-space:pre-wrap;overflow-wrap:anywhere}
.ap-details>summary{cursor:pointer;color:var(--ap-muted);font-size:.85rem;list-style:none;display:inline-flex;gap:.35rem;align-items:center}
.ap-details>summary::-webkit-details-marker{display:none}
.ap-details>summary::before{content:"›";display:inline-block;transition:transform .15s;font-size:1.1em}
.ap-details[open]>summary::before{transform:rotate(90deg)}
.ap-table-wrap{overflow-x:auto;border:1px solid var(--ap-border);border-radius:var(--ap-radius);background:var(--ap-surface)}
.ap-table{width:100%;border-collapse:collapse;font-size:.9rem}
.ap-table th{background:var(--ap-soft);color:var(--ap-muted);font-size:.75rem;font-weight:600;letter-spacing:.04em;text-transform:uppercase;text-align:left;padding:.6rem .85rem;border-bottom:1px solid var(--ap-border);white-space:nowrap}
.ap-table td{padding:.65rem .85rem;border-bottom:1px solid var(--ap-border);vertical-align:middle}
.ap-table tr:last-child td{border-bottom:0}
.ap-table tbody tr:hover td{background:var(--ap-soft)}
.ap-num{text-align:right;white-space:nowrap;font-variant-numeric:tabular-nums}
.ap-overlay{position:fixed;inset:0;z-index:1000;display:grid;place-items:center;padding:1rem;background:rgb(15 18 30/.45);backdrop-filter:blur(2px);animation:ap-fade .15s ease-out}
.ap-dialog{width:min(32rem,100%);max-height:calc(100vh - 2rem);overflow:auto;display:grid;gap:1rem;padding:1.5rem;border-radius:var(--ap-radius);background:var(--ap-surface);color:var(--ap-fg);box-shadow:var(--ap-shadow-lg);animation:ap-rise .18s ease-out}
.ap-dialog-actions{display:flex;gap:.5rem;justify-content:flex-end;flex-wrap:wrap}
.ap-skeleton{display:grid;gap:.6rem}
.ap-skeleton>span{display:block;height:3.25rem;border-radius:var(--ap-radius-sm);background:linear-gradient(90deg,var(--ap-soft),var(--ap-hover),var(--ap-soft));background-size:200% 100%;animation:ap-shimmer 1.2s linear infinite}
@keyframes ap-fade{from{opacity:0}}
@keyframes ap-rise{from{opacity:0;transform:translateY(8px)}}
@keyframes ap-shimmer{to{background-position:-200% 0}}
@media (max-width:640px){.ap-portal{margin-top:0}.ap-hero{padding:1rem}.ap-hero h1{font-size:1.3rem}.ap-avatar{width:2.5rem;height:2.5rem;font-size:.9rem}.ap-panel{padding:1rem}.ap-item{padding:.75rem}.ap-item-main{flex-basis:100%}.ap-item-actions{margin-left:0;width:100%;justify-content:flex-end}.ap-search{flex-basis:100%}.ap-stats{grid-template-columns:repeat(auto-fit,minmax(5.5rem,1fr));gap:.5rem}.ap-stat{padding:.6rem .7rem}.ap-stat .ap-muted{font-size:.75rem;line-height:1.25}.ap-stat-value{font-size:.95rem}.ap-nav-item{padding:.5rem .7rem}}
@media (prefers-reduced-motion:reduce){.ap-portal *{animation:none!important;transition:none!important}}
`

export function ensureStyles(): void {
  if (document.getElementById(STYLE_ID)) return
  const style = document.createElement('style')
  style.id = STYLE_ID
  style.textContent = CSS
  document.head.appendChild(style)
}
