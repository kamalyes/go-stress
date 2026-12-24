/**
 * 编译预览弹窗：展示 FlowCompile 产出的可执行配置
 *
 * 用来确认控制块语义（LOOP → repeat、BRANCH → condition、WAIT → think_time 等）是否按预期落成 config.Config。
 *
 * [EN] Compile preview dialog showing the executable config produced by FlowCompile.
 */
import { useState } from 'react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { IconCopy } from '@tabler/icons-react'
import { Drawer } from '@/components/drawer'
import { useI18n } from '@/lib/i18n'

export function FlowCompileDialog({
  yaml,
  json,
  onClose,
}: {
  yaml: string
  json: string
  onClose: () => void
}) {
  const { t } = useI18n()
  const [tab, setTab] = useState<'yaml' | 'json'>('yaml')
  const text = tab === 'yaml' ? yaml : json

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(t('cases.compile.copied'))
    } catch {
      toast.error(t('cases.compile.copyFailed'))
    }
  }

  return (
    <Drawer
      open
      width={880}
      title={t('cases.compile.title')}
      subtitle={t('cases.compile.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.close')}
          </button>
          <button type="button" className="btn btn-sm btn-primary" onClick={() => void copy()}>
            <IconCopy size={13} stroke={1.8} /> {t('cases.common.copy')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-[11px] text-subtle">
          {t('cases.compile.hint')}
        </p>
        <div className="segmented w-fit">
          <button type="button" className={clsx(tab === 'yaml' && 'is-active')} onClick={() => setTab('yaml')}>
            YAML
          </button>
          <button type="button" className={clsx(tab === 'json' && 'is-active')} onClick={() => setTab('json')}>
            JSON
          </button>
        </div>
        <pre className="modal-pre max-h-[56vh] overflow-auto whitespace-pre-wrap break-all">
          {text || t('cases.compile.empty')}
        </pre>
      </div>
    </Drawer>
  )
}
