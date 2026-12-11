import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Outlet } from 'react-router'
import { usePublicBrandSync } from '@/app/branding/api'
import { useBrand } from '@/app/branding/brand'
import { Brand } from '@/app/layout/Brand'
import { AuthSplitLayout } from '@/components/auth/AuthSplitLayout'
import { applyOrganizationColor } from '@/features/settings/organization/lib/apply-color'
import { PublicModulesSync } from '@/kernel/modules/ModulesSync'
import { Slot } from '@/kernel/modules/Slot'

export function AuthLayout() {
  const { t } = useTranslation('auth')
  usePublicBrandSync()
  const brand = useBrand()

  useEffect(() => {
    applyOrganizationColor(brand.primary_color)
    return () => applyOrganizationColor(null)
  }, [brand.primary_color])

  return (
    <AuthSplitLayout
      top={
        <>
          <PublicModulesSync />
          <Slot name="app.banner" props={{}} />
        </>
      }
      brand={<Brand tone="inverted" />}
      tagline={brand.login_tagline ?? t('layout.tagline')}
      subline={brand.login_subline ?? t('layout.subline')}
      image={brand.login_image_url}
    >
      <Outlet />
    </AuthSplitLayout>
  )
}
