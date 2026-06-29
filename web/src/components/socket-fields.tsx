/**
 * 原生 Socket（TCP / UDP）的载荷编码与响应分帧字段
 *
 * 用例设置、新建任务、快速开始三处共用：分帧四选一用一个下拉表达，界面上就不会出现互斥字段同时填写的情况。
 * [EN] Payload encoding and response framing for raw sockets, shared by case settings, task creation and quick start.
 */
import { Checkbox, Field } from '@/components/ui'
import { Select } from '@/components/select'
import { useI18n } from '@/lib/i18n'
import type { V1FlowSocketConfig } from '@/lib/api/business'

type Framing = 'auto' | 'delimiter' | 'length' | 'fixed' | 'none'

function framingOf(value: V1FlowSocketConfig): Framing {
  if (value.no_response) return 'none'
  if (value.delimiter) return 'delimiter'
  if (value.length_prefix) return 'length'
  if (value.read_bytes) return 'fixed'
  return 'auto'
}

/** 切换分帧方式时清掉其它方式的字段，并给新方式一个可用的默认值 */
function withFraming(value: V1FlowSocketConfig, framing: Framing): V1FlowSocketConfig {
  const next: V1FlowSocketConfig = {
    ...value,
    delimiter: undefined,
    length_prefix: undefined,
    read_bytes: undefined,
    no_response: undefined,
  }
  if (framing === 'delimiter') next.delimiter = value.encoding === 'hex' ? '0a' : '\n'
  if (framing === 'length') next.length_prefix = 2
  if (framing === 'fixed') next.read_bytes = 4
  if (framing === 'none') next.no_response = true
  return next
}

/** 分隔符在输入框里显示成转义写法，\n 才看得见 */
const showEscapes = (s: string) => s.replace(/\r/g, '\\r').replace(/\n/g, '\\n').replace(/\t/g, '\\t')
const parseEscapes = (s: string) => s.replace(/\\r/g, '\r').replace(/\\n/g, '\n').replace(/\\t/g, '\t')

export function SocketFields({
  value,
  onChange,
}: {
  value?: V1FlowSocketConfig
  onChange: (next: V1FlowSocketConfig) => void
}) {
  const { t } = useI18n()
  const socket = value ?? {}
  const framing = framingOf(socket)
  const hex = socket.encoding === 'hex'
  return (
    <div className="grid grid-cols-2 gap-2">
      <Field label={t('socket.encoding')} hint={t('socket.encodingHint')}>
        <Select
          className="input h-8"
          value={socket.encoding || 'text'}
          onChange={event => onChange({ ...socket, encoding: event.target.value === 'text' ? undefined : event.target.value })}
        >
          <option value="text">{t('socket.encoding.text')}</option>
          <option value="hex">{t('socket.encoding.hex')}</option>
          <option value="base64">{t('socket.encoding.base64')}</option>
        </Select>
      </Field>
      <Field label={t('socket.framing')} hint={t(`socket.framing.${framing}Hint`)}>
        <Select
          className="input h-8"
          value={framing}
          onChange={event => onChange(withFraming(socket, event.target.value as Framing))}
        >
          <option value="auto">{t('socket.framing.auto')}</option>
          <option value="delimiter">{t('socket.framing.delimiter')}</option>
          <option value="length">{t('socket.framing.length')}</option>
          <option value="fixed">{t('socket.framing.fixed')}</option>
          <option value="none">{t('socket.framing.none')}</option>
        </Select>
      </Field>
      {framing === 'delimiter' ? (
        <Field label={t('socket.delimiter')} hint={hex ? t('socket.delimiterHexHint') : t('socket.delimiterHint')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={hex ? (socket.delimiter ?? '') : showEscapes(socket.delimiter ?? '')}
            onChange={event => onChange({ ...socket, delimiter: hex ? event.target.value : parseEscapes(event.target.value) })}
          />
        </Field>
      ) : null}
      {framing === 'length' ? (
        <Field label={t('socket.lengthPrefix')}>
          <Select
            className="input h-8"
            value={String(socket.length_prefix ?? 2)}
            onChange={event => onChange({ ...socket, length_prefix: Number(event.target.value) })}
          >
            <option value="1">{t('socket.lengthPrefix.bytes', { n: 1 })}</option>
            <option value="2">{t('socket.lengthPrefix.bytes', { n: 2 })}</option>
            <option value="4">{t('socket.lengthPrefix.bytes', { n: 4 })}</option>
          </Select>
        </Field>
      ) : null}
      {framing === 'fixed' ? (
        <Field label={t('socket.readBytes')}>
          <input
            className="input h-8"
            type="number"
            min={1}
            value={socket.read_bytes ?? 4}
            onChange={event => onChange({ ...socket, read_bytes: Math.max(1, Number(event.target.value) || 1) })}
          />
        </Field>
      ) : null}
      <Field label={t('socket.connection')} className={framing === 'auto' || framing === 'none' ? '' : 'col-span-2'}>
        <Checkbox
          checked={socket.short_connection ?? false}
          onChange={next => onChange({ ...socket, short_connection: next || undefined })}
          title={t('socket.shortConnectionHint')}
        >
          {t('socket.shortConnection')}
        </Checkbox>
      </Field>
    </div>
  )
}
