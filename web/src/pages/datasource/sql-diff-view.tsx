import { useMemo, useState } from 'react'
import { AlignLeft, GitCompareArrows } from 'lucide-react'
import { useI18n } from '@/lib/i18n'
import { diffSQL } from './sql-diff'

/**
 * 优化结果的差异对比
 *
 * 默认看「差异」：+/- 行号、行内改动高亮、未改动片段折叠；
 * 想核对整条语句时可切到「结果」看完整改写后的 SQL
 */
export function SQLDiffView({ before, after }: { before: string; after: string }) {
  const { t } = useI18n()
  const diff = useMemo(() => diffSQL(before, after), [before, after])
  const [showFull, setShowFull] = useState(false)

  return (
    <div className="dbw__diff">
      <div className="dbw__diff-head">
        {diff.hasChanges ? (
          <span className="dbw__diff-stat">
            <b className="is-add">+{diff.added}</b>
            <b className="is-del">−{diff.removed}</b>
          </span>
        ) : (
          <span className="dbw__diff-stat is-same">{t('datasource.diff.same')}</span>
        )}
        <span className="dbw__diff-tabs">
          <button
            type="button"
            className={showFull ? 'dbw__diff-tab' : 'dbw__diff-tab is-active'}
            onClick={() => setShowFull(false)}
            title={t('datasource.diff.byLine')}
          >
            <GitCompareArrows size={10} strokeWidth={2} />
            {t('datasource.diff.tab')}
          </button>
          <button
            type="button"
            className={showFull ? 'dbw__diff-tab is-active' : 'dbw__diff-tab'}
            onClick={() => setShowFull(true)}
            title={t('datasource.diff.fullHint')}
          >
            <AlignLeft size={10} strokeWidth={2} />
            {t('datasource.diff.result')}
          </button>
        </span>
      </div>

      {showFull ? (
        <pre className="dbw__ai-sql">{after}</pre>
      ) : diff.hasChanges ? (
        <div className="dbw__diff-body">
          {diff.lines.map((line, index) =>
            line.collapsed ? (
              <div key={index} className="dbw__diff-row is-collapsed">
                {t('datasource.diff.unchanged', { count: line.collapsed })}
              </div>
            ) : (
              <div key={index} className={`dbw__diff-row is-${line.kind}`}>
                <span className="dbw__diff-num">{line.after ?? line.before ?? ''}</span>
                <span className="dbw__diff-sign">
                  {line.kind === 'add' ? '+' : line.kind === 'del' ? '−' : ''}
                </span>
                <span className="dbw__diff-text">
                  {line.tokens
                    ? line.tokens.map((token, tokenIndex) =>
                        token.changed ? <mark key={tokenIndex}>{token.text}</mark> : <span key={tokenIndex}>{token.text}</span>,
                      )
                    : line.text || '\u00a0'}
                </span>
              </div>
            ),
          )}
        </div>
      ) : (
        <p className="dbw__diff-empty">{t('datasource.diff.noChanges')}</p>
      )}
    </div>
  )
}
