import { useState } from 'react'
import { Link, useLocation } from 'react-router'
import clsx from 'clsx'
import { IconChevronRight, IconX } from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'

/**
 * 页头下方一行流程条：接口库 → 用例库 → 压测计划 → 压测记录，当前页高亮
 *
 * 每步的说明放在悬停提示里，不占版面；关掉后记在本地，不再出现
 */

const STEPS = [
  { path: '/definitions', key: 'definitions' },
  { path: '/cases', key: 'cases' },
  { path: '/plans', key: 'plans' },
  { path: '/runs', key: 'runs' },
]

const STORAGE_KEY = 'gs.flowGuide.hidden'

export function FlowGuide({ className }: { className?: string }) {
  const { t } = useI18n()
  const { pathname } = useLocation()
  const [hidden, setHidden] = useState(() => window.localStorage.getItem(STORAGE_KEY) === '1')
  if (hidden || !STEPS.some(step => step.path === pathname)) return null

  return (
    <div className={clsx('flow-guide', className)}>
      {STEPS.map((step, index) => (
        <span key={step.path} className="flow-guide-item">
          {index > 0 ? <IconChevronRight size={13} stroke={1.6} className="flow-guide-arrow" /> : null}
          <Link
            to={step.path}
            title={t(`flowGuide.${step.key}.desc`)}
            className={clsx('flow-guide-step', pathname === step.path && 'is-current')}
          >
            <span className="flow-guide-no">{index + 1}</span>
            {t(`flowGuide.${step.key}.name`)}
          </Link>
        </span>
      ))}
      <span className="flow-guide-tip">
        {t('flowGuide.flow.tip')}
        <Link to="/quick-start" className="text-primary hover:underline">
          {t('flowGuide.flow.quick')}
        </Link>
      </span>
      <button
        type="button"
        className="flow-guide-close"
        title={t('flowGuide.hide')}
        onClick={() => {
          window.localStorage.setItem(STORAGE_KEY, '1')
          setHidden(true)
        }}
      >
        <IconX size={13} stroke={1.8} />
      </button>
    </div>
  )
}
