import { useState, type ReactNode } from 'react'
import { useQuery, useQueryClient, useIsFetching } from '@tanstack/react-query'
import {
  IconActivity,
  IconBell,
  IconBook,
  IconChartHistogram,
  IconCirclePlus,
  IconCommand,
  IconDatabase,
  IconFileCode,
  IconFolders,
  IconGauge,
  IconGlobe,
  IconHistory,
  IconKey,
  IconLayoutDashboard,
  IconListCheck,
  IconListDetails,
  IconMenu2,
  IconPalette,
  IconPlugConnected,
  IconRefresh,
  IconRobot,
  IconRocket,
  IconServer2,
  IconShieldCheck,
  IconSparkles,
  IconX,
} from '@tabler/icons-react'
import { NavLink, useLocation } from 'react-router'
import clsx from 'clsx'
import { toast } from 'sonner'
import { AppearancePanel } from '@/components/appearance-panel'
import { CommandPalette } from '@/components/command-palette'
import { GlobalPet } from '@/components/global-pet'
import { LanguageSwitcher } from '@/components/language-switcher'
import { TokenGate } from '@/components/token-gate'
import { api, TASK_STATE } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import { useRefresh } from '@/lib/refresh'
import { useConsoleStream, type TaskStreamEvent } from '@/lib/stream'
import { useTheme } from '@/lib/theme-provider'

/** 任务结束时给一条全站通知：三种终态各用不同的语气 */
function notifyTaskEvent(
  event: TaskStreamEvent,
  t: (key: string, vars?: Record<string, string | number>) => string,
) {
  const target = event.target ? ` · ${event.target}` : ''
  switch (event.state) {
    case TASK_STATE.COMPLETED:
      toast.success(t('notify.completed.title', { id: event.task_id ?? '' }), {
        description: t('notify.completed.desc', { target }),
      })
      break
    case TASK_STATE.FAILED:
      toast.error(t('notify.failed.title', { id: event.task_id ?? '' }), {
        description: t('notify.failed.desc', { target }),
      })
      break
    case TASK_STATE.STOPPED:
      toast.warning(t('notify.stopped.title', { id: event.task_id ?? '' }), {
        description: t('notify.stopped.desc', { target }),
      })
      break
    default:
      break
  }
}

/** 导航项：站内路由用 to，外链用 href（实时总览在新标签打开） */
interface NavItem {
  label: string
  icon: typeof IconListDetails
  to?: string
  href?: string
  end?: boolean
}

interface NavGroup {
  label: string
  items: NavItem[]
}

// 按「压测执行 / 接口与用例 / AI / 配置 / 监控」分组：
// 同组按使用顺序排列，命名保持「业务对象 + 动作」一致，避免总览/计划/节点/历史混排
function buildNavGroups(t: (key: string) => string): NavGroup[] {
  return [
    {
      label: t('nav.group.stress'),
      items: [
        { to: '/quick-start', label: t('nav.quickStart'), icon: IconRocket },
        { to: '/dashboard', label: t('nav.dashboard'), icon: IconLayoutDashboard },
        { to: '/plans', label: t('nav.plans'), icon: IconListCheck },
        { to: '/nodes', label: t('nav.nodes'), icon: IconServer2 },
        { to: '/runs', label: t('nav.runs'), icon: IconHistory },
      ],
    },
    {
      label: t('nav.group.cases'),
      items: [
        { to: '/definitions', label: t('nav.definitions'), icon: IconFileCode },
        { to: '/cases', label: t('nav.cases'), icon: IconFolders },
        { to: '/operations', label: t('nav.operations'), icon: IconListDetails },
      ],
    },
    {
      label: t('nav.group.ai'),
      items: [
        { to: '/hub', label: t('nav.hub'), icon: IconActivity },
        { to: '/assistant', label: t('nav.assistant'), icon: IconSparkles },
        { to: '/tools', label: t('nav.tools'), icon: IconPlugConnected },
        { to: '/knowledge', label: t('nav.knowledge'), icon: IconBook },
        { to: '/policies', label: t('nav.policies'), icon: IconShieldCheck },
        { to: '/agents', label: t('nav.agents'), icon: IconRobot },
        { to: '/observability', label: t('nav.observability'), icon: IconGauge },
      ],
    },
    {
      label: t('nav.group.config'),
      items: [
        { to: '/datasource', label: t('nav.datasource'), icon: IconDatabase },
        { to: '/secrets', label: t('nav.secrets'), icon: IconKey },
        { to: '/environments', label: t('nav.environments'), icon: IconGlobe },
        { to: '/notify', label: t('nav.notify'), icon: IconRobot },
      ],
    },
    {
      label: t('nav.group.monitor'),
      items: [
        { href: '/realtime', label: t('nav.realtime'), icon: IconChartHistogram },
      ],
    },
  ]
}

const PAGE_META: Array<{ test: RegExp; key: string }> = [
  { test: /^\/plans\/new$/, key: 'plansNew' },
  { test: /^\/quick-start$/, key: 'quickStart' },
  { test: /^\/dashboard$/, key: 'dashboard' },
  { test: /^\/operations$/, key: 'operations' },
  { test: /^\/observability$/, key: 'observability' },
  { test: /^\/hub$/, key: 'hub' },
  { test: /^\/assistant$/, key: 'assistant' },
  { test: /^\/tools$/, key: 'tools' },
  { test: /^\/knowledge$/, key: 'knowledge' },
  { test: /^\/policies$/, key: 'policies' },
  { test: /^\/agents$/, key: 'agents' },
  { test: /^\/nodes$/, key: 'nodes' },
  { test: /^\/plans$/, key: 'plans' },
  { test: /^\/plans\/[^/]+$/, key: 'planDetail' },
  { test: /^\/create$/, key: 'create' },
  { test: /^\/definitions$/, key: 'definitions' },
  { test: /^\/cases$/, key: 'cases' },
  { test: /^\/har$/, key: 'har' },
  { test: /^\/swagger$/, key: 'swagger' },
  { test: /^\/jmx$/, key: 'jmx' },
  { test: /^\/record$/, key: 'record' },
  { test: /^\/runs$/, key: 'runs' },
  { test: /^\/datasource$/, key: 'datasource' },
  { test: /^\/secrets$/, key: 'secrets' },
  { test: /^\/environments$/, key: 'environments' },
  { test: /^\/notify$/, key: 'notify' },
  { test: /^\/tasks\//, key: 'taskDetail' },
  { test: /^\/slaves\//, key: 'slaveDetail' },
]

function resolveMeta(
  pathname: string,
  t: (key: string) => string,
): { title: string; subtitle: string } {
  const matched = PAGE_META.find(item => item.test.test(pathname)) ?? PAGE_META[1]
  return {
    title: t(`page.${matched.key}.title`),
    subtitle: t(`page.${matched.key}.subtitle`),
  }
}

function SidebarContent({
  compact,
  online,
  slaves,
  onClose,
}: {
  compact: boolean
  online: boolean
  slaves: number
  onClose?: () => void
}) {
  const { t } = useI18n()
  const navGroups = buildNavGroups(t)
  return (
    <>
      <div
        className={clsx(
          'flex h-16 shrink-0 items-center gap-2.5 border-b border-border px-4',
          compact && 'justify-center px-0',
        )}
      >
        <div className="grid h-8 w-8 shrink-0 place-items-center rounded-[10px] bg-primary text-[12px] font-bold text-primary-fg">
          GS
        </div>
        {compact ? null : (
          <div className="flex min-w-0 flex-col leading-tight">
            <span className="text-[15px] font-semibold tracking-[-0.01em]">Go-Stress</span>
            <span className="text-xs text-muted-fg">{t('shell.tagline')}</span>
          </div>
        )}
        {onClose ? (
          <button type="button" className="btn-remove ml-auto" onClick={onClose} aria-label={t('shell.closeNav')}>
            <IconX size={14} stroke={1.8} />
          </button>
        ) : null}
      </div>

      <nav className={clsx('flex flex-1 flex-col overflow-y-auto p-3', compact && 'items-center px-2')}>
        {navGroups.map((group, index) => (
          <div
            key={group.label}
            className={clsx('flex flex-col', compact && 'items-center', index > 0 && compact && 'mt-2 border-t border-border pt-2')}
          >
            {compact ? null : <span className="nav-group-label">{group.label}</span>}
            {group.items.map(item =>
              item.href ? (
                <a
                  key={item.href}
                  href={item.href}
                  target="_blank"
                  rel="noopener"
                  title={compact ? item.label : undefined}
                  className={clsx('nav-item', compact && 'is-compact w-11 justify-center px-0')}
                >
                  <item.icon size={18} stroke={1.7} className="shrink-0" />
                  {compact ? null : <span>{item.label}</span>}
                </a>
              ) : (
                <NavLink
                  key={item.to}
                  to={item.to ?? '/'}
                  end={item.end}
                  title={compact ? item.label : undefined}
                  className={({ isActive }) =>
                    clsx(
                      'nav-item',
                      compact && 'is-compact w-11 justify-center px-0',
                      isActive && 'is-active',
                    )
                  }
                >
                  <item.icon size={18} stroke={1.7} className="shrink-0" />
                  {compact ? null : <span>{item.label}</span>}
                </NavLink>
              ),
            )}
          </div>
        ))}
      </nav>

      {compact ? null : (
        <div className="sidebar-status">
          <span className={clsx('status-dot', online ? 'is-online' : 'is-offline')} />
          <span className="truncate">{online ? t('shell.masterOnline', { slaves }) : t('shell.masterOffline')}</span>
        </div>
      )}
    </>
  )
}

export function AppShell({ children }: { children: ReactNode }) {
  const location = useLocation()
  const { t } = useI18n()
  const meta = resolveMeta(location.pathname, t)
  const navGroups = buildNavGroups(t)
  // 助手页与数据源工作台要撑满剩余高度：外层改成 flex 链，避免用 calc 猜高度导致底部被裁
  const fillHeight = location.pathname === '/assistant'
  const workspacePage = location.pathname === '/datasource'
  const fillPage = fillHeight || workspacePage
  // AI 助手页默认进沉浸模式：会话区独占全屏，导航与顶栏收起，只留助手自己的顶栏
  const immersive = fillHeight
  const { enabled, setEnabled } = useRefresh()
  // 全站任务终态通知：只订阅事件通道，不拉整份集群快照
  useConsoleStream({ enabled, eventsOnly: true, onEvent: event => notifyTaskEvent(event, t) })
  const { sidebarVariant, layoutMode } = useTheme()
  const queryClient = useQueryClient()
  const fetching = useIsFetching() > 0
  const commandHint = /Mac|iPhone|iPad|iPod/.test(navigator.userAgent) ? '⌘K' : 'Ctrl K'

  const [appearanceOpen, setAppearanceOpen] = useState(false)
  const [navOpen, setNavOpen] = useState(false)

  const compact = layoutMode === 'compact'
  const hiddenSidebar = layoutMode === 'full' || immersive
  const framed = sidebarVariant !== 'attached'
  // 全屏布局下的助手页独占整个浏览器：连顶栏与四周留白都不要
  const flush = immersive || (hiddenSidebar && fillHeight)

  const health = useQuery({
    queryKey: ['healthz'],
    queryFn: api.healthz,
    refetchInterval: 15000,
    retry: false,
  })
  const online = health.isSuccess

  return (
    <div
      className={clsx(
        // 用 dvh 而不是 vh：iOS 地址栏收起/展开时不会把底部输入框顶出屏幕
        'flex h-dvh overflow-hidden bg-app',
        flush
          ? 'gap-0 p-0'
          : framed
            ? 'gap-3 p-3 max-lg:gap-0 max-lg:p-0'
            : 'gap-0 p-0',
      )}
    >
      {hiddenSidebar ? null : (
        <aside
          className={clsx(
            'console-sidebar flex shrink-0 flex-col max-lg:hidden',
            framed
              ? clsx(
                  'rounded-[14px] border border-border shadow-sm',
                  sidebarVariant === 'floating' && 'shadow-md',
                )
              : 'border-r border-border',
            compact ? 'w-16' : 'w-52',
          )}
        >
          <SidebarContent
            compact={compact}
            online={online}
            slaves={health.data?.slaves ?? 0}
            onClose={undefined}
          />
        </aside>
      )}

      <main
        className={clsx(
          'console-main flex min-w-0 flex-1 flex-col overflow-hidden bg-background max-lg:rounded-none max-lg:border-0',
          framed && !flush && 'rounded-[14px] border border-border',
          flush && 'app-flush',
        )}
      >
        {flush ? null : (
        <header className="flex h-16 shrink-0 items-center justify-between gap-4 border-b border-border px-8 max-lg:h-auto max-lg:flex-wrap max-lg:px-4 max-lg:py-3">
          <div className="flex min-w-0 items-center gap-3">
            {hiddenSidebar ? (
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                title={t('shell.openNav')}
                onClick={() => setNavOpen(true)}
              >
                <IconMenu2 size={16} stroke={1.7} />
              </button>
            ) : (
              // 窄屏下侧边栏收起成抽屉，这里补一个汉堡入口
              <button
                type="button"
                className="btn btn-sm btn-ghost lg:hidden"
                title={t('shell.openNav')}
                onClick={() => setNavOpen(true)}
              >
                <IconMenu2 size={16} stroke={1.7} />
              </button>
            )}
            <div className="breadcrumb">
              <span>{t('shell.breadcrumbRoot')}</span>
              <span className="text-subtle">›</span>
              <strong>{meta.title}</strong>
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <span className={clsx('sync-status max-sm:hidden', fetching && 'is-busy')}>
              <span className="sync-dot" />
              {fetching ? t('shell.syncBusy') : t('shell.synced')}
            </span>
            <label className="switch max-sm:hidden" title={t('shell.realtimePushHint')}>
              <input
                type="checkbox"
                checked={enabled}
                onChange={event => setEnabled(event.target.checked)}
              />
              <span className="track" />
              <span>{t('shell.realtimePush')}</span>
            </label>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title={t('shell.refresh')}
              onClick={() => void queryClient.invalidateQueries()}
            >
              <IconRefresh size={16} stroke={1.7} />
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost cmd-trigger max-sm:hidden"
              title={t('shell.commandPalette')}
              aria-label={t('shell.openCommandPalette')}
              onClick={() => window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', metaKey: true }))}
            >
              <IconCommand size={15} stroke={1.7} />
              <kbd className="kbd">{commandHint}</kbd>
            </button>
            <LanguageSwitcher />
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title={t('shell.appearance')}
              onClick={() => setAppearanceOpen(true)}
            >
              <IconPalette size={16} stroke={1.7} />
            </button>
            <button type="button" className="btn btn-sm btn-ghost max-sm:hidden" title={t('shell.notifications')}>
              <IconBell size={16} stroke={1.7} />
            </button>
            <span className="avatar">GS</span>
          </div>
        </header>
        )}

        <div
          className={clsx(
            flush ? 'flex min-h-0 flex-1 flex-col overflow-hidden' : 'scroll-stable flex-1 overflow-y-auto',
          )}
        >
          <div
            className={clsx(
              'w-full',
              flush
                ? 'p-0'
                : workspacePage
                  ? 'px-6 pb-4 pt-4 max-lg:px-3 max-lg:pb-3 max-lg:pt-3'
                  : 'px-8 pb-12 pt-7 max-lg:px-4 max-lg:pb-8 max-lg:pt-4',
              fillPage && 'flex h-full min-h-0 flex-col',
            )}
          >
            {/* 助手页与数据源工作台自带标题栏，不再重复大标题与副标题 */}
            {fillPage ? null : (
              <>
                <h1 className="app-title">{meta.title}</h1>
                <p className="app-subtitle mt-1.5">{meta.subtitle}</p>
              </>
            )}
            <div
              key={location.pathname}
              className={clsx(
                'page-enter flex flex-col gap-5',
                fillPage ? 'min-h-0 flex-1' : 'mt-6 max-lg:mt-4',
              )}
            >
              {children}
            </div>
          </div>
        </div>
      </main>

      {navOpen ? (
        <div className="nav-drawer-mask" onClick={() => setNavOpen(false)}>
          <aside className="nav-drawer-panel" onClick={event => event.stopPropagation()}>
            <SidebarContent
              compact={false}
              online={online}
              slaves={health.data?.slaves ?? 0}
              onClose={() => setNavOpen(false)}
            />
          </aside>
        </div>
      ) : null}

      <AppearancePanel open={appearanceOpen} onClose={() => setAppearanceOpen(false)} />
      <CommandPalette groups={navGroups} />
      {/* 全局宠物：挂在壳体上，切页面不消失；助手页由页面内那套带会话联动的宠物接管 */}
      <GlobalPet />
      {/* 令牌验证门：服务端启用 api_token 时先登录再进入控制台 */}
      <TokenGate />
    </div>
  )
}
