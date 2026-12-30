import assert from 'node:assert/strict'
import test from 'node:test'
import { NAV, resolvePage } from '../src/lib/navigation.ts'
import { planReturnPath, planTaskPath } from '../src/lib/plan-navigation.ts'
import en from '../src/lib/i18n/en.ts'
import zhCN from '../src/lib/i18n/zh-CN.ts'
import zhTW from '../src/lib/i18n/zh-TW.ts'

test('each internal entry resolves to its own section with translated headings', () => {
  for (const section of NAV.flatMap(group => group.sections)) {
    for (const page of section.pages) {
      if (page.external) {
        assert.equal(resolvePage(page.path), undefined)
        continue
      }
      for (const path of [page.path, ...Object.keys(page.details ?? {})]) {
        const current = resolvePage(path.replace(/:[^/]+/g, 'sample'))
        assert.equal(current?.page, page, path)
        assert.equal(current.section, section, path)
        for (const messages of [en, zhCN, zhTW]) {
          for (const key of [section.labelKey, page.labelKey, `page.${current.key}.title`, `page.${current.key}.subtitle`]) {
            assert.ok(messages[key], key)
          }
        }
      }
    }
  }
})

test('specific routes win over IDs and invalid links have no active page', () => {
  for (const [path, key, parent] of [
    ['/plans/new', 'plansNew', '/plans'],
    ['/plans/123', 'planDetail', '/plans'],
    ['/tasks/123/', 'taskDetail', '/runs'],
    ['/slaves/abc', 'slaveDetail', '/nodes'],
    ['/cases/abc/debug', 'caseDebug', '/cases'],
  ]) {
    const current = resolvePage(path)
    assert.equal(current?.key, key, path)
    assert.equal(current.page.path, parent, path)
  }
  for (const path of ['/unknown', '/cases/abc', '/plans/1/invalid', '/tasks/']) {
    assert.equal(resolvePage(path), undefined, path)
  }
})

test('lazy language packs cover the same keys as the default language', () => {
  const keys = Object.keys(zhCN).sort()
  assert.deepEqual(Object.keys(en).sort(), keys)
  assert.deepEqual(Object.keys(zhTW).sort(), keys)
})

test('plan task links preserve their source tab and limit return paths to plan details', () => {
  for (const tab of ['overview', 'runs']) {
    const url = new URL(planTaskPath('123-1', 'plan_abc', tab), 'http://localhost')
    assert.equal(url.pathname, '/tasks/123-1')
    assert.equal(planReturnPath(url.searchParams), tab === 'runs' ? '/plans/plan_abc?tab=runs' : '/plans/plan_abc')
  }
  for (const planId of ['', '..', '../runs', '//example.org']) {
    assert.equal(planReturnPath(new URLSearchParams({ planId })), null)
  }
})
