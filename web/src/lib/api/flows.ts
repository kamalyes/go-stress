/**
 * 积木流程 API 域
 *
 * 与 pb/business.proto 的 FlowService 一一对应：读取/保存流程 IR、校验、编译预览与单步试跑。
 * 画布与 YAML 源码视图共用同一份 IR，因此上层只需要这一组薄封装。
 *
 * [EN] Flow API domain mirroring FlowService: get/save flow IR, validate, compile preview, debug node.
 */
import { flowService } from './business'
import type {
  FlowServiceFlowSaveBody,
  V1Flow,
  V1FlowCompileRequest,
  V1FlowCompileResponse,
  V1FlowDebugNodeRequest,
  V1FlowDebugNodeResponse,
  V1FlowGetResponse,
  V1FlowSaveResponse,
  V1FlowValidateRequest,
  V1FlowValidateResponse,
} from './generated/business'

export type Flow = V1Flow
export type FlowCompileRequest = V1FlowCompileRequest
export type FlowCompileResponse = V1FlowCompileResponse
export type FlowDebugNodeRequest = V1FlowDebugNodeRequest
export type FlowDebugNodeResponse = V1FlowDebugNodeResponse
export type FlowGetResponse = V1FlowGetResponse
export type FlowSaveResponse = V1FlowSaveResponse
export type FlowValidateRequest = V1FlowValidateRequest
export type FlowValidateResponse = V1FlowValidateResponse

export const flowApi = {
  getFlow: async (caseId: string): Promise<Flow> => {
    const res = await flowService.flowGet({ caseId })
    return res.flow ?? { id: caseId, layout: 'apis', nodes: [], edges: [], variables: [] }
  },
  saveFlow: (caseId: string, flow: Flow, message?: string) => {
    const body: FlowServiceFlowSaveBody = { flow, message }
    return flowService.flowSave({ caseId, body }) as Promise<FlowSaveResponse>
  },
  validateFlow: (input: FlowValidateRequest) =>
    flowService.flowValidate({ body: input }) as Promise<FlowValidateResponse>,
  compileFlow: (input: FlowCompileRequest) =>
    flowService.flowCompile({ body: input }) as Promise<FlowCompileResponse>,
  debugNode: (input: FlowDebugNodeRequest) =>
    flowService.flowDebugNode({ body: input }) as Promise<FlowDebugNodeResponse>,
}
