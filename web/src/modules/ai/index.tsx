import { Sparkles } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { AI_KEY, AI_PATH, USE_PERMISSION } from './api'
import { useRecordAiVisible } from './visibility'
import { ComposerTool } from './ComposerTool'
import { QueryTool } from './QueryTool'
import { AiSettingsPanel } from './SettingsPanel'
import { registerAgents } from './agents'
import { registerFields } from './fields'
import { registerKnowledge } from './knowledge'
import { MANAGE_PERMISSION as AGENTS_MANAGE } from './agents/api'
import { MANAGE_PERMISSION as FIELDS_MANAGE } from './fields/api'
import { AgentStep, ClassificationStep, KnowledgeToolStep, ModelsStep, ProviderStep } from './SetupSteps'
import './setup'

const RecordAiSection = lazyComponent(async () => (await import('./RecordAiSection')).RecordAiSection)

const SETTINGS_PATH = AI_PATH

import { AiCard } from './IntegrationCard'

const aiModule = defineModule({
  key: AI_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  namespaces: {
    ai_fields: { 'pt-BR': () => import('./fields/i18n/pt-BR.json'), en: () => import('./fields/i18n/en.json') },
    ai_knowledge: { 'pt-BR': () => import('./knowledge/i18n/pt-BR.json'), en: () => import('./knowledge/i18n/en.json') },
    ai_agents: { 'pt-BR': () => import('./agents/i18n/pt-BR.json'), en: () => import('./agents/i18n/en.json') },
  },
  settingsPanel: AiSettingsPanel,
  register(app) {
    app.keybinding({ id: 'ai.compose_run', label: 'keybindings.composeRun', scope: 'editor', keys: ['mod+enter'] })
    app.slot('integrations.cards', { key: 'assistant', order: 200, permission: [USE_PERMISSION], render: AiCard })
    app.settings('integrations', {
      group: 'connections',
      path: 'ai',
      label: 'nav',
      description: 'page.menuDescription',
      icon: Sparkles,
      permission: USE_PERMISSION,
      lazy: async () => ({ Component: (await import('./AiPage')).AiPage }),
    })
    app.recordSection(() => true, {
      key: `${AI_KEY}.assistant`,
      group: 'insights',
      label: 'tab.label',
      icon: Sparkles,
      useVisible: useRecordAiVisible,
      render: RecordAiSection,
    })
    app.slot('composer.tools', { key: 'compose', permission: [USE_PERMISSION], render: ComposerTool })
    app.slot('record.list.toolbar', { key: 'query', permission: [USE_PERMISSION], render: QueryTool })
    app.slot('ai.setup.steps', { key: 'provider', order: 10, render: ProviderStep })
    app.slot('ai.setup.steps', { key: 'models', order: 20, render: ModelsStep })
    app.slot('ai.setup.steps', { key: 'classification', order: 40, permission: [FIELDS_MANAGE], render: ClassificationStep })
    app.slot('ai.setup.steps', { key: 'agents', order: 60, permission: [AGENTS_MANAGE], render: AgentStep })
    app.slot('ai.setup.steps', { key: 'knowledge-tool', order: 90, permission: [AGENTS_MANAGE], render: KnowledgeToolStep })
    registerFields(app, SETTINGS_PATH)
    registerAgents(app, SETTINGS_PATH)
    registerKnowledge(app)
  },
})

export default aiModule
