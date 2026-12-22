import { lazy, Suspense, useEffect } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter, Navigate, Route, Routes, useLocation } from 'react-router'
import { Toaster } from 'sonner'
import { AppShell } from '@/components/app-shell'
import { ConfirmProvider } from '@/components/confirm'
import { loadFunctionCatalog } from '@/lib/template-functions'
import { I18nProvider } from '@/lib/i18n'
import { RefreshProvider } from '@/lib/refresh'
import { ThemeProvider } from '@/lib/theme-provider'
import { NotFoundPage } from '@/pages/not-found'

// 各业务页按路由懒加载：首屏只加载壳与当前页面，避免把工作台/编辑器整包塞进入口
const AssistantPage = lazy(() => import('@/pages/assistant').then(m => ({ default: m.AssistantPage })))
const HubPage = lazy(() => import('@/pages/hub').then(m => ({ default: m.HubPage })))
const ToolsPage = lazy(() => import('@/pages/tools').then(m => ({ default: m.ToolsPage })))
const KnowledgePage = lazy(() => import('@/pages/knowledge').then(m => ({ default: m.KnowledgePage })))
const PoliciesPage = lazy(() => import('@/pages/policies').then(m => ({ default: m.PoliciesPage })))
const AgentsPage = lazy(() => import('@/pages/agents').then(m => ({ default: m.AgentsPage })))
const OperationsPage = lazy(() => import('@/pages/operations').then(m => ({ default: m.OperationsPage })))
const ObservabilityPage = lazy(() => import('@/pages/observability').then(m => ({ default: m.ObservabilityPage })))
const QuickStartPage = lazy(() => import('@/pages/quick-start').then(m => ({ default: m.QuickStartPage })))
const DashboardPage = lazy(() => import('@/pages/dashboard').then(m => ({ default: m.DashboardPage })))
const CreateTaskPage = lazy(() => import('@/pages/task/create').then(m => ({ default: m.CreateTaskPage })))
const CaseLibraryPage = lazy(() => import('@/pages/cases').then(m => ({ default: m.CaseLibraryPage })))
const CaseDebugPage = lazy(() => import('@/pages/cases/case-debug').then(m => ({ default: m.CaseDebugPage })))
const DefinitionsPage = lazy(() => import('@/pages/definitions').then(m => ({ default: m.DefinitionsPage })))
const SecretsPage = lazy(() => import('@/pages/secrets').then(m => ({ default: m.SecretsPage })))
const EnvironmentsPage = lazy(() => import('@/pages/environments').then(m => ({ default: m.EnvironmentsPage })))
const HARImportPage = lazy(() => import('@/pages/task/har-import').then(m => ({ default: m.HARImportPage })))
const JMXImportPage = lazy(() => import('@/pages/task/jmx-import').then(m => ({ default: m.JMXImportPage })))
const SwaggerImportPage = lazy(() => import('@/pages/task/swagger-import').then(m => ({ default: m.SwaggerImportPage })))
const DataSourcePage = lazy(() => import('@/pages/datasource').then(m => ({ default: m.DataSourcePage })))
const NodeListPage = lazy(() => import('@/pages/node').then(m => ({ default: m.NodeListPage })))
const NodeDetailPage = lazy(() => import('@/pages/node/detail').then(m => ({ default: m.NodeDetailPage })))
const NotifyPage = lazy(() => import('@/pages/notify').then(m => ({ default: m.NotifyPage })))
const PlanDetailPage = lazy(() => import('@/pages/plans/detail').then(m => ({ default: m.PlanDetailPage })))
const PlansPage = lazy(() => import('@/pages/plans').then(m => ({ default: m.PlansPage })))
const RecordPage = lazy(() => import('@/pages/task/record').then(m => ({ default: m.RecordPage })))
const RunsPage = lazy(() => import('@/pages/run').then(m => ({ default: m.RunsPage })))
const TaskListPage = lazy(() => import('@/pages/task').then(m => ({ default: m.TaskListPage })))
const TaskDetailPage = lazy(() => import('@/pages/task/detail').then(m => ({ default: m.TaskDetailPage })))

/** 路由懒加载占位：保持页面骨架节奏，避免切页闪白 */
function RouteFallback() {
  return (
    <div className="flex min-h-[240px] flex-col gap-3">
      <div className="h-6 w-40 animate-pulse rounded-md bg-muted" />
      <div className="h-28 animate-pulse rounded-xl bg-muted" />
      <div className="h-52 animate-pulse rounded-xl bg-muted" />
    </div>
  )
}

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      refetchOnWindowFocus: false,
      staleTime: 1000,
    },
  },
})

// 生产环境由 Go 在 /distributed/ 下托管，路由前缀跟随 Vite base
const basename = import.meta.env.BASE_URL.replace(/\/$/, '')

// 旧的新建入口统一收口到 /plans/new，保留导入向导写入的 state 与查询参数
function LegacyCreateRedirect() {
  const location = useLocation()
  return <Navigate to={`/plans/new${location.search}`} state={location.state} replace />
}

export default function App() {
  // 函数手册全站共用一份：启动就拉，打开建任务页时补全已有数据
  useEffect(() => {
    void loadFunctionCatalog()
  }, [])

  return (
    <ThemeProvider>
      <I18nProvider>
      <QueryClientProvider client={queryClient}>
        <RefreshProvider>
          <ConfirmProvider>
            <BrowserRouter basename={basename}>
              <AppShell>
                <Suspense fallback={<RouteFallback />}>
                  <Routes>
                  <Route path="/" element={<Navigate to="/quick-start" replace />} />
                  <Route path="/quick-start" element={<QuickStartPage />} />
                  <Route path="/dashboard" element={<DashboardPage />} />
                  <Route path="/assistant" element={<AssistantPage />} />
                  <Route path="/hub" element={<HubPage />} />
                  <Route path="/tools" element={<ToolsPage />} />
                  <Route path="/knowledge" element={<KnowledgePage />} />
                  <Route path="/policies" element={<PoliciesPage />} />
                  <Route path="/agents" element={<AgentsPage />} />
                  <Route path="/operations" element={<OperationsPage />} />
                  <Route path="/observability" element={<ObservabilityPage />} />
                  <Route path="/nodes" element={<NodeListPage />} />
                  <Route path="/create" element={<LegacyCreateRedirect />} />
                  <Route path="/definitions" element={<DefinitionsPage />} />
                  <Route path="/cases" element={<CaseLibraryPage />} />
                  <Route path="/cases/:caseId/debug" element={<CaseDebugPage />} />
                  <Route path="/plans" element={<PlansPage />} />
                  <Route path="/plans/new" element={<CreateTaskPage />} />
                  <Route path="/plans/:planId" element={<PlanDetailPage />} />
                  <Route path="/har" element={<HARImportPage />} />
                  <Route path="/jmx" element={<JMXImportPage />} />
                  <Route path="/swagger" element={<SwaggerImportPage />} />
                  <Route path="/record" element={<RecordPage />} />
                  <Route path="/datasource" element={<DataSourcePage />} />
                  <Route path="/secrets" element={<SecretsPage />} />
                  <Route path="/environments" element={<EnvironmentsPage />} />
                  <Route path="/notify" element={<NotifyPage />} />
                  <Route path="/runs" element={<RunsPage />} />
                  <Route path="/tasks/:taskId" element={<TaskDetailPage />} />
                  <Route path="/slaves/:slaveId" element={<NodeDetailPage />} />
                  <Route path="*" element={<NotFoundPage />} />
                  </Routes>
                </Suspense>
              </AppShell>
            </BrowserRouter>
            <Toaster position="bottom-right" closeButton richColors />
          </ConfirmProvider>
        </RefreshProvider>
      </QueryClientProvider>
      </I18nProvider>
    </ThemeProvider>
  )
}
