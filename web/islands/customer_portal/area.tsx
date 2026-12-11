import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import texts from './texts.json'
import { PortalError, ensureStyles, format, label, pick, portalJson } from '../_shared/portal'

interface Section {
  key: string
  label: Record<string, string>
  island: string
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
      <div className="ap-notice ap-error" role="alert">
        <p>{noAccess ? t.noAccess : t.failed}</p>
        {account && (
          <p>
            <a href={account}>{t.account}</a>
          </p>
        )}
      </div>
    )
  }
  if (!me) return <p className="ap-muted">{t.loading}</p>
  if (me.companies.length === 0) {
    return (
      <div className="ap-notice">
        <p>{t.noAccess}</p>
      </div>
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
    <div className="ap-group">
      <div className="ap-row">
        <div>
          <h1>{t.title}</h1>
          <p className="ap-muted">{format(t.greeting, { name: me.customer.name || me.customer.email })}</p>
        </div>
        {me.companies.length > 1 ? (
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
        ) : (
          <p>
            <strong>{company.name}</strong>
          </p>
        )}
      </div>
      {company.sections.length === 0 ? (
        <div className="ap-notice">
          <p>{t.noSections}</p>
        </div>
      ) : (
        <>
          <div className="ap-tabs" role="tablist" aria-label={t.sections}>
            {company.sections.map((item) => (
              <button
                key={item.key}
                type="button"
                role="tab"
                className="ap-tab"
                aria-selected={section?.key === item.key}
                onClick={() => chooseSection(item.key)}
              >
                {label(item.label, locale, item.key)}
              </button>
            ))}
          </div>
          {section && (
            <div role="tabpanel">
              <SectionMount key={`${company.id}:${section.key}`} company={company} section={section} locale={locale} />
            </div>
          )}
        </>
      )}
    </div>
  )
}

export default function mount(element: HTMLElement, props: Props) {
  ensureStyles()
  element.classList.add('ap-portal')
  const locale = props.locale || document.documentElement.lang || 'pt-BR'
  createRoot(element).render(<Area locale={locale} account={props.account} />)
}
