import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import texts from './texts.json'
import { PortalError, ensureStyles, format, label, pick, portalJson } from '../_shared/portal'
import { Empty, Icon, Loading, Notice } from '../_shared/ui'

interface Section {
  key: string
  label: Record<string, string>
  island: string
  icon?: string | null
}

interface Company {
  id: string
  name: string
  role: string
  sections: Section[]
}

interface Me {
  customer: { name: string; email: string }
  companies: Company[]
}

interface Props {
  locale?: string
  account?: string
}

const COMPANY_PARAM = 'empresa'
const SECTION_PARAM = 'secao'

function readParam(name: string): string | null {
  return new URLSearchParams(window.location.search).get(name)
}

function writeParams(company: string, section: string | null) {
  const url = new URL(window.location.href)
  url.search = ''
  url.searchParams.set(COMPANY_PARAM, company)
  if (section) url.searchParams.set(SECTION_PARAM, section)
  window.history.pushState(null, '', url)
}

function initials(name: string): string {
  const words = name
    .replace(/\b(ltda|me|epp|eireli|s\/?a|sa)\b\.?/gi, '')
    .split(/\s+/)
    .filter((word) => word.length > 2 || /^[A-Z0-9]/.test(word))
  return ((words[0]?.[0] ?? '') + (words[1]?.[0] ?? '')).toUpperCase() || name.slice(0, 2).toUpperCase()
}

function SectionMount({ company, section, locale }: { company: Company; section: Section; locale: string }) {
  useEffect(() => {
    document.dispatchEvent(new Event('aphel:islands'))
  }, [company.id, section.key])
  return (
    <div
      key={`${company.id}:${section.key}`}
      data-island={section.island}
      data-props={JSON.stringify({ company_id: company.id, role: company.role, locale, section: section.key })}
    />
  )
}

function Area({ locale, account }: { locale: string; account?: string }) {
  const t = pick({ 'pt-BR': texts['pt-BR'].area, en: texts.en.area }, locale)
  const [me, setMe] = useState<Me | null>(null)
  const [error, setError] = useState<PortalError | null>(null)
  const [companyId, setCompanyId] = useState<string | null>(readParam(COMPANY_PARAM))
  const [sectionKey, setSectionKey] = useState<string | null>(readParam(SECTION_PARAM))

  useEffect(() => {
    const restore = () => {
      setCompanyId(readParam(COMPANY_PARAM))
      setSectionKey(readParam(SECTION_PARAM))
    }
    window.addEventListener('popstate', restore)
    return () => window.removeEventListener('popstate', restore)
  }, [])

  useEffect(() => {
    portalJson<Me>('/me')
      .then(setMe)
      .catch((failure: PortalError) => setError(failure))
  }, [])

  if (error) {
    const noAccess = error.code === 'customer_portal_no_access'
    return (
      <Notice tone="warning">
        <p>{noAccess ? t.noAccess : t.failed}</p>
        {account && (
          <p>
            <a href={account}>{t.account}</a>
          </p>
        )}
      </Notice>
    )
  }
  if (!me) return <Loading />
  if (me.companies.length === 0) {
    return (
      <Empty icon="briefcase" title={t.noAccess}>
        {account && <a href={account}>{t.account}</a>}
      </Empty>
    )
  }
  const company = me.companies.find((item) => item.id === companyId) ?? me.companies[0]
  const section = company.sections.find((item) => item.key === sectionKey) ?? company.sections[0] ?? null
  const chooseCompany = (id: string) => {
    setCompanyId(id)
    setSectionKey(null)
    writeParams(id, null)
  }
  const chooseSection = (key: string) => {
    setSectionKey(key)
    writeParams(company.id, key)
  }
  return (
    <>
      <header className="ap-hero">
        <div className="ap-hero-main">
          <span className="ap-avatar" aria-hidden="true">
            {initials(company.name)}
          </span>
          <div className="ap-stack">
            <span className="ap-eyebrow">{t.title}</span>
            <h1>{company.name}</h1>
            <span className="ap-muted">{format(t.greeting, { name: me.customer.name || me.customer.email })}</span>
          </div>
        </div>
        {me.companies.length > 1 && (
          <label className="ap-field">
            <span>{t.company}</span>
            <select className="ap-select" value={company.id} onChange={(event) => chooseCompany(event.target.value)}>
              {me.companies.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.name}
                </option>
              ))}
            </select>
          </label>
        )}
      </header>
      {company.sections.length === 0 || !section ? (
        <Empty icon="folder" title={t.noSections} />
      ) : (
        <div className="ap-layout">
          <nav className="ap-nav" aria-label={t.sections}>
            {company.sections.map((item) => (
              <button
                key={item.key}
                type="button"
                className="ap-nav-item"
                aria-current={section.key === item.key ? 'page' : undefined}
                onClick={() => chooseSection(item.key)}
              >
                <Icon name={item.icon || 'folder'} />
                {label(item.label, locale, item.key)}
              </button>
            ))}
          </nav>
          <section className="ap-panel" aria-label={label(section.label, locale, section.key)}>
            <div className="ap-panel-head">
              <h2>{label(section.label, locale, section.key)}</h2>
            </div>
            <SectionMount key={`${company.id}:${section.key}`} company={company} section={section} locale={locale} />
          </section>
        </div>
      )}
    </>
  )
}

export default function mount(element: HTMLElement, props: Props) {
  ensureStyles()
  element.classList.add('ap-portal')
  const locale = props.locale || document.documentElement.lang || 'pt-BR'
  createRoot(element).render(<Area locale={locale} account={props.account} />)
}
