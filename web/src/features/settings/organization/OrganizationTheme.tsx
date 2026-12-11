import { useEffect } from 'react'
import { setBrand } from '@/app/branding/brand'
import { useSession } from '@/app/session/session-context'
import { applyOrganizationColor } from './lib/apply-color'

export function OrganizationTheme() {
  const { me } = useSession()
  const color = me.organization?.primary_color ?? null
  const brand = me.organization?.brand

  useEffect(() => {
    applyOrganizationColor(color)
    return () => applyOrganizationColor(null)
  }, [color])

  useEffect(() => {
    if (brand) setBrand(brand)
  }, [brand])

  return null
}
