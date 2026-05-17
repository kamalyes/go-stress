/**
 * 接口定义页（独立菜单）
 *
 * 对齐 MeterSphere：接口定义是独立的一级入口，负责维护接口清单（方法 / 路径 / 参数 / 认证），
 * 用例库只消费定义；从这里也可以把定义一键生成用例。
 */
import { useNavigate } from 'react-router'
import { Panel, PanelHead } from '@/components/ui'
import { APIDefsView } from '@/pages/cases/api-defs'

export function DefinitionsPage() {
  const navigate = useNavigate()

  return (
    <Panel className="flex h-[calc(100dvh-13rem)] min-h-[560px] flex-col">
      <PanelHead
        title="接口库"
        subtitle="接口清单的唯一来源：按目录维护或从 Swagger / OpenAPI 导入（自动创建并合并文档/标签目录）；用例引用定义后可对比差异并同步更新"
      />
      <APIDefsView onCaseCreated={caseId => navigate(`/cases?caseId=${encodeURIComponent(caseId)}`)} />
    </Panel>
  )
}
