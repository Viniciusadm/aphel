import { Navigate } from 'react-router'
import type { ModuleApp } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import { RECORD_ASSISTANT_OVERRIDE } from '@/sdk'
import { USE_PERMISSION } from './api'
import './slots'

const CopilotAssistant = lazyComponent(async () => (await import('./CopilotAssistant')).CopilotAssistant)
const CopilotReplyTool = lazyComponent(async () => (await import('./CopilotReplyTool')).CopilotReplyTool)
const AgentStatus = lazyComponent(async () => (await import('./AgentStatus')).AgentStatus)

export function registerAgents(app: ModuleApp, settingsPath: string) {
  app.override(RECORD_ASSISTANT_OVERRIDE, CopilotAssistant)
  app.slot('composer.tools', { key: 'copilot-reply', permission: [USE_PERMISSION], render: CopilotReplyTool })
  app.slot('record.detail.header', { key: 'agent-status', permission: [USE_PERMISSION], render: AgentStatus })
  app.routes([{ path: 'integrations/ai-agents', element: <Navigate to={`${settingsPath}?tab=agents`} replace /> }])
}
