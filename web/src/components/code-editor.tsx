import CodeMirror from '@uiw/react-codemirror'
import { json } from '@codemirror/lang-json'
import { yaml } from '@codemirror/lang-yaml'
import { IconAlignLeft, IconCopy } from '@tabler/icons-react'
import yamlLib from 'js-yaml'
import { toast } from 'sonner'
import { copyText } from '@/lib/clipboard'
import { translate, useI18n } from '@/lib/i18n'

/** 配置编辑器：YAML / JSON / XML，随语言切换高亮，顶部带语言标识与格式化 */

export type ConfigLanguage = 'yaml' | 'json' | 'xml' | 'text'

const LANGUAGE_LABEL: Record<ConfigLanguage, string> = {
  yaml: 'YAML',
  json: 'JSON',
  xml: 'XML',
  text: 'TEXT',
}

function escapeXmlText(value: string): string {
  return value.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}

function escapeXmlAttr(value: string): string {
  return escapeXmlText(value).replace(/"/g, '&quot;')
}

/** 浏览器内置 DOMParser 校验并重排 XML，不额外引入解析依赖 */
function formatXml(raw: string): string {
  const doc = new DOMParser().parseFromString(raw, 'application/xml')
  const error = doc.querySelector('parsererror')
  if (error) throw new Error(error.textContent?.trim() || translate('components.codeEditor.invalidXml'))
  const serialize = (node: Node, depth: number): string => {
    const pad = '  '.repeat(depth)
    if (node.nodeType === Node.ELEMENT_NODE) {
      const el = node as Element
      const attrs = Array.from(el.attributes)
        .map(attr => ` ${attr.name}="${escapeXmlAttr(attr.value)}"`)
        .join('')
      const children = Array.from(el.childNodes).filter(child => {
        if (child.nodeType === Node.TEXT_NODE) return Boolean(child.textContent?.trim())
        return true
      })
      if (children.length === 0) return `${pad}<${el.tagName}${attrs}/>`
      if (children.length === 1 && children[0].nodeType === Node.TEXT_NODE) {
        return `${pad}<${el.tagName}${attrs}>${escapeXmlText(children[0].textContent?.trim() ?? '')}</${el.tagName}>`
      }
      const inner = children.map(child => serialize(child, depth + 1)).join('\n')
      return `${pad}<${el.tagName}${attrs}>\n${inner}\n${pad}</${el.tagName}>`
    }
    if (node.nodeType === Node.COMMENT_NODE) return `${pad}<!--${node.textContent ?? ''}-->`
    if (node.nodeType === Node.CDATA_SECTION_NODE) {
      return `${pad}<![CDATA[${node.textContent ?? ''}]]>`
    }
    return `${pad}${new XMLSerializer().serializeToString(node)}`
  }
  return Array.from(doc.childNodes)
    .filter(child => !(child.nodeType === Node.TEXT_NODE && !child.textContent?.trim()))
    .map(child => serialize(child, 0))
    .join('\n')
}

export function ConfigEditor({
  value,
  language,
  onChange,
  height = '320px',
}: {
  value: string
  language: ConfigLanguage
  onChange: (value: string) => void
  /** 编辑器高度：用例库这类整页编辑给更高的可视区域 */
  height?: string
}) {
  const { t } = useI18n()
  const label = LANGUAGE_LABEL[language]
  const canFormat = language !== 'text'

  const format = () => {
    const raw = value.trim()
    if (!raw) {
      toast.info(t('components.codeEditor.emptyContent'))
      return
    }
    try {
      let formatted = value
      if (language === 'json') {
        formatted = JSON.stringify(JSON.parse(raw), null, 2)
      } else if (language === 'yaml') {
        formatted = yamlLib.dump(yamlLib.load(raw), { indent: 2, lineWidth: 120, noRefs: true }).trimEnd()
      } else if (language === 'xml') {
        formatted = formatXml(raw)
      }
      if (formatted !== value) onChange(formatted)
      toast.success(t('components.codeEditor.formatted', { lang: label }))
    } catch (error) {
      toast.error(t('components.codeEditor.parseFailed', { lang: label }), {
        description: error instanceof Error ? error.message : String(error),
      })
    }
  }

  return (
    <div
      className="code-editor"
      onKeyDown={event => {
        if (!canFormat) return
        if (event.altKey && event.shiftKey && event.key.toLowerCase() === 'f') {
          event.preventDefault()
          event.stopPropagation()
          format()
        }
      }}
    >
      <div className="code-editor-bar">
        <span className="code-editor-lang">
          <span className="code-editor-code">Code</span>
          <span className="code-editor-lang-name">{label}</span>
        </span>
        <span className="code-editor-actions">
          {canFormat ? (
            <button
              type="button"
              className="code-editor-action"
              title={t('components.codeEditor.formatTitle', { lang: label })}
              onClick={format}
            >
              <IconAlignLeft size={12} stroke={1.9} /> {t('components.codeEditor.format')}
            </button>
          ) : (
            <span className="code-editor-hint">{t('components.codeEditor.plainText')}</span>
          )}
          <button
            type="button"
            className="code-editor-action"
            title={t('components.codeEditor.copyAll')}
            onClick={() => void copyText(value, t('components.codeEditor.copied', { lang: label }))}
          >
            <IconCopy size={12} stroke={1.9} /> {t('components.common.copy')}
          </button>
        </span>
      </div>
      <CodeMirror
        value={value}
        height={height}
        extensions={[language === 'yaml' ? yaml() : language === 'json' ? json() : []]}
        onChange={onChange}
        basicSetup={{
          lineNumbers: true,
          foldGutter: true,
          highlightActiveLine: true,
          highlightActiveLineGutter: false,
          autocompletion: false,
        }}
      />
    </div>
  )
}
