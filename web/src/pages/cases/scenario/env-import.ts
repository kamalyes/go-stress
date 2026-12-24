/**
 * 环境变量解析：.env、Postman / Insomnia / Hoppscotch 环境 JSON、Bruno 环境 .bru
 *
 * 独立成纯函数模块，便于单测；抽屉组件只负责文件选择、预览与合并。
 *
 * [EN] Pure parsers for importing environment variables from common API client formats.
 */
import type { V1FlowVariable } from '@/lib/api/business'
import { translate } from '@/lib/i18n'

export type EnvImportFormat = 'env' | 'postman' | 'bruno' | 'insomnia' | 'hoppscotch' | 'json'

export interface ParsedEnvImport {
  format: EnvImportFormat
  label: string
  variables: V1FlowVariable[]
  secrets: string[]
  warnings: string[]
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value)
}

function toVarValue(value: unknown): string {
  if (typeof value === 'string') return value
  if (value === null || value === undefined) return ''
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  return JSON.stringify(value)
}

function normalizeImportedValue(value: string, format: EnvImportFormat): string {
  if (format === 'postman' || format === 'bruno') {
    return value.replace(/\{\{\s*([A-Za-z_][\w.-]*)\s*\}\}/g, (match, name: string) => {
      if (name.startsWith('.') || name.startsWith('process.env.')) return match
      return `{{.${name}}}`
    })
  }
  if (format === 'hoppscotch') {
    return value.replace(/<<\s*([A-Za-z_][\w.-]*)\s*>>/g, '{{.$1}}')
  }
  if (format === 'insomnia') {
    return value.replace(/\{\{\s*_\.([A-Za-z_][\w.-]*)\s*\}\}/g, '{{.$1}}')
  }
  return value
}

function finalize(
  format: EnvImportFormat,
  label: string,
  variables: V1FlowVariable[],
  secrets: string[],
  warnings: string[],
): ParsedEnvImport {
  const normalized = variables
    .filter(item => item.name)
    .map(item => ({
      name: item.name,
      value: normalizeImportedValue(String(item.value ?? ''), format),
    }))
  return { format, label, variables: normalized, secrets, warnings }
}

function parseDotenv(text: string): ParsedEnvImport {
  const variables: V1FlowVariable[] = []
  const warnings: string[] = []
  for (const rawLine of text.split(/\r?\n/)) {
    let line = rawLine.trim()
    if (!line || line.startsWith('#')) continue
    if (line.startsWith('export ')) line = line.slice(7).trim()
    const index = line.indexOf('=')
    if (index < 0) continue
    const key = line.slice(0, index).trim()
    if (!key || !/^[A-Za-z_][A-Za-z0-9_.-]*$/.test(key)) {
      warnings.push(translate('cases.envImport.warnSkippedVar', { name: key || rawLine.trim() }))
      continue
    }
    let value = line.slice(index + 1).trim()
    if (value.startsWith('"') && value.endsWith('"') && value.length >= 2) {
      value = value
        .slice(1, -1)
        .replace(/\\n/g, '\n')
        .replace(/\\r/g, '\r')
        .replace(/\\t/g, '\t')
        .replace(/\\"/g, '"')
        .replace(/\\\\/g, '\\')
    } else if (value.startsWith("'") && value.endsWith("'") && value.length >= 2) {
      value = value.slice(1, -1)
    } else {
      const commentIndex = value.search(/\s+#/)
      if (commentIndex >= 0) value = value.slice(0, commentIndex).trim()
    }
    variables.push({ name: key, value })
  }
  if (variables.length === 0) throw new Error(translate('cases.envImport.errNoKv'))
  return finalize('env', '.env', variables, [], warnings)
}

function parseBrunoEnv(text: string): ParsedEnvImport {
  const variables: V1FlowVariable[] = []
  const secretNames: string[] = []
  const warnings: string[] = []
  let mode: 'vars' | 'secret' | null = null

  const addVarsLine = (rawLine: string) => {
    const line = rawLine.trim()
    if (!line || line.startsWith('#')) return
    const index = line.indexOf(':')
    if (index < 0) return
    const key = line.slice(0, index).trim()
    if (!key) return
    let value = line.slice(index + 1).trim()
    if (
      (value.startsWith('"') && value.endsWith('"')) ||
      (value.startsWith("'") && value.endsWith("'"))
    ) {
      value = value.slice(1, -1)
    }
    variables.push({ name: key, value })
  }
  const addSecrets = (body: string) => {
    for (const rawName of body.split(/[\s,]+/)) {
      const name = rawName.replace(/^["']|["']$/g, '').trim()
      if (name && !secretNames.includes(name)) secretNames.push(name)
    }
  }

  for (const rawLine of text.split(/\r?\n/)) {
    const line = rawLine.trim()
    if (!line || line.startsWith('#')) continue
    if (mode === 'vars') {
      if (line.startsWith('}')) {
        mode = null
        continue
      }
      addVarsLine(line)
      continue
    }
    if (mode === 'secret') {
      if (line.includes(']')) {
        addSecrets(line.slice(0, line.indexOf(']')))
        mode = null
        continue
      }
      addSecrets(line)
      continue
    }
    if (/^vars\s*\{\s*$/.test(line)) {
      mode = 'vars'
      continue
    }
    if (/^vars:secret\s*\[\s*$/.test(line)) {
      mode = 'secret'
      continue
    }
    const singleVars = /^vars\s*\{\s*(.*?)\s*\}$/.exec(line)
    if (singleVars) {
      for (const part of singleVars[1].split(',')) addVarsLine(part)
      continue
    }
    const singleSecret = /^vars:secret\s*\[\s*(.*?)\s*\]$/.exec(line)
    if (singleSecret) addSecrets(singleSecret[1])
  }

  const existing = new Set(variables.map(item => item.name))
  for (const name of secretNames) {
    if (!existing.has(name)) variables.push({ name, value: '' })
  }
  if (variables.length === 0) throw new Error(translate('cases.envImport.errBrunoNoVars'))
  if (secretNames.length > 0) {
    warnings.push(
      translate('cases.envImport.warnBrunoSecrets', {
        names: secretNames.join(translate('cases.common.listSeparator')),
      }),
    )
  }
  return finalize('bruno', translate('cases.envImport.label.bruno'), variables, secretNames, warnings)
}

function parseHoppscotchVariables(
  list: unknown[],
): { variables: V1FlowVariable[]; secrets: string[] } {
  const variables: V1FlowVariable[] = []
  const secrets: string[] = []
  for (const item of list) {
    if (!isRecord(item)) continue
    const key = String(item.key ?? item.name ?? '').trim()
    if (!key) continue
    if (item.enabled === false) continue
    variables.push({ name: key, value: toVarValue(item.value) })
    if (item.secret === true) secrets.push(key)
  }
  return { variables, secrets }
}

function parseEnvJson(parsed: unknown): ParsedEnvImport {
  if (Array.isArray(parsed)) {
    // Hoppscotch 可能导出变量数组，或导出多个环境对象
    const envObjects = parsed.filter(
      item => isRecord(item) && Array.isArray(item.variables),
    ) as Array<Record<string, unknown>>
    if (envObjects.length > 0) {
      const variables: V1FlowVariable[] = []
      const secrets: string[] = []
      for (const env of envObjects) {
        const result = parseHoppscotchVariables(env.variables as unknown[])
        variables.push(...result.variables)
        secrets.push(...result.secrets)
      }
      if (variables.length === 0) throw new Error(translate('cases.envImport.errHoppscotchEmpty'))
      return finalize('hoppscotch', translate('cases.envImport.label.hoppscotchJson'), variables, secrets, [])
    }
    const { variables, secrets } = parseHoppscotchVariables(parsed)
    if (variables.length === 0) throw new Error(translate('cases.envImport.errJsonArrayEmpty'))
    return finalize('hoppscotch', translate('cases.envImport.label.variableArray'), variables, secrets, [])
  }

  if (!isRecord(parsed)) throw new Error(translate('cases.envImport.errNotObjectOrArray'))

  // Postman 环境：{ name, values: [{ key, value, enabled, type }] }
  if (Array.isArray(parsed.values)) {
    const variables: V1FlowVariable[] = []
    const secrets: string[] = []
    for (const item of parsed.values) {
      if (!isRecord(item)) continue
      const key = String(item.key ?? '').trim()
      if (!key || item.enabled === false) continue
      variables.push({ name: key, value: toVarValue(item.value) })
      if (item.type === 'secret') secrets.push(key)
    }
    if (variables.length === 0) throw new Error(translate('cases.envImport.errPostmanEmpty'))
    const warnings =
      secrets.length > 0
        ? [
            translate('cases.envImport.warnPostmanSecrets', {
              names: secrets.join(translate('cases.common.listSeparator')),
            }),
          ]
        : []
    return finalize('postman', translate('cases.envImport.label.postmanJson'), variables, secrets, warnings)
  }

  // Hoppscotch 环境：{ v, name, variables: [{ key, value, secret }] }
  if (Array.isArray(parsed.variables)) {
    const { variables, secrets } = parseHoppscotchVariables(parsed.variables)
    if (variables.length === 0) throw new Error(translate('cases.envImport.errHoppscotchEmpty'))
    return finalize('hoppscotch', translate('cases.envImport.label.hoppscotchJson'), variables, secrets, [])
  }

  // Insomnia 完整导出：{ resources: [{ _type: 'environment', data: {...} }] }
  if (Array.isArray(parsed.resources)) {
    const environments = parsed.resources.filter(
      item => isRecord(item) && item._type === 'environment' && isRecord(item.data),
    ) as Array<Record<string, unknown>>
    if (environments.length === 0) throw new Error(translate('cases.envImport.errInsomniaNoEnv'))
    const variables: V1FlowVariable[] = []
    for (const env of environments) {
      for (const [key, value] of Object.entries(env.data as Record<string, unknown>)) {
        if (!key.trim()) continue
        variables.push({ name: key.trim(), value: toVarValue(value) })
      }
    }
    return finalize('insomnia', translate('cases.envImport.label.insomniaJson'), variables, [], [])
  }

  // Insomnia 单个环境：{ _type: 'environment', name, data: {...} }
  if (parsed._type === 'environment' && isRecord(parsed.data)) {
    const variables: V1FlowVariable[] = []
    for (const [key, value] of Object.entries(parsed.data)) {
      if (!key.trim()) continue
      variables.push({ name: key.trim(), value: toVarValue(value) })
    }
    if (variables.length === 0) throw new Error(translate('cases.envImport.errInsomniaEmpty'))
    const name =
      typeof parsed.name === 'string' && parsed.name
        ? translate('cases.envImport.label.insomniaEnv', { name: parsed.name })
        : translate('cases.envImport.label.insomniaJson')
    return finalize('insomnia', name, variables, [], [])
  }

  // 普通 JSON 变量对象：{ baseUrl: 'https://...', token: '...' }
  const variables: V1FlowVariable[] = []
  for (const [key, value] of Object.entries(parsed)) {
    if (!key.trim() || key.startsWith('_')) continue
    variables.push({ name: key.trim(), value: toVarValue(value) })
  }
  if (variables.length === 0) throw new Error(translate('cases.envImport.errJsonEmpty'))
  return finalize('json', translate('cases.envImport.label.jsonObject'), variables, [], [])
}

export function parseEnvImport(input: string): ParsedEnvImport {
  const text = input.replace(/^\uFEFF/, '').trim()
  if (!text) throw new Error(translate('cases.envImport.errEmpty'))
  if (text.startsWith('{') || text.startsWith('[')) {
    try {
      return parseEnvJson(JSON.parse(text) as unknown)
    } catch (error) {
      if (error instanceof SyntaxError) throw new Error(translate('cases.envImport.errJsonParse', { message: error.message }))
      throw error
    }
  }
  if (/^\s*vars(?::secret)?\s*[\[{]/m.test(text)) return parseBrunoEnv(text)
  return parseDotenv(text)
}
