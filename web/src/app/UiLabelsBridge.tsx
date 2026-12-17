import { useMemo, type ReactNode } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { UiLabelsProvider } from '@/components/ui/labels'
import type { UiLabels } from '@/components/ui/labels-context'

const TOAST_HOTKEY = 'F8'

export function UiLabelsBridge({ children }: { children: ReactNode }) {
  const { t: common } = useTranslation()
  const { t: detail } = useTranslation('records-detail')

  const labels = useMemo<UiLabels>(
    () => ({
      sectionNavigation: common('actions.selectView'),
      close: common('actions.close'),
      retry: common('actions.retry'),
      emptyTitle: common('states.emptyTitle'),
      errorTitle: common('states.errorTitle'),
      errorDescription: common('states.errorDescription'),
      toastRegion: common('toast.label'),
      toastViewport: common('toast.viewport', { hotkey: TOAST_HOTKEY }),
      confirmCancel: detail('confirm.cancel'),
      confirmConfirm: detail('confirm.confirm'),
      confirmDelete: detail('confirm.delete'),
      confirmPending: detail('confirm.pending'),
      confirmTypeLabel: detail('confirm.typeToConfirmLabel'),
      confirmTypePrompt: (name) => (
        <Trans
          t={detail}
          i18nKey="confirm.typeToConfirm"
          values={{ name }}
          components={{ strong: <strong className="font-semibold break-all" /> }}
        />
      ),
      pageLoading: detail('pageLoader'),
      paginationPreviousShort: common('pagination.previousShort'),
      paginationNextShort: common('pagination.nextShort'),
      displaySettings: common('actions.display'),
      paginationPrevious: common('pagination.previous'),
      paginationNext: common('pagination.next'),
      paginationSummary: (from, to, total) => common('pagination.summary', { from, to, total }),
      paginationPage: (page, pages) => common('pagination.page', { page, pages }),
      paginationPerPage: common('pagination.perPage'),
      back: common('actions.back'),
      showPassword: common('actions.showPassword'),
      hidePassword: common('actions.hidePassword'),
      moreActions: common('actions.moreActions'),
      filters: common('actions.filters'),
      shortcuts: common('actions.shortcuts'),
      searchPlaceholder: common('ui.searchPlaceholder'),
      searchOptions: common('ui.searchOptions'),
      loading: common('ui.loading'),
      noResults: common('ui.noResults'),
      loadMore: common('ui.loadMore'),
      showAll: common('ui.showAll'),
      showLess: common('ui.showLess'),
      showHistory: common('ui.showHistory'),
      hideHistory: common('ui.hideHistory'),
      moveDialog: common('ui.moveDialog'),
      resizeList: common('ui.resizeList'),
      infiniteSummary: (shown, total) => common('ui.infiniteSummary', { shown, total }),
      backTo: (page) => common('ui.backTo', { page }),
      reorderHandle: (label) => common('ui.reorder.handle', { label }),
      reorderInstructions: common('ui.reorder.instructions'),
      reorderPicked: (label) => common('ui.reorder.picked', { label }),
      reorderOver: (label, position, total) => common('ui.reorder.over', { label, position, total }),
      reorderDropped: (label, position, total) => common('ui.reorder.dropped', { label, position, total }),
      reorderCancelled: (label) => common('ui.reorder.cancelled', { label }),
      richToolbar: common('ui.rich.toolbar'),
      richAction: (action) => common(`ui.rich.${action}`),
      richLink: common('ui.rich.link'),
      richUnlink: common('ui.rich.unlink'),
      richLinkUrl: common('ui.rich.linkUrl'),
      richApply: common('ui.rich.apply'),
      richCancel: common('ui.rich.cancel'),
      boardInstructions: common('ui.board.instructions'),
      boardPicked: (item) => common('ui.board.picked', { item }),
      boardOver: (item, column) => common('ui.board.over', { item, column }),
      boardDropped: (item, column) => common('ui.board.dropped', { item, column }),
      boardCancelled: (item) => common('ui.board.cancelled', { item }),
      fileDropPrompt: common('ui.fileDrop.prompt'),
      fileDropChoose: common('ui.fileDrop.choose'),
      fileDropTooLarge: (name, limit) => common('ui.fileDrop.tooLarge', { name, limit }),
      fileDropWrongType: (name) => common('ui.fileDrop.wrongType', { name }),
    }),
    [common, detail],
  )

  return <UiLabelsProvider labels={labels}>{children}</UiLabelsProvider>
}
