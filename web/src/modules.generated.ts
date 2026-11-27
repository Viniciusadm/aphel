import type { WebModule } from '@/kernel/modules/define'
import kernelModule from '@modules/kernel'
import objectsModule from '@modules/objects'
import notificationsModule from '@modules/notifications'
import configPackagesModule from '@modules/config_packages'
import searchModule from '@modules/search'
import savedViewsModule from '@modules/saved_views'
import recordLayoutsModule from '@modules/record_layouts'
import formulasModule from '@modules/formulas'
import validationRulesModule from '@modules/validation_rules'
import peopleModule from '@modules/people'
import organizationsModule from '@modules/organizations'
import leadsModule from '@modules/leads'
import scoringModule from '@modules/scoring'
import moneyModule from '@modules/money'
import workflowModule from '@modules/workflow'
import dealsModule from '@modules/deals'
import lineItemsModule from '@modules/line_items'
import dealsRevenueModule from '@modules/deals_revenue'
import renewalsModule from '@modules/renewals'
import goalsModule from '@modules/goals'
import forecastModule from '@modules/forecast'
import tasksModule from '@modules/tasks'
import notesModule from '@modules/notes'
import remindersModule from '@modules/reminders'
import timelineModule from '@modules/timeline'
import favoritesModule from '@modules/favorites'
import followersModule from '@modules/followers'
import dashboardModule from '@modules/dashboard'
import reportsModule from '@modules/reports'
import assignmentModule from '@modules/assignment'
import taggingModule from '@modules/tagging'
import segmentsModule from '@modules/segments'
import telephonyModule from '@modules/telephony'
import emailModule from '@modules/email'
import sequencesModule from '@modules/sequences'
import bookingModule from '@modules/booking'
import approvalsModule from '@modules/approvals'
import automationsModule from '@modules/automations'
import webhooksModule from '@modules/webhooks'
import integrationsModule from '@modules/integrations'
import connectorsModule from '@modules/connectors'
import documentLibraryModule from '@modules/document_library'
import customerPortalModule from '@modules/customer_portal'
import certificatesModule from '@modules/certificates'
import financeModule from '@modules/finance'
import wasmRuntimeModule from '@modules/wasm_runtime'
import importsModule from '@modules/imports'
import exportsModule from '@modules/exports'
import bulkActionsModule from '@modules/bulk_actions'
import duplicatesModule from '@modules/duplicates'
import trashModule from '@modules/trash'
import privacyModule from '@modules/privacy'
import orgExportModule from '@modules/org_export'
import catalogItemsModule from '@modules/catalog_items'
import pricingModule from '@modules/pricing'
import quotesModule from '@modules/quotes'
import proposalsModule from '@modules/proposals'
import formsModule from '@modules/forms'
import aiModule from '@modules/ai'
import ssoModule from '@modules/sso'
import googleModule from '@modules/google'
import microsoftModule from '@modules/microsoft'
import esignModule from '@modules/esign'
import enrichmentModule from '@modules/enrichment'
import messagingModule from '@modules/messaging'
import calendarModule from '@modules/calendar'
import businessCalendarModule from '@modules/business_calendar'
import serviceCatalogModule from '@modules/service_catalog'
import dependenciesModule from '@modules/dependencies'
import ticketsModule from '@modules/tickets'
import slaModule from '@modules/sla'
import knowledgeModule from '@modules/knowledge'
import aiFieldsModule from '@modules/ai_fields'
import aiAgentsModule from '@modules/ai_agents'
import botsModule from '@modules/bots'
import siteModule from '@modules/site'
import mediaModule from '@modules/media'

export const MODULES: WebModule[] = [
  kernelModule,
  objectsModule,
  notificationsModule,
  configPackagesModule,
  searchModule,
  savedViewsModule,
  recordLayoutsModule,
  formulasModule,
  validationRulesModule,
  peopleModule,
  organizationsModule,
  leadsModule,
  scoringModule,
  moneyModule,
  workflowModule,
  dealsModule,
  lineItemsModule,
  dealsRevenueModule,
  renewalsModule,
  goalsModule,
  forecastModule,
  tasksModule,
  notesModule,
  remindersModule,
  timelineModule,
  favoritesModule,
  followersModule,
  dashboardModule,
  reportsModule,
  assignmentModule,
  taggingModule,
  segmentsModule,
  telephonyModule,
  emailModule,
  sequencesModule,
  bookingModule,
  approvalsModule,
  automationsModule,
  webhooksModule,
  integrationsModule,
  connectorsModule,
  documentLibraryModule,
  customerPortalModule,
  certificatesModule,
  financeModule,
  wasmRuntimeModule,
  importsModule,
  exportsModule,
  bulkActionsModule,
  duplicatesModule,
  trashModule,
  privacyModule,
  orgExportModule,
  catalogItemsModule,
  pricingModule,
  quotesModule,
  proposalsModule,
  formsModule,
  aiModule,
  ssoModule,
  googleModule,
  microsoftModule,
  esignModule,
  enrichmentModule,
  messagingModule,
  calendarModule,
  businessCalendarModule,
  serviceCatalogModule,
  dependenciesModule,
  ticketsModule,
  slaModule,
  knowledgeModule,
  aiFieldsModule,
  aiAgentsModule,
  botsModule,
  siteModule,
  mediaModule,
]
