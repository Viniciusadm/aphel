import { TokenPicker } from '@/components/ui/token-picker'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { PROPOSALS_KEY, type ProposalVariable } from '@/sdk'

const GROUP_ORDER = ['deal', 'contact', 'company', 'owner', 'items', 'blocks', 'proposal', 'user', 'organization']

interface VariablePickerProps {
  variables: ProposalVariable[]
  disabled?: boolean
  onPick: (variable: ProposalVariable) => void
}

export function VariablePicker({ variables, disabled, onPick }: VariablePickerProps) {
  const t = useModuleTranslation(PROPOSALS_KEY)
  const sorted = [...variables].sort((left, right) => rank(left.group) - rank(right.group) || left.group.localeCompare(right.group))

  return (
    <TokenPicker
      items={sorted.map((variable) => ({
        key: variable.key,
        label: variable.label,
        group: variable.group,
        detail: variable.block ? t('editor.block') : variable.key,
      }))}
      onPick={(key) => {
        const variable = variables.find((item) => item.key === key)
        if (variable) onPick(variable)
      }}
      label={t('editor.insertVariable')}
      searchPlaceholder={t('editor.searchVariable')}
      emptyMessage={t('editor.noVariables')}
      groupLabel={(group) => (GROUP_ORDER.includes(group) ? t(`groups.${group}`) : group)}
      disabled={disabled}
    />
  )
}

function rank(group: string): number {
  const index = GROUP_ORDER.indexOf(group)
  return index === -1 ? GROUP_ORDER.length : index
}
