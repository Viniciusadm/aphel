import type { BadgeTone } from '@/components/ui/badge'
import type { EsignRequestStatus, EsignSignerStatus } from '@/sdk'

export const REQUEST_TONES: Record<EsignRequestStatus, BadgeTone> = {
  queued: 'neutral',
  sending: 'primary',
  cancel_pending: 'warning',
  cancelling: 'warning',
  failed: 'destructive',
  delivery_unknown: 'warning',
  sent: 'primary',
  completed: 'success',
  refused: 'destructive',
  cancelled: 'neutral',
  expired: 'warning',
}

export const SIGNER_TONES: Record<EsignSignerStatus, BadgeTone> = {
  pending: 'neutral',
  signed: 'success',
  refused: 'destructive',
}
