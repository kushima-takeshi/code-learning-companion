import { fireEvent, render, screen } from "@testing-library/react"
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

function installFetch(state: object, post?: () => Response) {
  const fetchMock = vi.fn(async (input: string, init?: RequestInit) => {
    expect(new URL(input).pathname).toBe("/web/notification-email")
    expect(init?.credentials).toBe("include")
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
