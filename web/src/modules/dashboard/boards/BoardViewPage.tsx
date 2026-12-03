import { useNavigate, useParams } from 'react-router'
import { ErrorState } from '@/components/ui/error-state'
import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { useBoard } from './api'
import { BoardDisplay } from './BoardDisplay'
import { BOARDS_PATH } from './BoardsPage'

export function BoardViewPage() {
  const { boardId = '' } = useParams()
  const navigate = useNavigate()
  const board = useBoard(boardId, 5 * 60 * 1000)
  if (board.isPending) {
    return (
      <div data-theme="dark" className="flex h-dvh flex-col gap-5 overflow-hidden bg-background p-5 text-foreground" aria-busy="true">
        <div className="flex items-center gap-6">
          <SkeletonLine line="h-9" className="h-7 w-72" />
          <div className="flex-1" />
          <div className="grid justify-items-end gap-1">
            <SkeletonLine line="h-9" className="h-8 w-24" />
            <SkeletonLine line="h-5" className="h-3.5 w-40" />
          </div>
        </div>
        <div className="grid min-h-0 flex-1 grid-cols-1 gap-5 md:grid-cols-2 xl:grid-cols-4">
          {Array.from({ length: 4 }, (_, index) => (
            <Skeleton key={index} className="rounded-2xl" />
          ))}
        </div>
      </div>
    )
  }
  if (board.isError) return <ErrorState onRetry={() => void board.refetch()} />
  return <BoardDisplay board={board.data} onExit={() => void navigate(BOARDS_PATH)} />
}
