import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { Orbit } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { isApiError } from '@/api'
import { useSession } from '@/app/session/session-context'
import { SESSION_QUERY_KEY } from '@/app/session/session-query'
import { notifyError, notifySuccess, ShapeScope, ShapeSkeleton, UnsavedChangesGuard } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { ErrorState } from '@/components/ui/error-state'
import { Input } from '@/components/ui/input'
import { fieldViolations } from '@/features/auth/lib/api-errors'
import { MailNotConfiguredNotice } from '../email/MailNotConfiguredNotice'
import { SETTINGS_MANAGE } from '../lib/permissions'
import { DEFAULT_PRODUCT_NAME, setBrand } from '@/app/branding/brand'
import { brandKeys } from '@/app/branding/api'
import { Textarea } from '@/components/ui/textarea'
import { ToggleField } from '@/components/ui/toggle-field'
import {
  brandImageUrl,
  organizationKeys,
  updateOrganization,
  useOrganizationSettings,
  type OrganizationSettings,
} from './api'
import { BrandImageField } from './components/BrandImageField'
import { FormRow } from './components/FormRow'
import { NativeSelect } from './components/NativeSelect'
import { brandPalette, contrastRatio, formatRatio, isHexColor } from './lib/contrast'
import { LOCALES, currencyLabel, currencyOptions, timezoneOptions } from './lib/preferences'
import { PageHeader } from '@/components/ui/page-header'
import { SettingsCard, WIDE_FIELD } from '../components/SettingsCard'
import { Page } from '@/components/ui/page'

const DEFAULT_PICKER_COLOR = '#4f46e5'

const schema = z.object({
  name: z.string().trim().min(1, 'errors.nameRequired').max(140, 'errors.nameLength'),
  primaryColor: z
    .string()
    .trim()
    .refine((value) => value === '' || isHexColor(value), 'errors.color'),
  locale: z.string().min(1),
  timezone: z.string().min(1, 'errors.timezone'),
  currency: z.string().regex(/^[A-Z]{3}$/, 'errors.currency'),
  productName: z.string().trim().max(40, 'errors.productName'),
  shortName: z.string().trim().max(20, 'errors.shortName'),
  loginTagline: z.string().trim().max(160, 'errors.loginText'),
  loginSubline: z.string().trim().max(160, 'errors.loginText'),
  emailSignature: z.string().trim().max(120, 'errors.emailSignature'),
  hidePoweredBy: z.boolean(),
  hideDocs: z.boolean(),
})

type FormValues = z.infer<typeof schema>

const serverFields: Record<string, keyof FormValues> = {
  name: 'name',
  primary_color: 'primaryColor',
  locale: 'locale',
  timezone: 'timezone',
  currency: 'currency',
  'branding.product_name': 'productName',
  'branding.short_name': 'shortName',
  'branding.login_tagline': 'loginTagline',
  'branding.login_subline': 'loginSubline',
  'branding.email_signature': 'emailSignature',
}

const serverMessages: Record<keyof FormValues, string> = {
  name: 'errors.nameLength',
  primaryColor: 'errors.color',
  locale: 'errors.locale',
  timezone: 'errors.timezone',
  currency: 'errors.currency',
  productName: 'errors.productName',
  shortName: 'errors.shortName',
  loginTagline: 'errors.loginText',
  loginSubline: 'errors.loginText',
  emailSignature: 'errors.emailSignature',
  hidePoweredBy: 'errors.productName',
  hideDocs: 'errors.productName',
}

type ImageField = 'logo_file_id' | 'logo_dark_file_id' | 'icon_file_id' | 'login_image_file_id'

const IMAGE_FIELDS: ImageField[] = ['logo_file_id', 'logo_dark_file_id', 'icon_file_id', 'login_image_file_id']

type ImageValues = Record<ImageField, string | null>

function toImageValues(organization: OrganizationSettings): ImageValues {
  return {
    logo_file_id: organization.logo_file_id ?? null,
    logo_dark_file_id: organization.logo_dark_file_id ?? null,
    icon_file_id: organization.icon_file_id ?? null,
    login_image_file_id: organization.login_image_file_id ?? null,
  }
}

function optional(value: string): string | null {
  const trimmed = value.trim()
  return trimmed === '' ? null : trimmed
}

function toFormValues(organization: OrganizationSettings): FormValues {
  return {
    name: organization.name,
    primaryColor: organization.primary_color ?? '',
    locale: organization.locale,
    timezone: organization.timezone,
    currency: organization.currency,
    productName: organization.branding.product_name ?? '',
    shortName: organization.branding.short_name ?? '',
    loginTagline: organization.branding.login_tagline ?? '',
    loginSubline: organization.branding.login_subline ?? '',
    emailSignature: organization.branding.email_signature ?? '',
    hidePoweredBy: organization.branding.hide_powered_by ?? false,
    hideDocs: organization.branding.hide_docs ?? false,
  }
}

const ORGANIZATION_SHAPE = 'settings.organization'

export function OrganizationSettingsPage() {
  const { t } = useTranslation('organization-settings')
  const query = useOrganizationSettings()

  if (query.isSuccess) {
    return (
      <ShapeScope shape={ORGANIZATION_SHAPE}>
        <OrganizationForm organization={query.data} />
      </ShapeScope>
    )
  }

  return (
    <Page>
      <PageHeader title={t('title')} description={t('description')} />
      <MailNotConfiguredNotice />
      {query.isPending ? (
        <ShapeSkeleton shape={ORGANIZATION_SHAPE} />
      ) : (
        <ErrorState title={t('loadError')} onRetry={() => void query.refetch()} />
      )}
    </Page>
  )
}

function OrganizationForm({ organization }: { organization: OrganizationSettings }) {
  const { t, i18n } = useTranslation('organization-settings')
  const { t: tAuth } = useTranslation('auth')
  const { hasPermission } = useSession()
  const queryClient = useQueryClient()
  const canEdit = hasPermission(SETTINGS_MANAGE)
  const [images, setImages] = useState<ImageValues>(() => toImageValues(organization))
  const [savedImages, setSavedImages] = useState<ImageValues>(() => toImageValues(organization))
  const [imageErrors, setImageErrors] = useState<Partial<Record<ImageField, string>>>({})
  const [uploads, setUploads] = useState(0)

  const {
    register,
    handleSubmit,
    setError,
    setValue,
    reset,
    control,
    formState: { errors, isSubmitting, isDirty },
  } = useForm<FormValues>({ resolver: zodResolver(schema), defaultValues: toFormValues(organization) })

  const primaryColor = useWatch({ control, name: 'primaryColor' })
  const timezone = useWatch({ control, name: 'timezone' })
  const currency = useWatch({ control, name: 'currency' })
  const productName = useWatch({ control, name: 'productName' })
  const hidePoweredBy = useWatch({ control, name: 'hidePoweredBy' })
  const hideDocs = useWatch({ control, name: 'hideDocs' })
  const timezones = useMemo(() => timezoneOptions(timezone), [timezone])
  const currencies = useMemo(() => currencyOptions(currency), [currency])
  const imagesChanged = IMAGE_FIELDS.some((field) => images[field] !== savedImages[field])

  const previewColor = isHexColor(primaryColor) ? primaryColor.toLowerCase() : null
  const palette = previewColor ? brandPalette(previewColor) : null
  const previewName = productName.trim() || DEFAULT_PRODUCT_NAME

  const setImage = (field: ImageField) => (fileId: string | null) => {
    setImageErrors((current) => ({ ...current, [field]: undefined }))
    setImages((current) => ({ ...current, [field]: fileId }))
  }
  const trackUpload = (uploading: boolean) => setUploads((count) => count + (uploading ? 1 : -1))

  const onSubmit = handleSubmit(async (values) => {
    try {
      const saved = await updateOrganization({
        name: values.name.trim(),
        primary_color: values.primaryColor.trim() === '' ? null : values.primaryColor.trim().toLowerCase(),
        locale: values.locale,
        timezone: values.timezone,
        currency: values.currency,
        ...images,
        branding: {
          product_name: optional(values.productName),
          short_name: optional(values.shortName),
          login_tagline: optional(values.loginTagline),
          login_subline: optional(values.loginSubline),
          email_signature: optional(values.emailSignature),
          hide_powered_by: values.hidePoweredBy,
          hide_docs: values.hideDocs,
        },
      })
      queryClient.setQueryData(organizationKeys.settings, saved)
      setBrand(saved.brand)
      await queryClient.invalidateQueries({ queryKey: SESSION_QUERY_KEY })
      await queryClient.invalidateQueries({ queryKey: brandKeys.public })
      reset(toFormValues(saved))
      setImages(toImageValues(saved))
      setSavedImages(toImageValues(saved))
      notifySuccess(t('saved'))
    } catch (error) {
      const violations = isApiError(error) ? fieldViolations(error.details) : []
      let handled = false
      const nextImageErrors: Partial<Record<ImageField, string>> = {}
      for (const violation of violations) {
        if ((IMAGE_FIELDS as string[]).includes(violation.field)) {
          const field = violation.field as ImageField
          nextImageErrors[field] =
            field === 'icon_file_id' ? t('brand.iconSize', { size: 192 }) : t('logo.invalidType')
          handled = true
          continue
        }
        const field = serverFields[violation.field]
        if (field) {
          setError(field, { message: serverMessages[field] })
          handled = true
        }
      }
      setImageErrors(nextImageErrors)
      if (!handled) notifyError(error)
    }
  })

  const errorText = (message?: string) => (message ? t(message as 'errors.nameLength') : undefined)
  const busy = isSubmitting || uploads > 0
  const dirty = isDirty || imagesChanged
  const iconPreview = images.icon_file_id ? brandImageUrl('icon', images.icon_file_id) : null

  const resetBrand = () => {
    for (const field of ['productName', 'shortName', 'loginTagline', 'loginSubline', 'emailSignature'] as const) {
      setValue(field, '', { shouldDirty: true, shouldValidate: true })
    }
    setValue('hidePoweredBy', false, { shouldDirty: true })
    setValue('hideDocs', false, { shouldDirty: true })
    setImage('icon_file_id')(null)
    setImage('login_image_file_id')(null)
  }

  return (
    <Page>
      <PageHeader
        title={t('title')}
        description={t('description')}
        actions={
          canEdit && (
            <Button type="submit" form="organization-form" disabled={busy || !dirty}>
              {isSubmitting ? t('saving') : t('save')}
            </Button>
          )
        }
      />
      <MailNotConfiguredNotice />
      <form id="organization-form" className="grid gap-6" onSubmit={onSubmit} noValidate>
      <UnsavedChangesGuard when={canEdit && dirty} />
      {!canEdit && <p className="rounded-md border bg-muted/50 p-3 text-sm text-muted-foreground">{t('readOnly')}</p>}
      <SettingsCard title={t('sections.identity')} description={t('sectionHints.identity')} disabled={!canEdit || busy}>
        <div className={WIDE_FIELD}>
        <FormRow id="organization-name" label={t('fields.name')} error={errorText(errors.name?.message)}>
          {(describedBy) => (
            <Input placeholder={t('placeholders.name')}
              id="organization-name"
              autoComplete="organization"
              aria-invalid={errors.name ? true : undefined}
              aria-describedby={describedBy}
              {...register('name')}
            />
          )}
        </FormRow>
        </div>

        <BrandImageField
          kind="logo"
          label={t('fields.logo')}
          hint={t('logo.hint')}
          fileId={images.logo_file_id}
          onChange={setImage('logo_file_id')}
          onUploadingChange={trackUpload}
          serverError={imageErrors.logo_file_id}
        />
        <BrandImageField
          kind="logo-dark"
          label={t('fields.logoDark')}
          hint={t('brand.logoDarkHint')}
          fileId={images.logo_dark_file_id}
          onChange={setImage('logo_dark_file_id')}
          onUploadingChange={trackUpload}
          serverError={imageErrors.logo_dark_file_id}
          dark
        />

        <div className={WIDE_FIELD}>
        <FormRow
          id="organization-primary-color"
          label={t('fields.primaryColor')}
          error={errorText(errors.primaryColor?.message)}
          hint={t('color.hint')}
        >
          {(describedBy) => (
            <div className="flex flex-wrap items-center gap-2">
              <input
                type="color"
                aria-label={t('fields.primaryColorPicker')}
                className="h-9 w-12 cursor-pointer rounded-md border border-input bg-background p-1"
                value={previewColor ?? DEFAULT_PICKER_COLOR}
                onChange={(event) => setValue('primaryColor', event.target.value, { shouldDirty: true, shouldValidate: true })}
              />
              <Input
                id="organization-primary-color"
                className="w-32 font-mono"
                placeholder="#4f46e5"
                aria-invalid={errors.primaryColor ? true : undefined}
                aria-describedby={describedBy}
                {...register('primaryColor')}
              />
              {primaryColor && (
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => setValue('primaryColor', '', { shouldDirty: true, shouldValidate: true })}
                >
                  {t('color.default')}
                </Button>
              )}
            </div>
          )}
        </FormRow>
        </div>
        {previewColor && palette && (
          <div className={`grid gap-2 ${WIDE_FIELD}`} aria-live="polite">
            <span className="text-sm font-medium">{t('color.preview')}</span>
            <div className="flex flex-wrap items-center gap-3">
              <span
                className="inline-flex h-9 items-center rounded-md px-4 text-sm font-medium"
                style={{ backgroundColor: palette.solid, color: palette.solidForeground }}
              >
                {t('color.sampleButton')}
              </span>
              <span className="text-sm text-muted-foreground">
                {t('color.contrast', { ratio: formatRatio(contrastRatio(palette.solid, palette.solidForeground)) })}{' '}
                {palette.solid === previewColor ? t('color.contrastOk') : t('color.adjusted')}
              </span>
            </div>
          </div>
        )}
      </SettingsCard>

      <SettingsCard title={t('sections.brand')} description={t('sectionHints.brand')} disabled={!canEdit || busy}>
        <FormRow
          id="brand-product-name"
          label={t('fields.productName')}
          error={errorText(errors.productName?.message)}
          hint={t('brand.productNameHint')}
        >
          {(describedBy) => (
            <Input
              id="brand-product-name"
              placeholder={DEFAULT_PRODUCT_NAME}
              aria-invalid={errors.productName ? true : undefined}
              aria-describedby={describedBy}
              {...register('productName')}
            />
          )}
        </FormRow>
        <FormRow
          id="brand-short-name"
          label={t('fields.shortName')}
          error={errorText(errors.shortName?.message)}
          hint={t('brand.shortNameHint')}
        >
          {(describedBy) => (
            <Input
              id="brand-short-name"
              placeholder={previewName}
              aria-invalid={errors.shortName ? true : undefined}
              aria-describedby={describedBy}
              {...register('shortName')}
            />
          )}
        </FormRow>
        <BrandImageField
          kind="icon"
          label={t('fields.icon')}
          hint={t('brand.iconHint')}
          fileId={images.icon_file_id}
          onChange={setImage('icon_file_id')}
          onUploadingChange={trackUpload}
          serverError={imageErrors.icon_file_id}
        />
        <div className="grid content-start gap-2" aria-live="polite">
          <span className="text-sm font-medium">{t('brand.preview')}</span>
          <div className="flex max-w-xs items-center gap-2 rounded-t-md border border-b-0 bg-muted/40 px-3 py-2 text-xs">
            {iconPreview ? (
              <img src={iconPreview} alt="" className="size-4 rounded-sm object-contain" />
            ) : (
              <Orbit className="size-4 text-primary" aria-hidden />
            )}
            <span className="truncate">{previewName}</span>
          </div>
          <div className="flex max-w-xs items-center gap-2 rounded-b-md border bg-background p-3">
            <span className="flex size-8 items-center justify-center overflow-hidden rounded-md bg-primary-solid text-primary-foreground">
              {iconPreview ? (
                <img src={iconPreview} alt="" className="size-full object-cover" />
              ) : (
                <Orbit className="size-5" aria-hidden />
              )}
            </span>
            <span className="truncate text-sm font-semibold">{previewName}</span>
          </div>
        </div>
      </SettingsCard>

      <SettingsCard title={t('sections.signIn')} description={t('sectionHints.signIn')} disabled={!canEdit || busy}>
        <BrandImageField
          kind="login-image"
          label={t('fields.loginImage')}
          hint={t('brand.loginImageHint')}
          fileId={images.login_image_file_id}
          onChange={setImage('login_image_file_id')}
          onUploadingChange={trackUpload}
          serverError={imageErrors.login_image_file_id}
          className={WIDE_FIELD}
          previewClassName="h-16 w-28"
        />
        <FormRow
          id="brand-login-tagline"
          label={t('fields.loginTagline')}
          error={errorText(errors.loginTagline?.message)}
          hint={t('brand.defaultHint')}
        >
          {(describedBy) => (
            <Input
              id="brand-login-tagline"
              placeholder={tAuth('layout.tagline')}
              aria-invalid={errors.loginTagline ? true : undefined}
              aria-describedby={describedBy}
              {...register('loginTagline')}
            />
          )}
        </FormRow>
        <FormRow
          id="brand-login-subline"
          label={t('fields.loginSubline')}
          error={errorText(errors.loginSubline?.message)}
          hint={t('brand.defaultHint')}
        >
          {(describedBy) => (
            <Textarea
              id="brand-login-subline"
              rows={2}
              placeholder={tAuth('layout.subline')}
              aria-invalid={errors.loginSubline ? true : undefined}
              aria-describedby={describedBy}
              {...register('loginSubline')}
            />
          )}
        </FormRow>
      </SettingsCard>

      <SettingsCard title={t('sections.communication')} description={t('sectionHints.communication')} disabled={!canEdit || busy}>
        <div className={WIDE_FIELD}>
        <FormRow
          id="brand-email-signature"
          label={t('fields.emailSignature')}
          error={errorText(errors.emailSignature?.message)}
          hint={t('brand.emailSignatureHint')}
        >
          {(describedBy) => (
            <Input
              id="brand-email-signature"
              placeholder={t('brand.emailSignaturePlaceholder', { name: previewName })}
              aria-invalid={errors.emailSignature ? true : undefined}
              aria-describedby={describedBy}
              {...register('emailSignature')}
            />
          )}
        </FormRow>
        </div>
        <ToggleField
          className={WIDE_FIELD}
          type="switch"
          label={t('fields.showPoweredBy', { name: previewName })}
          description={t('brand.showPoweredByHint')}
          checked={!hidePoweredBy}
          onCheckedChange={(checked) => setValue('hidePoweredBy', !checked, { shouldDirty: true })}
          disabled={!canEdit || busy}
        />
        <ToggleField
          className={WIDE_FIELD}
          type="switch"
          label={t('fields.showDocs')}
          description={t('brand.showDocsHint')}
          checked={!hideDocs}
          onCheckedChange={(checked) => setValue('hideDocs', !checked, { shouldDirty: true })}
          disabled={!canEdit || busy}
        />
        {canEdit && (
          <div className={WIDE_FIELD}>
            <Button type="button" variant="outline" onClick={resetBrand}>
              {t('brand.reset')}
            </Button>
          </div>
        )}
      </SettingsCard>

      <SettingsCard title={t('sections.regional')} disabled={!canEdit || busy}>
        <FormRow id="organization-locale" label={t('fields.locale')} error={errorText(errors.locale?.message)}>
          {(describedBy) => (
            <NativeSelect id="organization-locale" aria-describedby={describedBy} {...register('locale')}>
              {LOCALES.map((locale) => (
                <option key={locale} value={locale}>
                  {t(`locales.${locale}`)}
                </option>
              ))}
            </NativeSelect>
          )}
        </FormRow>
        <FormRow
          id="organization-timezone"
          label={t('fields.timezone')}
          error={errorText(errors.timezone?.message)}
          hint={t('hints.timezone')}
        >
          {(describedBy) => (
            <NativeSelect id="organization-timezone" aria-describedby={describedBy} {...register('timezone')}>
              {timezones.map((zone) => (
                <option key={zone} value={zone}>
                  {zone.replaceAll('_', ' ')}
                </option>
              ))}
            </NativeSelect>
          )}
        </FormRow>
        <FormRow
          id="organization-currency"
          label={t('fields.currency')}
          error={errorText(errors.currency?.message)}
          hint={t('hints.currency')}
        >
          {(describedBy) => (
            <NativeSelect id="organization-currency" aria-describedby={describedBy} {...register('currency')}>
              {currencies.map((code) => (
                <option key={code} value={code}>
                  {currencyLabel(code, i18n.language)}
                </option>
              ))}
            </NativeSelect>
          )}
        </FormRow>
      </SettingsCard>
      </form>
    </Page>
  )
}
