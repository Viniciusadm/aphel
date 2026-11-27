import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { type PortalSectionProps, ensureStyles, format, formatDate, pick, portalJson, sectionPath } from '../_shared/portal'
import texts from './texts.json'

interface Charge {
  id: string
  name: string
  amount: number
  paid_amount: number
  due_on: string
  status: 'open' | 'partial' | 'paid'
  overdue: boolean
  charge_url?: string | null
  charge_code?: string | null
}

function money(value: number, locale: string) {
  return value.toLocaleString(locale, { style: 'currency', currency: 'BRL' })
}

function Receivables(props: PortalSectionProps) {
  const t = pick(texts, props.locale)
  const [items, setItems] = useState<Charge[] | null>(null)
  const [failed, setFailed] = useState(false)
  const [copied, setCopied] = useState<string | null>(null)

  useEffect(() => {
    portalJson<{ items: Charge[] }>(sectionPath(props))
      .then((data) => setItems(data.items))
      .catch(() => setFailed(true))
  }, [props])

  if (failed) return <p className="ap-notice ap-error">{t.failed}</p>
  if (!items) return <p className="ap-muted">{t.loading}</p>
  if (items.length === 0) return <p className="ap-notice">{t.empty}</p>

  const copy = async (charge: Charge) => {
    if (!charge.charge_code) return
    await navigator.clipboard.writeText(charge.charge_code)
    setCopied(charge.id)
  }

  return (
    <ul className="ap-list">
      {items.map((charge) => {
        const label = charge.overdue && charge.status !== 'paid' ? t.overdue : t[charge.status]
        const tone = charge.status === 'paid' ? 'success' : charge.overdue ? 'warning' : undefined
        return (
          <li key={charge.id} className="ap-item">
            <div className="ap-group">
              <strong>{charge.name}</strong>
              <span className="ap-muted">
                {money(charge.amount, props.locale)} · {format(t.dueOn, { date: formatDate(charge.due_on, props.locale) })}
                {charge.status === 'partial' ? ` · ${format(t.paidPart, { amount: money(charge.paid_amount, props.locale) })}` : ''}
              </span>
            </div>
            <div className="ap-row">
              <span className="ap-badge" data-tone={tone}>{label}</span>
              {charge.status !== 'paid' && charge.charge_url && (
                <a className="ap-button" href={charge.charge_url} target="_blank" rel="noopener noreferrer">{t.pay}</a>
              )}
              {charge.status !== 'paid' && charge.charge_code && (
                <button type="button" className="ap-button" data-variant="outline" onClick={() => void copy(charge)}>
                  {copied === charge.id ? t.copied : t.copy}
                </button>
              )}
            </div>
          </li>
        )
      })}
    </ul>
  )
}

export default function mount(element: HTMLElement, props: PortalSectionProps) {
  ensureStyles()
  createRoot(element).render(<Receivables {...props} />)
}
