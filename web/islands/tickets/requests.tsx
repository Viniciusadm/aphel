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
import { Button, Dialog, Empty, Field, Icon, Input, Loading, Notice, Select, Textarea } from '../_shared/ui'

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

  if (failed) return <Notice tone="warning">{t.failed}</Notice>
  if (!listing) return <Loading />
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

  const close = () => setCreating(false)

  return (
    <div className="ap-group">
      <div className="ap-row">
        <p className="ap-muted">{t.intro}</p>
        <Button onClick={() => setCreating(true)}>
          <Icon name="plus" />
          {t.new}
        </Button>
      </div>
      {message && <Notice tone="success">{message}</Notice>}
      {creating && (
        <Dialog
          title={t.new}
          onClose={close}
          actions={
            <>
              <Button variant="outline" onClick={close}>
                {t.cancel}
              </Button>
              <Button disabled={!canSend} onClick={() => void send()}>
                {sending ? t.sending : t.send}
              </Button>
            </>
          }
        >
          {listing.services.length > 0 && (
            <Field label={t.service}>
              <Select
                value={serviceId}
                placeholder={t.otherService}
                options={listing.services.map((item) => ({ value: item.id, label: item.name }))}
                onChange={(event) => setServiceId(event.target.value)}
              />
            </Field>
          )}
          {service?.description && <p className="ap-muted">{service.description}</p>}
          {service && service.required_info.length > 0 && (
            <p className="ap-muted">{format(t.required, { items: service.required_info.join(', ') })}</p>
          )}
          <Field label={t.subject}>
            <Input value={subject} maxLength={200} placeholder={service?.name || t.subjectHint} onChange={(event) => setSubject(event.target.value)} />
          </Field>
          <Field label={t.description}>
            <Textarea value={description} maxLength={4000} onChange={(event) => setDescription(event.target.value)} />
          </Field>
        </Dialog>
      )}
      {listing.tickets.length === 0 ? (
        <Empty icon="message" title={t.empty}>
          <span>{t.emptyHint}</span>
        </Empty>
      ) : (
        <ul className="ap-list">
          {listing.tickets.map((ticket) => {
            const tone = ticket.situation === 'resolved' ? 'success' : ticket.situation === 'canceled' ? undefined : 'accent'
            return (
              <li key={ticket.number} className="ap-item">
                <div className="ap-item-main" style={{ alignItems: 'flex-start' }}>
                  <span className="ap-tile" data-tone={tone}>
                    <Icon name={ticket.situation === 'resolved' ? 'check' : 'message'} />
                  </span>
                  <div className="ap-stack">
                    <span className="ap-item-title">{ticket.subject}</span>
                    <span className="ap-item-meta">
                      {format(t.number, { number: ticket.number })}
                      {ticket.service ? ` · ${ticket.service}` : ''}
                      {ticket.created_at ? ` · ${format(t.createdAt, { date: formatDate(ticket.created_at, props.locale) })}` : ''}
                    </span>
                    {ticket.replies && ticket.replies.length > 0 && (
                      <details className="ap-details">
                        <summary>{format(t.replies, { count: ticket.replies.length })}</summary>
                        <div className="ap-group" style={{ gap: '.5rem', marginTop: '.5rem' }}>
                          {ticket.replies.map((reply) => (
                            <div key={reply.at} className="ap-notice" style={{ display: 'grid', gap: '.25rem' }}>
                              <span className="ap-muted">
                                {t.firm} · {formatDate(reply.at, props.locale)}
                              </span>
                              <div className="ap-reply">{reply.body}</div>
                            </div>
                          ))}
                        </div>
                      </details>
                    )}
                  </div>
                </div>
                <div className="ap-item-actions">
                  <span className="ap-badge" data-tone={tone}>
                    {ticket.stage || (ticket.situation ? t[ticket.situation] : '')}
                  </span>
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

export default function mount(element: HTMLElement, props: PortalSectionProps) {
  ensureStyles()
  createRoot(element).render(<Requests {...props} />)
}
