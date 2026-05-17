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

export function FlowCompileDialog({
  yaml,
  json,
  onClose,
}: {
  yaml: string
  json: string
  onClose: () => void
}) {
  const [tab, setTab] = useState<'yaml' | 'json'>('yaml')
  const text = tab === 'yaml' ? yaml : json

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      toast.success('已复制到剪贴板')
    } catch {
      toast.error('复制失败，请手动选择文本')
    }
  }

  return (
    <Drawer
      open
      width={880}
      title="编译预览"
      subtitle="控制块编译成的可执行配置，不改动用例内容"
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            关闭
          </button>
          <button type="button" className="btn btn-sm btn-primary" onClick={() => void copy()}>
            <IconCopy size={13} stroke={1.8} /> 复制
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-[11px] text-subtle">
          控制块会被翻译成执行器可读的配置：循环块 → 下游 repeat、分支块 → 下游 condition、等待 → think_time、
          提取/断言/脚本 → 挂到最近上游请求；此预览不修改用例内容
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
          {text || '（编译结果为空）'}
        </pre>
      </div>
    </Drawer>
  )
}
