import type { SnapshotSummary } from "./api/prSnapshots"
import { createSnapshot, listSnapshots } from "./api/prSnapshots"
import type { CurrentUser } from "./api/auth"
import { useCallback, useEffect, useRef, useState, type MouseEvent } from "react"
import { apiBaseURL, fetchHealth } from "./api/health"
import { fetchMe, logout } from "./api/auth"
import type { CreateSnapshotResponse } from "./api/prSnapshots"
import {
  AccountDeleteSection,
  AccountDeletedMessage,
} from "./account/AccountDeleteSection"
import { ConnectionSection } from "./connection/ConnectionSection"
import { DueReviewsSection } from "./learning/DueReviewsSection"
import { LearningHistorySection } from "./learning/LearningHistorySection"
import { LearningRecordDetailSection } from "./learning/LearningRecordDetailSection"
import {
  NotificationEmailConfirmationMessage,
  NotificationEmailSection,
  type NotificationEmailConfirmation,
} from "./learning/NotificationEmailSection"

function HomeNotificationEmail({
  confirmation,
  onSessionExpired,
}: {
  confirmation: NotificationEmailConfirmation | null
  onSessionExpired: () => void
}) {
  return <NotificationEmailSection confirmation={confirmation} onSessionExpired={onSessionExpired} />
}

function App() {
  const [health, setHealth] = useState("loading")
  const [user, setUser] = useState<CurrentUser | null>(null)
  const [authLoading, setAuthLoading] = useState(true)
  const [authError, setAuthError] = useState<string | null>(null)
  const [logoutPending, setLogoutPending] = useState(false)
  const [logoutError, setLogoutError] = useState<string | null>(null)
  const [snapshots, setSnapshots] = useState<SnapshotSummary[]>([])
  const [snapshotsLoading, setSnapshotsLoading] = useState(false)
  const [snapshotsError, setSnapshotsError] = useState<string | null>(null)
  const [prURL, setPrURL] = useState("")
  const conversationFileInput = useRef<HTMLInputElement>(null)
  const [importPending, setImportPending] = useState(false)
  const [importError, setImportError] = useState<string | null>(null)
  const [importResult, setImportResult] =
    useState<CreateSnapshotResponse | null>(null)
  const [pathname, setPathname] = useState(() => window.location.pathname)
  const [recordDeleted, setRecordDeleted] = useState(false)
  const [accountDeleted, setAccountDeleted] = useState(false)
  const [accountDeleteBusy, setAccountDeleteBusy] = useState(false)
  const detailId = pathname.match(/^\/learning-records\/([^/]+)\/?$/)?.[1]
  const [confirmationParam] = useState(() =>
    detailId === undefined ? new URLSearchParams(window.location.search).get("notification_email") : null,
  )
  const confirmation = confirmationParam === "verified" || confirmationParam === "invalid" || confirmationParam === "error"
    ? confirmationParam
    : null
  const isHomeReady = !authLoading && !authError && detailId === undefined
  const showHome = isHomeReady && user !== null

  const handleSessionExpired = useCallback(() => {
    setAccountDeleteBusy(false)
    setUser(null)
  }, [])

  const handleAccountDeleted = useCallback(() => {
    setAccountDeleteBusy(false)
    setAccountDeleted(true)
    setUser(null)
  }, [])

  useEffect(() => {
    if (!isHomeReady || confirmationParam === null) return

    const url = new URL(window.location.href)
    if (url.searchParams.get("notification_email") !== confirmationParam) return

    url.searchParams.delete("notification_email")
    window.history.replaceState(window.history.state, "", url)
  }, [isHomeReady, confirmationParam])

  useEffect(() => {
    const syncPathname = () => {
      setPathname(window.location.pathname)
      if (window.location.pathname !== "/") setRecordDeleted(false)
    }
    window.addEventListener("popstate", syncPathname)
    return () => window.removeEventListener("popstate", syncPathname)
  }, [])

  function handleNavigate(event: MouseEvent<HTMLAnchorElement>) {
    if (accountDeleteBusy) {
      event.preventDefault()
      return
    }
    if (event.defaultPrevented || event.button !== 0 || event.metaKey ||
        event.ctrlKey || event.shiftKey || event.altKey) return

    event.preventDefault()
    navigate(event.currentTarget.href)
  }

  function navigate(href: string, deleted = false) {
    window.history.pushState(null, "", href)
    setPathname(window.location.pathname)
    setRecordDeleted(deleted)
  }

  useEffect(() => {
    let ignore = false

    fetchHealth()
      .then((body) => {
        if (!ignore) {
          setHealth(body.status)
        }
      })
      .catch((err: unknown) => {
        if (!ignore) {
          setHealth(err instanceof Error ? err.message : "request failed")
        }
      })

    return () => {
      ignore = true
    }
  }, [])

  useEffect(() => {
    let ignore = false

    async function checkAuth() {
      try {
        const currentUser = await fetchMe()

        if (!ignore) {
          setUser(currentUser)
          setAuthError(null)
        }
      } catch (err: unknown) {
        if (!ignore) {
          setAuthError(
            err instanceof Error
              ? err.message
              : "ログイン状態を確認できませんでした",
          )
        }
      } finally {
        if (!ignore) {
          setAuthLoading(false)
        }
      }
    }

    checkAuth()

    return () => {
      ignore = true
    }
  }, [])

  useEffect(() => {
    if (user === null) {
      setSnapshots([])
      setSnapshotsLoading(false)
      setSnapshotsError(null)
      return
    }
    if (!showHome) return

    let ignore = false

    async function loadSnapshots() {
      setSnapshotsLoading(true)
      setSnapshotsError(null)

      try {
        const items = await listSnapshots()

        if (!ignore) {
          setSnapshots(items)
        }
      } catch {
        if (!ignore) {
          setSnapshotsError("取り込み履歴を取得できませんでした")
        }
      } finally {
        if (!ignore) {
          setSnapshotsLoading(false)
        }
      }
    }

    loadSnapshots()

    return () => {
      ignore = true
    }
  }, [user, showHome])

  async function handleImport(conversationFile: File | null) {
    setImportPending(true)
    setImportError(null)
    setImportResult(null)

    try {
      const result = await createSnapshot(prURL, conversationFile)
      setImportResult(result)
      setSnapshotsLoading(true)
      setSnapshotsError(null)

      try {
        const items = await listSnapshots()
        setSnapshots(items)
      } catch {
        setSnapshotsError(
          "PR は保存しましたが、取り込み履歴を取得できませんでした",
        )
      } finally {
        setSnapshotsLoading(false)
      }
    } catch (err: unknown) {
      const code = err instanceof Error ? err.message : ""

      switch (code) {
        case "invalid_url":
          setImportError("GitHub の公開 PR の URL を入力してください")
          break

        case "pr_not_found":
          setImportError(
            "公開 PR のみ対応しています。URL と公開状態を確認してください",
          )
          break

        case "github_unavailable":
          setImportError(
            "GitHub から取得できませんでした。時間をおいて再試行してください",
          )
          break

        default:
          setImportError("取り込みできませんでした")
      }
    } finally {
      setImportPending(false)
    }
  }

  async function handleLogout() {
    setLogoutPending(true)
    setLogoutError(null)

    try {
      await logout()
      const currentUser = await fetchMe()
      setUser(currentUser)
    } catch (err: unknown) {
      setLogoutError(
        err instanceof Error
          ? err.message
          : "ログアウト後の状態を確認できませんでした",
      )
    } finally {
      setLogoutPending(false)
    }
  }

  return (
    <main style={{ padding: "2rem", fontFamily: "sans-serif" }}>
      <h1>Code Learning Companion</h1>
      <p>API health: {health}</p>

      {authLoading ? (
        <p>確認中</p>
      ) : authError ? (
        <p role="alert">{authError}</p>
      ) : user ? (
        <div>
          <p>{user.display_name || user.github_login}</p>

          {user.avatar_url && (
            <img
              src={user.avatar_url}
              alt="プロフィール画像"
              width={64}
              height={64}
            />
          )}

          <button
            type="button"
            onClick={handleLogout}
            disabled={logoutPending || importPending || accountDeleteBusy}
          >
            {logoutPending ? "ログアウト中…" : "ログアウト"}
          </button>

          {logoutError && <p role="alert">{logoutError}</p>}

          {detailId !== undefined && (
            <LearningRecordDetailSection
              key={`${user.id}:${detailId}`}
              encodedRecordId={detailId}
              onNavigate={handleNavigate}
              onReviewSaved={() => navigate("/")}
              onDeleted={() => navigate("/", true)}
              onSessionExpired={handleSessionExpired}
            />
          )}
        </div>
      ) : (
        <div>
          {new URLSearchParams(window.location.search).has("auth_error") && (
            <p role="alert">ログインできませんでした</p>
          )}

          {isHomeReady && <NotificationEmailConfirmationMessage confirmation={confirmation} />}

          {accountDeleted && <AccountDeletedMessage />}

          <a href={`${apiBaseURL()}/auth/github/login`}>
            GitHubでログイン
          </a>
        </div>
      )}

      {showHome && (
        <div>
          <fieldset
            className="home-operations"
            disabled={accountDeleteBusy}
            onClick={(event) => {
              if (!accountDeleteBusy) return
              const target = event.target
              if (target instanceof Element && target.closest("a")) {
                event.preventDefault()
              }
            }}
          >
            <DueReviewsSection
              key={`due-reviews-${user.id}`}
              onNavigate={handleNavigate}
              onSessionExpired={handleSessionExpired}
            />
            <LearningHistorySection
              key={user.id}
              deletedNotice={recordDeleted}
              onNavigate={handleNavigate}
              onSessionExpired={handleSessionExpired}
            />

            <section>
              <h2>PR を取り込む</h2>

              <form
                onSubmit={(event) => {
                  event.preventDefault()
                  void handleImport(conversationFileInput.current?.files?.[0] ?? null)
                }}
              >
                <div>
                  <label htmlFor="pr-url">公開 PR の URL</label>
                  <input
                    id="pr-url"
                    type="url"
                    value={prURL}
                    onChange={(event) => setPrURL(event.target.value)}
                    placeholder="https://github.com/owner/repo/pull/123"
                    required
                  />
                </div>

                <div>
                  <label htmlFor="conversation-file">
                    会話の Markdown ファイル（任意）
                  </label>
                  <input
                    id="conversation-file"
                    type="file"
                    ref={conversationFileInput}
                  />
                </div>
                <button type="submit" disabled={importPending}>
                  {importPending ? "取り込んでいます" : "取り込む"}
                </button>

                {importError && <p role="alert">{importError}</p>}

                {importResult && (
                  <div>
                    <p role="status">
                      {importResult.warning
                        ? "PR は保存しました。Markdown を選び直してください"
                        : "PR を保存しました"}
                    </p>
                    <h3>{importResult.title}</h3>

                    <p>
                      <a
                        href={importResult.html_url}
                        target="_blank"
                        rel="noreferrer"
                      >
                        {importResult.html_url}
                      </a>
                    </p>

                    <p>
                      head SHA：<code>{importResult.head_sha}</code>
                    </p>
                    <h4>変更ファイル</h4>

                    {importResult.changed_files.length === 0 ? (
                      <p>変更ファイルはありません</p>
                    ) : (
                      <ul>
                        {importResult.changed_files.map((filename) => (
                          <li key={filename}>
                            <code>{filename}</code>
                          </li>
                        ))}
                      </ul>
                    )}
                    <p>
                      会話ファイル：
                      {importResult.conversation_filename ?? "保存なし"}
                    </p>
                  </div>
                )}
              </form>
            </section>
            <section>
              <h2>取り込み履歴</h2>

              {snapshotsLoading ? (
                <p>履歴を読み込んでいます</p>
              ) : snapshotsError ? (
                <p role="alert">{snapshotsError}</p>
              ) : snapshots.length === 0 ? (
                <p>取り込み履歴はまだありません</p>
              ) : (
                <ul>
                  {snapshots.map((snapshot) => (
                    <li key={snapshot.ID}>
                      <a
                        href={snapshot.HTMLURL}
                        target="_blank"
                        rel="noreferrer"
                      >
                        {snapshot.Title}
                      </a>
                      <p>{snapshot.HTMLURL}</p>
                      <p>
                        head SHA：<code>{snapshot.HeadSHA}</code>
                      </p>
                      <p>
                        取り込み日時：
                        {new Date(snapshot.CreatedAt).toLocaleString()}
                      </p>
                    </li>
                  ))}
                </ul>
              )}
            </section>
            <ConnectionSection />
            <HomeNotificationEmail
              key={`notification-email-${user.id}`}
              confirmation={confirmation}
              onSessionExpired={handleSessionExpired}
            />
          </fieldset>
          <AccountDeleteSection
            key={`account-delete-${user.id}`}
            githubLogin={user.github_login}
            onDeleted={handleAccountDeleted}
            onSessionExpired={handleSessionExpired}
            onBusyChange={setAccountDeleteBusy}
          />
        </div>
      )}
    </main>
  )
}

export default App
