import { recordService } from './business'
import type * as T from './types'
import { required } from './transport'

export const recordApi = {
  recordStatus: () => recordService.recordStatus().then(res => res.status as T.RecordStatus),
  startRecord: () => recordService.recordStart({ body: {} }).then(res => res.status as T.RecordStatus),
  stopRecord: () => recordService.recordStop({ body: {} }).then(res => res.status as T.RecordStatus),
  clearRecord: () => recordService.recordClear({ body: {} }).then(res => res.status as T.RecordStatus),
  recordSnapshot: () => recordService.recordSnapshot().then(res => res.har ?? ''),
  recordEntryDetail: (seq: number) =>
    recordService
      .recordEntry({ seq })
      .then(res => required(res.entry, 'api.entity.record') as T.RecordEntryDetail),
  deleteRecordEntry: (seq: number) =>
    recordService.recordEntryDelete({ seq }).then(res => res.status as T.RecordStatus),
  recordCA: () =>
    recordService.recordCA().then(res => ({ pem: res.pem ?? '', filename: res.filename ?? '' })),
}

export type { RecordEntryView, RecordEntryDetail, RecordStatus } from './types'
