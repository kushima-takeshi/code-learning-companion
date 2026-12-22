import { useEffect, useRef, useState, type FormEvent } from "react"
import { deleteAccount } from "../api/account"
import "./AccountDeleteSection.css"

export const accountDeleteWarning =
  "アカウントを削除すると、学習記録・復習履歴・通知設定・連携トークン・取り込み済みPRがすべて消え、元に戻せません。"

export const accountDeleteError =
  "アカウントを削除できませんでした。時間をおいて、もう一度お試しください。"

export function AccountDeletedMessage() {
  return (
    <p className="account-deleted-notice" role="status">
      アカウントを削除しました
    </p>
  )
}

export function AccountDeleteSection({
  githubLogin,
  onDeleted,
  onSessionExpired,
  onBusyChange,
}: {
  githubLogin: string
  onDeleted: () => void
  onSessionExpired: () => void
  onBusyChange: (busy: boolean) => void
}) {
  const [confirming, setConfirming] = useState(false)
  const [loginInput, setLoginInput] = useState("")
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const request = useRef<AbortController | null>(null)
  const matched = loginInput === githubLogin

  useEffect(() => {
    onBusyChange(confirming || submitting)
  }, [confirming, submitting, onBusyChange])

  useEffect(() => {
    return () => {
      request.current?.abort()
      onBusyChange(false)
    }
  }, [onBusyChange])

  function openConfirm() {
    setConfirming(true)
    setLoginInput("")
    setError(null)
  }

  function cancelConfirm() {
    if (submitting) return
    setConfirming(false)
    setLoginInput("")
    setError(null)
  }

  async function handleDelete(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!matched || request.current) return

    const controller = new AbortController()
    request.current = controller
    setSubmitting(true)
    setError(null)

    try {
      const outcome = await deleteAccount(controller.signal)
      if (controller.signal.aborted) return

      if (outcome === "deleted") {
        onDeleted()
      } else {
        onSessionExpired()
      }
    } catch {
      if (!controller.signal.aborted) setError(accountDeleteError)
    } finally {
      request.current = null
      if (!controller.signal.aborted) setSubmitting(false)
    }
  }

  return (
    <>
      <hr className="account-delete-divider" />
      <section aria-labelledby="account-delete-heading" className="account-delete">
        <h2 id="account-delete-heading">アカウント削除</h2>
        {!confirming ? (
          <button
            className="account-delete-open-button"
            type="button"
            onClick={openConfirm}
          >
            アカウントを削除する
          </button>
        ) : (
          <>
            <form className="account-delete-confirm" onSubmit={(event) => void handleDelete(event)}>
              <p className="account-delete-question">アカウントを削除しますか？</p>
              <p className="account-delete-warning">{accountDeleteWarning}</p>
              <label htmlFor="account-delete-login">
                確認のため、ユーザー名（{githubLogin}）を入力してください
              </label>
              <input
                id="account-delete-login"
                className="account-delete-login"
                value={loginInput}
                autoComplete="off"
                spellCheck={false}
                disabled={submitting}
                onChange={(event) => setLoginInput(event.target.value)}
              />
              <div className="account-delete-actions">
                <button
                  className="account-delete-confirm-button"
                  type="submit"
                  disabled={!matched || submitting}
                >
                  アカウントを削除する
                </button>
                <button
                  className="account-delete-cancel-button"
                  type="button"
                  disabled={submitting}
                  onClick={cancelConfirm}
                >
                  キャンセル
                </button>
              </div>
            </form>
            {error && <p className="account-delete-error" role="alert">{error}</p>}
          </>
        )}
      </section>
    </>
  )
}
