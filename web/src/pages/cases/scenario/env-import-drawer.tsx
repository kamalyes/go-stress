/**
 * 环境变量导入抽屉
 *
 * 移植 Postman / Bruno / Insomnia / Hoppscotch 的环境迁移体验：
 * 支持 .env、Postman 环境 JSON、Bruno 环境 .bru、Insomnia 环境 JSON、
 * Hoppscotch 环境 JSON 与普通 JSON 变量对象，解析后预览并合并到流程变量。
 *
 * [EN] Environment variable import drawer supporting common API client formats.
 */
import { useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { IconFileImport } from '@tabler/icons-react'
import { Drawer } from '@/components/drawer'
import type { V1FlowVariable } from '@/lib/api/business'
import { useI18n } from '@/lib/i18n'
import { parseEnvImport } from './env-import'

export function EnvImportDrawer({
  onClose,
  onImport,
}: {
  onClose: () => void
  onImport: (variables: V1FlowVariable[]) => void
}) {
  const { t } = useI18n()
  const [text, setText] = useState('')
  const [fileName, setFileName] = useState('')
  const fileRef = useRef<HTMLInputElement>(null)

  const parsedState = useMemo(() => {
    if (!text.trim()) return null
    try {
      return { result: parseEnvImport(text), error: '' }
    } catch (error) {
      return { result: null, error: error instanceof Error ? error.message : String(error) }
    }
  }, [text])

  const handleFile = async (file: File | undefined) => {
    if (!file) return
    try {
      const content = await file.text()
      setText(content)
      setFileName(file.name)
    } catch (error) {
      toast.error(
        t('cases.envImport.readFailed', {
          message: error instanceof Error ? error.message : String(error),
        }),
      )
    }
  }

  const apply = () => {
    const result = parsedState?.result
    if (!result || result.variables.length === 0) return
    onImport(result.variables)
    toast.success(t('cases.envImport.importedToast', { count: result.variables.length }), { description: result.label })
    onClose()
  }

  return (
    <Drawer
      open
      width={760}
      title={t('cases.envImport.title')}
      subtitle={t('cases.envImport.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!parsedState?.result || parsedState.result.variables.length === 0}
            onClick={apply}
          >
            {t('cases.envImport.importButton', { count: parsedState?.result?.variables.length ?? 0 })}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => fileRef.current?.click()}
          >
            <IconFileImport size={14} stroke={1.8} /> {t('cases.envImport.chooseFile')}
          </button>
          <input
            ref={fileRef}
            type="file"
            className="hidden"
            accept=".env,.txt,.json,.bru,text/plain,application/json"
            onChange={event => {
              void handleFile(event.target.files?.[0])
              event.target.value = ''
            }}
          />
          {fileName ? <span className="text-xs text-subtle">{t('cases.envImport.fileSelected', { name: fileName })}</span> : null}
          <span className="ml-auto text-[11px] text-subtle">
            {t('cases.envImport.overrideHint')}
          </span>
        </div>

        <textarea
          className="textarea mono min-h-[180px]"
          rows={10}
          spellCheck={false}
          placeholder={t('cases.envImport.placeholder')}
          value={text}
          onChange={event => {
            setText(event.target.value)
            setFileName('')
          }}
        />

        {parsedState ? (
          parsedState.error ? (
            <p className="rounded-[8px] border border-danger/30 bg-danger-soft px-2.5 py-2 text-xs text-danger">
              {parsedState.error}
            </p>
          ) : parsedState.result ? (
            <div className="flex flex-col gap-2 rounded-[8px] border border-border bg-background p-3">
              <div className="flex flex-wrap items-center gap-2 text-xs">
                <span className="badge badge-info">{parsedState.result.label}</span>
                <span className="text-subtle">{t('cases.envImport.detectedCount', { count: parsedState.result.variables.length })}</span>
                {parsedState.result.secrets.length > 0 ? (
                  <span className="text-subtle">{t('cases.envImport.secretCount', { count: parsedState.result.secrets.length })}</span>
                ) : null}
              </div>
              {parsedState.result.warnings.map((warning, index) => (
                <p key={index} className="text-[11px] text-warn">
                  {warning}
                </p>
              ))}
              <div className="max-h-64 overflow-auto rounded-[6px] border border-border">
                <table className="gs-table">
                  <thead>
                    <tr>
                      <th>{t('cases.envImport.colName')}</th>
                      <th>{t('cases.envImport.colValue')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {parsedState.result.variables.map(item => (
                      <tr key={item.name}>
                        <td className="mono whitespace-nowrap text-xs">{item.name}</td>
                        <td
                          className="mono max-w-[420px] truncate text-xs"
                          title={String(item.value ?? '')}
                        >
                          {String(item.value ?? '') || <span className="text-subtle">{t('cases.envImport.emptyValue')}</span>}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          ) : null
        ) : null}
      </div>
    </Drawer>
  )
}
