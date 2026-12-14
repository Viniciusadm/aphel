import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ImageUp, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { PageLoader } from '@/components/ui/page-loader'
import { isHexColor } from '@/features/settings/organization/lib/contrast'
import { consoleApi, consoleKeys, type ConsoleBrand } from '../api'
import { applyConsoleBrand } from '../brand'
import { FormError } from '../components/FormError'
import { consoleErrorMessage, notifyConsoleSuccess } from '../errors'
import { FileButton } from '@/components/ui/file-drop'

const LOGO_TYPES = ['image/png', 'image/jpeg', 'image/webp', 'image/gif']
const MAX_LOGO_BYTES = 1024 * 1024

export function BrandPage() {
  const { t } = useTranslation('console')
  const query = useQuery({ queryKey: consoleKeys.brand, queryFn: consoleApi.brand })
  if (!query.data) return <PageLoader />
  return <BrandForm brand={query.data} key={query.dataUpdatedAt} title={t('brandSettings.title')} />
}

function BrandForm({ brand, title }: { brand: ConsoleBrand; title: string }) {
  const { t } = useTranslation('console')
  const queryClient = useQueryClient()
  const [name, setName] = useState(brand.custom_name ?? '')
  const [color, setColor] = useState(brand.primary_color ?? '')
  const [failure, setFailure] = useState<string | null>(null)

  useEffect(() => {
    applyConsoleBrand(brand)
  }, [brand])

  const saved = (next: ConsoleBrand) => {
    queryClient.setQueryData(consoleKeys.brand, next)
    notifyConsoleSuccess(t('brandSettings.saved'))
  }
  const onError = (error: unknown) => setFailure(consoleErrorMessage(error))

  const save = useMutation({
    mutationFn: () =>
      consoleApi.updateBrand(name.trim() === '' ? null : name.trim(), color.trim() === '' ? null : color.trim().toLowerCase()),
    onSuccess: saved,
    onError,
  })
  const upload = useMutation({ mutationFn: consoleApi.uploadBrandLogo, onSuccess: saved, onError })
  const remove = useMutation({ mutationFn: consoleApi.removeBrandLogo, onSuccess: saved, onError })

  const select = (file: File | undefined) => {
    if (!file) return
    setFailure(null)
    if (!LOGO_TYPES.includes(file.type)) return setFailure(t('brandSettings.invalidLogo'))
    if (file.size > MAX_LOGO_BYTES) return setFailure(t('brandSettings.logoTooLarge'))
    upload.mutate(file)
  }

  const colorInvalid = color.trim() !== '' && !isHexColor(color.trim())
  const busy = save.isPending || upload.isPending || remove.isPending

  return (
    <Page width="narrow">
      <PageHeader title={title} description={t('brandSettings.description')} />
      <Card>
        <CardContent className="pt-6">
          <form
            className="grid gap-4"
            noValidate
            onSubmit={(event) => {
              event.preventDefault()
              setFailure(null)
              if (!colorInvalid) save.mutate()
            }}
          >
            <FormError message={failure} />
            <Field label={t('brandSettings.name')} description={t('brandSettings.nameHint')}>
              {(control) => (
                <Input {...control} maxLength={40} placeholder="Aphel" value={name} onChange={(event) => setName(event.target.value)} />
              )}
            </Field>
            <Field
              label={t('brandSettings.color')}
              description={t('brandSettings.colorHint')}
              error={colorInvalid ? t('brandSettings.invalidColor') : undefined}
            >
              {(control) => (
                <Input {...control} className="w-32 font-mono" placeholder="#4f46e5" value={color} onChange={(event) => setColor(event.target.value)} />
              )}
            </Field>
            <div className="grid gap-2">
              <span className="text-sm font-medium" id="console-logo-label">
                {t('brandSettings.logo')}
              </span>
              <div className="flex flex-wrap items-center gap-3">
                <div className="flex size-16 items-center justify-center overflow-hidden rounded-md border bg-muted/40">
                  {brand.logo_url ? (
                    <img src={brand.logo_url} alt="" className="size-full object-contain" />
                  ) : (
                    <ImageUp className="size-6 text-muted-foreground" aria-hidden />
                  )}
                </div>
                <FileButton
                  variant="outline"
                  disabled={busy}
                  accept={LOGO_TYPES.join(',')}
                  onFiles={(files) => select(files[0])}
                  onReject={() => setFailure(t('brandSettings.invalidLogo'))}
                >
                  {brand.logo_url ? t('brandSettings.replaceLogo') : t('brandSettings.uploadLogo')}
                </FileButton>
                {brand.logo_url && (
                  <Button type="button" variant="ghost" disabled={busy} onClick={() => remove.mutate()}>
                    <Trash2 aria-hidden />
                    {t('brandSettings.removeLogo')}
                  </Button>
                )}
              </div>
              <p className="text-xs text-muted-foreground">{t('brandSettings.logoHint')}</p>
            </div>
            <div>
              <Button type="submit" disabled={busy || colorInvalid}>
                {t('brandSettings.save')}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>
    </Page>
  )
}
