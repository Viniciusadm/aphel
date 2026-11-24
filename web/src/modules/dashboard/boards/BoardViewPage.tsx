import { useNavigate, useParams } from 'react-router'
import { ErrorState } from '@/components/ui/error-state'
import { Skeleton } from '@/components/ui/skeleton'
import { useBoard } from './api'
import { BoardDisplay } from './BoardDisplay'
import { BOARDS_PATH } from './BoardsPage'

export function BoardViewPage() {
  const { boardId = '' } = useParams()
  const navigate = useNavigate()
  const board = useBoard(boardId, 5 * 60 * 1000)
  if (board.isPending) return <Skeleton className="m-6 h-96" />
  if (board.isError) return <ErrorState onRetry={() => void board.refetch()} />
  return <BoardDisplay board={board.data} onExit={() => void navigate(BOARDS_PATH)} />
}
