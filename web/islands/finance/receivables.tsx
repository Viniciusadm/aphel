import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { type PortalSectionProps, ensureStyles, format, formatDate, pick, portalJson, sectionPath } from '../_shared/portal'
import { Empty, Icon, Loading, Notice } from '../_shared/ui'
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

function daysLate(due: string): number {
  const today = new Date()
  today.setHours(12, 0, 0, 0)
  return Math.round((today.getTime() - new Date(`${due}T12:00:00`).getTime()) / 86400000)
}

function Receivables(props: PortalSectionProps) {
  const t = pick(texts, props.locale)
  const [items, setItems] = useState<Charge[] | null>(null)
  const [failed, setFailed] = useState(false)
  const [copied, setCopied] = useState<string | null>(null)
  const [year] = useState(() => String(new Date().getFullYear()))

  useEffect(() => {
    portalJson<{ items: Charge[] }>(sectionPath(props))
      .then((data) => setItems(data.items))
      .catch(() => setFailed(true))
  }, [props])

  if (failed) return <Notice tone="warning">{t.failed}</Notice>
  if (!items) return <Loading />
  if (items.length === 0) {
    return (
      <Empty icon="wallet" title={t.empty}>
        <span>{t.emptyHint}</span>
      </Empty>
    )
  }

  const copy = async (charge: Charge) => {
    if (!charge.charge_code) return
    await navigator.clipboard.writeText(charge.charge_code)
    setCopied(charge.id)
  }

  const pending = items.filter((charge) => charge.status !== 'paid').sort((left, right) => left.due_on.localeCompare(right.due_on))
  const paid = items.filter((charge) => charge.status === 'paid').sort((left, right) => right.due_on.localeCompare(left.due_on))
  const remaining = (charge: Charge) => charge.amount - charge.paid_amount
  const openTotal = pending.reduce((sum, charge) => sum + remaining(charge), 0)
  const overdueTotal = pending.filter((charge) => charge.overdue).reduce((sum, charge) => sum + remaining(charge), 0)
  const paidTotal = paid.filter((charge) => charge.due_on.startsWith(year)).reduce((sum, charge) => sum + charge.amount, 0)

  const when = (charge: Charge) => {
    if (charge.status === 'paid') return format(t.dueOn, { date: formatDate(charge.due_on, props.locale) })
    const late = daysLate(charge.due_on)
    if (charge.overdue && late > 0) return late === 1 ? t.oneDayLate : format(t.daysLate, { days: late })
    if (late === 0) return t.dueToday
    return format(t.dueOn, { date: formatDate(charge.due_on, props.locale) })
  }

  const row = (charge: Charge) => {
    const label = charge.overdue && charge.status !== 'paid' ? t.overdue : t[charge.status]
    const tone = charge.status === 'paid' ? 'success' : charge.overdue ? 'danger' : charge.status === 'partial' ? 'warning' : undefined
    return (
      <li key={charge.id} className="ap-item">
        <div className="ap-item-main">
          <span className="ap-tile" data-tone={tone}>
            <Icon name={charge.status === 'paid' ? 'check' : 'receipt'} />
          </span>
          <div className="ap-stack">
            <span className="ap-item-title">{charge.name}</span>
            <span className="ap-item-meta">
              <span className="ap-badge" data-tone={tone}>
                {label}
              </span>
              {when(charge)}
              {charge.status === 'partial' ? ` · ${format(t.paidPart, { amount: money(charge.paid_amount, props.locale) })}` : ''}
            </span>
          </div>
        </div>
        <div className="ap-item-actions">
          <strong className="ap-num">{money(charge.status === 'paid' ? charge.amount : remaining(charge), props.locale)}</strong>
          {charge.status !== 'paid' && charge.charge_code && (
            <button type="button" className="ap-button" data-variant="outline" data-size="sm" onClick={() => void copy(charge)}>
              <Icon name={copied === charge.id ? 'check' : 'copy'} />
              {copied === charge.id ? t.copied : t.copy}
            </button>
          )}
          {charge.status !== 'paid' && charge.charge_url && (
            <a className="ap-button" data-size="sm" href={charge.charge_url} target="_blank" rel="noopener noreferrer">
              {t.pay}
              <Icon name="external" />
            </a>
          )}
        </div>
      </li>
    )
  }

  return (
    <div className="ap-group">
      <div className="ap-stats">
        <div className="ap-stat">
          <span className="ap-muted">{t.stats.open}</span>
          <span className="ap-stat-value">{money(openTotal, props.locale)}</span>
        </div>
        <div className="ap-stat" data-tone={overdueTotal > 0 ? 'danger' : undefined}>
          <span className="ap-muted">{t.stats.overdue}</span>
          <span className="ap-stat-value">{money(overdueTotal, props.locale)}</span>
        </div>
        <div className="ap-stat" data-tone="success">
          <span className="ap-muted">{t.stats.paid}</span>
          <span className="ap-stat-value">{money(paidTotal, props.locale)}</span>
        </div>
      </div>
      <section className="ap-group" style={{ gap: '.6rem' }}>
        <h3>{t.toPay}</h3>
        {pending.length === 0 ? <Notice tone="success">{t.allPaid}</Notice> : <ul className="ap-list">{pending.map(row)}</ul>}
      </section>
      {paid.length > 0 && (
        <section className="ap-group" style={{ gap: '.6rem' }}>
          <h3>{t.paidList}</h3>
          <ul className="ap-list">{paid.map(row)}</ul>
        </section>
      )}
    </div>
  )
}

export default function mount(element: HTMLElement, props: PortalSectionProps) {
  ensureStyles()
  createRoot(element).render(<Receivables {...props} />)
}
