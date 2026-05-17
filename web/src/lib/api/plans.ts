import {
  planService,
  type V1CreatePlanRequest,
  type V1Plan,
  type V1PlanTrigger,
} from './business'
import type * as T from './types'
import { fromWire, toWire, WIRE_PLAN_TRIGGER_MODE } from './wire'

export type PlanStage = T.PlanStage
export type PlanTrigger = T.PlanTrigger
export type Plan = T.Plan
export type PlanInput = T.PlanInput
export type PlanRunBrief = T.PlanRunBrief
export type PlanListResponse = T.PlanListResponse
export type PlanDetailResponse = T.PlanDetailResponse

function planFromWire(plan: V1Plan): T.Plan {
  return {
    ...plan,
    trigger: {
      ...plan.trigger,
      mode: fromWire(WIRE_PLAN_TRIGGER_MODE, plan.trigger?.mode) ?? plan.trigger?.mode,
    },
  } as T.Plan
}

function planToWire(input: PlanInput): V1CreatePlanRequest {
  return {
    ...input,
    trigger: {
      ...input.trigger,
      mode: toWire(WIRE_PLAN_TRIGGER_MODE, input.trigger.mode) as V1PlanTrigger['mode'],
    },
  } as V1CreatePlanRequest
}

export const planApi = {
  listPlans: () =>
    planService
      .listPlans()
      .then(res => ({ ...res, plans: res.plans?.map(planFromWire) })) as Promise<T.PlanListResponse>,
  createPlan: (input: PlanInput) =>
    planService
      .createPlan({ body: planToWire(input) })
      .then(res => ({ ...res, plan: res.plan && planFromWire(res.plan) })) as Promise<{ plan: T.Plan }>,
  getPlan: (id: string) =>
    planService
      .getPlan({ id })
      .then(res => ({ ...res, plan: res.plan && planFromWire(res.plan) })) as Promise<T.PlanDetailResponse>,
  updatePlan: (id: string, input: PlanInput) =>
    planService
      .updatePlan({ id, body: planToWire(input) })
      .then(res => ({ ...res, plan: res.plan && planFromWire(res.plan) })) as Promise<{ plan: T.Plan }>,
  deletePlan: (id: string) => planService.deletePlan({ id }),
  runPlan: (id: string) => planService.runPlan({ id, body: {} }),
  stopPlan: (id: string) => planService.stopPlan({ id, body: {} }),
}
