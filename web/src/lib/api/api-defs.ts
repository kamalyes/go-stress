import {
  apiDefService,
  type V1ApiDefExtractor,
  type V1ApiDefinition,
  type V1CreateApiDefRequest,
} from './business'
import type * as T from './types'
import {
  fromWire,
  toWire,
  WIRE_API_DEF_AUTH_TYPE,
  WIRE_API_DEF_BODY_TYPE,
  WIRE_API_DEF_EXTRACTOR_SOURCE,
  WIRE_API_DEF_EXTRACTOR_TYPE,
  WIRE_API_DEF_STATUS,
  WIRE_API_DEF_VERIFY_TYPE,
  WIRE_PROTOCOL,
} from './wire'

export type APIDefinition = T.APIDefinition
export type APIDefInput = T.APIDefInput
export type APIDefKV = T.APIDefKV
export type APIDefAuth = T.APIDefAuth
export type DefReference = T.DefReference
export type VerifyRule = T.VerifyRule
export type APIDefListResponse = {
  definitions: T.APIDefinition[] | null
  total: number
}

function toWirePayload(input: APIDefInput): V1CreateApiDefRequest {
  return {
    ...input,
    status: toWire(WIRE_API_DEF_STATUS, input.status) as V1ApiDefinition['status'],
    body_type: toWire(WIRE_API_DEF_BODY_TYPE, input.body_type) as V1ApiDefinition['body_type'],
    auth_type: toWire(WIRE_API_DEF_AUTH_TYPE, input.auth_type) as V1ApiDefinition['auth_type'],
    verify: input.verify?.map(rule => ({
      ...rule,
      type: toWire(WIRE_API_DEF_VERIFY_TYPE, rule.type) as never,
    })),
    extractors: input.extractors?.map(item => {
      const extractor = item as { source?: string; type?: string }
      return {
        ...extractor,
        source: toWire(WIRE_API_DEF_EXTRACTOR_SOURCE, extractor.source),
        type: toWire(WIRE_API_DEF_EXTRACTOR_TYPE, extractor.type),
      } as V1ApiDefExtractor
    }),
  } as V1CreateApiDefRequest
}

function fromWireDef(def: V1ApiDefinition): T.APIDefinition {
  return {
    ...def,
    status: fromWire(WIRE_API_DEF_STATUS, def.status) ?? def.status,
    protocol: fromWire(WIRE_PROTOCOL, def.protocol) ?? def.protocol,
    body_type: fromWire(WIRE_API_DEF_BODY_TYPE, def.body_type) ?? def.body_type,
    auth_type: fromWire(WIRE_API_DEF_AUTH_TYPE, def.auth_type) ?? def.auth_type,
    verify: def.verify?.map(rule => ({
      ...rule,
      type: fromWire(WIRE_API_DEF_VERIFY_TYPE, rule.type) ?? rule.type,
    })),
    extractors: def.extractors?.map(item => {
      const extractor = item as { source?: string; type?: string }
      return {
        ...extractor,
        source: fromWire(WIRE_API_DEF_EXTRACTOR_SOURCE, extractor.source),
        type: fromWire(WIRE_API_DEF_EXTRACTOR_TYPE, extractor.type),
      }
    }),
  } as T.APIDefinition
}

export const apiDefApi = {
  listAPIDefs: () =>
    apiDefService.defServiceListApiDefs().then(
      res =>
        ({
          ...res,
          definitions: res.definitions?.map(fromWireDef),
        }) as APIDefListResponse,
    ),
  getAPIDef: (id: string) =>
    apiDefService
      .defServiceGetApiDef({ id })
      .then(res => ({ ...res, definition: res.definition && fromWireDef(res.definition) })) as Promise<{
      definition: T.APIDefinition
    }>,
  createAPIDef: (input: APIDefInput) =>
    apiDefService
      .defServiceCreateApiDef({ body: toWirePayload(input) })
      .then(res => ({ ...res, definition: res.definition && fromWireDef(res.definition) })) as Promise<{
      definition: T.APIDefinition
    }>,
  updateAPIDef: (id: string, input: APIDefInput) =>
    apiDefService
      .defServiceUpdateApiDef({ id, body: toWirePayload(input) })
      .then(res => ({ ...res, definition: res.definition && fromWireDef(res.definition) })) as Promise<{
      definition: T.APIDefinition
    }>,
  deleteAPIDef: (id: string) => apiDefService.defServiceDeleteApiDef({ id }),
  defReferences: (id: string) =>
    apiDefService.defServiceListApiDefReferences({ id }) as Promise<{
      references: T.DefReference[] | null
    }>,
  createCaseFromDef: (id: string, input: { name?: string; folder_id?: string } = {}) =>
    apiDefService.defServiceCreateCaseFromApiDef({ id, body: input }) as Promise<{
      case: T.CaseItem
    }>,
}
