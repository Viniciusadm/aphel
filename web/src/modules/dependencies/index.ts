import { defineModule } from '@/kernel/modules/define'
import i18n from '@/i18n'
import { useIsStaged } from '@/sdk'
import { DependenciesIcon, DependenciesSection } from './DependenciesSection'

const dependenciesModule = defineModule({
  key: 'dependencies',
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.ruleError('dependencies_open', () => i18n.t('errors.open', { ns: 'dependencies' }))
    app.recordSection(() => true, {
      key: 'dependencies.section',
      label: 'title',
      icon: DependenciesIcon,
      group: 'relationships',
      order: 40,
      useVisible: ({ recordType }) => useIsStaged(recordType),
      render: DependenciesSection,
    })
  },
})

export default dependenciesModule
