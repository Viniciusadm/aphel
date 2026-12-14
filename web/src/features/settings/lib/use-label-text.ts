import { useTranslation } from 'react-i18next'
import { useModules } from '@/kernel/modules/api'
import { useCustomObjectsAdmin } from '@/modules/objects/ui/api'
import { useModuleName } from '../modules/text'
import type { PermissionLabel } from './permissions'
import { pluginDisplayName } from '@/kernel/modules/wasm_runtime'

export function useLabelText() {
  const { t } = useTranslation('settings')
  const objects = useCustomObjectsAdmin()
  const modules = useModules()
  const moduleName = useModuleName()
  const fallbackLabel = (fallback: string) => {
    const object = objects.data?.find((candidate) => candidate.record_type === fallback)
    if (object) return object.label_plural
    const module = modules.data?.find((candidate) => candidate.key === fallback)
    if (module) return moduleName(module)
    const plugin = pluginDisplayName(fallback)
    return plugin !== fallback ? plugin : fallback.replaceAll('_', ' ')
  }
  return (label: PermissionLabel) => (label.key ? t(label.key) : fallbackLabel(label.fallback))
}
