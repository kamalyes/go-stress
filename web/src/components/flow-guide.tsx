import { useState } from 'react'
import { Link, useLocation } from 'react-router'
import clsx from 'clsx'
import { IconArrowRight, IconChevronDown, IconChevronUp } from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'

/**
 * 页头下方的流程指引：告诉使用者当前页在整条压测流程里的位置
 *
 * 压测流程四步：接口库 → 用例库 → 压测计划 → 压测记录；
 * 配置三页（环境 / 数据源 / 凭证）说明各自在用例里怎么被用到。
 * 收起状态按组记在本地，熟手收起后不再打扰。
 */

type Step = { path: string; key: string }

const FLOW: Step[] = [
  { path: '/definitions', key: 'definitions' },
  { path: '/cases', key: 'cases' },
  { path: '/plans', key: 'plans' },
  { path: '/runs', key: 'runs' },
]

const CONFIG: Step[] = [
  { path: '/environments', key: 'environments' },
  { path: '/datasource', key: 'datasource' },
  { path: '/secrets', key: 'secrets' },
]

const GROUPS = { flow: FLOW, config: CONFIG } as const
type Group = keyof typeof GROUPS

const storageKey = (group: Group) => `gs.flowGuide.${group}.collapsed`

function groupOf(pathname: string): Group | null {
  if (FLOW.some(step => step.path === pathname)) return 'flow'
  if (CONFIG.some(step => step.path === pathname)) return 'config'
  return null
}

export function FlowGuide({ className }: { className?: string }) {
  const { t } = useI18n()
  const { pathname } = useLocation()
  const group = groupOf(pathname)
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>(() => ({
    flow: window.localStorage.getItem(storageKey('flow')) === '1',
    config: window.localStorage.getItem(storageKey('config')) === '1',
  }))
  if (!group) return null

  const toggle = () => {
    const next = !collapsed[group]
    window.localStorage.setItem(storageKey(group), next ? '1' : '0')
    setCollapsed(prev => ({ ...prev, [group]: next }))
  }

  const steps = GROUPS[group]
  if (collapsed[group]) {
    return (
      <button type="button" className={clsx('flow-guide-toggle', className)} onClick={toggle}>
        <IconChevronDown size={12} stroke={1.8} /> {t(`flowGuide.${group}.show`)}
      </button>
    )
  }

  return (
    <div className={clsx('flow-guide', className)}>
      <div className="flow-guide-steps">
        {steps.map((step, index) => (
          <div key={step.path} className="flow-guide-item">
            {group === 'flow' && index > 0 ? <IconArrowRight size={14} stroke={1.6} className="flow-guide-arrow" /> : null}
            <Link to={step.path} className={clsx('flow-guide-step', pathname === step.path && 'is-current')}>
              <span className="flow-guide-name">
                {group === 'flow' ? <span className="flow-guide-no">{index + 1}</span> : null}
                {t(`flowGuide.${step.key}.name`)}
              </span>
              <span className="flow-guide-desc">{t(`flowGuide.${step.key}.desc`)}</span>
            </Link>
          </div>
        ))}
      </div>
      <div className="flow-guide-foot">
        <span>{t(`flowGuide.${group}.tip`)}</span>
        {group === 'flow' ? (
          <Link to="/quick-start" className="text-primary hover:underline">
            {t('flowGuide.flow.quick')}
          </Link>
        ) : null}
        <button type="button" className="flow-guide-hide" onClick={toggle}>
          <IconChevronUp size={12} stroke={1.8} /> {t('flowGuide.hide')}
        </button>
      </div>
    </div>
  )
}
