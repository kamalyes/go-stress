import { useState, type ReactNode } from 'react'
import { useQuery, useQueryClient, useIsFetching } from '@tanstack/react-query'
import {
  IconActivity,
  IconBell,
  IconChartHistogram,
  IconCirclePlus,
  IconCommand,
  IconDatabase,
  IconFileCode,
  IconFolders,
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
  IconServer2,
  IconSparkles,
  IconX,
} from '@tabler/icons-react'
import { NavLink, useLocation } from 'react-router'
import clsx from 'clsx'
import { toast } from 'sonner'
import { AppearancePanel } from '@/components/appearance-panel'
import { CommandPalette } from '@/components/command-palette'
import { GlobalPet } from '@/components/global-pet'
import { api, TASK_STATE } from '@/lib/api'
import { useRefresh } from '@/lib/refresh'
import { useConsoleStream, type TaskStreamEvent } from '@/lib/stream'
import { useTheme } from '@/lib/theme-provider'

/** 任务结束时给一条全站通知：三种终态各用不同的语气 */
function notifyTaskEvent(event: TaskStreamEvent) {
  const target = event.target ? ` · ${event.target}` : ''
  switch (event.state) {
    case TASK_STATE.COMPLETED:
      toast.success(`任务完成：${event.task_id}`, { description: `压测已结束${target}` })
      break
    case TASK_STATE.FAILED:
      toast.error(`任务失败：${event.task_id}`, { description: `执行过程中出错${target}` })
      break
    case TASK_STATE.STOPPED:
      toast.warning(`任务已停止：${event.task_id}`, { description: `已手动停止${target}` })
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
const NAV_GROUPS: NavGroup[] = [
  {
    label: '压测',
    items: [
      { to: '/dashboard', label: '压测总览', icon: IconLayoutDashboard },
      { to: '/plans', label: '压测计划', icon: IconListCheck },
      { to: '/nodes', label: '执行节点', icon: IconServer2 },
      { to: '/runs', label: '压测记录', icon: IconHistory },
    ],
  },
  {
    label: '接口与用例',
    items: [
      { to: '/definitions', label: '接口库', icon: IconFileCode },
      { to: '/cases', label: '用例库', icon: IconFolders },
    ],
  },
  {
    label: 'AI',
    items: [
      { to: '/hub', label: '智能体总览', icon: IconActivity },
      { to: '/assistant', label: 'AI 助手', icon: IconSparkles },
      { to: '/tools', label: '工具与技能', icon: IconPlugConnected },
    ],
  },
  {
    label: '配置',
    items: [
      { to: '/datasource', label: '数据源', icon: IconDatabase },
      { to: '/secrets', label: '凭证库', icon: IconKey },
      { to: '/environments', label: '环境配置', icon: IconGlobe },
      { to: '/notify', label: '通知机器人', icon: IconRobot },
    ],
  },
  {
    label: '监控',
    items: [{ href: '/realtime', label: '实时总览', icon: IconChartHistogram }],
  },
]

const PAGE_META: Array<{ test: RegExp; title: string; subtitle: string }> = [
  { test: /^\/plans\/new$/, title: '新建压测', subtitle: '统一向导：基本信息 → 场景 → 压力 → 环境与节点 → 触发与运行' },
  {
    test: /^\/dashboard$/,
    title: '压测总览',
    subtitle: '集群实时吞吐、节点资源与任务动态，每 2 秒自动刷新',
  },
  {
    test: /^\/hub$/,
    title: '智能体总览',
    subtitle: '跨会话总览：谁在跑、谁在等授权、最近聊过什么，可当场停止或批准',
  },
  {
    test: /^\/assistant$/,
    title: 'AI 助手',
    subtitle: '对话里写用例、小流量试跑、读报告归因，工具调用过程全程可见',
  },
  {
    test: /^\/tools$/,
    title: '工具与技能',
    subtitle: 'MCP 能做什么一目了然；导入或新建技能，下一轮对话自动生效',
  },
  { test: /^\/nodes$/, title: '执行节点', subtitle: 'Slave 执行节点状态、负载与实时报告入口' },
  {
    test: /^\/plans$/,
    title: '压测计划',
    subtitle: '用例按阶段串成流水线：手动触发、按间隔或 cron 自动执行，同一计划同时只跑一份',
  },
  {
    test: /^\/plans\/[^/]+$/,
    title: '计划详情',
    subtitle: '阶段编排、触发设置与运行历史',
  },
  { test: /^\/create$/, title: '新建压测', subtitle: '统一入口已收口到压测计划，正在跳转' },
  {
    test: /^\/definitions$/,
    title: '接口库',
    subtitle: '接口定义集中维护：按目录管理或从 Swagger / OpenAPI 导入并自动合并目录，用例引用后支持差异同步',
  },
  {
    test: /^\/cases$/,
    title: '用例库',
    subtitle: '压测配置集中保存在 Master：上传 zip、导入 Git、编辑预检后直接试跑',
  },
  { test: /^\/har$/, title: 'HAR 导入', subtitle: '重排录制请求、确认步骤间变量注入，再生成任务配置' },
  { test: /^\/swagger$/, title: 'Swagger 导入', subtitle: '解析接口清单、选接口排顺序、确认变量，再生成任务配置' },
  {
    test: /^\/jmx$/,
    title: 'JMeter 导入',
    subtitle: '上传 .jmx 转成配置，转换报告逐条列出没能原样搬过来的元素',
  },
  { test: /^\/record$/, title: '流量录制', subtitle: '代理录制真实请求，HTTPS 经本地 CA 解密，录完直接生成配置' },
  { test: /^\/runs$/, title: '压测记录', subtitle: '每次压测执行的关键指标与终态报告产物' },
  { test: /^\/datasource$/, title: '数据源', subtitle: '选连接写 SQL 直接看结果，也可维护 Redis / Kafka 连接供压测复用' },
  {
    test: /^\/secrets$/,
    title: '凭证库',
    subtitle: '账号 / 令牌在这里配一次，用例里的 {{env "X"}} 在构建任务时自动替换，值加密落盘',
  },
  {
    test: /^\/environments$/,
    title: '环境配置',
    subtitle: '集中维护各部署的 host、公共请求头、环境变量与凭证映射，用例写 environment 名称即可复用',
  },
  {
    test: /^\/notify$/,
    title: '通知机器人',
    subtitle: '任务完成 / 失败 / 停止时推送到企业微信或钉钉群，可先发测试消息确认 webhook',
  },
  { test: /^\/tasks\//, title: '任务详情', subtitle: '单次任务的分发、进度与原始配置' },
  { test: /^\/slaves\//, title: '节点详情', subtitle: '节点状态、系统资源与任务历史' },
]

function resolveMeta(pathname: string): { title: string; subtitle: string } {
  const matched = PAGE_META.find(item => item.test.test(pathname))
  return matched ?? PAGE_META[0]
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
            <span className="text-xs text-muted-fg">分布式压测</span>
          </div>
        )}
        {onClose ? (
          <button type="button" className="btn-remove ml-auto" onClick={onClose} aria-label="关闭导航">
            <IconX size={14} stroke={1.8} />
          </button>
        ) : null}
      </div>

      <nav className={clsx('flex flex-1 flex-col overflow-y-auto p-3', compact && 'items-center px-2')}>
        {NAV_GROUPS.map((group, index) => (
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
          <span className="truncate">{online ? `Master 在线 · ${slaves} 节点` : 'Master 连接失败'}</span>
        </div>
      )}
    </>
  )
}

export function AppShell({ children }: { children: ReactNode }) {
  const location = useLocation()
  const meta = resolveMeta(location.pathname)
  // 助手页与数据源工作台要撑满剩余高度：外层改成 flex 链，避免用 calc 猜高度导致底部被裁
  const fillHeight = location.pathname === '/assistant'
  const workspacePage = location.pathname === '/datasource'
  const fillPage = fillHeight || workspacePage
  // AI 助手页默认进沉浸模式：会话区独占全屏，导航与顶栏收起，只留助手自己的顶栏
  const immersive = fillHeight
  const { enabled, setEnabled } = useRefresh()
  // 全站任务终态通知：只订阅事件通道，不拉整份集群快照
  useConsoleStream({ enabled, eventsOnly: true, onEvent: notifyTaskEvent })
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
                title="打开导航"
                onClick={() => setNavOpen(true)}
              >
                <IconMenu2 size={16} stroke={1.7} />
              </button>
            ) : (
              // 窄屏下侧边栏收起成抽屉，这里补一个汉堡入口
              <button
                type="button"
                className="btn btn-sm btn-ghost lg:hidden"
                title="打开导航"
                onClick={() => setNavOpen(true)}
              >
                <IconMenu2 size={16} stroke={1.7} />
              </button>
            )}
            <div className="breadcrumb">
              <span>压测</span>
              <span className="text-subtle">›</span>
              <strong>{meta.title}</strong>
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <span className={clsx('sync-status max-sm:hidden', fetching && 'is-busy')}>
              <span className="sync-dot" />
              {fetching ? '同步中…' : '已同步'}
            </span>
            <label className="switch max-sm:hidden" title="关闭后断开实时推送，回到手动刷新">
              <input
                type="checkbox"
                checked={enabled}
                onChange={event => setEnabled(event.target.checked)}
              />
              <span className="track" />
              <span>实时推送</span>
            </label>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title="刷新"
              onClick={() => void queryClient.invalidateQueries()}
            >
              <IconRefresh size={16} stroke={1.7} />
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost cmd-trigger max-sm:hidden"
              title="命令面板（⌘K / Ctrl+K）"
              aria-label="打开命令面板"
              onClick={() => window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', metaKey: true }))}
            >
              <IconCommand size={15} stroke={1.7} />
              <kbd className="kbd">{commandHint}</kbd>
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title="外观设置"
              onClick={() => setAppearanceOpen(true)}
            >
              <IconPalette size={16} stroke={1.7} />
            </button>
            <button type="button" className="btn btn-sm btn-ghost max-sm:hidden" title="通知">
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
      <CommandPalette groups={NAV_GROUPS} />
      {/* 全局宠物：挂在壳体上，切页面不消失；助手页由页面内那套带会话联动的宠物接管 */}
      <GlobalPet />
    </div>
  )
}
