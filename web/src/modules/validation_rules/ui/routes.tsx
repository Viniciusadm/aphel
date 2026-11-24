import { type RouteObject } from 'react-router'
import { DefaultRecordTypeRedirect } from '@/sdk'
export const VALIDATION_RULES_PATH = '/settings/validation-rules'
export const VALIDATION_RULES_TRAIT = 'validation_rules.subject'

export const validationRulesSettingsRoute: RouteObject = {
  path: 'validation-rules',
  children: [
    { index: true, element: <DefaultRecordTypeRedirect trait={VALIDATION_RULES_TRAIT} /> },
    {
      path: ':recordType',
      lazy: async () => ({ Component: (await import('@/modules/validation_rules/ui/ValidationRulesPage')).ValidationRulesPage }),
    },
    {
      path: ':recordType/:ruleId',
      lazy: async () => ({ Component: (await import('@/modules/validation_rules/ui/ValidationRulePage')).ValidationRulePage }),
    },
  ],
}
