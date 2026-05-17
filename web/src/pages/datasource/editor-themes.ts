import type { Extension } from '@codemirror/state'
import { githubDark, githubLight } from '@uiw/codemirror-theme-github'
import { dracula } from '@uiw/codemirror-theme-dracula'
import { nord } from '@uiw/codemirror-theme-nord'
import { monokai } from '@uiw/codemirror-theme-monokai'
import { solarizedLight, solarizedDark } from '@uiw/codemirror-theme-solarized'
import { materialDark, materialLight } from '@uiw/codemirror-theme-material'
import { vscodeDark } from '@uiw/codemirror-theme-vscode'
import { xcodeLight } from '@uiw/codemirror-theme-xcode'
import { duotoneLight } from '@uiw/codemirror-theme-duotone'

export interface EditorThemeOption {
  key: string
  label: string
  /** 深色主题：编辑器外的容器也按深色处理 */
  dark?: boolean
  extension?: Extension
}

/** 编辑器主题清单：和 dbx 一样给多套，默认跟随控制台外观 */
export const EDITOR_THEMES: EditorThemeOption[] = [
  { key: 'auto', label: '跟随外观' },
  { key: 'github-light', label: 'GitHub Light', extension: githubLight },
  { key: 'github-dark', label: 'GitHub Dark', dark: true, extension: githubDark },
  { key: 'xcode', label: 'Xcode', extension: xcodeLight },
  { key: 'solarized-light', label: 'Solarized Light', extension: solarizedLight },
  { key: 'duotone-light', label: 'Duotone Light', extension: duotoneLight },
  { key: 'material-light', label: 'Material Light', extension: materialLight },
  { key: 'dracula', label: 'Dracula', dark: true, extension: dracula },
  { key: 'nord', label: 'Nord', dark: true, extension: nord },
  { key: 'monokai', label: 'Monokai', dark: true, extension: monokai },
  { key: 'vscode', label: 'VS Code Dark', dark: true, extension: vscodeDark },
  { key: 'material-dark', label: 'Material Dark', dark: true, extension: materialDark },
  { key: 'solarized-dark', label: 'Solarized Dark', dark: true, extension: solarizedDark },
]

/** resolveEditorTheme 按主题名取扩展；auto 时用控制台的明暗 */
export function resolveEditorTheme(key: string, dark: boolean): { extension?: Extension; dark: boolean } {
  if (!key || key === 'auto') return { dark }
  const option = EDITOR_THEMES.find(item => item.key === key)
  if (!option) return { dark }
  return { extension: option.extension, dark: Boolean(option.dark) }
}
