import { FileJson } from 'lucide-react'
import { useId, useState } from 'react'
import { FieldError as SharedFieldError } from '@/components/ui/field-error'
import { FileDrop } from '@/components/ui/file-drop'
import type { PackageJson } from '@/sdk'
import { readPackageFile, type PackageFileError } from '@/modules/config_packages/ui/lib/package-file'

interface PackageFileDropProps {
  disabled: boolean
  hint: string
  chooseLabel: string
  fileLabel: string
  errorText: (error: PackageFileError) => string
  onChoose: (pkg: PackageJson) => void
}

export function PackageFileDrop({ disabled, hint, chooseLabel, fileLabel, errorText, onChoose }: PackageFileDropProps) {
  const errorId = useId()
  const [error, setError] = useState<string | null>(null)
  const [fileName, setFileName] = useState<string | null>(null)

  const handleFile = async (file: File | undefined) => {
    if (!file) return
    setFileName(file.name)
    setError(null)
    const result = await readPackageFile(file)
    if (!result.ok) {
      setError(errorText(result.error))
      return
    }
    onChoose(result.package)
  }

  return (
    <div className="grid gap-3">
      <FileDrop
        accept=".json,application/json"
        disabled={disabled}
        icon={<FileJson className="size-8 text-muted-foreground" aria-hidden="true" />}
        chooseLabel={chooseLabel}
        hint={fileName ?? undefined}
        aria-label={fileLabel}
        aria-invalid={error !== null}
        aria-describedby={error ? errorId : undefined}
        onFiles={(files) => void handleFile(files[0])}
        onReject={(rejections) => setError(rejections[0]?.message ?? null)}
      >
        {hint}
      </FileDrop>
      <div aria-live="assertive">{error && <SharedFieldError id={errorId}>{error}</SharedFieldError>}</div>
    </div>
  )
}
