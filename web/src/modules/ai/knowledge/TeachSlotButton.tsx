import type { TeachSlotProps } from './slots'
import { TeachAiButton } from './TeachDialog'

export function TeachSlotButton({ recordType, recordId, about, text, label }: TeachSlotProps) {
  return <TeachAiButton variant="ghost" source={{ recordType, recordId, about }} text={text} label={label} />
}
