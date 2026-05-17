/** 彩色方法标签：配色对齐 pikaWeb 录制页的胶囊样式 */
export function MethodTag({ method }: { method: string }) {
  const key = methodClass(method)
  return (
    <span className={`method-tag ${key}`}>
      {method.toUpperCase()}
    </span>
  )
}

function methodClass(method: string): string {
  switch (method.toUpperCase()) {
    case 'GET':
      return 'method-get'
    case 'POST':
      return 'method-post'
    case 'PUT':
      return 'method-put'
    case 'PATCH':
      return 'method-put'
    case 'DELETE':
      return 'method-delete'
    default:
      return 'method-other'
  }
}
