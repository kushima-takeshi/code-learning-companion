import { render, screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"
import App from "./App"

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  })
}

function pathOf(input: RequestInfo | URL): string {
  const raw =
    typeof input === "string"
      ? input
      : input instanceof URL
        ? input.toString()
        : input.url
  return new URL(raw).pathname
}

afterEach(() => {
  window.history.replaceState(null, "", "/")
  vi.unstubAllGlobals()
})

function installFetch(
  session: { loggedIn: boolean; authFailure?: boolean },
  notificationEmail: (init?: RequestInit) => Response = () => jsonResponse({}),
) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = pathOf(input)
      if (path === "/health") {
        return jsonResponse({ status: "ok" })
      }
      if (path === "/auth/me") {
        if (session.authFailure) return jsonResponse({}, 500)
        if (!session.loggedIn) {
          return new Response(null, { status: 401 })
        }
        return jsonResponse({
          id: "user-1",
          github_login: "octocat",
          display_name: "Octo",
          avatar_url: null,
        })
      }
      if (path === "/auth/logout") {
        session.loggedIn = false
        return new Response(null, { status: 204 })
      }
      if (path === "/pr-snapshots") {
        return jsonResponse([])
      }
      if (path === "/web/learning-records") {
        return jsonResponse({ records: [], has_more: false })
      }
      if (path === "/web/reviews/due") {
        return jsonResponse({ records: [] })
      }
      if (path === "/web/notification-email" || path === "/web/notification-email/unsubscribe") {
        return notificationEmail(init)
      }
      if (path === "/connection-tokens" && (!init || init.method === undefined)) {
        return jsonResponse([])
      }
      if (path === "/web/learning-records/record-id") {
        return jsonResponse({ error: "internal_error" }, 500)
      }
      throw new Error(`unexpected fetch ${path}`)
    }),
  )
}

describe("接続セクションの置き場所", () => {
  it("未ログインの単一ページには出さない", async () => {
    installFetch({ loggedIn: false })
    render(<App />)

    expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
    expect(
      screen.queryByRole("heading", { name: "AIツールの接続" }),
    ).not.toBeInTheDocument()
  })

  it("ログイン後の取り込み履歴の下に出し、ログアウトで消す", async () => {
    const user = userEvent.setup()
    installFetch({ loggedIn: true })
    render(<App />)

    const history = await screen.findByRole("heading", { name: "取り込み履歴" })
    const connection = await screen.findByRole("heading", {
      name: "AIツールの接続",
    })
    expect(
      history.compareDocumentPosition(connection) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy()
    expect(screen.getByRole("heading", { name: "Code Learning Companion" })).toBeInTheDocument()

    await user.click(screen.getByRole("button", { name: "ログアウト" }))
    expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
    expect(
      screen.queryByRole("heading", { name: "AIツールの接続" }),
    ).not.toBeInTheDocument()
  })
})

describe("復習通知のメール", () => {
  const heading = "復習通知のメール"

  it("ログイン後のホームで接続欄の下に表示する", async () => {
    installFetch({ loggedIn: true })
    render(<App />)

    const section = await screen.findByRole("region", { name: heading })
    const connection = screen.getByRole("heading", { name: "AIツールの接続" })
    expect(connection.compareDocumentPosition(section) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(await within(section).findByText("まだ登録されていません。")).toBeInTheDocument()
  })

  it.each(["GET", "POST"])("設定APIの %s が401を返すとログイン画面に戻る", async (method) => {
    const notificationEmail = vi.fn((init?: RequestInit) =>
      (init?.method ?? "GET") === method
        ? jsonResponse({ error: "unauthorized" }, 401)
        : jsonResponse({ verified_email: "old@example.com" }),
    )
    installFetch({ loggedIn: true }, notificationEmail)
    render(<App />)

    if (method === "POST") {
      await userEvent.setup().click(await screen.findByRole("switch", { name: "復習通知を受け取る" }))
    }
    expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
    expect(screen.queryByRole("region", { name: heading })).not.toBeInTheDocument()
    expect(notificationEmail).toHaveBeenCalledTimes(method === "GET" ? 1 : 2)
  })

  it.each([
    { path: "/?notification_email=verified", loggedIn: true, authFailure: true, alert: "failed to fetch current user: 500" },
    { path: "/learning-records/record-id?notification_email=verified", loggedIn: true, authFailure: false, alert: "学習記録を取得できませんでした" },
    { path: "/learning-records/record-id?auth_error=denied&notification_email=verified", loggedIn: false, authFailure: false, alert: "ログインできませんでした" },
  ])("$path で認証または詳細の表示を優先し、欄の取得とクエリ消費をしない（$alert）", async ({ path, loggedIn, authFailure, alert }) => {
    window.history.replaceState(null, "", path)
    const notificationEmail = vi.fn(() => jsonResponse({}))
    installFetch({ loggedIn, authFailure }, notificationEmail)
    render(<App />)

    expect(await screen.findByRole("alert")).toHaveTextContent(alert)
    expect(screen.queryByText("メールアドレスを確認しました。")).not.toBeInTheDocument()
    expect(screen.queryByRole("region", { name: heading })).not.toBeInTheDocument()
    expect(notificationEmail).not.toHaveBeenCalled()
    expect(new URLSearchParams(window.location.search).get("notification_email")).toBe("verified")
  })

  const confirmationCases = [
    ["verified", "メールアドレスを確認しました。"],
    ["invalid", "この確認リンクは使えません。"],
    ["error", "確認できませんでした。時間をおいて、同じリンクをもう一度開いてください。"],
  ] as const

  it.each(confirmationCases)("未ログインでも確認結果 %s を一度表示する", async (result, message) => {
    window.history.replaceState(null, "", `/?notification_email=${result}&keep=1#home`)
    const notificationEmail = vi.fn(() => jsonResponse({}))
    installFetch({ loggedIn: false }, notificationEmail)
    const { unmount } = render(<App />)

    expect(screen.getByText("確認中")).toBeInTheDocument()
    expect(screen.queryByText(message)).not.toBeInTheDocument()
    expect(new URLSearchParams(window.location.search).get("notification_email")).toBe(result)

    expect(await screen.findByRole(result === "verified" ? "status" : "alert")).toHaveTextContent(message)
    expect(screen.getByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
    expect(screen.queryByText(/ログインしてください/)).not.toBeInTheDocument()
    expect(screen.queryByRole("heading", { name: heading })).not.toBeInTheDocument()
    expect(screen.queryByRole("textbox", { name: "メールアドレス" })).not.toBeInTheDocument()
    expect(notificationEmail).not.toHaveBeenCalled()
    expect(window.location.search).toBe("?keep=1")
    expect(window.location.hash).toBe("#home")

    unmount()
    render(<App />)
    expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
    expect(screen.queryByText(message)).not.toBeInTheDocument()
  })

  it("未ログインのホームでログイン失敗と確認結果を併記する", async () => {
    window.history.replaceState(null, "", "/?auth_error=denied&notification_email=verified")
    installFetch({ loggedIn: false })
    render(<App />)

    expect(await screen.findByRole("status")).toHaveTextContent("メールアドレスを確認しました。")
    expect(screen.getByRole("alert")).toHaveTextContent("ログインできませんでした")
    expect(window.location.search).toBe("?auth_error=denied")
  })

  it.each(confirmationCases)("確認結果 %s を一度表示し、他のクエリとフラグメントを残す", async (result, message) => {
    window.history.replaceState(null, "", `/?notification_email=${result}&keep=1&auth_error=denied#home`)
    installFetch({ loggedIn: true })
    const { unmount } = render(<App />)

    const section = within(await screen.findByRole("region", { name: heading }))
    expect(await section.findByText(message)).toBeInTheDocument()
    expect(window.location.search).toBe("?keep=1&auth_error=denied")
    expect(window.location.hash).toBe("#home")

    unmount()
    render(<App />)
    expect(await screen.findByText("まだ登録されていません。")).toBeInTheDocument()
    expect(screen.queryByText(message)).not.toBeInTheDocument()
  })

  it("不明な確認結果は表示せず、URL から取り除く", async () => {
    window.history.replaceState(null, "", "/?notification_email=unknown")
    installFetch({ loggedIn: true })
    render(<App />)

    const section = within(await screen.findByRole("region", { name: heading }))
    expect(await section.findByText("まだ登録されていません。")).toBeInTheDocument()
    expect(section.queryByRole("alert")).not.toBeInTheDocument()
    expect(section.queryByRole("status")).not.toBeInTheDocument()
    expect(window.location.search).toBe("")
  })

  it("未ログインのホームでも不明な確認結果は URL から取り除く", async () => {
    window.history.replaceState(null, "", "/?notification_email=unknown&keep=1#home")
    installFetch({ loggedIn: false })
    render(<App />)

    expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
    expect(screen.queryByRole("alert")).not.toBeInTheDocument()
    expect(screen.queryByRole("status")).not.toBeInTheDocument()
    expect(window.location.search).toBe("?keep=1")
    expect(window.location.hash).toBe("#home")
  })

  it.each(["GET", "POST"])("%s の401でGitHubログインへ戻る", async (method) => {
    installFetch({ loggedIn: true }, (init) =>
      (init?.method ?? "GET") === method ? jsonResponse({ error: "unauthorized" }, 401) : jsonResponse({}),
    )
    const user = userEvent.setup()
    render(<App />)

    if (method === "POST") {
      await user.type(await screen.findByRole("textbox", { name: "メールアドレス" }), "new@example.com")
      await user.click(screen.getByRole("checkbox"))
      await user.click(screen.getByRole("button", { name: "確認メールを送る" }))
    }

    expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
    expect(screen.queryByRole("region", { name: heading })).not.toBeInTheDocument()
  })
})
