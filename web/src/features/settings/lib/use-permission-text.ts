import { useTranslation } from 'react-i18next'
import type { PermissionDefinition } from '../api'
import { moduleLabel, permissionLabel } from './permissions'
import { useLabelText } from './use-label-text'

type Translate = (key: string, options: Record<string, unknown>) => string

export function usePermissionText() {
  const { t } = useTranslation()
  const translate = t as unknown as Translate
  const labelText = useLabelText()
  return {
    area: (module: string) => labelText(moduleLabel(module)),
    permission: (definition: PermissionDefinition) => {
      if (definition.module) {
        const own = translate(`permissions.${definition.permission}`, { ns: definition.module, defaultValue: '' })
        if (own) return own
      }
      return labelText(permissionLabel(definition.permission, definition.record_scoped, definition.label))
    },
  }
}
