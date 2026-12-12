import { useEffect, useMemo, useState } from 'react'
import { createRoot } from 'react-dom/client'
import {
  type PortalSectionProps,
  ensureStyles,
  format,
  formatDate,
  pick,
  portalJson,
  sectionPath,
} from '../_shared/portal'
import texts from './texts.json'
import { Dialog, Empty, Icon, Loading, Notice } from '../_shared/ui'

function formatMonth(value: string, locale: string): string {
  const date = new Date(`${value.slice(0, 10)}T12:00:00`)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleDateString(locale, { month: 'long', year: 'numeric' })
}

interface Item {
  id: string
  name: string
  status: 'valid' | 'expired'
  period?: string | null
  issued_on?: string | null
  expires_on?: string | null
}

interface DocumentType {
  key: string
  name: string
  documents: Item[]
}

interface Listing {
  groups: { name: string; types: DocumentType[] }[]
  can_request: boolean
}

function Documents(props: PortalSectionProps) {
  const t = pick(texts, props.locale)
  const [listing, setListing] = useState<Listing | null>(null)
  const [failed, setFailed] = useState(false)
  const [requesting, setRequesting] = useState<DocumentType | null>(null)
  const [note, setNote] = useState('')
  const [sending, setSending] = useState(false)
  const [message, setMessage] = useState<string | null>(null)
  const [group, setGroup] = useState('')
  const [query, setQuery] = useState('')
  const [selected, setSelected] = useState<string[]>([])

  useEffect(() => {
    portalJson<Listing>(sectionPath(props))
      .then(setListing)
      .catch(() => setFailed(true))
  }, [props])

  const totals = useMemo(() => {
    const kinds = listing?.groups.flatMap((item) => item.types) ?? []
    return {
      valid: kinds.filter((kind) => kind.documents[0]?.status === 'valid').length,
      expired: kinds.filter((kind) => kind.documents[0]?.status === 'expired').length,
      missing: kinds.filter((kind) => kind.documents.length === 0).length,
    }
  }, [listing])

  if (failed) return <Notice tone="warning">{t.failed}</Notice>
  if (!listing) return <Loading />
  if (listing.groups.length === 0) {
    return (
      <Empty icon="file" title={t.empty}>
        <span>{t.emptyHint}</span>
      </Empty>
    )
  }

  const send = async () => {
    if (!requesting) return
    setSending(true)
    try {
      const result = await portalJson<{ number: number }>(sectionPath(props, 'request'), {
        method: 'POST',
        body: JSON.stringify({ type_key: requesting.key, note: note.trim() || undefined }),
        headers: { 'Content-Type': 'application/json' },
      })
      setMessage(format(t.requested, { number: result.number }))
      setRequesting(null)
      setNote('')
    } catch (error) {
      setMessage((error as Error).message)
    } finally {
      setSending(false)
    }
  }

  const describe = (item: Item) =>
    [
      item.period ? format(t.period, { date: formatMonth(item.period, props.locale) }) : null,
      item.issued_on ? format(t.issuedOn, { date: formatDate(item.issued_on, props.locale) }) : null,
      item.expires_on
        ? format(item.status === 'expired' ? t.expiredOn : t.expiresOn, {
            date: formatDate(item.expires_on, props.locale),
          })
        : null,
    ]
      .filter(Boolean)
      .join(' · ')

  const downloadUrl = (id: string) => `/_aphel/site/api/customer_portal${sectionPath(props, `download/${id}`)}`

  const downloadSelected = async () => {
    for (const id of selected) {
      const link = document.createElement('a')
      link.href = downloadUrl(id)
      link.download = ''
      link.click()
      await new Promise((resolve) => setTimeout(resolve, 400))
    }
  }

  const toggle = (id: string, checked: boolean) => setSelected((current) => (checked ? [...current, id] : current.filter((item) => item !== id)))

  const needle = query.trim().toLocaleLowerCase(props.locale)
  const groups = listing.groups
    .filter((item) => !group || item.name === group)
    .map((item) => ({ ...item, types: item.types.filter((kind) => !needle || kind.name.toLocaleLowerCase(props.locale).includes(needle)) }))
    .filter((item) => item.types.length > 0)

  const row = (kind: DocumentType) => {
    const latest = kind.documents[0]
    const expired = latest?.status === 'expired'
    return (
      <li key={kind.key} className="ap-item">
        <div className="ap-item-main">
          <input
            type="checkbox"
            className="ap-check"
            aria-label={format(t.select, { name: kind.name })}
            checked={selected.includes(latest.id)}
            onChange={(event) => toggle(latest.id, event.target.checked)}
          />
          <span className="ap-tile" data-tone={expired ? 'warning' : 'accent'}>
            <Icon name="file" />
          </span>
          <div className="ap-stack">
            <span className="ap-item-title">{kind.name}</span>
            <span className="ap-item-meta">
              <span className="ap-badge" data-tone={expired ? 'warning' : 'success'}>
                {expired ? t.expired : t.valid}
              </span>
              {describe(latest)}
            </span>
            {kind.documents.length > 1 && (
              <details className="ap-details">
                <summary>{format(t.previous, { count: String(kind.documents.length - 1) })}</summary>
                <ul className="ap-list">
                  {kind.documents.slice(1).map((item) => (
                    <li key={item.id} className="ap-item">
                      <div className="ap-item-main">
                        <input
                          type="checkbox"
                          className="ap-check"
                          aria-label={format(t.select, { name: describe(item) || kind.name })}
                          checked={selected.includes(item.id)}
                          onChange={(event) => toggle(item.id, event.target.checked)}
                        />
                        <span className="ap-muted">{describe(item) || kind.name}</span>
                      </div>
                      <a className="ap-icon-button" href={downloadUrl(item.id)} title={t.download} aria-label={`${t.download} ${describe(item) || kind.name}`}>
                        <Icon name="download" />
                      </a>
                    </li>
                  ))}
                </ul>
              </details>
            )}
          </div>
        </div>
        <div className="ap-item-actions">
          {listing.can_request && expired && (
            <button type="button" className="ap-button" data-variant="ghost" data-size="sm" onClick={() => setRequesting(kind)}>
              {t.requestAgain}
            </button>
          )}
          <a className="ap-button" data-variant="outline" data-size="sm" href={downloadUrl(latest.id)}>
            <Icon name="download" />
            {t.download}
          </a>
        </div>
      </li>
    )
  }

  return (
    <div className="ap-group">
      <div className="ap-stats">
        <div className="ap-stat" data-tone="success">
          <span className="ap-muted">{t.stats.valid}</span>
          <span className="ap-stat-value">{totals.valid}</span>
        </div>
        <div className="ap-stat" data-tone={totals.expired > 0 ? 'warning' : undefined}>
          <span className="ap-muted">{t.stats.expired}</span>
          <span className="ap-stat-value">{totals.expired}</span>
        </div>
        <div className="ap-stat">
          <span className="ap-muted">{t.stats.missing}</span>
          <span className="ap-stat-value">{totals.missing}</span>
        </div>
      </div>
      <div className="ap-row">
        <div className="ap-chips" role="group">
          <button type="button" className="ap-chip" aria-pressed={group === ''} onClick={() => setGroup('')}>
            {t.all}
          </button>
          {listing.groups.map((item) => (
            <button key={item.name} type="button" className="ap-chip" aria-pressed={group === item.name} onClick={() => setGroup(item.name)}>
              {item.name}
              <span className="ap-chip-count">{item.types.filter((kind) => kind.documents.length > 0).length}</span>
            </button>
          ))}
        </div>
        <input className="ap-input ap-search" type="search" placeholder={t.search} aria-label={t.search} value={query} onChange={(event) => setQuery(event.target.value)} />
      </div>
      {selected.length > 0 && (
        <div className="ap-notice">
          <div className="ap-row" style={{ flex: 1 }}>
            <span>{format(t.downloadSelected, { count: String(selected.length) })}</span>
            <div className="ap-inline">
              <button type="button" className="ap-button" data-variant="ghost" data-size="sm" onClick={() => setSelected([])}>
                {t.clearSelection}
              </button>
              <button type="button" className="ap-button" data-size="sm" onClick={() => void downloadSelected()}>
                <Icon name="download" />
                {t.download}
              </button>
            </div>
          </div>
        </div>
      )}
      {message && <Notice tone="success">{message}</Notice>}
      {groups.length === 0 && <Empty icon="search" title={t.noMatch} />}
      {groups.map((item) => {
        const sent = item.types.filter((kind) => kind.documents.length > 0)
        const missing = item.types.filter((kind) => kind.documents.length === 0)
        return (
          <section key={item.name} className="ap-group" style={{ gap: '.6rem' }}>
            <div className="ap-row">
              <h3>{item.name}</h3>
              <span className="ap-muted">{sent.length}/{item.types.length}</span>
            </div>
            {sent.length > 0 && <ul className="ap-list">{sent.map(row)}</ul>}
            {missing.length > 0 && (
              <details className="ap-details" open={sent.length === 0 || needle !== ''}>
                <summary>{missing.length === 1 ? t.missingOne : format(t.missing, { count: String(missing.length) })}</summary>
                <ul className="ap-list" style={{ marginTop: '.5rem' }}>
                  {missing.map((kind) => (
                    <li key={kind.key} className="ap-item" style={{ minHeight: '3rem' }}>
                      <div className="ap-item-main">
                        <span className="ap-tile">
                          <Icon name="file" />
                        </span>
                        <div className="ap-stack">
                          <span>{kind.name}</span>
                          <span className="ap-item-meta">
                            <span className="ap-badge">{t.none}</span>
                          </span>
                        </div>
                      </div>
                      {listing.can_request && (
                        <div className="ap-item-actions">
                          <button type="button" className="ap-button" data-variant="outline" data-size="sm" onClick={() => setRequesting(kind)}>
                            {t.request}
                          </button>
                        </div>
                      )}
                    </li>
                  ))}
                </ul>
              </details>
            )}
          </section>
        )
      })}
      {requesting && (
        <Dialog
          title={format(t.requestTitle, { name: requesting.name })}
          onClose={() => setRequesting(null)}
          actions={
            <>
              <button type="button" className="ap-button" data-variant="outline" onClick={() => setRequesting(null)}>
                {t.cancel}
              </button>
              <button type="button" className="ap-button" disabled={sending} onClick={() => void send()}>
                {sending ? t.sending : t.send}
              </button>
            </>
          }
        >
          <p className="ap-muted">{t.requestHint}</p>
          <label className="ap-field">
            <span>{t.note}</span>
            <textarea className="ap-textarea" value={note} maxLength={2000} onChange={(event) => setNote(event.target.value)} />
          </label>
        </Dialog>
      )}
    </div>
  )
}

export default function mount(element: HTMLElement, props: PortalSectionProps) {
  ensureStyles()
  createRoot(element).render(<Documents {...props} />)
}
