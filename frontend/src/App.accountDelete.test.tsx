import { render, screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, expect, it, vi } from "vitest"
import App from "./App"
import { accountDeleteError, accountDeleteWarning } from "./account/AccountDeleteSection"

const githubLogin = "octocat"
const historyTheme = "学習テーマ keep"

function installFetch(
  deleteAccount?: (init: RequestInit) => Response | Promise<Response>,
  options: {
    loggedIn?: boolean
    meAfterDelete?: boolean
  } = {},
) {
  let deleted = false
  const fetchMock = vi.fn(async (input: string, init?: RequestInit) => {
    const url = new URL(input)
    switch (url.pathname) {
      case "/health":
        return Response.json({ status: "ok" })
      case "/auth/me": {
        const loggedIn = options.loggedIn ?? true
        if (!loggedIn || (deleted && options.meAfterDelete === false)) {
          return new Response(null, { status: 401 })
        }
        return Response.json({
          id: "user-1",
          github_login: githubLogin,
          display_name: "Octo",
          avatar_url: null,
        })
      }
      case "/pr-snapshots":
        return Response.json([])
      case "/web/notification-email":
        return Response.json({})
      case "/connection-tokens":
        return Response.json([])
      case "/web/learning-records":
        return Response.json({
          records: [{ id: "keep", theme: historyTheme, created_at: "2026-11-19T10:15:00Z" }],
          has_more: false,
        })
      case "/web/reviews/due":
        return Response.json({
          records: [{
            id: "due",
            theme: "期限の記録",
            stage: 1,
            due_at: "2026-12-03T10:15:00Z",
          }],
        })
      case "/web/account/delete":
        expect(init?.method).toBe("POST")
        expect(init?.credentials).toBe("include")
        if (!deleteAccount) throw new Error("unexpected account delete")
        {
          const response = await deleteAccount(init ?? {})
          if (response.status === 204) deleted = true
          return response
        }
      default:
        if (url.pathname.startsWith("/web/learning-records/")) {
          return new Response(null, { status: 404 })
        }
        throw new Error(`unexpected fetch ${url.pathname}`)
    }
  })
  vi.stubGlobal("fetch", fetchMock)
  return fetchMock
}

afterEach(() => {
  window.history.replaceState(null, "", "/")
  vi.unstubAllGlobals()
})

async function renderHome() {
  render(<App />)
  await screen.findByRole("heading", { name: "アカウント削除" })
  await screen.findByRole("link", { name: historyTheme })
  await screen.findByRole("link", { name: "期限の記録" })
  await screen.findByLabelText("メールアドレス")
  await screen.findByRole("button", { name: "追加する" })
}

async function openConfirm() {
  const user = userEvent.setup()
  await user.click(screen.getByRole("button", { name: "アカウントを削除する" }))
  return user
}

function confirmSection() {
  return within(screen.getByRole("region", { name: "アカウント削除" }))
}

it("未ログインではアカウント削除欄を出さない", async () => {
  installFetch(undefined, { loggedIn: false })
  render(<App />)

  expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
  expect(screen.queryByRole("heading", { name: "アカウント削除" })).not.toBeInTheDocument()
})

it("ログイン中ホームの最下部にアカウント削除欄を出す", async () => {
  installFetch()
  await renderHome()

  const email = screen.getByRole("region", { name: "復習通知のメール" })
  const account = screen.getByRole("region", { name: "アカウント削除" })
  expect(email.compareDocumentPosition(account) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect(screen.getByRole("button", { name: "アカウントを削除する" })).toBeEnabled()
})

it("確認欄を出し、キャンセルで通常のホームへ戻す", async () => {
  installFetch()
  await renderHome()
  const user = await openConfirm()

  const confirm = confirmSection()
  expect(confirm.getByText("アカウントを削除しますか？")).toBeInTheDocument()
  expect(confirm.getByText(accountDeleteWarning)).toBeInTheDocument()
  expect(confirm.getByLabelText(`確認のため、ユーザー名（${githubLogin}）を入力してください`)).toHaveValue("")
  expect(confirm.getByRole("button", { name: "アカウントを削除する" })).toBeDisabled()
  expect(confirm.getByRole("button", { name: "キャンセル" })).toBeEnabled()

  await user.click(confirm.getByRole("button", { name: "キャンセル" }))
  expect(screen.getByRole("button", { name: "アカウントを削除する" })).toBeEnabled()
  expect(screen.queryByText(accountDeleteWarning)).not.toBeInTheDocument()
  expect(screen.getByRole("button", { name: "ログアウト" })).toBeEnabled()
})

it("ユーザー名が完全一致したときだけ削除ボタンを有効にする", async () => {
  installFetch()
  await renderHome()
  const user = await openConfirm()
  const input = confirmSection().getByLabelText(`確認のため、ユーザー名（${githubLogin}）を入力してください`)
  const deleteButton = confirmSection().getByRole("button", { name: "アカウントを削除する" })

  await user.type(input, "octoca")
  expect(deleteButton).toBeDisabled()
  await user.type(input, "t")
  expect(deleteButton).toBeEnabled()
  await user.type(input, "x")
  expect(deleteButton).toBeDisabled()
  await user.clear(input)
  await user.type(input, "Octocat")
  expect(deleteButton).toBeDisabled()
  await user.clear(input)
  await user.type(input, ` ${githubLogin}`)
  expect(deleteButton).toBeDisabled()
})

it("確認中はホームの他操作を止め、キャンセルでまた押せる", async () => {
  installFetch()
  await renderHome()
  const user = await openConfirm()

  expect(screen.getByRole("button", { name: "ログアウト" })).toBeDisabled()
  expect(screen.getByRole("button", { name: "取り込む" })).toBeDisabled()
  expect(screen.getByRole("button", { name: "追加する" })).toBeDisabled()
  expect(screen.getByLabelText("メールアドレス")).toBeDisabled()
  expect(screen.getByLabelText("公開 PR の URL")).toBeDisabled()
  await user.click(screen.getByRole("link", { name: historyTheme }))
  expect(window.location.pathname).toBe("/")
  await user.click(screen.getByRole("link", { name: "期限の記録" }))
  expect(window.location.pathname).toBe("/")

  await user.click(confirmSection().getByRole("button", { name: "キャンセル" }))
  expect(screen.getByRole("button", { name: "ログアウト" })).toBeEnabled()
  expect(screen.getByRole("button", { name: "取り込む" })).toBeEnabled()
  expect(screen.getByRole("button", { name: "追加する" })).toBeEnabled()
  expect(screen.getByLabelText("メールアドレス")).toBeEnabled()
})

it("削除に成功すると未ログインのホームへ切り替え、完了通知を出す", async () => {
  const remove = vi.fn(() => new Response(null, { status: 204 }))
  installFetch(remove, { meAfterDelete: false })
  await renderHome()
  const user = await openConfirm()
  await user.type(
    confirmSection().getByLabelText(`確認のため、ユーザー名（${githubLogin}）を入力してください`),
    githubLogin,
  )
  await user.click(confirmSection().getByRole("button", { name: "アカウントを削除する" }))

  expect(remove).toHaveBeenCalledWith(expect.objectContaining({
    method: "POST",
    credentials: "include",
  }))
  expect(await screen.findByText("アカウントを削除しました")).toBeInTheDocument()
  const login = screen.getByRole("link", { name: "GitHubでログイン" })
  expect(screen.getByText("アカウントを削除しました").compareDocumentPosition(login) & Node.DOCUMENT_POSITION_FOLLOWING)
    .toBeTruthy()
  expect(screen.queryByRole("heading", { name: "アカウント削除" })).not.toBeInTheDocument()
  expect(window.location.search).toBe("")
})

it("完了通知は再読み込みでは残さない", async () => {
  installFetch(() => new Response(null, { status: 204 }), { meAfterDelete: false })
  const { unmount } = render(<App />)
  await screen.findByRole("heading", { name: "アカウント削除" })
  const user = userEvent.setup()
  await user.click(screen.getByRole("button", { name: "アカウントを削除する" }))
  await user.type(
    confirmSection().getByLabelText(`確認のため、ユーザー名（${githubLogin}）を入力してください`),
    githubLogin,
  )
  await user.click(confirmSection().getByRole("button", { name: "アカウントを削除する" }))
  expect(await screen.findByText("アカウントを削除しました")).toBeInTheDocument()

  unmount()
  render(<App />)
  expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
  expect(screen.queryByText("アカウントを削除しました")).not.toBeInTheDocument()
})

it("送信中は確認欄とホームの他操作を止め、二重送信しない", async () => {
  const remove = vi.fn((_init: RequestInit) => new Promise<Response>(() => {}))
  installFetch(remove)
  const { unmount } = render(<App />)
  await screen.findByRole("heading", { name: "アカウント削除" })
  await screen.findByLabelText("メールアドレス")
  const user = userEvent.setup()
  await user.click(screen.getByRole("button", { name: "アカウントを削除する" }))
  await user.type(
    confirmSection().getByLabelText(`確認のため、ユーザー名（${githubLogin}）を入力してください`),
    githubLogin,
  )
  await user.click(confirmSection().getByRole("button", { name: "アカウントを削除する" }))

  expect(confirmSection().getByLabelText(`確認のため、ユーザー名（${githubLogin}）を入力してください`)).toBeDisabled()
  expect(confirmSection().getByRole("button", { name: "アカウントを削除する" })).toBeDisabled()
  expect(confirmSection().getByRole("button", { name: "キャンセル" })).toBeDisabled()
  expect(screen.getByRole("button", { name: "ログアウト" })).toBeDisabled()
  expect(screen.getByRole("button", { name: "取り込む" })).toBeDisabled()
  expect(remove).toHaveBeenCalledTimes(1)

  unmount()
  expect(remove.mock.calls[0][0].signal?.aborted).toBe(true)
})

it("確認中にブラウザの戻るで詳細へ移ると、詳細の操作を止めない", async () => {
  installFetch()
  await renderHome()
  await openConfirm()
  expect(screen.getByRole("button", { name: "ログアウト" })).toBeDisabled()

  window.history.pushState(null, "", "/learning-records/keep")
  window.dispatchEvent(new PopStateEvent("popstate"))

  expect(await screen.findByRole("link", { name: "学習履歴へ戻る" })).toBeInTheDocument()
  expect(screen.getByRole("button", { name: "ログアウト" })).toBeEnabled()
  const user = userEvent.setup()
  await user.click(screen.getByRole("link", { name: "学習履歴へ戻る" }))
  expect(window.location.pathname).toBe("/")
  expect(await screen.findByRole("heading", { name: "アカウント削除" })).toBeInTheDocument()
  expect(screen.getByRole("button", { name: "ログアウト" })).toBeEnabled()
})

it.each([
  { failure: "403", respond: () => Response.json({ error: "cross_origin_forbidden" }, { status: 403 }) },
  { failure: "500", respond: () => Response.json({ error: "internal_error" }, { status: 500 }) },
  { failure: "403", respond: () => Response.json({ error: "forbidden" }, { status: 403 }) },
  { failure: "通信失敗", respond: () => Promise.reject(new Error("offline")) },
])("削除が$failureならログイン中の画面にとどまり、確認欄の下にエラーを出す", async ({ respond }) => {
  installFetch(respond)
  await renderHome()
  const user = await openConfirm()
  await user.type(
    confirmSection().getByLabelText(`確認のため、ユーザー名（${githubLogin}）を入力してください`),
    githubLogin,
  )
  await user.click(confirmSection().getByRole("button", { name: "アカウントを削除する" }))

  const confirm = confirmSection()
  expect(await confirm.findByRole("alert")).toHaveTextContent(accountDeleteError)
  expect(screen.getByRole("heading", { name: "アカウント削除" })).toBeInTheDocument()
  expect(screen.queryByRole("link", { name: "GitHubでログイン" })).not.toBeInTheDocument()
  expect(confirm.getByRole("button", { name: "アカウントを削除する" })).toBeEnabled()
  expect(screen.getByRole("button", { name: "ログアウト" })).toBeDisabled()
})

it("削除APIの401で既存のGitHubログインへ戻し、完了通知は出さない", async () => {
  installFetch(() => Response.json({ error: "unauthorized" }, { status: 401 }))
  await renderHome()
  const user = await openConfirm()
  await user.type(
    confirmSection().getByLabelText(`確認のため、ユーザー名（${githubLogin}）を入力してください`),
    githubLogin,
  )
  await user.click(confirmSection().getByRole("button", { name: "アカウントを削除する" }))

  expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
  expect(screen.queryByText("アカウントを削除しました")).not.toBeInTheDocument()
  expect(screen.queryByRole("heading", { name: "アカウント削除" })).not.toBeInTheDocument()
})

it("キャンセルすると入力とエラーを消す", async () => {
  installFetch(() => Response.json({ error: "internal_error" }, { status: 500 }))
  await renderHome()
  const user = await openConfirm()
  const input = confirmSection().getByLabelText(`確認のため、ユーザー名（${githubLogin}）を入力してください`)
  await user.type(input, githubLogin)
  await user.click(confirmSection().getByRole("button", { name: "アカウントを削除する" }))
  expect(await confirmSection().findByRole("alert")).toHaveTextContent(accountDeleteError)

  await user.click(confirmSection().getByRole("button", { name: "キャンセル" }))
  await user.click(screen.getByRole("button", { name: "アカウントを削除する" }))
  expect(confirmSection().getByLabelText(`確認のため、ユーザー名（${githubLogin}）を入力してください`)).toHaveValue("")
  expect(confirmSection().queryByRole("alert")).not.toBeInTheDocument()
  expect(confirmSection().getByRole("button", { name: "アカウントを削除する" })).toBeDisabled()
})
