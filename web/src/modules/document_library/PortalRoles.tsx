import { useQuery } from '@tanstack/react-query'
import { api } from '@/api'
import { ToggleField } from '@/components/ui/toggle-field'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { DOCUMENT_LIBRARY_KEY } from './api'

interface Role {
  key: string
  label: Record<string, string>
}

export function PortalRoles({ value, onChange }: { value: string[]; onChange: (value: string[]) => void }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const roles = useQuery({ queryKey: ['document-library', 'portal-roles'], queryFn: () => api.get<Role[]>('/v1/customer-portal/roles'), retry: false })
  const options = (roles.data ?? []).filter((role) => role.key !== 'admin')
  if (options.length === 0) return null
  return (
    <fieldset className="grid gap-2">
      <legend className="text-sm font-medium">{t('editor.portalRoles')}</legend>
      <p className="text-sm text-muted-foreground">{t('editor.portalRolesHelp')}</p>
      {options.map((role) => (
        <ToggleField
          key={role.key}
          type="checkbox"
          label={role.label[document.documentElement.lang] ?? role.label['pt-BR'] ?? role.key}
          checked={value.includes(role.key)}
          onCheckedChange={(checked) => onChange(checked ? [...value, role.key] : value.filter((item) => item !== role.key))}
        />
      ))}
    </fieldset>
  )
}
