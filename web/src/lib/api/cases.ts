import {
  caseService,
  type CaseServiceAddCaseStepsBody,
  type CaseServiceCommitCaseBody,
  type CaseServiceDebugCaseBody,
  type CaseServiceSaveCaseFromDebugBody,
  type CaseServiceSaveCaseScenarioBody,
  type CaseServiceUpdateCaseBody,
  type V1CasePreview,
  type V1CreateCaseFromDefsRequest,
  type V1CreateCaseRequest,
  type V1CreateSwaggerScheduleRequest,
  type V1ImportCasesGitRequest,
  type V1ImportCasesPostmanRequest,
  type V1ImportCasesSwaggerRequest,
  type V1ImportCasesZipRequest,
} from './business'
import { fileToBase64 } from './transport'
import type * as T from './types'

function preview(res: V1CasePreview): T.CasePreview {
  return {
    ...res,
    thresholds: res.thresholds
      ? Object.fromEntries(Object.entries(res.thresholds).map(([k, v]) => [k, v.values ?? []]))
      : null,
  } as unknown as T.CasePreview
}

export const caseApi = {
  listCases: () => caseService.listCases() as Promise<T.CaseListResponse>,
  createCase: (input: V1CreateCaseRequest) =>
    caseService.createCase({ body: input }) as Promise<{ case: T.CaseItem }>,
  createCaseFromDefs: (input: V1CreateCaseFromDefsRequest) =>
    caseService.createCaseFromDefs({ body: input }) as Promise<{ case: T.CaseItem; apis: number }>,
  addCaseSteps: (caseId: string, input: { steps: T.CaseStepInput[]; link_depends?: boolean; message?: string }) =>
    caseService.addCaseSteps({ caseId, body: input as CaseServiceAddCaseStepsBody }).then(res => ({
      ...res,
      revision: res.revision?.seq ?? 0,
    })) as Promise<{ case: T.CaseItem; revision: number; added: string[] }>,
  getCase: (caseId: string) => caseService.getCase({ caseId }) as Promise<T.CaseDetailResponse>,
  saveCase: (caseId: string, input: V1CreateCaseRequest) =>
    caseService.updateCase({ caseId, body: input as CaseServiceUpdateCaseBody }) as Promise<{ case: T.CaseItem }>,
  deleteCase: (caseId: string) => caseService.deleteCase({ caseId }),
  batchDeleteCases: (ids: string[]) =>
    caseService.batchDeleteCases({ body: { ids } }) as Promise<T.CaseBatchResult>,
  batchMoveCases: (ids: string[], folder_id: string) =>
    caseService.batchMoveCases({ body: { ids, folder_id } }) as Promise<T.CaseBatchResult>,
  saveCaseFromDebug: (caseId: string, input: CaseServiceSaveCaseFromDebugBody) =>
    caseService.saveCaseFromDebug({ caseId, body: input }) as Promise<{ case: T.CaseItem }>,
  commitCase: (caseId: string, input: CaseServiceCommitCaseBody) =>
    caseService.commitCase({ caseId, body: input }) as Promise<{ case: T.CaseItem; revision: T.CaseRevision }>,
  caseRevisions: (caseId: string) =>
    caseService.listCaseRevisions({ caseId }) as Promise<{ revisions: T.CaseRevision[] | null }>,
  caseDiff: (caseId: string, from: number, to = 0) =>
    caseService.diffCase({ caseId, from, to }) as Promise<{ diff: string; from: number; to: number }>,
  revertCase: (caseId: string, seq: number, message = '') =>
    caseService.revertCase({ caseId, body: { seq, message } }) as Promise<{
      case: T.CaseItem
      revision: T.CaseRevision
    }>,
  previewCase: (caseId: string) => caseService.previewCase({ caseId }).then(preview),
  debugCase: (caseId: string, input: CaseServiceDebugCaseBody = {}) =>
    caseService.debugCase({ caseId, body: input }) as Promise<T.CaseDebugResult>,
  validateCase: (caseId: string) =>
    caseService.validateCase({ caseId, body: {} }) as Promise<T.CaseValidation>,
  runCase: (
    caseId: string,
    options: { concurrency?: number; duration_seconds?: number; requests?: number; start?: boolean; api_name?: string } = {},
  ) =>
    caseService.runCase({ caseId, body: options }) as Promise<{
      case_id: string
      task_id: string
      started: boolean
      warning?: string
    }>,
  importCasesZip: async (
    file: File,
    options: { folder?: string; folder_id?: string; tags?: string } = {},
  ): Promise<T.CaseImportResult> => {
    const body: V1ImportCasesZipRequest = {
      file: await fileToBase64(file),
      filename: file.name,
      folder: options.folder || undefined,
      folder_id: options.folder_id || undefined,
      tags: options.tags
        ? options.tags
            .split(/[,，;\s]+/)
            .map(tag => tag.trim())
            .filter(Boolean)
        : [],
    }
    return caseService.importCasesZip({ body }) as Promise<T.CaseImportResult>
  },
  importCasesGit: (input: V1ImportCasesGitRequest) =>
    caseService.importCasesGit({ body: input }) as Promise<T.CaseImportResult>,
  importCaseSwagger: async (input: {
    file?: File
    source?: string
    base_url?: string
    filter?: string
    name?: string
    folder_id?: string
    tags?: string[]
    interval_minutes?: number
    order?: number[]
    variables?: Record<string, string>
    target?: 'case' | 'definition'
    mode?: 'overwrite' | 'skip'
  }): Promise<T.SwaggerImportResult> => {
    const body: V1ImportCasesSwaggerRequest = {
      ...input,
      file: input.file ? await fileToBase64(input.file) : undefined,
    }
    return caseService.importCasesSwagger({ body }) as Promise<T.SwaggerImportResult>
  },
  importCasePostman: async (input: {
    file?: File
    source?: string
    base_url?: string
    filter?: string
    name?: string
    folder_id?: string
    tags?: string[]
    order?: number[]
    variables?: Record<string, string>
    target?: 'case' | 'definition'
    mode?: 'overwrite' | 'skip'
  }): Promise<T.PostmanImportResult> => {
    const body: V1ImportCasesPostmanRequest = {
      ...input,
      file: input.file ? await fileToBase64(input.file) : undefined,
    }
    return caseService.importCasesPostman({ body }) as Promise<T.PostmanImportResult>
  },
  listSwaggerSchedules: () =>
    caseService.listSwaggerSchedules() as Promise<{ schedules: T.SwaggerSchedule[] | null }>,
  createSwaggerSchedule: (input: V1CreateSwaggerScheduleRequest) =>
    caseService.createSwaggerSchedule({ body: input }) as Promise<{ schedule: T.SwaggerSchedule }>,
  deleteSwaggerSchedule: (scheduleId: string) => caseService.deleteSwaggerSchedule({ scheduleId }),
  syncSwaggerSchedule: (scheduleId: string) =>
    caseService.syncSwaggerSchedule({ scheduleId, body: {} }) as Promise<{ schedule: T.SwaggerSchedule }>,
  caseReferences: (caseId: string) =>
    caseService.listCaseReferences({ caseId }) as Promise<{ references: T.CaseReference[] | null }>,
  caseRuns: (caseId: string) =>
    caseService.listCaseRuns({ caseId }) as Promise<{ runs: T.CaseRunRecord[] | null }>,
  createCaseFromRun: (taskId: string, name = '') =>
    caseService.createCaseFromRun({ body: { task_id: taskId, name } }) as Promise<{ case: T.CaseItem }>,
  caseSyncPreview: (caseId: string, api: string) =>
    caseService.previewCaseSync({ caseId, api }) as Promise<{
      diff: string
      api: string
      definition_name?: string
      definition_version?: number
    }>,
  caseSyncApply: (caseId: string, api: string) =>
    caseService.syncCaseAPI({ caseId, body: { api } }) as Promise<{ case: T.CaseItem; diff: string }>,
  saveCaseScenario: (
    caseId: string,
    input: { steps: T.ScenarioStepInput[]; message?: string; link_depends?: boolean },
  ) =>
    caseService
      .saveCaseScenario({ caseId, body: input as CaseServiceSaveCaseScenarioBody })
      .then(res => ({ ...res, revision: res.revision?.seq ?? 0 })) as Promise<{ case: T.CaseItem; revision: number }>,
  listCaseSnapshots: () =>
    caseService.listCaseSnapshots() as Promise<T.CaseSnapshotListResponse>,
  diffCaseSnapshot: (snapshotId: string) =>
    caseService.diffCaseSnapshot({ snapshotId }) as Promise<{
      changes: T.CaseSnapshotChange[] | null
      total: number
    }>,
  restoreCaseSnapshot: (snapshotId: string) =>
    caseService.restoreCaseSnapshot({ snapshotId, body: {} }),
}
