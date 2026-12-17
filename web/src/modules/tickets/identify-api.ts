import { api } from '@/api'
import type { components } from '@/api/schema'
import type { ConversationLine, ConversationReply } from './AiConversation'

type Schemas = components['schemas']
type RawReply = Schemas['IdentifyReply']
type RawProposal = Schemas['IdentifyProposal']
export type IdentifyResult = Schemas['IdentifyResult']
export type IdentifySubject = 'inbound' | 'ticket'
export type CompanyMode = 'existing' | 'new' | 'none'

export interface IdentifyProposal {
  contact: {
    existing_id: string
    existing_name: string
    first_name: string
    last_name: string
    email: string
    phone: string
  }
  company: {
    mode: CompanyMode
    existing_id: string
    existing_name: string
    name: string
    domain: string
    cnpj: string
    phone: string
  }
  other_companies: { id: string; name: string }[]
}

export interface IdentifyReply extends ConversationReply<IdentifyProposal> {
  companies: boolean
}

function modeOf(value: string | undefined): CompanyMode {
  return value === 'existing' || value === 'new' ? value : 'none'
}

function proposalOf(raw: RawProposal): IdentifyProposal {
  const contact = raw.contact ?? {}
  const company = raw.company ?? {}
  return {
    contact: {
      existing_id: contact.existing_id ?? '',
      existing_name: contact.existing_name ?? '',
      first_name: contact.first_name ?? '',
      last_name: contact.last_name ?? '',
      email: contact.email ?? '',
      phone: contact.phone ?? '',
    },
    company: {
      mode: modeOf(company.mode),
      existing_id: company.existing_id ?? '',
      existing_name: company.existing_name ?? '',
      name: company.name ?? '',
      domain: company.domain ?? '',
      cnpj: company.cnpj ?? '',
      phone: company.phone ?? '',
    },
    other_companies: (raw.other_companies ?? []).map((other) => ({ id: other.id, name: other.name ?? '' })),
  }
}

function base(subject: IdentifySubject, id: string): string {
  const encoded = encodeURIComponent(id)
  return subject === 'inbound' ? `/v1/tickets/triage/${encoded}/identify` : `/v1/tickets/${encoded}/identify`
}

export const identifyApi = {
  converse: async (subject: IdentifySubject, id: string, lines: ConversationLine[]): Promise<IdentifyReply> => {
    const raw = await api.post<RawReply>(base(subject, id), { lines })
    return {
      message: raw.message,
      options: raw.options,
      proposal: raw.proposal ? proposalOf(raw.proposal) : null,
      companies: raw.companies,
    }
  },
  apply: (subject: IdentifySubject, id: string, proposal: IdentifyProposal) =>
    api.post<IdentifyResult>(`${base(subject, id)}/apply`, proposal),
}
