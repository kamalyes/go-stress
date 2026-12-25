/**
 * proto 枚举适配层
 *
 * 网关按 protojson 约定输出枚举名下划线字面量，页面继续使用旧字面量；
 * 转换统一收敛在 API 边界，避免每个页面重复感知 wire 枚举命名。
 *
 * [EN] Proto enum adapter: the gateway emits protojson enum names while pages keep legacy literals;
 * [EN] translations live at the API boundary so pages never deal with wire enum names.
 */
interface WireEnum {
  toProto: Record<string, string>
  toLegacy: Record<string, string>
}

function makeWireEnum(prefix: string, entries: Array<[string, string]>): WireEnum {
  const toProto: Record<string, string> = {}
  const toLegacy: Record<string, string> = { [`${prefix}_UNSPECIFIED`]: '' }
  for (const [suffix, legacy] of entries) {
    const proto = `${prefix}_${suffix}`
    toProto[legacy] = proto
    toLegacy[proto] = legacy
  }
  return { toProto, toLegacy }
}

function wireAlias(codec: WireEnum, alias: string, proto: string): WireEnum {
  codec.toProto[alias] = proto
  return codec
}

export function toWire(codec: WireEnum, value: string | undefined): string | undefined {
  if (!value) return undefined
  return codec.toProto[value] ?? value
}

export function fromWire(codec: WireEnum, value: string | undefined): string | undefined {
  if (!value) return value
  return codec.toLegacy[value] ?? value
}

export const WIRE_PROTOCOL = makeWireEnum('PROTOCOL', [
  ['HTTP', 'http'],
  ['GRPC', 'grpc'],
  ['WEBSOCKET', 'websocket'],
])

export const WIRE_API_DEF_STATUS = makeWireEnum('API_DEF_STATUS', [
  ['UNDERWAY', 'underway'],
  ['COMPLETED', 'completed'],
  ['DEPRECATED', 'deprecated'],
])

export const WIRE_API_DEF_BODY_TYPE = makeWireEnum('API_DEF_BODY_TYPE', [
  ['NONE', 'none'],
  ['JSON', 'json'],
  ['XML', 'xml'],
  ['RAW', 'raw'],
  ['FORM_DATA', 'form-data'],
  ['X_WWW_FORM_URLENCODED', 'x-www-form-urlencoded'],
])

export const WIRE_API_DEF_AUTH_TYPE = makeWireEnum('API_DEF_AUTH_TYPE', [
  ['NONE', 'none'],
  ['BEARER', 'bearer'],
  ['BASIC', 'basic'],
  ['APIKEY', 'apikey'],
])

export const WIRE_API_DEF_VERIFY_TYPE = makeWireEnum('API_DEF_VERIFY_TYPE', [
  ['STATUS_CODE', 'STATUS_CODE'],
  ['JSONPATH', 'JSONPATH'],
  ['CONTAINS', 'CONTAINS'],
  ['REGEX', 'REGEX'],
  ['JSON_SCHEMA', 'JSON_SCHEMA'],
  ['JSON_VALID', 'JSON_VALID'],
  ['JSON_EQUAL', 'JSON_EQUAL'],
  ['JSON_SUBSET', 'JSON_SUBSET'],
  ['HEADER', 'HEADER'],
  ['RESPONSE_TIME', 'RESPONSE_TIME'],
  ['RESPONSE_SIZE', 'RESPONSE_SIZE'],
  ['EMAIL', 'EMAIL'],
  ['IP', 'IP'],
  ['URL', 'URL'],
  ['UUID', 'UUID'],
  ['BASE64', 'BASE64'],
  ['LENGTH', 'LENGTH'],
  ['PREFIX', 'PREFIX'],
  ['SUFFIX', 'SUFFIX'],
  ['EMPTY', 'EMPTY'],
  ['NOT_EMPTY', 'NOT_EMPTY'],
  ['CUSTOM', 'CUSTOM'],
])

export const WIRE_API_DEF_EXTRACTOR_SOURCE = makeWireEnum('API_DEF_EXTRACTOR_SOURCE', [
  ['RESPONSE', 'response'],
  ['REQUEST', 'request'],
])

export const WIRE_API_DEF_EXTRACTOR_TYPE = makeWireEnum('API_DEF_EXTRACTOR_TYPE', [
  ['JSONPATH', 'JSONPATH'],
  ['REGEX', 'REGEX'],
  ['BOUNDARY', 'BOUNDARY'],
  ['HEADER', 'HEADER'],
  ['EXPRESSION', 'EXPRESSION'],
  ['CSS', 'CSS'],
])

export const WIRE_PLAN_TRIGGER_MODE = makeWireEnum('PLAN_TRIGGER_MODE', [
  ['MANUAL', 'manual'],
  ['INTERVAL', 'interval'],
  ['CRON', 'cron'],
])

export const WIRE_DATA_SOURCE_TYPE = makeWireEnum('DATA_SOURCE_TYPE', [
  ['SQL', 'sql'],
  ['REDIS', 'redis'],
  ['KAFKA', 'kafka'],
])

export const WIRE_SQL_DRIVER = wireAlias(
  makeWireEnum('SQL_DRIVER', [
    ['MYSQL', 'mysql'],
    ['POSTGRES', 'postgres'],
  ]),
  'postgresql',
  'SQL_DRIVER_POSTGRES',
)

export const WIRE_KAFKA_SASL_MECHANISM = makeWireEnum('KAFKA_SASL_MECHANISM', [['PLAIN', 'plain']])

export const WIRE_SQL_STATEMENT_KIND = makeWireEnum('SQL_STATEMENT_KIND', [
  ['QUERY', 'query'],
  ['EXEC', 'exec'],
])

export const WIRE_SQL_TABLE_KIND = makeWireEnum('SQL_TABLE_KIND', [
  ['TABLE', 'table'],
  ['VIEW', 'view'],
])

export const WIRE_SQL_FIELD_KEY = wireAlias(
  makeWireEnum('SQL_FIELD_KEY', [
    ['PRIMARY', 'PK'],
    ['UNIQUE', 'UNI'],
    ['INDEX', 'MUL'],
  ]),
  'PRI',
  'SQL_FIELD_KEY_PRIMARY',
)

export const WIRE_SQL_ASSIST_MODE = makeWireEnum('SQL_ASSIST_MODE', [
  ['GENERATE', 'generate'],
  ['EXPLAIN', 'explain'],
  ['OPTIMIZE', 'optimize'],
])

export const WIRE_REDIS_VALUE_TYPE = makeWireEnum('REDIS_VALUE_TYPE', [
  ['STRING', 'string'],
  ['ARRAY', 'array'],
  ['MAP', 'map'],
  ['NUMBER', 'number'],
  ['BOOL', 'bool'],
  ['NIL', 'nil'],
])

export const WIRE_FUNCTION_SCOPE = makeWireEnum('FUNCTION_SCOPE', [
  ['TEMPLATE', 'template'],
  ['SCRIPT', 'script'],
])

export const WIRE_HAR_VALUE_SOURCE = makeWireEnum('HAR_VALUE_SOURCE', [
  ['JSONPATH', 'jsonpath'],
  ['HEADER', 'header'],
  ['BOUNDARY', 'boundary'],
])

export const WIRE_HAR_LOCATION = makeWireEnum('HAR_LOCATION', [
  ['URL', 'url'],
  ['HEADER', 'header'],
  ['BODY', 'body'],
])

export const WIRE_JMX_DROP_SEVERITY = makeWireEnum('JMX_DROP_SEVERITY', [
  ['INFO', 'INFO'],
  ['WARN', 'WARN'],
  ['FATAL', 'FATAL'],
])

export const WIRE_SWAGGER_PARAM_LOCATION = makeWireEnum('SWAGGER_PARAM_LOCATION', [
  ['QUERY', 'query'],
  ['HEADER', 'header'],
  ['PATH', 'path'],
  ['COOKIE', 'cookie'],
  ['FORM_DATA', 'formData'],
  ['BODY', 'body'],
])

export const WIRE_POSTMAN_BODY_MODE = makeWireEnum('POSTMAN_BODY_MODE', [
  ['NONE', 'none'],
  ['RAW', 'raw'],
  ['URLENCODED', 'urlencoded'],
  ['FORM_DATA', 'formdata'],
  ['GRAPHQL', 'graphql'],
  ['FILE', 'file'],
])

export const WIRE_NOTIFY_KIND = makeWireEnum('NOTIFY_KIND', [
  ['DINGTALK', 'dingtalk'],
  ['WECOM', 'wecom'],
])

export const WIRE_NOTIFY_TRIGGER = makeWireEnum('NOTIFY_TRIGGER', [
  ['ALWAYS', 'always'],
  ['FAILURE', 'failure'],
])

export const WIRE_NOTIFY_EVENT = makeWireEnum('NOTIFY_EVENT', [
  ['TASK_COMPLETED', 'task_completed'],
  ['TASK_FAILED', 'task_failed'],
  ['TASK_STOPPED', 'task_stopped'],
  ['TEST', 'test'],
])

export const WIRE_CASE_TEST_TYPE = makeWireEnum('CASE_TEST_TYPE', [
  ['API', 'api'],
  ['FUNCTIONAL', 'functional'],
  ['PERFORMANCE', 'performance'],
  ['INTEGRATION', 'integration'],
])

export const WIRE_PRIORITY_LEVEL = makeWireEnum('PRIORITY_LEVEL', [
  ['P0', 'P0'],
  ['P1', 'P1'],
  ['P2', 'P2'],
  ['P3', 'P3'],
])

export const WIRE_REVIEW_STATUS = makeWireEnum('REVIEW_STATUS', [
  ['DRAFT', 'draft'],
  ['PENDING', 'pending'],
  ['APPROVED', 'approved'],
  ['REJECTED', 'rejected'],
])

export const WIRE_REQUIREMENT_DIMENSION_KEY = makeWireEnum('REQUIREMENT_DIMENSION_KEY', [
  ['CLARITY', 'clarity'],
  ['TESTABILITY', 'testability'],
  ['BOUNDARY', 'boundary'],
  ['DEPENDENCY', 'dependency'],
  ['PERFORMANCE', 'performance'],
  ['SECURITY', 'security'],
])

export const WIRE_REQUIREMENT_TEST_POINT_TYPE = makeWireEnum('REQUIREMENT_TEST_POINT_TYPE', [
  ['POSITIVE', 'positive'],
  ['NEGATIVE', 'negative'],
  ['BOUNDARY', 'boundary'],
  ['PERFORMANCE', 'performance'],
  ['SECURITY', 'security'],
])

export const WIRE_REQUIREMENT_GRADE = makeWireEnum('REQUIREMENT_GRADE', [
  ['A', 'A'],
  ['B', 'B'],
  ['C', 'C'],
  ['D', 'D'],
])

export const WIRE_REQUIREMENT_STATUS = makeWireEnum('REQUIREMENT_STATUS', [
  ['REVIEWED', 'reviewed'],
  ['CONVERTED', 'converted'],
])

export const WIRE_EVIDENCE_LEVEL = makeWireEnum('EVIDENCE_LEVEL', [
  ['L1', 'L1'],
  ['L2', 'L2'],
  ['L3', 'L3'],
  ['L4', 'L4'],
])

export const WIRE_GRAPH_NODE_KIND = makeWireEnum('GRAPH_NODE_KIND', [
  ['API', 'api'],
  ['CASE', 'case'],
  ['PLAN', 'plan'],
])

export const WIRE_GRAPH_EDGE_KIND = makeWireEnum('GRAPH_EDGE_KIND', [
  ['REFERENCES', 'references'],
  ['DEPENDS_ON', 'depends_on'],
  ['CONTAINS', 'contains'],
])

export const WIRE_EGRESS_MODE = makeWireEnum('EGRESS_MODE', [
  ['DIRECT', 'direct'],
  ['PROXY', 'proxy'],
])

export const WIRE_EGRESS_STRATEGY = makeWireEnum('EGRESS_STRATEGY', [
  ['ROUND_ROBIN', 'round_robin'],
  ['RANDOM', 'random'],
])

export const WIRE_RESILIENCE_PHASE = makeWireEnum('RESILIENCE_PHASE', [
  ['RUNNING', 'running'],
  ['PAUSED', 'paused'],
  ['DONE', 'done'],
])

export const WIRE_GOAL_STATUS = makeWireEnum('GOAL_STATUS', [
  ['MET', 'met'],
  ['UNMET', 'unmet'],
  ['SKIPPED', 'skipped'],
])

export const WIRE_UPDATE_STATUS = makeWireEnum('UPDATE_STATUS', [
  ['APPLIED', 'applied'],
  ['FAILED', 'failed'],
  ['ROLLED_BACK', 'rolled_back'],
])
