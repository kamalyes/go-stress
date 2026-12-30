import { matchPath } from 'react-router'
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
  details?: Record<string, string>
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
          { labelKey: 'nav.cases', path: '/cases', details: { '/cases/:caseId/debug': 'caseDebug' } },
          { labelKey: 'nav.definitions', path: '/definitions' },
          { labelKey: 'nav.operations', path: '/operations' },
        ],
      },
      {
        labelKey: 'nav.plans',
        icon: IconListCheck,
        pages: [
          { labelKey: 'nav.plans', path: '/plans', details: { '/plans/new': 'plansNew', '/plans/:planId': 'planDetail' } },
        ],
      },
      {
        labelKey: 'nav.runs',
        icon: IconHistory,
        pages: [
          { labelKey: 'nav.runs', path: '/runs', details: { '/tasks/:taskId': 'taskDetail' } },
        ],
      },
      {
        labelKey: 'nav.hub',
        icon: IconSparkles,
        pages: [
          { labelKey: 'nav.hub', path: '/hub' },
          { labelKey: 'nav.tools', path: '/tools' },
          { labelKey: 'nav.knowledge', path: '/knowledge' },
          { labelKey: 'nav.policies', path: '/policies' },
          { labelKey: 'nav.agents', path: '/agents' },
          { labelKey: 'nav.observability', path: '/observability' },
          { labelKey: 'nav.assistant', path: '/assistant' },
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
          { labelKey: 'nav.nodes', path: '/nodes', details: { '/slaves/:slaveId': 'slaveDetail' } },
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

function pageKey(page: NavPage, pathname: string) {
  if (page.external) return
  if (matchPath(page.path, pathname)) return page.labelKey.slice('nav.'.length)
  return Object.entries(page.details ?? {}).find(([pattern]) => matchPath(pattern, pathname))?.[1]
}

/** 详情路由与列表共享导航归属，标题按当前页面独立解析。 */
export function resolvePage(pathname: string) {
  for (const group of NAV) {
    for (const section of group.sections) {
      for (const page of section.pages) {
        const key = pageKey(page, pathname)
        if (key) return { section, page, key }
      }
    }
  }
}
