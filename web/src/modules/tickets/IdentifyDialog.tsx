import { Sparkles } from 'lucide-react'
import { useState } from 'react'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Link } from 'react-router'
import { formatNationalNumber, resolvePhoneCountry, splitPhoneNumber } from '@/components/fields/lib/phone'
import { Button } from '@/components/ui/button'
import { Notice } from '@/components/ui/notice'
import { isInternal } from './resource'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatStoredTextMask } from '@/lib/text-mask'
import type { RecordSlotProps } from '@/kernel/modules/slots'
import { AiConversationDialog, DoneSummary } from './AiConversation'
import { identifyApi, type IdentifyProposal, type IdentifyResult, type IdentifySubject } from './identify-api'
import { useTicketCompanies, useTicketCompanyMutations } from './companies-api'
import { TICKETS_PATH } from './resource'

function phoneText(value: string): string {
  const parts = splitPhoneNumber(value, resolvePhoneCountry(null))
  const national = formatNationalNumber(parts.country, parts.national)
  return national ? `+${parts.country.dialCode} ${national}` : value
}

function Details({ items }: { items: [string, string][] }) {
  const shown = items.filter(([, value]) => value.trim())
  if (shown.length === 0) return null
  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
      {shown.map(([label, value]) => (
        <div key={label} className="contents">
          <dt className="text-muted-foreground">{label}</dt>
          <dd className="break-all">{value}</dd>
        </div>
      ))}
    </dl>
  )
}

function ProposalView({ proposal }: { proposal: IdentifyProposal }) {
  const t = useModuleTranslation('tickets')
  const { contact, company } = proposal
  const name = `${contact.first_name} ${contact.last_name}`.trim()
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <section className="grid content-start gap-2 rounded-md border bg-card p-3 text-sm" aria-label={t('identify.contact')}>
        <p className="text-muted-foreground">{t('identify.contact')}</p>
        {contact.existing_id ? (
          <h4 className="font-semibold">{t('identify.useExisting', { name: contact.existing_name })}</h4>
        ) : (
          <>
            <h4 className="font-semibold">{t('identify.newContact', { name: name || contact.email || phoneText(contact.phone) })}</h4>
            <Details
              items={[
                [t('identify.email'), contact.email],
                [t('identify.phone'), contact.phone ? phoneText(contact.phone) : ''],
              ]}
            />
          </>
        )}
      </section>
      <section className="grid content-start gap-2 rounded-md border bg-card p-3 text-sm" aria-label={t('identify.company')}>
        <p className="text-muted-foreground">{t('identify.company')}</p>
        {company.mode === 'existing' && <h4 className="font-semibold">{t('identify.useExisting', { name: company.existing_name })}</h4>}
        {company.mode === 'new' && (
          <>
            <h4 className="font-semibold">{t('identify.newCompany', { name: company.name })}</h4>
            <Details
              items={[
                [t('identify.cnpj'), company.cnpj ? formatStoredTextMask(company.cnpj, 'cnpj') : ''],
                [t('identify.domain'), company.domain],
                [t('identify.phone'), company.phone ? phoneText(company.phone) : ''],
              ]}
            />
          </>
        )}
        {company.mode === 'none' && <h4 className="font-semibold">{t('identify.noCompany')}</h4>}
        {proposal.other_companies.length > 0 && (
          <div className="grid gap-1">
            <p className="text-muted-foreground">{t('identify.otherCompanies')}</p>
            <ul className="grid gap-0.5">
              {proposal.other_companies.map((other) => (
                <li key={other.id} className="break-words">
                  {other.name}
                </li>
              ))}
            </ul>
          </div>
        )}
      </section>
    </div>
  )
}

function DoneView({ result, proposal, subject }: { result: IdentifyResult; proposal: IdentifyProposal; subject: IdentifySubject }) {
  const t = useModuleTranslation('tickets')
  const { contact, company } = proposal
  const contactName = contact.existing_id ? contact.existing_name : `${contact.first_name} ${contact.last_name}`.trim() || contact.email
  const companyName = company.mode === 'existing' ? company.existing_name : company.name
  return (
    <DoneSummary
      title={t('identify.doneTitle')}
      items={[
        t(result.contact_created ? 'identify.doneContactCreated' : 'identify.doneContact', { name: contactName }),
        result.company_id && t(result.company_created ? 'identify.doneCompanyCreated' : 'identify.doneCompany', { name: companyName }),
        subject === 'inbound' && result.ticket_id && (
          <Link key="ticket" className="text-primary underline-offset-4 hover:underline" to={`${TICKETS_PATH}/${encodeURIComponent(result.ticket_id)}`}>
            {t('identify.openTicket')}
          </Link>
        ),
      ]}
      note={t('identify.doneNext')}
    />
  )
}

export function IdentifyDialog({
  subject,
  id,
  open,
  onOpenChange,
}: {
  subject: IdentifySubject
  id: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const t = useModuleTranslation('tickets')
  return (
    <AiConversationDialog<IdentifyProposal, IdentifyResult>
      open={open}
      onOpenChange={onOpenChange}
      icon={Sparkles}
      title={t('identify.title')}
      description={t('identify.description')}
      reading={t(subject === 'inbound' ? 'identify.readingMessage' : 'identify.readingTicket')}
      converse={(lines) => identifyApi.converse(subject, id, lines)}
      apply={(proposal) => identifyApi.apply(subject, id, proposal)}
      applyLabel={() => t(subject === 'inbound' ? 'identify.applyInbound' : 'identify.applyTicket')}
      renderProposal={(proposal) => <ProposalView proposal={proposal} />}
      renderDone={(result, proposal) => <DoneView result={result} proposal={proposal} subject={subject} />}
    />
  )
}

export function IdentifyTrigger({ onClick, disabled }: { onClick: () => void; disabled?: boolean }) {
  const t = useModuleTranslation('tickets')
  return (
    <Button size="sm" disabled={disabled} onClick={onClick}>
      <Sparkles aria-hidden="true" />
      {t('identify.open')}
    </Button>
  )
}

function UnlinkedRequester({ record }: Pick<RecordSlotProps, 'record'>) {
  const t = useModuleTranslation('tickets')
  const companies = useTicketCompanies(record, true)
  const { link } = useTicketCompanyMutations(record.id)
  if (!companies.data || companies.data.requester_belongs) return null
  const submit = () =>
    link.mutate(undefined, { onSuccess: () => notifySuccess(t('companies.linked')), onError: (error) => notifyError(error) })
  return (
    <Notice>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="grid gap-0.5">
          <strong className="font-medium">{t('companies.unlinkedTitle')}</strong>
          <span>{t('companies.unlinkedHelp')}</span>
        </div>
        <Button size="sm" variant="outline" disabled={link.isPending} onClick={submit}>
          {t('companies.link')}
        </Button>
      </div>
    </Notice>
  )
}

function CompanyChoice({ record }: Pick<RecordSlotProps, 'record'>) {
  const t = useModuleTranslation('tickets')
  const companies = useTicketCompanies(record, true)
  const { choose } = useTicketCompanyMutations(record.id)
  const options = companies.data?.options ?? []
  if (options.length === 0) return null
  return (
    <div className="flex basis-full flex-wrap items-center gap-2 text-sm" role="group" aria-label={t('companies.choose')}>
      <span className="text-muted-foreground">{t('companies.choose')}</span>
      {options.map((option) => (
        <Button
          key={option.id}
          size="sm"
          variant="outline"
          className="h-auto min-h-8 max-w-full whitespace-normal text-left"
          disabled={choose.isPending}
          onClick={() =>
            choose.mutate(option.id, {
              onSuccess: () => notifySuccess(t('companies.chosen', { name: option.name })),
              onError: (error) => notifyError(error),
            })
          }
        >
          {option.name}
        </Button>
      ))}
    </div>
  )
}

export function IdentifyCard({ record, readOnly }: RecordSlotProps) {
  const t = useModuleTranslation('tickets')
  const [open, setOpen] = useState(false)
  if (!open && !readOnly && !record.no_reply && record.organization_id && record.requester_id) return <UnlinkedRequester record={record} />
  if (record.no_reply && !open && (isInternal(record) || readOnly || record.organization_id)) {
    return (
      <Notice>
        <strong className="font-medium">{t(isInternal(record) ? 'detail.internal' : 'detail.noReply')}.</strong>{' '}
        {t(isInternal(record) ? 'detail.internalHelp' : 'detail.noReplyHelp')}
      </Notice>
    )
  }
  if (!open && (readOnly || record.organization_id)) return null
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-primary/30 bg-primary/5 p-3">
      <div className="grid gap-0.5 text-sm">
        <p className="font-medium">{t(record.requester_id ? 'identify.cardTitle' : 'identify.cardNoContactTitle')}</p>
        <p className="text-muted-foreground">{t('identify.cardDescription')}</p>
      </div>
      <IdentifyTrigger onClick={() => setOpen(true)} />
      {!readOnly && <CompanyChoice record={record} />}
      {open && <IdentifyDialog subject="ticket" id={record.id} open={open} onOpenChange={setOpen} />}
    </div>
  )
}
