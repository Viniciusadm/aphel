import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'

type Scheme = 'basic' | 'bearer' | 'header'

const SCHEMES: Scheme[] = ['basic', 'bearer', 'header']

function compose(scheme: Scheme, first: string, second: string): string {
  if (scheme === 'basic') return first.trim() ? JSON.stringify({ scheme, username: first.trim(), password: second }) : ''
  if (scheme === 'bearer') return first.trim() ? JSON.stringify({ scheme, token: first.trim() }) : ''
  return first.trim() && second ? JSON.stringify({ scheme, name: first.trim(), value: second }) : ''
}

interface HttpCredentialInputProps {
  id: string
  disabled: boolean
  fixedScheme?: string | null
  labels?: string[]
  onChange: (value: string) => void
}

function isScheme(value: string | null | undefined): value is Scheme {
  return SCHEMES.includes(value as Scheme)
}

export function HttpCredentialInput({ id, disabled, fixedScheme, labels = [], onChange }: HttpCredentialInputProps) {
  const { t } = useTranslation('modules')
  const fixed = isScheme(fixedScheme) ? fixedScheme : null
  const [scheme, setScheme] = useState<Scheme>(fixed ?? 'basic')
  const [first, setFirst] = useState('')
  const [second, setSecond] = useState('')
  const update = (nextScheme: Scheme, nextFirst: string, nextSecond: string) => {
    setScheme(nextScheme)
    setFirst(nextFirst)
    setSecond(nextSecond)
    onChange(compose(nextScheme, nextFirst, nextSecond))
  }
  const firstSecret = scheme === 'bearer'
  return (
    <div className="grid gap-3 rounded-md border p-3">
      {!fixed && <Field id={`${id}-scheme`} label={t('plugins.credential.scheme')}>
        <NativeSelect
          id={`${id}-scheme`}
          value={scheme}
          disabled={disabled}
          onValueChange={(next) => update(next as Scheme, '', '')}
        >
          {SCHEMES.map((option) => (
            <option key={option} value={option}>
              {t(`plugins.credential.schemes.${option}`)}
            </option>
          ))}
        </NativeSelect>
      </Field>}
      <Field id={id} label={(fixed && labels[0]) || t(`plugins.credential.first.${scheme}`)}>
        <Input
          id={id}
          type={firstSecret ? 'password' : 'text'}
          autoComplete={firstSecret ? 'new-password' : 'off'}
          disabled={disabled}
          value={first}
          onChange={(event) => update(scheme, event.target.value, second)}
        />
      </Field>
      {scheme !== 'bearer' && (
        <Field id={`${id}-second`} label={(fixed && labels[1]) || t(`plugins.credential.second.${scheme}`)}>
          <Input
            id={`${id}-second`}
            type="password"
            autoComplete="new-password"
            disabled={disabled}
            value={second}
            onChange={(event) => update(scheme, first, event.target.value)}
          />
        </Field>
      )}
    </div>
  )
}
