import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { RefreshCw, Send } from 'lucide-react'
import { api, errorText, type DataSource } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

/** Kafka 浏览：左侧 topic、右侧最近消息 */
export function KafkaConsole({ source }: { source: DataSource }) {
  const { t } = useI18n()
  const [topic, setTopic] = useState('')
  const topicsQuery = useQuery({
    queryKey: ['kafka-topics', source.name],
    queryFn: () => api.kafkaTopics(source.name),
  })
  const messagesQuery = useQuery({
    queryKey: ['kafka-messages', source.name, topic],
    queryFn: () => api.kafkaMessages(source.name, topic, 20),
    enabled: Boolean(topic),
  })

  const topics = topicsQuery.data?.topics ?? []
  const messages = messagesQuery.data?.messages ?? []

  return (
    <div className="dbx__console is-kafka">
      <div className="dbx__console-bar">
        <span className="dbw__bar-name">{source.name}</span>
        <span className="dbw__chip">kafka</span>
        <span className="dbw__dsn">{(source.brokers ?? []).join(', ')}</span>
        <span className="dbw__bar-actions">
          <button type="button" className="dbw__ghost" onClick={() => void topicsQuery.refetch()}>
            <RefreshCw size={11} strokeWidth={2} />
            {t('datasource.kafka.refresh')}
          </button>
        </span>
      </div>
      <div className="dbx__kafka-body">
        <aside className="dbx__kafka-topics">
          {topicsQuery.isLoading ? (
            <p className="dbx__hint">{t('datasource.kafka.loadingTopics')}</p>
          ) : topicsQuery.isError ? (
            <p className="dbx__hint is-danger">{errorText(topicsQuery.error)}</p>
          ) : topics.length === 0 ? (
            <p className="dbx__hint">{t('datasource.kafka.emptyTopics')}</p>
          ) : (
            topics.map(item => (
              <button
                key={item.name}
                type="button"
                className={item.name === topic ? 'dbx__topic is-active' : 'dbx__topic'}
                onClick={() => setTopic(item.name)}
              >
                <span className="dbx__topic-name">{item.name}</span>
                <span className="dbx__topic-parts">{item.partitions}</span>
              </button>
            ))
          )}
        </aside>
        <section className="dbx__kafka-messages">
          {!topic ? (
            <p className="dbx__hint">{t('datasource.kafka.pickTopic')}</p>
          ) : messagesQuery.isLoading ? (
            <p className="dbx__hint">{t('datasource.kafka.loadingMessages')}</p>
          ) : messagesQuery.isError ? (
            <p className="dbx__hint is-danger">{errorText(messagesQuery.error)}</p>
          ) : messages.length === 0 ? (
            <p className="dbx__hint">{t('datasource.kafka.emptyMessages')}</p>
          ) : (
            messages.map(message => (
              <div key={`${message.partition}-${message.offset}`} className="dbx__message">
                <div className="dbx__message-head">
                  <Send size={10} strokeWidth={2} />
                  P{message.partition} · offset {message.offset}
                  {message.key ? <span className="dbx__message-key">key: {message.key}</span> : null}
                  {message.timestamp ? <span className="dbx__message-time">{message.timestamp}</span> : null}
                </div>
                <pre>{message.value}</pre>
              </div>
            ))
          )}
        </section>
      </div>
    </div>
  )
}
