import {
  IconFolders,
  IconHistory,
  IconLayoutDashboard,
  IconListCheck,
  IconRocket,
  IconSettings,
  IconSparkles,
} from '@tabler/icons-react'

/** 一个页面；external 表示由服务端直出的独立页面，在新标签打开 */
export interface NavPage {
  labelKey: string
  path: string
  external?: boolean
  /** 不放进功能区分段标签（例如 AI 助手改由全局宠物 / 悬浮会话按钮唤起） */
  hideInTabs?: boolean
}

/** 功能区：侧栏一个入口，指向第一页；多页时在页头下方用分段标签切换 */
export interface NavSection {
  labelKey: string
  icon: typeof IconRocket
  pages: NavPage[]
}

export interface NavGroup {
  labelKey: string
  sections: NavSection[]
}

/** 控制台导航的唯一数据源：侧栏、分段标签与命令面板都从这里派生 */
export const NAV: NavGroup[] = [
  {
    labelKey: 'nav.group.start',
    sections: [
      { labelKey: 'nav.quickStart', icon: IconRocket, pages: [{ labelKey: 'nav.quickStart', path: '/quick-start' }] },
      {
        labelKey: 'nav.cases',
        icon: IconFolders,
        pages: [
          { labelKey: 'nav.cases', path: '/cases' },
          { labelKey: 'nav.definitions', path: '/definitions' },
          { labelKey: 'nav.operations', path: '/operations' },
        ],
      },
      {
        labelKey: 'nav.plans',
        icon: IconListCheck,
        pages: [
          { labelKey: 'nav.plans', path: '/plans' },
          { labelKey: 'plans.tab.tasks', path: '/tasks' },
        ],
      },
      { labelKey: 'nav.runs', icon: IconHistory, pages: [{ labelKey: 'nav.runs', path: '/runs' }] },
      {
        labelKey: 'nav.assistant',
        icon: IconSparkles,
        // 默认落在总览，页头分段标签展示其它 AI 能力页；AI 助手只靠宠物 / 悬浮按钮唤起
        // [EN] Land on the hub by default so section tabs expose the other AI pages;
        // [EN] the assistant itself is opened from the pet or the floating button.
        pages: [
          { labelKey: 'nav.hub', path: '/hub' },
          { labelKey: 'nav.tools', path: '/tools' },
          { labelKey: 'nav.knowledge', path: '/knowledge' },
          { labelKey: 'nav.policies', path: '/policies' },
          { labelKey: 'nav.agents', path: '/agents' },
          { labelKey: 'nav.observability', path: '/observability' },
          { labelKey: 'nav.assistant', path: '/assistant', hideInTabs: true },
        ],
      },
    ],
  },
  {
    labelKey: 'nav.group.manage',
    sections: [
      {
        labelKey: 'nav.monitor',
        icon: IconLayoutDashboard,
        pages: [
          { labelKey: 'nav.dashboard', path: '/dashboard' },
          { labelKey: 'nav.nodes', path: '/nodes' },
          { labelKey: 'nav.realtime', path: '/realtime', external: true },
        ],
      },
      {
        labelKey: 'nav.config',
        icon: IconSettings,
        pages: [
          { labelKey: 'nav.environments', path: '/environments' },
          { labelKey: 'nav.datasource', path: '/datasource' },
          { labelKey: 'nav.secrets', path: '/secrets' },
          { labelKey: 'nav.notify', path: '/notify' },
        ],
      },
    ],
  },
]

export function pageActive(page: NavPage, pathname: string): boolean {
  return !page.external && (pathname === page.path || pathname.startsWith(page.path + '/'))
}

/** 当前路径所属的功能区 */
export function findSection(pathname: string): NavSection | undefined {
  return NAV.flatMap(group => group.sections).find(section =>
    section.pages.some(page => pageActive(page, pathname)),
  )
}
