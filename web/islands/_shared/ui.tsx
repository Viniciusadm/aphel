import { type ComponentProps, type ReactNode, useEffect, useRef } from 'react'

const PATHS: Record<string, string> = {
  file: 'M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8zM14 3v5h5M9 13h6M9 17h4',
  folder: 'M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z',
  inbox: 'M22 12h-6l-2 3h-4l-2-3H2M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11',
  message: 'M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z',
  wallet: 'M19 7V5a2 2 0 0 0-2-2H5a2 2 0 0 0 0 4h14a2 2 0 0 1 2 2v3M3 5v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-3M21 12h-4a2 2 0 0 0 0 4h4z',
  receipt: 'M4 2v20l3-2 3 2 3-2 3 2 3-2 1 .67V2l-1 .67L16 2l-3 2-3-2-3 2zM8 8h8M8 12h8M8 16h5',
  users: 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75',
  calendar: 'M8 2v4M16 2v4M3 10h18M5 4h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2',
  chart: 'M3 3v18h18M7 15l4-4 3 3 5-6',
  briefcase: 'M16 20V4a2 2 0 0 0-2-2h-4a2 2 0 0 0-2 2v16M4 6h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2',
  shield: 'M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10M9 12l2 2 4-4',
  clipboard: 'M9 2h6a1 1 0 0 1 1 1v2a1 1 0 0 1-1 1H9a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2M9 12h6M9 16h6',
  home: 'm3 10 9-7 9 7v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2zM9 22V12h6v10',
  download: 'M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M7 10l5 5 5-5M12 15V3',
  plus: 'M12 5v14M5 12h14',
  check: 'M20 6 9 17l-5-5',
  alert: 'M12 9v4M12 17h.01M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0',
  clock: 'M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20M12 6v6l4 2',
  x: 'M18 6 6 18M6 6l12 12',
  copy: 'M20 9h-9a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h9a2 2 0 0 0 2-2v-9a2 2 0 0 0-2-2M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1',
  external: 'M15 3h6v6M10 14 21 3M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6',
  search: 'M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16M21 21l-4.35-4.35',
}

export function Icon({ name, label }: { name: string; label?: string }) {
  return (
    <svg className="ap-icon" viewBox="0 0 24 24" aria-hidden={label ? undefined : true} role={label ? 'img' : undefined} aria-label={label}>
      <path d={PATHS[name] ?? PATHS.folder} />
    </svg>
  )
}

export function Empty({ icon, title, children }: { icon: string; title: string; children?: ReactNode }) {
  return (
    <div className="ap-empty">
      <span className="ap-tile">
        <Icon name={icon} />
      </span>
      <strong>{title}</strong>
      {children}
    </div>
  )
}

export function Loading() {
  return (
    <div className="ap-skeleton" aria-busy="true">
      <span />
      <span />
      <span />
    </div>
  )
}

export function Notice({ tone, children }: { tone?: 'success' | 'warning' | 'danger'; children: ReactNode }) {
  const alarming = tone === 'warning' || tone === 'danger'
  return (
    <div className="ap-notice" data-tone={tone} role={alarming ? 'alert' : 'status'}>
      <Icon name={alarming ? 'alert' : 'check'} />
      <div>{children}</div>
    </div>
  )
}

export function Dialog({ title, onClose, children, actions }: { title: string; onClose: () => void; children: ReactNode; actions: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const close = useRef(onClose)
  useEffect(() => {
    close.current = onClose
  }, [onClose])
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null
    ref.current?.querySelector<HTMLElement>('input,select,textarea,button')?.focus()
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') close.current()
    }
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
      previous?.focus()
    }
  }, [])
  return (
    <div className="ap-overlay" onMouseDown={(event) => event.target === event.currentTarget && onClose()}>
      <div ref={ref} className="ap-dialog" role="dialog" aria-modal="true" aria-label={title}>
        <h2>{title}</h2>
        {children}
        <div className="ap-dialog-actions">{actions}</div>
      </div>
    </div>
  )
}

export interface ButtonProps extends ComponentProps<'button'> {
  variant?: 'default' | 'outline' | 'ghost'
  size?: 'default' | 'sm'
}

export function Button({ variant = 'default', size = 'default', type = 'button', className, ...props }: ButtonProps) {
  return (
    <button
      type={type}
      className={className ? `ap-button ${className}` : 'ap-button'}
      data-variant={variant === 'default' ? undefined : variant}
      data-size={size === 'default' ? undefined : size}
      {...props}
    />
  )
}

export interface FileButtonProps extends Omit<ButtonProps, 'onClick' | 'type'> {
  accept?: string
  multiple?: boolean
  onFiles: (files: File[]) => void
}

export function FileButton({ accept, multiple, onFiles, disabled, children, ...props }: FileButtonProps) {
  const input = useRef<HTMLInputElement>(null)
  return (
    <>
      <input
        ref={input}
        type="file"
        hidden
        accept={accept}
        multiple={multiple}
        disabled={disabled}
        onChange={(event) => {
          const files = Array.from(event.target.files ?? [])
          event.target.value = ''
          if (files.length > 0) onFiles(files)
        }}
      />
      <Button disabled={disabled} onClick={() => input.current?.click()} {...props}>
        {children}
      </Button>
    </>
  )
}

export function Field({ label, hint, error, children }: { label: ReactNode; hint?: ReactNode; error?: ReactNode; children: ReactNode }) {
  return (
    <label className="ap-field">
      <span>{label}</span>
      {children}
      {hint && <small className="ap-muted">{hint}</small>}
      {error && (
        <small className="ap-field-error" role="alert">
          {error}
        </small>
      )}
    </label>
  )
}

export function Input({ className, ...props }: ComponentProps<'input'>) {
  return <input className={className ? `ap-input ${className}` : 'ap-input'} {...props} />
}

export function Textarea({ className, ...props }: ComponentProps<'textarea'>) {
  return <textarea className={className ? `ap-textarea ${className}` : 'ap-textarea'} {...props} />
}

export interface SelectOption {
  value: string
  label: string
}

export interface SelectProps extends ComponentProps<'select'> {
  options?: SelectOption[]
  placeholder?: string
}

export function Select({ options, placeholder, className, children, ...props }: SelectProps) {
  return (
    <select className={className ? `ap-select ${className}` : 'ap-select'} {...props}>
      {placeholder !== undefined && <option value="">{placeholder}</option>}
      {options?.map((option) => (
        <option key={option.value} value={option.value}>
          {option.label}
        </option>
      ))}
      {children}
    </select>
  )
}

export function Checkbox({ label, className, ...props }: Omit<ComponentProps<'input'>, 'type'> & { label?: ReactNode }) {
  if (label === undefined) return <input type="checkbox" className={className ? `ap-check ${className}` : 'ap-check'} {...props} />
  return (
    <label className={className ? `ap-checkbox ${className}` : 'ap-checkbox'}>
      <input type="checkbox" className="ap-check" {...props} />
      <span>{label}</span>
    </label>
  )
}

export function Table({ label, children }: { label?: string; children: ReactNode }) {
  return (
    <div className="ap-table-wrap">
      <table className="ap-table" aria-label={label}>
        {children}
      </table>
    </div>
  )
}

export function Card({ className, ...props }: ComponentProps<'div'>) {
  return <div className={className ? `ap-card ${className}` : 'ap-card'} {...props} />
}

export function Badge({ tone, children }: { tone?: 'accent' | 'success' | 'warning' | 'danger'; children: ReactNode }) {
  return (
    <span className="ap-badge" data-tone={tone}>
      {children}
    </span>
  )
}

export interface TabsProps<T extends string> {
  value: T
  options: { value: T; label: ReactNode }[]
  onValueChange: (value: T) => void
  label?: string
}

export function Tabs<T extends string>({ value, options, onValueChange, label }: TabsProps<T>) {
  return (
    <div className="ap-tabs" role="tablist" aria-label={label}>
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          role="tab"
          className="ap-tab"
          aria-selected={value === option.value}
          onClick={() => onValueChange(option.value)}
        >
          {option.label}
        </button>
      ))}
    </div>
  )
}

export function NavItem({ current, className, type = 'button', ...props }: ComponentProps<'button'> & { current?: boolean }) {
  return (
    <button
      type={type}
      className={className ? `ap-nav-item ${className}` : 'ap-nav-item'}
      aria-current={current ? 'page' : undefined}
      {...props}
    />
  )
}

export function Chip({ pressed, count, className, type = 'button', children, ...props }: ComponentProps<'button'> & { pressed: boolean; count?: number }) {
  return (
    <button type={type} className={className ? `ap-chip ${className}` : 'ap-chip'} aria-pressed={pressed} {...props}>
      {children}
      {count !== undefined && <span className="ap-chip-count">{count}</span>}
    </button>
  )
}
