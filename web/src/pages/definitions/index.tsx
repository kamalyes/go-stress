/**
 * 接口定义页（独立菜单）
 *
 * 对齐 MeterSphere：接口定义是独立的一级入口，负责维护接口清单（方法 / 路径 / 参数 / 认证），
 * 用例库只消费定义；从这里也可以把定义一键生成用例。
 */
import { useNavigate } from 'react-router'
import { Panel } from '@/components/ui'
import { APIDefsView } from '@/pages/cases/api-defs'

export function DefinitionsPage() {
  const navigate = useNavigate()

  // 页面标题与说明已在页头，这里不再重复一条面板标题
  return (
    <Panel className="flex h-[calc(100dvh-13rem)] min-h-[560px] flex-col">
      <APIDefsView onCaseCreated={caseId => navigate(`/cases?caseId=${encodeURIComponent(caseId)}`)} />
    </Panel>
  )
}
