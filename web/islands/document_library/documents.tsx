import { useEffect, useState } from 'react'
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
  const [filter, setFilter] = useState('')
  const [selected, setSelected] = useState<string[]>([])

  useEffect(() => {
    portalJson<Listing>(sectionPath(props))
      .then(setListing)
      .catch(() => setFailed(true))
  }, [props])

  if (failed) return <p className="ap-notice ap-error">{t.failed}</p>
  if (!listing) return <p className="ap-muted">{t.loading}</p>
  if (listing.groups.length === 0) return <p className="ap-notice">{t.empty}</p>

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
      item.period ? format(t.period, { date: formatDate(item.period, props.locale) }) : null,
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

  const kinds = listing.groups.flatMap((group) => group.types)
  const groups = listing.groups
    .map((group) => ({ ...group, types: group.types.filter((kind) => !filter || kind.key === filter) }))
    .filter((group) => group.types.length > 0)

  return (
    <div className="ap-group">
      <div className="ap-row">
        <label className="ap-field">
          <span>{t.filter}</span>
          <select className="ap-select" value={filter} onChange={(event) => setFilter(event.target.value)}>
            <option value="">{t.allTypes}</option>
            {kinds.map((kind) => (
              <option key={kind.key} value={kind.key}>
                {kind.name}
              </option>
            ))}
          </select>
        </label>
        {selected.length > 0 && (
          <button type="button" className="ap-button" onClick={() => void downloadSelected()}>
            {format(t.downloadSelected, { count: String(selected.length) })}
          </button>
        )}
      </div>
      {message && (
        <p className="ap-notice" role="status">
          {message}
        </p>
      )}
      {groups.map((group) => (
        <section key={group.name} className="ap-group">
          <h2>{group.name}</h2>
          <ul className="ap-list">
            {group.types.map((kind) => {
              const latest = kind.documents[0]
              return (
                <li key={kind.key} className="ap-item">
                  <div>
                    {latest && (
                      <input type="checkbox" aria-label={format(t.select, { name: kind.name })} checked={selected.includes(latest.id)} onChange={(event) => toggle(latest.id, event.target.checked)} />
                    )}{' '}
                    <strong>{kind.name}</strong>
                    <div className="ap-muted">
                      {latest ? (
                        <>
                          <span className="ap-badge" data-tone={latest.status === 'expired' ? 'warning' : 'success'}>
                            {latest.status === 'expired' ? t.expired : t.valid}
                          </span>{' '}
                          {describe(latest)}
                        </>
                      ) : (
                        <span className="ap-badge">{t.none}</span>
                      )}
                    </div>
                    {kind.documents.length > 1 && (
                      <details className="ap-muted">
                        <summary>{format(t.previous, { count: String(kind.documents.length - 1) })}</summary>
                        <ul className="ap-list">
                          {kind.documents.slice(1).map((item) => (
                            <li key={item.id} className="ap-row">
                              <input type="checkbox" aria-label={format(t.select, { name: describe(item) || kind.name })} checked={selected.includes(item.id)} onChange={(event) => toggle(item.id, event.target.checked)} />
                              <span>{describe(item) || kind.name}</span>
                              <a href={downloadUrl(item.id)}>
                                {t.download}
                              </a>
                            </li>
                          ))}
                        </ul>
                      </details>
                    )}
                  </div>
                  <div className="ap-row">
                    {latest && (
                      <a className="ap-button" data-variant="outline" href={downloadUrl(latest.id)}>
                        {t.download}
                      </a>
                    )}
                    {listing.can_request && (!latest || latest.status === 'expired') && (
                      <button type="button" className="ap-button" onClick={() => setRequesting(kind)}>
                        {t.request}
                      </button>
                    )}
                  </div>
                </li>
              )
            })}
          </ul>
        </section>
      ))}
      {requesting && (
        <div className="ap-card ap-group" role="dialog" aria-label={format(t.requestTitle, { name: requesting.name })}>
          <h3>{format(t.requestTitle, { name: requesting.name })}</h3>
          <label className="ap-field">
            <span>{t.note}</span>
            <textarea className="ap-textarea" value={note} maxLength={2000} onChange={(event) => setNote(event.target.value)} />
          </label>
          <div className="ap-row">
            <button type="button" className="ap-button" data-variant="outline" onClick={() => setRequesting(null)}>
              {t.cancel}
            </button>
            <button type="button" className="ap-button" disabled={sending} onClick={() => void send()}>
              {sending ? t.sending : t.send}
            </button>
          </div>
        </div>
      )}
    </div>
  )
}

export default function mount(element: HTMLElement, props: PortalSectionProps) {
  ensureStyles()
  createRoot(element).render(<Documents {...props} />)
}
