/**
 * 文本用例导入弹窗：支持 .http、.hurl、Bruno YAML/.bru 与 Insomnia 导出 JSON
 *
 * 粘贴或选择文件后实时预览将生成的请求节点、断言、提取器与依赖关系，确认后一次性写入画布。
 *
 * [EN] Drawer that parses .http / .hurl / Bruno / Insomnia exports and previews generated nodes.
 */
import { useMemo, useRef, useState } from 'react'
import clsx from 'clsx'
import {
  IconAlertTriangle,
  IconClipboardText,
  IconFileImport,
  IconUpload,
  IconWand,
} from '@tabler/icons-react'
import { Drawer } from '@/components/drawer'
import { useI18n } from '@/lib/i18n'
import {
  TEXT_CASE_FORMATS,
  detectTextCaseFormat,
  parseTextCaseImport,
  type ParsedTextImport,
  type TextCaseFormat,
} from './text-case-import'

const IMPORT_FORMATS = TEXT_CASE_FORMATS.filter(item => item.importable !== false)

export function TextCaseImportDialog({
  onClose,
  onImport,
}: {
  onClose: () => void
  onImport: (result: ParsedTextImport) => void
}) {
  const { t } = useI18n()
  const [format, setFormat] = useState<TextCaseFormat>('http')
  const [texts, setTexts] = useState<Record<TextCaseFormat, string>>({
    http: '',
    hurl: '',
    bruno: '',
    bru: '',
    insomnia: '',
    har: '',
  })
  const fileRef = useRef<HTMLInputElement>(null)
  const text = texts[format]
  const meta = IMPORT_FORMATS.find(item => item.value === format) ?? IMPORT_FORMATS[0]

  const setText = (value: string) => setTexts(prev => ({ ...prev, [format]: value }))

  const handleFile = async (file: File) => {
    const content = await file.text()
    const ext = file.name.toLowerCase().split('.').pop() ?? ''
    const byExt: Record<string, TextCaseFormat> = {
      http: 'http',
      rest: 'http',
      hurl: 'hurl',
      bru: 'bru',
      yml: 'bruno',
      yaml: 'bruno',
      json: 'insomnia',
    }
    const nextFormat = byExt[ext] ?? detectTextCaseFormat(content)
    setTexts(prev => ({ ...prev, [nextFormat]: content }))
    setFormat(nextFormat)
  }

  const detected = useMemo<TextCaseFormat | null>(
    () => (text.trim() ? detectTextCaseFormat(text) : null),
    [text],
  )
  const detectedMeta = detected
    ? IMPORT_FORMATS.find(item => item.value === detected)
    : null

  const parsed = useMemo(() => {
    if (!text.trim()) return null
    try {
      return { ok: true as const, value: parseTextCaseImport(format, text) }
    } catch (error) {
      return {
        ok: false as const,
        error: error instanceof Error ? error.message : t('cases.textImport.parseFailed'),
      }
    }
  }, [format, text, t])

  const result = parsed?.ok ? parsed.value : null
  const error = parsed && !parsed.ok ? parsed.error : ''
  const totalVerify = result?.requests.reduce((sum, item) => sum + item.verify.length, 0) ?? 0
  const totalExtractors =
    result?.requests.reduce((sum, item) => sum + item.extractors.length, 0) ?? 0
  const allWarnings = result
    ? [
        ...result.warnings,
        ...result.requests.flatMap((item, index) =>
          item.warnings.map(warning =>
            t('cases.textImport.requestWarn', { index: index + 1, name: item.name, warning }),
          ),
        ),
      ]
    : []

  const switchToDetected = () => {
    if (!detected || detected === format) return
    setTexts(prev => ({ ...prev, [detected]: text }))
    setFormat(detected)
  }

  const submit = () => {
    if (!result) return
    onImport(result)
  }

  return (
    <Drawer
      open
      width={720}
      title={t('cases.textImport.title')}
      subtitle={t('cases.textImport.subtitle')}
      onClose={onClose}
    >
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="segmented w-fit">
            {IMPORT_FORMATS.map(item => (
              <button
                key={item.value}
                type="button"
                className={clsx(format === item.value && 'is-active')}
                onClick={() => setFormat(item.value)}
              >
                {item.label}
              </button>
            ))}
          </div>
          <div className="flex items-center gap-1.5">
            <input
              ref={fileRef}
              type="file"
              accept=".http,.rest,.hurl,.bru,.yml,.yaml,.json,text/plain,application/json"
              className="hidden"
              onChange={event => {
                const file = event.target.files?.[0]
                if (file) void handleFile(file)
                event.target.value = ''
              }}
            />
            <button type="button" className="btn btn-xs" onClick={() => fileRef.current?.click()}>
              <IconUpload size={12} stroke={1.8} /> {t('cases.envImport.chooseFile')}
            </button>
            <button type="button" className="btn btn-xs" onClick={() => setText(meta.sample)}>
              <IconClipboardText size={12} stroke={1.8} /> {t('cases.textImport.fillSample')}
            </button>
          </div>
        </div>
        <p className="text-[11px] text-subtle">{meta.hint}</p>

        {detected && detected !== format && detectedMeta ? (
          <div className="flex items-center justify-between gap-2 rounded-[8px] border border-border bg-muted/40 px-2.5 py-2 text-[11px] text-muted-fg">
            <span className="flex items-center gap-1.5">
              <IconWand size={13} stroke={1.8} /> {t('cases.textImport.detectedFormat', { label: detectedMeta.label })}
            </span>
            <button type="button" className="btn btn-xs" onClick={switchToDetected}>
              {t('cases.textImport.switchFormat', { label: detectedMeta.label })}
            </button>
          </div>
        ) : null}

        <textarea
          className="input min-h-[190px] w-full resize-y font-mono text-[11px] leading-relaxed"
          value={text}
          placeholder={meta.sample}
          spellCheck={false}
          onChange={event => setText(event.target.value)}
        />

        {error ? (
          <p className="flex items-start gap-1.5 rounded-[8px] border border-danger/30 bg-danger-soft px-2.5 py-2 text-xs text-danger">
            <IconAlertTriangle size={14} stroke={1.8} className="mt-0.5 shrink-0" /> {error}
          </p>
        ) : null}

        {result ? (
          <div className="flex flex-col gap-2.5">
            <div className="flex flex-wrap items-center gap-2 text-[11px] text-subtle">
              <span className="rounded bg-primary/10 px-1.5 py-0.5 font-medium text-primary">
                {t('cases.textImport.requestCount', { count: result.requests.length })}
              </span>
              {result.variables.length > 0 ? <span>{t('cases.textImport.variableCount', { count: result.variables.length })}</span> : null}
              {totalVerify > 0 ? <span>{t('cases.textImport.assertCount', { count: totalVerify })}</span> : null}
              {totalExtractors > 0 ? <span>{t('cases.textImport.extractorCount', { count: totalExtractors })}</span> : null}
              {allWarnings.length > 0 ? (
                <span className="text-warning">{t('cases.textImport.warningCount', { count: allWarnings.length })}</span>
              ) : null}
            </div>

            {result.variables.length > 0 ? (
              <div className="flex flex-wrap gap-1.5 rounded-[8px] border border-border bg-muted/30 px-2.5 py-2">
                {result.variables.map(variable => (
                  <span
                    key={variable.name}
                    className="rounded bg-card px-1.5 py-0.5 font-mono text-[10px] text-muted-fg"
                    title={`${variable.name} = ${variable.value}`}
                  >
                    {variable.name} = {variable.value}
                  </span>
                ))}
              </div>
            ) : null}

            <div className="flex max-h-[300px] flex-col gap-2 overflow-auto pr-1">
              {result.requests.map((item, index) => (
                <div
                  key={`${item.method}-${item.url}-${index}`}
                  className="flex flex-col gap-1.5 rounded-[10px] border border-border bg-card p-3"
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="rounded bg-primary/10 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-primary">
                      {item.method}
                    </span>
                    <span
                      className="min-w-0 flex-1 truncate font-mono text-[11px] text-foreground"
                      title={item.url}
                    >
                      {item.url}
                    </span>
                    <span className="text-[11px] text-subtle">{item.name}</span>
                  </div>
                  {item.refName ? (
                    <p className="text-[11px] text-subtle">{t('cases.textImport.refName', { name: item.refName })}</p>
                  ) : null}
                  {item.refs.length > 0 ? (
                    <p className="text-[11px] text-subtle">
                      {t('cases.textImport.refs', { names: item.refs.join(t('cases.common.listSeparator')) })}
                    </p>
                  ) : null}
                  {Object.keys(item.headers).length > 0 ? (
                    <p className="text-[11px] text-subtle">
                      {t('cases.textImport.headersCount', { count: Object.keys(item.headers).length })}
                    </p>
                  ) : null}
                  {item.body ? (
                    <pre className="max-h-[100px] overflow-auto whitespace-pre-wrap break-all rounded border border-border bg-muted/40 p-2 font-mono text-[10px] text-muted-fg">
                      {item.body}
                    </pre>
                  ) : null}
                  {item.verify.length > 0 ? (
                    <div className="flex flex-wrap gap-1">
                      {item.verify.map((rule, ruleIndex) => (
                        <span
                          key={ruleIndex}
                          className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-fg"
                          title={rule.description}
                        >
                          {rule.type}
                          {rule.jsonpath ? ` ${rule.jsonpath}` : ''}
                        </span>
                      ))}
                    </div>
                  ) : null}
                  {item.extractors.length > 0 ? (
                    <div className="flex flex-wrap gap-1">
                      {item.extractors.map((extractor, extractorIndex) => (
                        <span
                          key={extractorIndex}
                          className="rounded bg-violet-500/10 px-1.5 py-0.5 font-mono text-[10px] text-violet-600"
                        >
                          {extractor.name} ← {extractor.type}
                        </span>
                      ))}
                    </div>
                  ) : null}
                </div>
              ))}
            </div>

            {allWarnings.length > 0 ? (
              <div className="flex flex-col gap-1">
                {allWarnings.map((warning, index) => (
                  <p key={index} className="flex items-start gap-1.5 text-[11px] text-warning">
                    <IconAlertTriangle size={12} stroke={1.8} className="mt-0.5 shrink-0" />
                    {warning}
                  </p>
                ))}
              </div>
            ) : null}
          </div>
        ) : null}

        <div className="flex items-center justify-end gap-2 border-t border-border pt-3">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!result}
            title={!result ? t('cases.textImport.pasteFirst') : t('cases.curl.generateHint')}
            onClick={submit}
          >
            <IconFileImport size={14} stroke={1.8} />{' '}
            {result ? t('cases.textImport.generate', { count: result.requests.length }) : t('cases.textImport.generateEmpty')}
          </button>
        </div>
      </div>
    </Drawer>
  )
}
