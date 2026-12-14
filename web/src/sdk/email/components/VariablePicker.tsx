import { useTranslation } from 'react-i18next'
import { TokenPicker } from '@/components/ui/token-picker'
import { useTemplateVariables } from '../api'

interface VariablePickerProps {
  recordType?: string | null
  onInsert: (token: string) => void
  disabled?: boolean
}

export function VariablePicker({ recordType, onInsert, disabled }: VariablePickerProps) {
  const { t } = useTranslation('email')
  const variables = useTemplateVariables(recordType)

  return (
    <TokenPicker
      items={(variables.data ?? []).map((variable) => ({ key: variable.key, label: variable.label, detail: `{{${variable.key}}}` }))}
      onPick={(key) => onInsert(`{{${key}}}`)}
      label={t('templates.insertVariable')}
      searchPlaceholder={t('templates.searchVariables')}
      emptyMessage={t('templates.noVariables')}
      errorMessage={variables.isError ? t('templates.variablesError') : undefined}
      loading={variables.isPending}
      disabled={disabled}
      align="end"
    />
  )
}
