import { api } from '@/api'
import type { components } from '@/api/schema'
import type { ConversationLine } from './AiConversation'

type Schemas = components['schemas']
export type TeachResult = Schemas['TeachResult']
type RawProposal = Schemas['Proposal']
type RawReply = Schemas['TeachReply']

export interface TeachProposal {
  existing_service_id: string
  existing_service_name: string
  team_name: string
  service: {
    name: string
    description: string
    ai_instructions: string
    team_id: string
    default_priority: string
    execution_mode: string
    required_info: string[]
    tasks: string[]
  }
  article: { title: string; summary: string; body: string }
}

export interface TeachReply {
  kind: string
  message: string
  options: string[]
  proposal: TeachProposal | null
  knowledge: boolean
}

function proposalOf(raw: RawProposal): TeachProposal {
  const service = raw.service ?? {}
  const article = raw.article ?? {}
  return {
    existing_service_id: raw.existing_service_id ?? '',
    existing_service_name: raw.existing_service_name ?? '',
    team_name: raw.team_name ?? '',
    service: {
      name: service.name ?? '',
      description: service.description ?? '',
      ai_instructions: service.ai_instructions ?? '',
      team_id: service.team_id ?? '',
      default_priority: service.default_priority ?? 'normal',
      execution_mode: service.execution_mode ?? 'assisted',
      required_info: service.required_info ?? [],
      tasks: service.tasks ?? [],
    },
    article: { title: article.title ?? '', summary: article.summary ?? '', body: article.body ?? '' },
  }
}

function replyOf(raw: RawReply): TeachReply {
  return {
    kind: raw.kind,
    message: raw.message,
    options: raw.options,
    proposal: raw.proposal ? proposalOf(raw.proposal) : null,
    knowledge: raw.knowledge,
  }
}

export const teachApi = {
  converse: async (ticketId: string, lines: ConversationLine[], gap: string | null) =>
    replyOf(await api.post<RawReply>(`/v1/tickets/${encodeURIComponent(ticketId)}/teach`, { lines, gap: gap ?? '' })),
  apply: (ticketId: string, proposal: TeachProposal) =>
    api.post<TeachResult>(`/v1/tickets/${encodeURIComponent(ticketId)}/teach/apply`, proposal),
}
