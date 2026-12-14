import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Field } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import { OptionCard } from '@/components/ui/option-card'
import { ToggleField } from '@/components/ui/toggle-field'
import { useCustomObjectsAdmin } from '@/modules/objects/ui/api'
import type { PermissionDefinition, PermissionLevel, RecordScope } from '../api'
import { usePermissionText } from '../lib/use-permission-text'
import { MATRIX_SCOPES, type MatrixValue } from './matrix'
import {
  administrativeDefinitions,
  applyAreaLevel,
  applyScope,
  areaLevel,
  dominantScope,
  accessAreas,
  scopeExceptions,
} from './simple'

interface RoleAccessEditorProps {
  catalog: PermissionDefinition[]
  value: MatrixValue
  onChange: (value: MatrixValue) => void
}

export function RoleAccessEditor({ catalog, value, onChange }: RoleAccessEditorProps) {
  const { t } = useTranslation('settings')
  const text = usePermissionText()
  const objects = useCustomObjectsAdmin()
  const internal = new Set((objects.data ?? []).filter((object) => object.is_internal).map((object) => object.record_type))
  const areas = accessAreas(catalog)
    .filter((area) => !internal.has(area.module))
    .map((area) => ({ ...area, name: text.area(area.module, area.definitions) }))
    .sort((left, right) => left.name.localeCompare(right.name))
  const administrative = administrativeDefinitions(catalog)
  const [scope, setScope] = useState<RecordScope>(() => dominantScope(value, catalog))
  const exceptions = scopeExceptions(value, catalog, scope)

  const chooseScope = (next: RecordScope) => {
    setScope(next)
    onChange(applyScope(value, catalog, scope, next))
  }

  return (
    <div className="grid gap-6">
      <fieldset className="grid gap-2">
        <legend className="mb-1 text-sm font-medium">{t('roles.simple.scopeQuestion')}</legend>
        <div className="grid gap-2 sm:grid-cols-3">
          {MATRIX_SCOPES.map((option) => (
            <OptionCard
              key={option}
              type="radio"
              name="role-scope"
              value={option}
              checked={scope === option}
              onChange={(checked) => checked && chooseScope(option)}
              title={t(`roles.simple.scopes.${option}.title`)}
              description={t(`roles.simple.scopes.${option}.description`)}
            />
          ))}
        </div>
        {exceptions > 0 && (
          <p className="text-sm text-muted-foreground">{t('roles.simple.scopeExceptions', { count: exceptions })}</p>
        )}
      </fieldset>

      <fieldset className="grid gap-2">
        <legend className="mb-1 text-sm font-medium">{t('roles.simple.areasTitle')}</legend>
        <ul className="divide-y rounded-lg border">
          {areas.map((area) => {
            const name = area.name
            const current = areaLevel(area, value)
            const id = `role-area-${area.module}`
            return (
              <li key={area.module} className="px-3 py-2">
                <Field id={id} label={name} inline className="flex-nowrap justify-between gap-3 [&_label]:font-normal">
                  {(control) => (
                <NativeSelect
                  {...control}
                  className="w-48"
                  value={current}
                  onValueChange={(next) => onChange(applyAreaLevel(area, value, next as 'none' | PermissionLevel, scope))}
                >
                  <option value="none">{t('roles.simple.levels.none')}</option>
                  {area.levels.map((level) => (
                    <option key={level} value={level}>
                      {t(`roles.simple.levels.${level}`)}
                    </option>
                  ))}
                  {current === 'custom' && (
                    <option value="custom" disabled>
                      {t('roles.simple.levels.custom')}
                    </option>
                  )}
                </NativeSelect>
                  )}
                </Field>
              </li>
            )
          })}
        </ul>
        <p className="text-sm text-muted-foreground">{t('roles.simple.levelsHint')}</p>
      </fieldset>

      {administrative.length > 0 && (
        <fieldset className="grid gap-3">
          <legend className="mb-1 text-sm font-medium">{t('roles.simple.administrationTitle')}</legend>
          {administrative.map((definition) => (
            <ToggleField
              key={definition.permission}
              label={text.permission(definition)}
              description={definition.description?.trim() || undefined}
              checked={Boolean(value[definition.permission])}
              onCheckedChange={(checked) =>
                onChange({ ...value, [definition.permission]: checked ? 'organization' : null })
              }
            />
          ))}
        </fieldset>
      )}
    </div>
  )
}
