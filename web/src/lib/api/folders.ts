import { controlApi, type Folder, type FolderListResponse, type FolderInput } from './client'
import type { V1CreateFolderRequest } from './generated/control'

export type { Folder, FolderListResponse, FolderInput }

export const folderApi = {
  listFolders: () => controlApi.listFolders() as Promise<FolderListResponse>,
  createFolder: (input: FolderInput) =>
    controlApi.createFolder({ body: input }) as Promise<{ folder: Folder }>,
  updateFolder: (folderId: string, input: Partial<FolderInput>) =>
    controlApi.updateFolder({ folderId, body: input as V1CreateFolderRequest }) as Promise<{ folder: Folder }>,
  deleteFolder: (folderId: string) => controlApi.deleteFolder({ folderId }),
}
