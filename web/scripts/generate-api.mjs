#!/usr/bin/env node
/**
 * 前端接口类型与客户端生成脚本
 *
 * 链路只有一条：control / business 两份 swagger → kamalyes/openapi-generator-ts-cli → 按域拆分的
 * typed client（apis / models）。后端改字段重新执行 `make web-api` 即可，手写类型不再是来源。
 *
 * [EN] Single source pipeline: control / business swagger → kamalyes/openapi-generator-ts-cli →
 * [EN] per-domain typed clients (apis/models). Run `make web-api` after changing the backend contract.
 */
import { execFileSync } from 'node:child_process'
import { createRequire } from 'node:module'
import {
  existsSync,
  lstatSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
} from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const scriptDir = dirname(fileURLToPath(import.meta.url))
const webDir = resolve(scriptDir, '..')
const repoDir = resolve(webDir, '..')
const pbDir = join(repoDir, 'pb')
const generatedRoot = join(webDir, 'src', 'lib', 'api', 'generated')
const checkMode = process.argv.includes('--check')
const require = createRequire(import.meta.url)

const domains = [
  { name: 'control', swagger: 'control.swagger.yaml' },
  { name: 'business', swagger: 'business.swagger.yaml' },
]

function resolveGenerator() {
  try {
    return require.resolve('openapi-generator-ts-cli/dist/cli.js')
  } catch {
    throw new Error(
      '找不到 openapi-generator-ts-cli：请先在 web 目录执行 pnpm install（依赖来自 github:kamalyes/openapi-generator-ts-cli#dist）',
    )
  }
}

function listFiles(dir, base = dir) {
  if (!existsSync(dir)) return []
  const entries = []
  for (const item of readdirSync(dir, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
    const full = join(dir, item.name)
    if (item.isDirectory()) entries.push(...listFiles(full, base))
    else if (item.isFile()) entries.push(relative(base, full))
  }
  return entries
}

function sameDirectories(a, b) {
  const filesA = listFiles(a)
  const filesB = listFiles(b)
  if (filesA.length !== filesB.length) return false
  for (let i = 0; i < filesA.length; i += 1) {
    if (filesA[i] !== filesB[i]) return false
    if (readFileSync(join(a, filesA[i]), 'utf8') !== readFileSync(join(b, filesB[i]), 'utf8')) {
      return false
    }
  }
  return true
}

function generate(cliPath, swaggerPath, outputDir) {
  execFileSync(
    process.execPath,
    [
      cliPath,
      'generate',
      '--input',
      swaggerPath,
      '--output',
      outputDir,
      '--clean',
      '--method-style',
      'object',
      '--strip-operation-prefix',
    ],
    { cwd: webDir, stdio: 'inherit' },
  )
}

const cliPath = resolveGenerator()
const tmp = mkdtempSync(join(tmpdir(), 'go-stress-api-'))
try {
  for (const domain of domains) {
    const swaggerPath = join(pbDir, domain.swagger)
    const target = join(generatedRoot, domain.name)
    if (checkMode) {
      const generated = join(tmp, domain.name)
      generate(cliPath, swaggerPath, generated)
      if (!existsSync(target) || !lstatSync(target).isDirectory() || !sameDirectories(target, generated)) {
        console.error(`✗ ${target} 与 swagger 不一致，请执行 make web-api | out of date`)
        process.exitCode = 1
      }
      continue
    }
    generate(cliPath, swaggerPath, target)
  }
  if (!checkMode && process.exitCode !== 1) {
    console.log('✅ 已生成 control / business typed client')
  }
} finally {
  rmSync(tmp, { recursive: true, force: true })
}
