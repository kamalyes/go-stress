import { controlApi } from './client'

/** 一个全局环境配置：用例里写 environment: name 即可套用 */
export interface EnvironmentSetting {
  name: string
  description?: string
  host?: string
  headers?: Record<string, string>
  variables?: Record<string, string>
  secrets?: Record<string, string>
  updated_at?: string
}

export interface EnvironmentInput {
  description?: string
  host?: string
  headers?: Record<string, string>
  variables?: Record<string, string>
  secrets?: Record<string, string>
}

export interface EnvironmentListResponse {
  environments?: EnvironmentSetting[]
  total?: number
}

export const environmentApi = {
  listEnvironments: () =>
    controlApi.listEnvironments() as unknown as Promise<EnvironmentListResponse>,
  saveEnvironment: (name: string, body: EnvironmentInput) =>
    controlApi.saveEnvironment({ name, body }) as unknown as Promise<{
      environment?: EnvironmentSetting
    }>,
  deleteEnvironment: (name: string) => controlApi.deleteEnvironment({ name }),
}
