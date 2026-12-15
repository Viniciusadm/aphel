import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Notice } from '@/components/ui/notice'
import type { PermissionDefinition } from '../api'
import { permissionModule } from '../lib/permissions'
import { usePermissionText } from '../lib/use-permission-text'
import { missingNeeds, type MatrixValue } from './matrix'

export function RoleNeedsNotice({
  catalog,
  value,
  onChange,
}: {
  catalog: PermissionDefinition[]
  value: MatrixValue
  onChange: (value: MatrixValue) => void
}) {
  const { t } = useTranslation('settings')
  const text = usePermissionText()
  const missing = missingNeeds(catalog, value)
  if (missing.length === 0) return null
  const describe = (definition: PermissionDefinition) =>
    `${text.area(permissionModule(definition), [definition])} · ${text.permission(definition)}`
  const include = () => {
    const next = { ...value }
    for (const { need } of missing) next[need.permission] = 'organization'
    onChange(next)
  }
  return (
    <Notice className="grid gap-2">
      <p className="font-medium">{t('roles.needs.title')}</p>
      <ul className="grid list-disc gap-1 pl-5">
        {missing.map(({ need, grantedBy }) => (
          <li key={need.permission}>
            {t('roles.needs.item', {
              need: describe(need),
              by: [...new Set(grantedBy.map((definition) => text.area(permissionModule(definition), [definition])))].join(', '),
            })}
          </li>
        ))}
      </ul>
      <Button type="button" size="sm" variant="outline" className="justify-self-start" onClick={include}>
        {t('roles.needs.include', { count: missing.length })}
      </Button>
    </Notice>
  )
}
