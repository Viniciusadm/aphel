import { useCallback, useEffect, useState } from 'react'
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

interface Ticket {
  number: number
  subject: string
  service?: string | null
  stage?: string | null
  situation?: 'open' | 'resolved' | 'canceled' | null
  created_at?: string | null
  replies?: { body: string; at: string }[]
}

interface Service {
  id: string
  name: string
  description?: string | null
  required_info: string[]
}

interface Listing {
  tickets: Ticket[]
  services: Service[]
}

function Requests(props: PortalSectionProps) {
  const t = pick(texts, props.locale)
  const [listing, setListing] = useState<Listing | null>(null)
  const [failed, setFailed] = useState(false)
  const [creating, setCreating] = useState(false)
  const [serviceId, setServiceId] = useState('')
  const [subject, setSubject] = useState('')
  const [description, setDescription] = useState('')
  const [sending, setSending] = useState(false)
  const [message, setMessage] = useState<string | null>(null)

  const load = useCallback(() => {
    portalJson<Listing>(sectionPath(props))
      .then(setListing)
      .catch(() => setFailed(true))
  }, [props])

  useEffect(load, [load])

  if (failed) return <p className="ap-notice ap-error">{t.failed}</p>
  if (!listing) return <p className="ap-muted">{t.loading}</p>
  const service = listing.services.find((item) => item.id === serviceId)

  const send = async () => {
    setSending(true)
    try {
      const result = await portalJson<{ number: number }>(sectionPath(props), {
        method: 'POST',
        body: JSON.stringify({
          subject: subject.trim() || service?.name || '',
          description: description.trim() || undefined,
          service_id: serviceId || undefined,
        }),
        headers: { 'Content-Type': 'application/json' },
      })
      setMessage(format(t.sent, { number: result.number }))
      setCreating(false)
      setSubject('')
      setDescription('')
      setServiceId('')
      load()
    } catch (error) {
      setMessage((error as Error).message)
    } finally {
      setSending(false)
    }
  }

  const canSend = !sending && (subject.trim() !== '' || Boolean(service))

  return (
    <div className="ap-group">
      {message && (
        <p className="ap-notice" role="status">
          {message}
        </p>
      )}
      <div className="ap-row">
        <span />
        {!creating && (
          <button type="button" className="ap-button" onClick={() => setCreating(true)}>
            {t.new}
          </button>
        )}
      </div>
      {creating && (
        <div className="ap-card ap-group">
          <h3>{t.new}</h3>
          {listing.services.length > 0 && (
            <label className="ap-field">
              <span>{t.service}</span>
              <select className="ap-select" value={serviceId} onChange={(event) => setServiceId(event.target.value)}>
                <option value="">{t.otherService}</option>
                {listing.services.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.name}
                  </option>
                ))}
              </select>
            </label>
          )}
          {service?.description && <p className="ap-muted">{service.description}</p>}
          {service && service.required_info.length > 0 && (
            <p className="ap-muted">{format(t.required, { items: service.required_info.join(', ') })}</p>
          )}
          <label className="ap-field">
            <span>{t.subject}</span>
            <input className="ap-input" value={subject} maxLength={200} onChange={(event) => setSubject(event.target.value)} />
          </label>
          <label className="ap-field">
            <span>{t.description}</span>
            <textarea className="ap-textarea" value={description} maxLength={4000} onChange={(event) => setDescription(event.target.value)} />
          </label>
          <div className="ap-row">
            <button type="button" className="ap-button" data-variant="outline" onClick={() => setCreating(false)}>
              {t.cancel}
            </button>
            <button type="button" className="ap-button" disabled={!canSend} onClick={() => void send()}>
              {sending ? t.sending : t.send}
            </button>
          </div>
        </div>
      )}
      {listing.tickets.length === 0 ? (
        <p className="ap-notice">{t.empty}</p>
      ) : (
        <ul className="ap-list">
          {listing.tickets.map((ticket) => (
            <li key={ticket.number} className="ap-item">
              <div>
                <strong>{ticket.subject}</strong>
                <div className="ap-muted">
                  {format(t.number, { number: ticket.number })}
                  {ticket.service ? ` · ${ticket.service}` : ''}
                  {ticket.created_at ? ` · ${format(t.createdAt, { date: formatDate(ticket.created_at, props.locale) })}` : ''}
                </div>
                {ticket.replies && ticket.replies.length > 0 && (
                  <details>
                    <summary>{format(t.replies, { count: ticket.replies.length })}</summary>
                    <ul className="ap-list">
                      {ticket.replies.map((reply) => (
                        <li key={reply.at}>
                          <div className="ap-muted">{formatDate(reply.at, props.locale)}</div>
                          <div className="ap-reply">{reply.body}</div>
                        </li>
                      ))}
                    </ul>
                  </details>
                )}
              </div>
              <span className="ap-badge" data-tone={ticket.situation === 'resolved' ? 'success' : undefined}>
                {ticket.stage || (ticket.situation ? t[ticket.situation] : '')}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

export default function mount(element: HTMLElement, props: PortalSectionProps) {
  ensureStyles()
  createRoot(element).render(<Requests {...props} />)
}
