import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/api/schema'
import type { WidgetSettings } from '@/sdk'

type Schemas = components['schemas']

export type BoardWidget = Omit<Schemas['DashboardLayoutWidget'], 'settings'> & { settings?: WidgetSettings }
export type BoardPage = Omit<Schemas['DashboardBoardPage'], 'widgets'> & { widgets: BoardWidget[] }
export type Board = Omit<Schemas['DashboardBoardResponse'], 'pages'> & { pages: BoardPage[] }
export type BoardRequest = Omit<Schemas['DashboardBoardRequest'], 'pages'> & { pages: BoardPage[] }
export type BoardWidgetData = Schemas['WidgetDataResponse']

export const MANAGE_BOARDS_PERMISSION = 'dashboard.manage_boards'

export const boardsKeys = {
  all: ['dashboard', 'boards'] as const,
  list: () => [...boardsKeys.all, 'list'] as const,
  detail: (id: string) => [...boardsKeys.all, 'detail', id] as const,
  data: (id: string) => [...boardsKeys.all, 'data', id] as const,
  widget: (id: string, widgetId: string) => [...boardsKeys.data(id), widgetId] as const,
}

function boardPath(id: string, action?: string) {
  const base = `/v1/dashboard/boards/${encodeURIComponent(id)}`
  return action ? `${base}/${action}` : base
}

export const boardsApi = {
  list: () => api.get<Board[]>('/v1/dashboard/boards'),
  get: (id: string) => api.get<Board>(boardPath(id)),
  create: (body: BoardRequest) => api.post<Board>('/v1/dashboard/boards', body),
  update: (id: string, body: BoardRequest) => api.put<Board>(boardPath(id), body),
  remove: (id: string) => api.delete<void>(boardPath(id)),
  widgetData: (id: string, widgetId: string) =>
    api.get<BoardWidgetData>(boardPath(id, `widgets/${encodeURIComponent(widgetId)}/data`)),
}

export function useBoards({ enabled = true, refreshMs }: { enabled?: boolean; refreshMs?: number } = {}) {
  return useQuery({ queryKey: boardsKeys.list(), queryFn: boardsApi.list, enabled, retry: false, refetchInterval: refreshMs })
}

export function useBoard(id: string, refreshMs?: number) {
  const queryClient = useQueryClient()
  return useQuery({
    queryKey: boardsKeys.detail(id),
    queryFn: () => boardsApi.get(id),
    placeholderData: () => queryClient.getQueryData<Board[]>(boardsKeys.list())?.find((board) => board.id === id),
    refetchInterval: refreshMs,
    retry: false,
  })
}

export function useBoardWidgetData(boardId: string, widgetId: string, refreshMs: number) {
  return useQuery({
    queryKey: boardsKeys.widget(boardId, widgetId),
    queryFn: () => boardsApi.widgetData(boardId, widgetId),
    refetchInterval: refreshMs,
    refetchIntervalInBackground: true,
  })
}

export function useInvalidateBoards() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: boardsKeys.all })
}

export function newId(prefix: string) {
  return `${prefix}-${Math.random().toString(36).slice(2, 10)}`
}
