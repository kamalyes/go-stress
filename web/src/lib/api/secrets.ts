import { controlApi, type SecretListResponse, type SecretMeta } from './client'

export type { SecretListResponse, SecretMeta }

export const secretApi = {
  listSecrets: () => controlApi.listSecrets() as Promise<SecretListResponse>,
  saveSecret: (key: string, input: { value: string; description?: string }) =>
    controlApi.setSecret({ key, body: input }) as Promise<{ secret: SecretMeta }>,
  deleteSecret: (key: string) => controlApi.deleteSecret({ key }),
}
