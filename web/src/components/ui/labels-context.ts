import { createContext, useContext, type ReactNode } from 'react'
import { defaultUiLabels } from './default-labels'

export interface UiLabels {
  sectionNavigation?: string
  close: string
  retry: string
  emptyTitle: string
  errorTitle: string
  errorDescription: string
  toastRegion: string
  toastViewport: string
  confirmCancel: string
  confirmConfirm: string
  confirmDelete: string
  confirmPending: string
  confirmTypeLabel: string
  confirmTypePrompt: (name: string) => ReactNode
  pageLoading: string
  paginationPreviousShort?: string
  paginationNextShort?: string
  displaySettings?: string
  paginationPrevious: string
  paginationNext: string
  paginationSummary: (from: string, to: string, total: string) => string
  paginationPage: (page: number, pages: number) => string
  paginationPerPage: string
  back: string
  showPassword?: string
  hidePassword?: string
  moreActions?: string
  filters?: string
  shortcuts?: string
  searchPlaceholder?: string
  searchOptions?: string
  loading?: string
  noResults?: string
  loadMore?: string
  showAll?: string
  showLess?: string
  showHistory?: string
  hideHistory?: string
  moveDialog?: string
  resizeList?: string
  infiniteSummary?: (shown: string, total: string) => string
  backTo?: (page: string) => string
  reorderHandle?: (label: string) => string
  reorderInstructions?: string
  reorderPicked?: (label: string) => string
  reorderOver?: (label: string, position: number, total: number) => string
  reorderDropped?: (label: string, position: number, total: number) => string
  reorderCancelled?: (label: string) => string
  boardInstructions?: string
  richToolbar?: string
  richAction?: (action: RichActionLabelKey) => string
  richLink?: string
  richUnlink?: string
  richLinkUrl?: string
  richApply?: string
  richCancel?: string
  boardPicked?: (item: string) => string
  boardOver?: (item: string, column: string) => string
  boardDropped?: (item: string, column: string) => string
  boardCancelled?: (item: string) => string
  fileDropPrompt?: string
  fileDropChoose?: string
  fileDropTooLarge?: (name: string, limit: string) => string
  fileDropWrongType?: (name: string) => string
}

export type RichActionLabelKey =
  | 'bold'
  | 'italic'
  | 'underline'
  | 'strike'
  | 'heading2'
  | 'heading3'
  | 'bulletList'
  | 'orderedList'
  | 'blockquote'
  | 'code'
  | 'undo'
  | 'redo'

export const UiLabelsContext = createContext<UiLabels | null>(null)

export function useUiLabels(): UiLabels {
  return useContext(UiLabelsContext) ?? defaultUiLabels()
}
