import {
  importService,
  type V1FunctionCatalogResponse,
  type V1GrpcProbeRequest,
  type V1HarAnalyzeResponse,
  type V1HarVariableChoice,
  type V1JmeterImportResponse,
  type V1PostmanAnalysis,
  type V1SwaggerAnalysis,
} from './business'
import type * as T from './types'
import { request, textToBase64 } from './transport'
import {
  fromWire,
  toWire,
  WIRE_FUNCTION_SCOPE,
  WIRE_HAR_LOCATION,
  WIRE_HAR_VALUE_SOURCE,
  WIRE_JMX_DROP_SEVERITY,
  WIRE_POSTMAN_BODY_MODE,
  WIRE_SWAGGER_PARAM_LOCATION,
} from './wire'

export interface FunctionDebugInput {
  lang?: string
  template?: string
  code?: string
  params?: string[]
  args?: Record<string, string>
  timeout?: string
  command?: string[]
  variables?: Record<string, string>
}

export interface FunctionDebugResult {
  ok: boolean
  output: string
  error?: string
  elapsed_ms: number
}

function harFromWire(res: V1HarAnalyzeResponse): T.HARAnalysis {
  return {
    steps: res.steps ?? [],
    variables: (res.variables ?? []).map(variable => ({
      ...variable,
      source: fromWire(WIRE_HAR_VALUE_SOURCE, variable.source) ?? variable.source,
      occurrences: (variable.occurrences ?? []).map(occurrence => ({
        ...occurrence,
        location: fromWire(WIRE_HAR_LOCATION, occurrence.location) ?? occurrence.location,
      })),
    })),
  } as T.HARAnalysis
}

export const importApi = {
  functions: () =>
    importService.getFunctionCatalog().then(
      (res: V1FunctionCatalogResponse) =>
        ({
          ...res,
          functions: res.functions?.map(doc => ({
            ...doc,
            scope: fromWire(WIRE_FUNCTION_SCOPE, doc.scope) ?? doc.scope,
          })),
        }) as T.FunctionCatalogResponse,
    ),

  analyzeHAR: (har: string, order?: number[]) =>
    importService.harAnalyze({ body: { har, order: order ?? [] } }).then(harFromWire),

  buildHAR: (har: string, order: number[], variables: T.HARVariableChoice[]) =>
    importService
      .harBuild({
        body: {
          har,
          order,
          variables: variables.map(choice => ({
            ...choice,
            source: toWire(WIRE_HAR_VALUE_SOURCE, choice.source),
            occurrences: (choice.occurrences ?? []).map(occurrence => ({
              ...occurrence,
              location: toWire(WIRE_HAR_LOCATION, occurrence.location),
            })),
          })) as unknown as V1HarVariableChoice[],
        },
      }) as Promise<T.HARBuildResult>,

  importJMeter: (jmx: string, allowLossy = false) =>
    importService
      .jmeterImport({ body: { jmx: textToBase64(jmx), allow_lossy: allowLossy } })
      .then((res: V1JmeterImportResponse) => ({
        ...res,
        drops: res.drops?.map(drop => ({
          ...drop,
          severity: fromWire(WIRE_JMX_DROP_SEVERITY, drop.severity) ?? drop.severity,
        })),
      })) as Promise<T.JMXImportResult>,

  grpcProbe: (input: V1GrpcProbeRequest) =>
    importService.grpcProbe({ body: input }) as Promise<T.GRPCProbeResult>,

  /** 试跑一个自定义函数（模板或脚本），不落库 */
  debugFunction: (input: FunctionDebugInput) =>
    request<FunctionDebugResult>('/api/v1/functions/debug', {
      method: 'POST',
      body: JSON.stringify(input),
    }),

  analyzeSwagger: (input: { source: string; base_url?: string; filter?: string }) =>
    importService.swaggerAnalyze({ body: input }).then(
      (res: V1SwaggerAnalysis) =>
        ({
          ...res,
          operations: res.operations?.map(operation => ({
            ...operation,
            parameters: operation.parameters?.map(param => ({
              ...param,
              in: fromWire(WIRE_SWAGGER_PARAM_LOCATION, param.in) ?? param.in,
            })),
          })),
        }) as T.SwaggerAnalysis,
    ),

  buildSwagger: (input: T.SwaggerBuildInput) =>
    importService.swaggerBuild({ body: input }) as Promise<T.SwaggerBuildResult>,

  analyzePostman: (input: { source: string; base_url?: string; filter?: string }) =>
    importService.postmanAnalyze({ body: input }).then(
      (res: V1PostmanAnalysis) =>
        ({
          ...res,
          requests: res.requests?.map(request => ({
            ...request,
            body_mode: fromWire(WIRE_POSTMAN_BODY_MODE, request.body_mode) ?? request.body_mode,
            headers: request.headers?.map(param => ({
              ...param,
              in: fromWire(WIRE_SWAGGER_PARAM_LOCATION, param.in) ?? param.in,
            })),
            query: request.query?.map(param => ({
              ...param,
              in: fromWire(WIRE_SWAGGER_PARAM_LOCATION, param.in) ?? param.in,
            })),
          })),
        }) as T.PostmanAnalysis,
    ),

  buildPostman: (input: T.PostmanBuildInput) =>
    importService.postmanBuild({ body: input }) as Promise<T.PostmanBuildResult>,

  importPostman: (input: { source: string; base_url?: string; filter?: string }) =>
    importService.postmanImport({ body: input }) as Promise<T.PostmanBuildResult>,

  exportPostman: (input: T.ExportSpecInput) =>
    importService.exportPostman({ body: input }) as Promise<T.ExportSpecResult>,

  exportOpenAPI: (input: T.ExportSpecInput) =>
    importService.exportOpenAPI({ body: input }) as Promise<T.ExportSpecResult>,
}

export type {
  FunctionDoc,
  FunctionCatalogResponse,
  HARStep,
  HAROccurrence,
  HAROccurrenceChoice,
  HARVariableCandidate,
  HARVariableChoice,
  HARValueSource,
  HARAnalysis,
  HARBuildResult,
  JMXDrop,
  JMXImportResult,
  GRPCProbeInput,
  GRPCProbeResult,
  GRPCProbeService,
  GRPCProbeMethod,
  SwaggerAnalysis,
  SwaggerOperationInfo,
  SwaggerParamInfo,
  SwaggerBuildInput,
  SwaggerBuildResult,
  PostmanAnalysis,
  PostmanRequestInfo,
  PostmanParamInfo,
  PostmanBodyMode,
  PostmanBuildInput,
  PostmanBuildResult,
  PostmanImportResult,
  ExportSpecInput,
  ExportSpecResult,
} from './types'
