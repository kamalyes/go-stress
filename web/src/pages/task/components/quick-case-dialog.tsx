/**
 * 快速新建场景：压测向导里选不到现成用例时就地建一个最小 HTTP 配置
 *
 * 只收名称、方法、URL 三个必填项，创建后直接追加到当前阶段的用例顺序里，
 * 后续想调断言 / 处理器再进用例库编辑
 */
import { Select } from '@/components/select'
import { useEffect, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import yaml from 'js-yaml'
import { toast } from 'sonner'
import { Field } from '@/components/ui'
import { api, errorText, type CaseItem } from '@/lib/api'
import { CaseModal } from '@/pages/cases/case-modal'
import { METHODS, YAML_DUMP_OPTIONS } from '../hooks/create-task-config'

export function QuickCaseDialog({
  open,
  onClose,
  onCreated,
}: {
  open: boolean
  onClose: () => void
  onCreated: (item: CaseItem) => void
}) {
  const queryClient = useQueryClient()
  const [name, setName] = useState('')
  const [method, setMethod] = useState('GET')
  const [url, setUrl] = useState('https://api.example.com')

  useEffect(() => {
    if (!open) return
    setName('')
    setMethod('GET')
    setUrl('https://api.example.com')
  }, [open])

  const create = useMutation({
    mutationFn: () => {
      const content = yaml.dump(
        {
          protocol: 'http',
          url: url.trim(),
          method,
          concurrency: 2,
          requests: 10,
          duration: '60s',
          headers: { 'Content-Type': 'application/json' },
        },
        YAML_DUMP_OPTIONS,
      )
      return api.createCase({ name: name.trim(), content })
    },
    onSuccess: data => {
      if (!data.case) return
      toast.success(`场景已创建：${data.case.name}`)
      void queryClient.invalidateQueries({ queryKey: ['cases'] })
      onCreated(data.case)
      onClose()
    },
    onError: error => toast.error('创建场景失败', { description: errorText(error) }),
  })

  const canSubmit = name.trim() !== '' && /^https?:\/\//.test(url.trim()) && !create.isPending

  return (
    <CaseModal
      open={open}
      title="新建场景"
      subtitle="生成一份最小 HTTP 配置，创建后追加到当前阶段"
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!canSubmit}
            onClick={() => create.mutate()}
          >
            {create.isPending ? '创建中…' : '创建并加入阶段'}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <Field label="场景名称" required>
          <input
            className="input"
            value={name}
            placeholder="如 登录接口冒烟"
            autoFocus
            onChange={event => setName(event.target.value)}
          />
        </Field>
        <div className="grid gap-3 md:grid-cols-[110px_1fr]">
          <Field label="方法">
            <Select className="select" value={method} onChange={event => setMethod(event.target.value)}>
              {METHODS.map(item => (
                <option key={item} value={item}>
                  {item}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="目标 URL" required hint="需以 http:// 或 https:// 开头">
            <input
              className="input mono"
              value={url}
              spellCheck={false}
              placeholder="https://api.example.com/login"
              onChange={event => setUrl(event.target.value)}
            />
          </Field>
        </div>
      </div>
    </CaseModal>
  )
}
