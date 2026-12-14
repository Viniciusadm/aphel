import {
  ConfirmDialog as UiConfirmDialog,
  type ConfirmDialogProps as UiConfirmDialogProps,
  type ConfirmDialogVariant,
} from '@/components/ui/confirm-dialog'
import { notifyError } from './notify'

export type { ConfirmDialogVariant }

export interface ConfirmDialogProps extends UiConfirmDialogProps {
  notifyOnError?: boolean
}

export function ConfirmDialog({ notifyOnError = true, onError, ...props }: ConfirmDialogProps) {
  return <UiConfirmDialog {...props} onError={onError ?? (notifyOnError ? (error) => void notifyError(error) : undefined)} />
}
