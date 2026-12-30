import assert from 'node:assert/strict'
import test from 'node:test'
import { showRequestBody, plannedRequestCount, requestBudget } from '../src/lib/task-request.ts'
import { planLoadShape } from '../src/pages/quick-start/load-shapes.ts'

test('hidden request bodies are excluded without affecting other protocols', () => {
  for (const method of ['GET', 'DELETE']) assert.equal(showRequestBody('http', method), false)
  for (const method of ['POST', 'PUT', 'PATCH']) assert.equal(showRequestBody('http', method), true)
  assert.equal(showRequestBody('redis', 'SET'), false)
  assert.equal(showRequestBody('kafka', 'GET'), true)
})

test('count-based tasks show the total instead of an estimated duration', () => {
  const config = { concurrency: 4, requests: 10, duration: 0 }
  assert.deepEqual(plannedRequestCount(JSON.stringify(config)), { concurrency: 4, requests: 10, total: 40 })
  for (const extra of [{ duration: 15 }, { advanced: { stages: [{}] } }, { requests: 0 }, { requests: 0.5 }]) {
    assert.equal(plannedRequestCount(JSON.stringify({ ...config, ...extra })), null)
  }
  assert.equal(plannedRequestCount('invalid'), null)
})

test('the stepped profile keeps five one-minute stages as concurrency changes', () => {
  const plan = planLoadShape('step', 200, 102)
  assert.equal(plan.durationSeconds, 300)
  assert.equal(plan.advanced.max_concurrency, 200)
  assert.deepEqual(plan.advanced.stages.map(s => s.target_qps), [13, 25, 50, 100, 200])
})

test('request totals use concurrency once, regardless of the number of nodes', () => {
  assert.deepEqual(requestBudget(2, 4), { requests: 4, concurrency: 2, total: 8 })
  assert.equal(requestBudget(0, 4), null)
  assert.equal(requestBudget(2, Number.MAX_SAFE_INTEGER), null)
})
