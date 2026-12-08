import { useEffect, useRef, useState, type FormEvent } from "react"
import {
  getNotificationEmail,
  registerNotificationEmail,
  setNotificationEmailUnsubscribed,
  type NotificationEmailState,
} from "../api/notificationEmail"
import "./NotificationEmailSection.css"

export type NotificationEmailConfirmation = "verified" | "invalid" | "error"

const confirmationMessages = {
  verified: "メールアドレスを確認しました。",
  invalid: "この確認リンクは使えません。",
  error: "確認できませんでした。時間をおいて、同じリンクをもう一度開いてください。",
}

export function NotificationEmailConfirmationMessage({
  confirmation,
}: {
  confirmation: NotificationEmailConfirmation | null
}) {
  if (!confirmation) return null

  return (
    <p role={confirmation === "verified" ? "status" : "alert"}>
      {confirmationMessages[confirmation]}
    </p>
  )
}

function registrationErrorMessage(error: unknown): string {
  switch (error instanceof Error ? error.message : "") {
    case "invalid_email":
      return "メールアドレスを確認してください。"
    case "invalid_json":
      return "登録内容を送信できませんでした。"
    case "notification_email_unconfigured":
      return "確認メールの送信が設定されていません。"
    case "notification_email_send_failed":
      return "確認メールを送れませんでした。時間をおいて再試行してください。"
    default:
      return "メールアドレスを登録できませんでした。"
  }
}

export function NotificationEmailSection({
  confirmation,
  onSessionExpired,
}: {
  confirmation: NotificationEmailConfirmation | null
  onSessionExpired: () => void
}) {
  const [result, setResult] = useState<NotificationEmailState | "loading" | "failed">("loading")
  const [email, setEmail] = useState("")
  const [consented, setConsented] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [sentAfterPost, setSentAfterPost] = useState(false)
  const [switching, setSwitching] = useState(false)
  const [switchError, setSwitchError] = useState<string | null>(null)
  const requestSignal = useRef<AbortSignal | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    requestSignal.current = controller.signal

    async function loadNotificationEmail() {
      try {
        const state = await getNotificationEmail(controller.signal)
        if (controller.signal.aborted) return
        if (state === null) {
          onSessionExpired()
          return
        }
        setResult(state)
        setEmail(state.pending_email ?? "")
      } catch {
        if (!controller.signal.aborted) setResult("failed")
      }
    }

    void loadNotificationEmail()
    return () => controller.abort()
  }, [onSessionExpired])

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const signal = requestSignal.current
    if (!consented || submitting || switching || !signal || signal.aborted) return

    setSubmitting(true)
    setSubmitError(null)
    setSentAfterPost(false)
    try {
      const state = await registerNotificationEmail(email, signal)
      if (signal.aborted) return
      if (state === null) {
        onSessionExpired()
        return
      }
      setResult(state)
      setEmail(state.pending_email ?? "")
      setSentAfterPost(Boolean(state.pending_email))
      setConsented(false)
    } catch (error: unknown) {
      if (!signal.aborted) setSubmitError(registrationErrorMessage(error))
    } finally {
      if (!signal.aborted) setSubmitting(false)
    }
  }

  async function handleSwitch() {
    const signal = requestSignal.current
    if (typeof result !== "object" || !result.verified_email ||
        submitting || switching || !signal || signal.aborted) return

    setSwitching(true)
    setSwitchError(null)
    try {
      const state = await setNotificationEmailUnsubscribed(!result.unsubscribed_at, signal)
      if (signal.aborted) return
      if (state === null) {
        onSessionExpired()
        return
      }
      setResult(state)
    } catch (error: unknown) {
      if (!signal.aborted) {
        setSwitchError(error instanceof Error && error.message === "notification_email_not_verified"
          ? "確認済みのアドレスがありません。"
          : "配信の設定を変更できませんでした。")
      }
    } finally {
      if (!signal.aborted) setSwitching(false)
    }
  }

  const pendingExpired = typeof result === "object" && result.pending_email &&
    result.pending_expires_at && Date.parse(result.pending_expires_at) < Date.now()

  return (
    <section aria-labelledby="notification-email-heading" className="notification-email">
      <h2 id="notification-email-heading">復習通知のメール</h2>

      <NotificationEmailConfirmationMessage confirmation={confirmation} />
      {result === "loading" && <p role="status">メールの登録状態を読み込んでいます</p>}
      {result === "failed" && <p role="alert">メールの登録状態を取得できませんでした。</p>}
      {typeof result === "object" && (
        <>
          {!result.verified_email && !result.pending_email && <p>まだ登録されていません。</p>}
          {result.verified_email && <p>確認済み：{result.verified_email}</p>}
          {result.pending_email && (pendingExpired ? (
            <p role="status">確認待ちの期限が切れました。もう一度送ってください</p>
          ) : (
            <>
              <p>確認待ち：{result.pending_email}</p>
              {result.pending_expires_at && (
                <p>
                  期限：
                  <time dateTime={result.pending_expires_at}>
                    {new Date(result.pending_expires_at).toLocaleString()}
                  </time>
                </p>
              )}
              {sentAfterPost && !submitting && !submitError && (
                <p role="status">確認メールを送りました。24時間以内にリンクを開いてください。</p>
              )}
            </>
          ))}

          {result.verified_email && (
            <div className="notification-email-preference">
              <button
                type="button"
                role="switch"
                aria-label="復習通知を受け取る"
                aria-checked={!result.unsubscribed_at}
                aria-describedby="notification-email-preference-description"
                disabled={submitting || switching}
                onClick={handleSwitch}
              >
                <span className="notification-email-switch-track" aria-hidden="true" />
                {result.unsubscribed_at ? "配信を停止しています" : "復習通知を受け取る"}
              </button>
              <p id="notification-email-preference-description">
                {result.unsubscribed_at
                  ? "アドレスを変えても、ここをオンに戻すまで日次の復習通知は送りません。確認メールの送信はこの停止の対象外です。"
                  : "日次の復習メールを送る対象になる。"}
              </p>
              {switchError && <p role="alert">{switchError}</p>}
            </div>
          )}

          <form className="notification-email-form" onSubmit={handleSubmit}>
            <label htmlFor="notification-email-address">メールアドレス</label>
            <input
              id="notification-email-address"
              type="email"
              autoComplete="email"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              required
              disabled={submitting}
            />
            <label>
              <input
                type="checkbox"
                checked={consented}
                onChange={(event) => setConsented(event.target.checked)}
                disabled={submitting}
              />
              復習の期限が来たら、このアドレスに通知を受け取る
            </label>
            <button type="submit" disabled={!consented || submitting || switching}>
              {submitting ? "送信中…" : "確認メールを送る"}
            </button>
            {submitError && <p role="alert">{submitError}</p>}
          </form>
        </>
      )}
    </section>
  )
}
