import { useEffect, useRef, useState, type MouseEventHandler } from "react"
import {
  deleteLearningRecord,
  getLearningRecord,
  reviewResults,
  saveReviewResult,
  setReviewEnded,
  type LearningRecordDetail,
  type ReviewResult,
} from "../api/learningRecords"
import "./LearningRecordDetailSection.css"

function reviewHeading(review: LearningRecordDetail["review"]) {
  if (review.ended) return "終了"
  if (review.completed) return "復習完了"
  const stage = `復習 ${review.stage}回目`
  if (review.due) return stage

  const deadline = new Date(review.due_at)
  return `${stage}（期限 ${deadline.getMonth() + 1}月${deadline.getDate()}日）`
}

export function LearningRecordDetailSection({
  encodedRecordId,
  onNavigate,
  onReviewSaved,
  onDeleted,
  onSessionExpired,
}: {
  encodedRecordId: string
  onNavigate: MouseEventHandler<HTMLAnchorElement>
  onReviewSaved: () => void
  onDeleted: () => void
  onSessionExpired: () => void
}) {
  const [result, setResult] = useState<LearningRecordDetail | "loading" | "not-found" | "failed">("loading")
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  const [endError, setEndError] = useState(false)
  const [copyState, setCopyState] = useState<"copying" | "copied" | "failed">()
  const [confirmingDelete, setConfirmingDelete] = useState(false)
  const [deleteError, setDeleteError] = useState<string | null>(null)
  const saveRequest = useRef<AbortController | null>(null)
  const review = typeof result === "object" ? result.review : undefined
  const canReview = review && !review.ended && !review.completed && review.due
  const reviewLocked = saving || confirmingDelete

  useEffect(() => {
    const controller = new AbortController()

    async function loadRecord() {
      try {
        const record = await getLearningRecord(encodedRecordId, controller.signal)
        if (controller.signal.aborted) return

        if (record === null) {
          onSessionExpired()
          return
        }
        setResult(record)
      } catch {
        if (!controller.signal.aborted) setResult("failed")
      }
    }

    void loadRecord()
    return () => {
      controller.abort()
      saveRequest.current?.abort()
    }
  }, [encodedRecordId, onSessionExpired])

  async function handleCopyResumeRequest(recordId: string) {
    setCopyState("copying")
    try {
      await navigator.clipboard.writeText(
        `get_learning_record で記録 ${recordId} を取得し、その復習を進めてください。`,
      )
      setCopyState("copied")
    } catch {
      setCopyState("failed")
    }
  }

  async function handleSaveReview(reviewResult: ReviewResult) {
    if (!canReview || saveRequest.current) return

    const controller = new AbortController()
    saveRequest.current = controller
    setSaving(true)
    setSaveError(null)
    setEndError(false)

    try {
      const outcome = await saveReviewResult(
        encodedRecordId,
        { result: reviewResult, stage: review.stage },
        controller.signal,
      )
      if (controller.signal.aborted) return

      if (outcome === "saved") {
        onReviewSaved()
      } else if (outcome === "unauthorized") {
        onSessionExpired()
      } else {
        setSaveError("復習の状態が変わりました。詳細を開き直してください。")
      }
    } catch {
      if (!controller.signal.aborted) setSaveError("復習の結果を保存できませんでした")
    } finally {
      saveRequest.current = null
      if (!controller.signal.aborted) setSaving(false)
    }
  }

  async function handleSetReviewEnded(ended: boolean) {
    if (typeof result !== "object" || saveRequest.current) return

    const controller = new AbortController()
    saveRequest.current = controller
    setSaving(true)
    setEndError(false)
    setSaveError(null)

    try {
      const outcome = await setReviewEnded(encodedRecordId, ended, controller.signal)
      if (controller.signal.aborted) return

      if (outcome === "unauthorized") {
        onSessionExpired()
      } else if (outcome === "not-found") {
        setEndError(true)
      } else {
        setResult({ ...result, review: outcome.review })
        setCopyState(undefined)
      }
    } catch {
      if (!controller.signal.aborted) setEndError(true)
    } finally {
      saveRequest.current = null
      if (!controller.signal.aborted) setSaving(false)
    }
  }

  async function handleDelete() {
    if (typeof result !== "object" || saveRequest.current) return

    const controller = new AbortController()
    saveRequest.current = controller
    setSaving(true)
    setDeleteError(null)
    setSaveError(null)
    setEndError(false)

    try {
      const outcome = await deleteLearningRecord(encodedRecordId, controller.signal)
      if (controller.signal.aborted) return

      if (outcome === "deleted") {
        onDeleted()
      } else if (outcome === "unauthorized") {
        onSessionExpired()
      } else {
        setDeleteError("学習記録が見つかりませんでした")
      }
    } catch {
      if (!controller.signal.aborted) setDeleteError("学習記録を削除できませんでした")
    } finally {
      saveRequest.current = null
      if (!controller.signal.aborted) setSaving(false)
    }
  }

  return (
    <section aria-labelledby="learning-record-detail-heading" className="learning-record-detail">
      <a href="/" onClick={onNavigate}>学習履歴へ戻る</a>
      <h2 id="learning-record-detail-heading">学習記録の詳細</h2>

      {result === "loading" && <p role="status">学習記録を読み込んでいます</p>}
      {result === "not-found" && <p role="alert">学習記録が見つかりませんでした</p>}
      {result === "failed" && <p role="alert">学習記録を取得できませんでした</p>}
      {typeof result === "object" && (
        <>
          <h3>{result.theme}</h3>
          {result.repository && <p>リポジトリ：{result.repository}</p>}
          <p>
            保存日時：
            <time dateTime={result.created_at}>
              {new Date(result.created_at).toLocaleString()}
            </time>
          </p>
          <section aria-labelledby="current-review-heading" className={canReview ? "current-review is-due" : "current-review"}>
            <h4 id="current-review-heading">{reviewHeading(result.review)}</h4>
            {canReview && (
              <>
                <p>
                  期限：
                  <time dateTime={review.due_at}>{new Date(review.due_at).toLocaleString()}</time>
                </p>
                <p>結果を保存しても復習期限は変わりません。</p>
                <div className="review-results">
                  {reviewResults.map((reviewResult) => (
                    <button
                      key={reviewResult}
                      type="button"
                      disabled={reviewLocked}
                      onClick={() => void handleSaveReview(reviewResult)}
                    >
                      {reviewResult}
                    </button>
                  ))}
                </div>
                {saveError && <p role="alert">{saveError}</p>}
                <button
                  className="resume-copy-button"
                  type="button"
                  disabled={copyState === "copying" || reviewLocked}
                  onClick={() => void handleCopyResumeRequest(decodeURIComponent(encodedRecordId))}
                >
                  再開用の依頼文をコピー
                </button>
                {copyState === "copied" && <p role="status">コピーしました</p>}
                {copyState === "failed" && <p role="alert">コピーできませんでした</p>}
              </>
            )}
            {(result.review.ended || !result.review.completed) && (
              <button
                className="review-end-button"
                type="button"
                disabled={reviewLocked}
                onClick={() => void handleSetReviewEnded(!result.review.ended)}
              >
                {result.review.ended ? "再開する" : "復習を終える"}
              </button>
            )}
            {endError && <p role="alert">復習の状態を変更できませんでした</p>}
          </section>
          {result.questions.map(({ prompt, answer, feedback }, index) => (
            <section key={index} aria-labelledby={`question-${index}`}>
              <h4 id={`question-${index}`}>問題 {index + 1}</h4>
              <p className="learning-record-text">{prompt}</p>
              <dl>
                <dt>回答</dt>
                <dd className="learning-record-text">{answer.text}</dd>
                {answer.code && (
                  <>
                    <dt>回答コード</dt>
                    <dd><pre><code>{answer.code}</code></pre></dd>
                  </>
                )}
                <dt>ヒント利用</dt>
                <dd>{answer.hint_used === null ? "記録なし" : answer.hint_used ? "あり" : "なし"}</dd>
                <dt>理解度</dt>
                <dd>{feedback.understanding}</dd>
                <dt>解説</dt>
                <dd className="learning-record-text">{feedback.explanation}</dd>
              </dl>
            </section>
          ))}
          <hr className="learning-record-delete-divider" />
          <section aria-labelledby="learning-record-delete-heading" className="learning-record-delete">
            <h3 id="learning-record-delete-heading">学習記録の削除</h3>
            {!confirmingDelete ? (
              <button
                className="learning-record-delete-button"
                type="button"
                disabled={saving}
                onClick={() => {
                  setConfirmingDelete(true)
                  setDeleteError(null)
                }}
              >
                この記録を削除
              </button>
            ) : (
              <div className="learning-record-delete-confirm">
                <p>テーマ：{result.theme}</p>
                <p>
                  保存日時：
                  <time dateTime={result.created_at}>
                    {new Date(result.created_at).toLocaleString()}
                  </time>
                </p>
                <p>削除すると元に戻せません。復習結果も一緒に消えます。</p>
                <div className="learning-record-delete-actions">
                  <button
                    className="learning-record-delete-confirm-button"
                    type="button"
                    disabled={saving}
                    onClick={() => void handleDelete()}
                  >
                    削除する
                  </button>
                  <button
                    className="learning-record-delete-cancel-button"
                    type="button"
                    disabled={saving}
                    onClick={() => {
                      setConfirmingDelete(false)
                      setDeleteError(null)
                    }}
                  >
                    キャンセル
                  </button>
                </div>
                {deleteError && <p role="alert">{deleteError}</p>}
              </div>
            )}
          </section>
        </>
      )}
    </section>
  )
}
