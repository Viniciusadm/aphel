import { useQuery } from '@tanstack/react-query'
import { api } from '@/api'
import { documentPublicationApi, type DocumentRecord } from '@/sdk'
import type { components } from '@/modules/knowledge/api-types'

type Schemas = components['schemas']
export type KnowledgeSearch = Schemas['SearchOutput']

export const KNOWLEDGE_KEY = 'knowledge'
export const ARTICLE = 'knowledge.article'
export const READ_PERMISSION = 'knowledge.article.read'
export const CREATE_PERMISSION = 'knowledge.article.create'
export const UPDATE_PERMISSION = 'knowledge.article.update'
export const PUBLISH_PERMISSION = 'knowledge.publish'
export const KNOWLEDGE_PATH = '/knowledge'
const RECORDS = `/v1/entities/${ARTICLE}/records`
export const MIN_SEARCH_CHARS = 2

export interface Article extends DocumentRecord {
  draft_summary?: string | null
  summary?: string | null
  draft_body?: string | null
  body?: string | null
  team_id?: string | null
}

export type ArticleChanges = Partial<Pick<Article, 'draft_title' | 'draft_summary' | 'draft_body' | 'team_id'>>

export const knowledgeKeys = {
  all: ['knowledge'] as const,
  list: (search: string) => [...knowledgeKeys.all, 'list', search] as const,
  search: (query: string) => [...knowledgeKeys.all, 'search', query] as const,
  article: (id: string) => [...knowledgeKeys.all, 'article', id] as const,
  status: (id: string) => [...knowledgeKeys.all, 'status', id] as const,
}

export const publication = documentPublicationApi(ARTICLE)

export const knowledgeApi = {
  list: async (search: string) => {
    const query: Record<string, string> = { per_page: '100', sort: '-updated_at' }
    if (search.trim()) query.search = search.trim()
    return (await api.get<{ data: Article[] }>(RECORDS, { query })).data
  },
  get: (id: string) => api.get<Article>(`${RECORDS}/${encodeURIComponent(id)}`),
  create: (title: string) => api.post<Article>(RECORDS, { draft_title: title }),
  update: (id: string, changes: ArticleChanges) => api.patch<Article>(`${RECORDS}/${encodeURIComponent(id)}`, changes),
  search: (query: string) => api.get<KnowledgeSearch>('/v1/knowledge/search', { query: { q: query, limit: '10' } }),
}

export function useArticle(id: string) {
  return useQuery({ queryKey: knowledgeKeys.article(id), queryFn: () => knowledgeApi.get(id) })
}

export function useArticleStatus(id: string) {
  return useQuery({ queryKey: knowledgeKeys.status(id), queryFn: () => publication.status(id) })
}
