import { act, fireEvent, render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, expect, it, vi } from "vitest"
import { NotificationEmailSection } from "./NotificationEmailSection"

const verified = { verified_email: "old@example.com" }
const pending = {
  pending_email: "new@example.com",
  pending_expires_at: "2099-12-05T02:00:00Z",
}
const expiredPending = { ...pending, pending_expires_at: "2000-01-01T00:00:00Z" }
const expired = "確認待ちの期限が切れました。もう一度送ってください"
const sent = "確認メールを送りました。24時間以内にリンクを開いてください。"

function installFetch(
  state: object,
  post?: () => Response,
  switchPost?: () => Response | Promise<Response>,
) {
  const fetchMock = vi.fn(async (input: string, init?: RequestInit) => {
    const path = new URL(input).pathname
    expect(init?.credentials).toBe("include")
    if (path === "/web/notification-email/unsubscribe" && switchPost) {
      expect(init?.method).toBe("POST")
      return switchPost()
    }
    expect(path).toBe("/web/notification-email")
    if (init?.method === "POST" && post) return post()
    expect(init?.method ?? "GET").toBe("GET")
    return Response.json(state)
  })
  vi.stubGlobal("fetch", fetchMock)
  return fetchMock
}

function renderSection() {
  render(<NotificationEmailSection confirmation={null} onSessionExpired={vi.fn()} />)
}

afterEach(() => {
  vi.unstubAllGlobals()
})

it("同意前は送らず、同意後はアドレスを送り、確認待ちを表示する", async () => {
  const post = vi.fn(() => Response.json(pending))
  const fetchMock = installFetch({}, post)
  const user = userEvent.setup()
  renderSection()

  expect(await screen.findByText("まだ登録されていません。")).toBeInTheDocument()
  const email = screen.getByRole("textbox", { name: "メールアドレス" })
  const consent = screen.getByRole("checkbox", { name: "復習の期限が来たら、このアドレスに通知を受け取る" })
  const submit = screen.getByRole("button", { name: "確認メールを送る" })
  await user.type(email, pending.pending_email)
  expect(consent).not.toBeChecked()
  expect(submit).toBeDisabled()
  await user.click(submit)
  fireEvent.submit(submit.closest("form")!)
  expect(post).not.toHaveBeenCalled()

  await user.click(consent)
  await user.click(submit)
  expect(await screen.findByText(`確認待ち：${pending.pending_email}`)).toBeInTheDocument()
  expect(screen.getByText(sent)).toBeInTheDocument()
  expect(fetchMock).toHaveBeenLastCalledWith(expect.stringContaining("/web/notification-email"), expect.objectContaining({
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: '{"email":"new@example.com"}',
  }))
  expect(consent).not.toBeChecked()
  expect(submit).toBeDisabled()
})

it("確認済みと確認待ちを並べ、端末の日時で期限を表示する", async () => {
  installFetch({ ...verified, ...pending })
  renderSection()

  expect(await screen.findByText(`確認済み：${verified.verified_email}`)).toBeInTheDocument()
  expect(screen.getByText(`確認待ち：${pending.pending_email}`)).toBeInTheDocument()
  expect(screen.queryByText(sent)).not.toBeInTheDocument()
  expect(screen.getByText(new Date(pending.pending_expires_at).toLocaleString()))
    .toHaveAttribute("datetime", pending.pending_expires_at)
  expect(screen.getByRole("textbox", { name: "メールアドレス" })).toHaveValue(pending.pending_email)
})

it("期限切れの確認待ちを再送できるようにし、確認済みのアドレスも表示する", async () => {
  const post = vi.fn(() => Response.json({ ...verified, ...pending }))
  installFetch({ ...verified, ...expiredPending }, post)
  const user = userEvent.setup()
  renderSection()

  const message = await screen.findByText(expired)
  expect(message).toHaveAttribute("role", "status")
  expect(screen.getByText(`確認済み：${verified.verified_email}`)).toBeInTheDocument()
  expect(screen.queryByText(/^確認待ち：/)).not.toBeInTheDocument()
  expect(screen.queryByText(/^期限：/)).not.toBeInTheDocument()
  expect(screen.queryByText(sent)).not.toBeInTheDocument()
  expect(screen.getByRole("textbox", { name: "メールアドレス" })).toHaveValue(pending.pending_email)

  await user.click(screen.getByRole("checkbox"))
  await user.click(screen.getByRole("button", { name: "確認メールを送る" }))

  expect(await screen.findByText(sent)).toBeInTheDocument()
  expect(screen.queryByText(expired)).not.toBeInTheDocument()
  expect(post).toHaveBeenCalledTimes(1)
})

it("POST が成功しても応答の確認待ちが期限切れなら送信成功の案内を出さない", async () => {
  installFetch(pending, () => Response.json(expiredPending))
  const user = userEvent.setup()
  renderSection()

  await screen.findByText(`確認待ち：${pending.pending_email}`)
  await user.click(screen.getByRole("checkbox"))
  await user.click(screen.getByRole("button", { name: "確認メールを送る" }))

  expect(await screen.findByText(expired)).toBeInTheDocument()
  expect(screen.queryByText(sent)).not.toBeInTheDocument()
})

it("確認済みのアドレスを再登録して確認待ちが消えたときは確認済みだけを表示する", async () => {
  installFetch({ ...verified, ...pending }, () => Response.json(verified))
  const user = userEvent.setup()
  renderSection()

  const email = await screen.findByRole("textbox", { name: "メールアドレス" })
  await user.clear(email)
  await user.type(email, verified.verified_email)
  await user.click(screen.getByRole("checkbox"))
  await user.click(screen.getByRole("button", { name: "確認メールを送る" }))

  expect(screen.getByText(`確認済み：${verified.verified_email}`)).toBeInTheDocument()
  expect(screen.queryByText(`確認待ち：${pending.pending_email}`)).not.toBeInTheDocument()
  expect(screen.queryByText(sent)).not.toBeInTheDocument()
  expect(email).toHaveValue("")
})

it.each([
  [400, "invalid_email", "メールアドレスを確認してください。"],
  [400, "invalid_json", "登録内容を送信できませんでした。"],
  [503, "notification_email_unconfigured", "確認メールの送信が設定されていません。"],
  [502, "notification_email_send_failed", "確認メールを送れませんでした。時間をおいて再試行してください。"],
  [500, "internal_error", "メールアドレスを登録できませんでした。"],
])("POST の %s %s を表示し、入力を保つ", async (status, error, message) => {
  installFetch({}, () => Response.json({ error }, { status }))
  const user = userEvent.setup()
  renderSection()

  const email = await screen.findByRole("textbox", { name: "メールアドレス" })
  await user.type(email, pending.pending_email)
  await user.click(screen.getByRole("checkbox"))
  await user.click(screen.getByRole("button", { name: "確認メールを送る" }))

  expect(await screen.findByRole("alert")).toHaveTextContent(message)
  expect(screen.getByText("まだ登録されていません。")).toBeInTheDocument()
  expect(screen.queryByText(sent)).not.toBeInTheDocument()
  expect(email).toHaveValue(pending.pending_email)
})

it("再送に失敗しても確認待ちと期限を残す", async () => {
  const post = vi.fn(() => Response.json({ error: "notification_email_send_failed" }, { status: 502 }))
  installFetch(pending, post)
  const user = userEvent.setup()
  renderSection()

  expect(await screen.findByText(`確認待ち：${pending.pending_email}`)).toBeInTheDocument()
  expect(screen.queryByText(sent)).not.toBeInTheDocument()
  await user.click(screen.getByRole("checkbox"))
  await user.click(screen.getByRole("button", { name: "確認メールを送る" }))

  expect(await screen.findByRole("alert")).toHaveTextContent("確認メールを送れませんでした。")
  expect(post).toHaveBeenCalledTimes(1)
  expect(screen.getByText(`確認待ち：${pending.pending_email}`)).toBeInTheDocument()
  expect(screen.getByText(new Date(pending.pending_expires_at).toLocaleString())).toBeInTheDocument()
  expect(screen.queryByText(sent)).not.toBeInTheDocument()
})

const switchName = "復習通知を受け取る"
const stopped = { ...verified, unsubscribed_at: "2026-12-05T00:00:00Z" }
const stoppedMessage = "配信を停止しています"

it.each([
  { state: {}, message: "まだ登録されていません。" },
  { state: pending, message: `確認待ち：${pending.pending_email}` },
  { state: expiredPending, message: expired },
])("確認済み宛先がないときはスイッチを出さない（$message）", async ({ state, message }) => {
  installFetch(state)
  renderSection()
  expect(await screen.findByText(message)).toBeInTheDocument()
  expect(screen.queryByRole("switch")).not.toBeInTheDocument()
})

it.each([stopped, { ...stopped, ...pending }])("停止中はオフにし、確認待ちがあれば併記する", async (state) => {
  installFetch(state)
  renderSection()
  expect(await screen.findByRole("switch", { name: switchName })).toHaveAttribute("aria-checked", "false")
  expect(screen.getByText(stoppedMessage)).toBeInTheDocument()
  expect(screen.getByText("アドレスを変えても、ここをオンに戻すまで日次の復習通知は送りません。確認メールの送信はこの停止の対象外です。")).toBeInTheDocument()
  if ("pending_email" in state) {
    expect(screen.getByText(`確認待ち：${pending.pending_email}`)).toBeInTheDocument()
  }
})

it("一度ずつ停止・再開を送信し、応答を反映してフォーム入力と同意を保持する", async () => {
  const stop = Promise.withResolvers<Response>()
  const switchPost = vi.fn()
    .mockReturnValueOnce(stop.promise)
    .mockReturnValueOnce(Response.json(verified))
  const fetchMock = installFetch(verified, undefined, switchPost)
  const user = userEvent.setup()
  renderSection()

  const toggle = await screen.findByRole("switch", { name: switchName })
  const email = screen.getByRole("textbox", { name: "メールアドレス" })
  const consent = screen.getByRole("checkbox")
  expect(toggle).toHaveAttribute("aria-checked", "true")
  expect(screen.getByText("日次の復習メールを送る対象になる。")).toBeInTheDocument()
  await user.type(email, pending.pending_email)
  await user.click(consent)
  expect(toggle).toHaveAttribute("aria-checked", "true")

  await user.click(toggle)
  expect(toggle).toBeDisabled()
  expect(toggle).toHaveAttribute("aria-checked", "true")
  await user.click(toggle)
  expect(switchPost).toHaveBeenCalledTimes(1)
  expect(fetchMock).toHaveBeenLastCalledWith(expect.stringContaining("/web/notification-email/unsubscribe"), expect.objectContaining({
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: '{"unsubscribed":true}',
  }))

  stop.resolve(Response.json(stopped))
  expect(await screen.findByText(stoppedMessage)).toBeInTheDocument()
  expect(toggle).toHaveAttribute("aria-checked", "false")
  expect(email).toHaveValue(pending.pending_email)
  expect(consent).toBeChecked()
  await user.click(toggle)
  expect(await screen.findByText("日次の復習メールを送る対象になる。")).toBeInTheDocument()
  expect(toggle).toHaveAttribute("aria-checked", "true")
  expect(switchPost).toHaveBeenCalledTimes(2)
  expect(fetchMock).toHaveBeenLastCalledWith(expect.stringContaining("/web/notification-email/unsubscribe"), expect.objectContaining({
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: '{"unsubscribed":false}',
  }))
  expect(email).toHaveValue(pending.pending_email)
  expect(consent).toBeChecked()
})

it.each([
  [409, "notification_email_not_verified", "確認済みのアドレスがありません。"],
  [500, "internal_error", "配信の設定を変更できませんでした。"],
])("切り替えが %i のときエラーを表示し、元の設定を保つ", async (status, error, message) => {
  installFetch(stopped, undefined, () => Response.json({ error }, { status }))
  renderSection()
  const toggle = await screen.findByRole("switch", { name: switchName })
  await userEvent.setup().click(toggle)
  expect(await screen.findByRole("alert")).toHaveTextContent(message)
  expect(toggle).toHaveAttribute("aria-checked", "false")
  expect(toggle).toBeEnabled()
})

it("停止中の再登録で確認待ちが付いてもスイッチはオフのまま", async () => {
  installFetch(stopped, () => Response.json({ ...stopped, ...pending }))
  const user = userEvent.setup()
  renderSection()

  const toggle = await screen.findByRole("switch", { name: switchName })
  await user.type(screen.getByRole("textbox", { name: "メールアドレス" }), pending.pending_email)
  await user.click(screen.getByRole("checkbox"))
  expect(toggle).toHaveAttribute("aria-checked", "false")
  await user.click(screen.getByRole("button", { name: "確認メールを送る" }))
  expect(await screen.findByText(`確認待ち：${pending.pending_email}`)).toBeInTheDocument()
  expect(toggle).toHaveAttribute("aria-checked", "false")
})

it("アンマウント後に切り替えの401が届いてもセッション終了を通知しない", async () => {
  const response = Promise.withResolvers<Response>()
  const fetchMock = installFetch(verified, undefined, () => response.promise)
  const onSessionExpired = vi.fn()
  const { unmount } = render(<NotificationEmailSection confirmation={null} onSessionExpired={onSessionExpired} />)
  await userEvent.setup().click(await screen.findByRole("switch", { name: switchName }))
  const signal = fetchMock.mock.lastCall?.[1]?.signal
  expect(signal?.aborted).toBe(false)
  unmount()
  expect(signal?.aborted).toBe(true)

  await act(async () => {
    response.resolve(new Response(null, { status: 401 }))
  })
  expect(onSessionExpired).not.toHaveBeenCalled()
})
