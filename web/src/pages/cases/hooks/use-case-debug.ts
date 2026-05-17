import { useQuery } from '@tanstack/react-query'
import { api } from '@/lib/api'

export function useCasePreview(caseId: string) {
  return useQuery({
    queryKey: ['case-preview', caseId],
    queryFn: () => api.previewCase(caseId),
    enabled: Boolean(caseId),
  })
}

export function useFolders() {
  return useQuery({ queryKey: ['folders'], queryFn: api.listFolders, retry: 1 })
}
