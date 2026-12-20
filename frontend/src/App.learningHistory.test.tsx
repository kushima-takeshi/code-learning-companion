import { fireEvent, render, screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, expect, it, vi } from "vitest"
import App from "./App"
import type { LearningRecordDetail, LearningRecordSummary } from "./api/learningRecords"

function installFetch(
  list: (url: URL) => Response | Promise<Response>,
  loggedIn = true,
  detail?: (url: URL) => Response | Promise<Response>,
  due: () => Response | Promise<Response> = () => Response.json({ records: [] }),
  saveReview?: (init: RequestInit) => Response | Promise<Response>,
  changeReviewEnd?: (init: RequestInit) => Response | Promise<Response>,
  deleteRecord?: (init: RequestInit) => Response | Promise<Response>,
) {
  const fetchMock = vi.fn(async (input: string, init?: RequestInit) => {
    const url = new URL(input)
    switch (url.pathname) {
      case "/health":
        return Response.json({ status: "ok" })
      case "/auth/me":
        return loggedIn
          ? Response.json({
              id: "user-1",
              github_login: "octocat",
              display_name: "Octo",
              avatar_url: null,
            })
          : new Response(null, { status: 401 })
      case "/pr-snapshots":
        return init?.method === "POST"
          ? Response.json({
              snapshot_id: "snapshot-1",
              warning: "",
              conversation_filename: null,
              title: "PRのタイトル",
              html_url: "https://github.com/owner/repo/pull/123",
              head_sha: "commit-1",
              changed_files: [],
            })
          : Response.json([])
      case "/web/notification-email":
        expect(init?.method ?? "GET").toBe("GET")
        return Response.json({})
      case "/connection-tokens":
        return Response.json([])
      case "/web/learning-records":
        expect(init?.credentials).toBe("include")
        return list(url)
      case "/web/reviews/due":
        expect(init?.credentials).toBe("include")
        expect(init?.method ?? "GET").toBe("GET")
        return due()
      default:
        if (init?.method === "POST" && saveReview && decodeURIComponent(url.pathname) === `/web${detailPath}/reviews`) {
          return saveReview(init)
        }
        if (init?.method === "POST" && changeReviewEnd && url.pathname === `/web${detailPath}/review-end`) {
          return changeReviewEnd(init)
        }
        if (init?.method === "POST" && deleteRecord && url.pathname === `/web${detailPath}/delete`) {
          expect(init.credentials).toBe("include")
          return deleteRecord(init)
        }
        if (url.pathname.startsWith("/web/learning-records/") && detail) {
          expect(init?.credentials).toBe("include")
          expect(init?.method ?? "GET").toBe("GET")
          return detail(url)
        }
        throw new Error(`unexpected fetch ${url.pathname}`)
    }
  })
  vi.stubGlobal("fetch", fetchMock)
  return fetchMock
}

const createdAt = "2026-11-19T10:15:00Z"

function record(id: string, repository?: string): LearningRecordSummary {
  return { id, theme: `学習テーマ ${id}`, created_at: createdAt, repository }
}

afterEach(() => {
  window.history.replaceState(null, "", "/")
  vi.unstubAllGlobals()
})

it("リポジトリ別にまとめ、テーマと保存日時を表示する", async () => {
  installFetch(() => Response.json({
    records: [
      record("5"),
      record("4", "owner/z"),
      record("3", "owner/a"),
      record("2", "owner/z"),
      record("1", ""),
    ],
    has_more: false,
  }))
  render(<App />)

  const history = await screen.findByRole("region", { name: "学習履歴" })
  const importHeading = screen.getByRole("heading", { name: "PR を取り込む" })
  expect(history.compareDocumentPosition(importHeading) & Node.DOCUMENT_POSITION_FOLLOWING)
    .toBeTruthy()
  await within(history).findByRole("heading", { name: "owner/z" })
  const headings = within(history).getAllByRole("heading", { level: 3 })
  expect(headings.map((heading) => heading.textContent)).toEqual([
    "owner/z", "owner/a", "リポジトリなし",
  ])
  const expectedThemes = [["4", "2"], ["3"], ["5", "1"]]
  headings.forEach((heading, index) => {
    const rows = within(heading.parentElement!).getAllByRole("listitem")
    const links = rows.map((row) => within(row).getByRole("link", { name: /^学習テーマ/ }))
    expect(links.map((link) => link.textContent))
      .toEqual(expectedThemes[index].map((id) => `学習テーマ ${id}`))
    expect(links.map((link) => link.getAttribute("href")))
      .toEqual(expectedThemes[index].map((id) => `/learning-records/${id}`))
    for (const row of rows) {
      const time = within(row).getByText(new Date(createdAt).toLocaleString())
      expect(time).toHaveAttribute("datetime", createdAt)
    }
  })
})

it("初回取得が終わるまで読み込み中を表示する", async () => {
  installFetch(() => new Promise<Response>(() => {}))
  render(<App />)

  const history = within(await screen.findByRole("region", { name: "学習履歴" }))
  expect(history.getByRole("status")).toHaveTextContent("学習履歴を読み込んでいます")
  expect(screen.queryByText("学習記録はまだありません")).not.toBeInTheDocument()
})

it("0件のときは空の状態を表示する", async () => {
  installFetch(() => Response.json({ records: [], has_more: false }))
  render(<App />)

  expect(await screen.findByText("学習記録はまだありません")).toBeInTheDocument()
  expect(screen.queryByRole("button", { name: "さらに表示" })).not.toBeInTheDocument()
})

it("取得失敗を表示し、同じページを再試行できる", async () => {
  const list = vi.fn(() => Response.json({ records: [], has_more: false }))
    .mockImplementationOnce(() => Response.json({ error: "internal_error" }, { status: 500 }))
  const user = userEvent.setup()
  installFetch(list)
  render(<App />)

  expect(await screen.findByRole("alert")).toHaveTextContent("学習履歴を取得できませんでした")
  await user.click(screen.getByRole("button", { name: "再試行" }))
  expect(await screen.findByText("学習記録はまだありません")).toBeInTheDocument()
  expect(list.mock.calls).toHaveLength(2)
})

it("履歴APIの401で既存のGitHubログインへ戻る", async () => {
  installFetch(() => Response.json({ error: "unauthorized" }, { status: 401 }))
  render(<App />)

  expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
  expect(screen.queryByRole("heading", { name: "学習履歴" })).not.toBeInTheDocument()
})

it("続きがあれば次のページを取得して既存のグループへ追加する", async () => {
  const offsets: string[] = []
  installFetch((url) => {
    offsets.push(url.search)
    if (!url.search) {
      return Response.json({
        records: Array.from({ length: 20 }, (_, index) => record(String(20 - index), "owner/repo")),
        has_more: true,
      })
    }
    return Response.json({
      records: [record("1", "owner/repo"), record("0", "owner/repo")],
      has_more: false,
    })
  })
  const user = userEvent.setup()
  render(<App />)

  await user.click(await screen.findByRole("button", { name: "さらに表示" }))
  expect(await screen.findByText("学習テーマ 0")).toBeInTheDocument()
  const history = screen.getByRole("region", { name: "学習履歴" })
  expect(within(history).getAllByRole("heading", { name: "owner/repo" })).toHaveLength(1)
  expect(within(history).getAllByRole("listitem")).toHaveLength(21)
  expect(within(history).getByText("学習テーマ 20")).toBeInTheDocument()
  expect(screen.queryByRole("button", { name: "さらに表示" })).not.toBeInTheDocument()
  expect(offsets).toEqual(["", "?limit=20&offset=20"])
})

it("未ログインでは履歴を表示せず、一覧APIも呼ばない", async () => {
  const list = vi.fn()
  installFetch(list, false)
  render(<App />)

  expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
  expect(screen.queryByRole("heading", { name: "学習履歴" })).not.toBeInTheDocument()
  expect(list).not.toHaveBeenCalled()
})

const detailId = "02ffab69-b9ac-4aa7-985d-6d4eacfdedb0"
const detailPath = `/learning-records/${detailId}`
const detailRecord: LearningRecordDetail = {
  ...record(detailId, "owner/repo"),
  request_id: "c221862c-0a37-4961-be89-7f1ff5e5edd7",
  review: { completed: false, stage: 2, due_at: "2026-12-03T10:15:00Z", due: true },
  questions: [
    {
      type: "free_text",
      prompt: "defer はいつ実行されますか？",
      answer: { text: "関数を抜けるときです。", hint_used: true, code: 'defer fmt.Println("終了")' },
      feedback: { understanding: "できた", explanation: "実行のタイミングを説明できています。" },
    },
    {
      type: "free_text",
      prompt: "複数の defer の実行順は？",
      answer: { text: "登録した順です。", hint_used: false },
      feedback: { understanding: "もう一度", explanation: "最後に登録したものから実行されます。" },
    },
  ],
}

const emptyList = () => Response.json({ records: [], has_more: false })

it("期限一覧を履歴の上にAPI順で表示し、テーマから詳細を開く", async () => {
  const dueAt = "2026-11-22T10:15:00Z"
  const detail = vi.fn(() => Response.json(detailRecord))
  installFetch(emptyList, true, detail, () => Response.json({
    records: [
      { id: "another-record", theme: "SQL", stage: 1, due_at: "2026-11-21T10:15:00Z" },
      { id: detailId, theme: detailRecord.theme, repository: "owner/repo", stage: 2, due_at: dueAt },
    ],
  }))
  const user = userEvent.setup()
  render(<App />)

  const dueReviews = await screen.findByRole("region", { name: "復習期限が来ている記録" })
  const history = screen.getByRole("region", { name: "学習履歴" })
  expect(dueReviews.compareDocumentPosition(history) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  const [first, second] = await within(dueReviews).findAllByRole("listitem")
  expect(within(first).getByRole("link", { name: "SQL" })).toBeInTheDocument()
  expect(within(first).queryByText(/^リポジトリ/)).not.toBeInTheDocument()
  const link = within(second).getByRole("link", { name: detailRecord.theme })
  expect(link).toHaveAttribute("href", detailPath)
  expect(within(second).getByText("リポジトリ：owner/repo")).toBeInTheDocument()
  expect(within(second).getByText("復習 2回目")).toBeInTheDocument()
  expect(within(second).getByText(new Date(dueAt).toLocaleString())).toHaveAttribute("datetime", dueAt)

  await user.click(link)
  expect(window.location.pathname).toBe(detailPath)
  expect(await screen.findByRole("heading", { name: detailRecord.theme })).toBeInTheDocument()
  expect(detail).toHaveBeenCalledWith(expect.objectContaining({ pathname: `/web${detailPath}` }))
})

it("期限一覧の取得中と失敗を表示し、再試行で0件を表示する", async () => {
  const initialResponse = Promise.withResolvers<Response>()
  const due = vi.fn<() => Response | Promise<Response>>(() => Response.json({ records: [] }))
    .mockReturnValueOnce(initialResponse.promise)
  installFetch(emptyList, true, undefined, due)
  const user = userEvent.setup()
  render(<App />)

  const section = within(await screen.findByRole("region", { name: "復習期限が来ている記録" }))
  expect(section.getByRole("status")).toHaveTextContent("復習期限の一覧を読み込んでいます")
  initialResponse.resolve(Response.json({ error: "internal_error" }, { status: 500 }))
  expect(await section.findByRole("alert")).toHaveTextContent("復習期限の一覧を取得できませんでした")
  await user.click(section.getByRole("button", { name: "再試行" }))
  expect(await section.findByText("復習期限が来ている記録はありません")).toBeInTheDocument()
  expect(due).toHaveBeenCalledTimes(2)
})

it("期限一覧APIの401で既存のGitHubログインへ戻る", async () => {
  installFetch(emptyList, true, undefined, () => Response.json({ error: "unauthorized" }, { status: 401 }))
  render(<App />)

  expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
  expect(screen.queryByRole("region", { name: "復習期限が来ている記録" })).not.toBeInTheDocument()
})

it("期限到来の復習を詳細で保存し、ホームで期限一覧を再取得する", async () => {
  // URL中の %30 は詳細のID先頭の 0 と同じ文字。
  const encodedPath = detailPath.replace(detailId, `%30${detailId.slice(1)}`)
  window.history.replaceState(null, "", encodedPath)
  const response = Promise.withResolvers<Response>()
  const save = vi.fn(() => response.promise)
  const due = vi.fn(() => Response.json({ records: [] }))
  installFetch(
    emptyList, true, () => Response.json(detailRecord), due, save,
  )
  const user = userEvent.setup()
  render(<App />)

  const review = within(await screen.findByRole("region", { name: "復習 2回目" }))
  const dueAt = "2026-12-03T10:15:00Z"
  expect(review.getByText(new Date(dueAt).toLocaleString())).toHaveAttribute("datetime", dueAt)
  expect(due).not.toHaveBeenCalled()
  expect(review.getByText("結果を保存しても復習期限は変わりません。")).toBeInTheDocument()
  const buttons = within(review.getByRole("button", { name: "できた" }).parentElement!)
    .getAllByRole("button")
  expect(buttons.map((button) => button.textContent)).toEqual(["できた", "一部できた", "もう一度", "判定保留"])
  expect(review.getByRole("button", { name: "復習を終える" })).toBeEnabled()

  await user.click(review.getByRole("button", { name: "できた" }))
  expect(save).toHaveBeenCalledWith(expect.objectContaining({
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ result: "できた", stage: 2 }),
  }))
  expect(window.location.pathname).toBe(encodedPath)
  for (const button of buttons) expect(button).toBeDisabled()
  expect(review.getByRole("button", { name: "復習を終える" })).toBeDisabled()
  await user.click(review.getByRole("button", { name: "一部できた" }))
  expect(save).toHaveBeenCalledTimes(1)

  response.resolve(Response.json({ stage: 2 }, { status: 201 }))
  const homeDue = within(await screen.findByRole("region", { name: "復習期限が来ている記録" }))
  expect(await homeDue.findByText("復習期限が来ている記録はありません")).toBeInTheDocument()
  expect(homeDue.queryByRole("link", { name: detailRecord.theme })).not.toBeInTheDocument()
  expect(window.location.pathname).toBe("/")
  expect(due).toHaveBeenCalledTimes(1)
})

it.each([
  { outcome: "成功", clipboard: { writeText: vi.fn().mockResolvedValue(undefined) }, role: "status", message: "コピーしました" },
  { outcome: "拒否", clipboard: { writeText: vi.fn().mockRejectedValue(new DOMException("Denied", "NotAllowedError")) }, role: "alert", message: "コピーできませんでした" },
  { outcome: "APIなし", clipboard: undefined, role: "alert", message: "コピーできませんでした" },
])("期限到来の詳細で再開用の依頼文をコピーする（$outcome）", async ({ clipboard, role, message }) => {
  window.history.replaceState(null, "", detailPath.replace(detailId, `%30${detailId.slice(1)}`))
  vi.stubGlobal("navigator", { clipboard })
  installFetch(emptyList, true, () => Response.json(detailRecord))
  render(<App />)

  const review = within(await screen.findByRole("region", { name: "復習 2回目" }))
  fireEvent.click(review.getByRole("button", { name: "再開用の依頼文をコピー" }))

  expect(await review.findByRole(role)).toHaveTextContent(message)
  if (clipboard) {
    expect(clipboard.writeText).toHaveBeenCalledExactlyOnceWith(
      `get_learning_record で記録 ${detailId} を取得し、その復習を進めてください。`,
    )
  }
})

it.each([
  { status: 409, error: "review_conflict", message: "復習の状態が変わりました" },
  { status: 500, error: "internal_error", message: "復習の結果を保存できませんでした" },
  { status: 401, error: "unauthorized", message: null },
])("復習保存の $status を画面に反映する", async ({ status, error, message }) => {
  window.history.replaceState(null, "", detailPath)
  installFetch(
    emptyList, true, () => Response.json(detailRecord), undefined,
    () => Response.json({ error }, { status }),
  )
  const user = userEvent.setup()
  render(<App />)

  await user.click(await screen.findByRole("button", { name: "できた" }))
  if (message) {
    expect(await screen.findByRole("alert")).toHaveTextContent(message)
    expect(screen.getByRole("heading", { name: detailRecord.theme })).toBeInTheDocument()
    expect(window.location.pathname).toBe(detailPath)
  } else {
    expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
    expect(screen.queryByRole("heading", { name: detailRecord.theme })).not.toBeInTheDocument()
  }
})

function renderReviewEnd(
  review: LearningRecordDetail["review"],
  changeReviewEnd?: (init: RequestInit) => Response | Promise<Response>,
) {
  window.history.replaceState(null, "", detailPath)
  const detail = vi.fn(() => Response.json({ ...detailRecord, review }))
  installFetch(emptyList, true, detail, undefined, undefined, changeReviewEnd)
  return { ...render(<App />), detail }
}

it.each([
  { name: "期限到来", review: { ...detailRecord.review, ended: true } },
  { name: "全段階完了", review: { completed: true, ended: true } as const },
])("終了した記録は$nameでも復習欄に再開ボタンだけを表示する", async ({ review }) => {
  renderReviewEnd(review)

  const section = within(await screen.findByRole("region", { name: "終了" }))
  expect(section.getByRole("heading", { name: "終了" })).toBeInTheDocument()
  expect(section.getAllByRole("button").map((button) => button.textContent)).toEqual(["再開する"])
  expect(section.queryByText(/期限/)).not.toBeInTheDocument()
  const question = detailRecord.questions[0]
  for (const text of [question.prompt, question.answer.text, question.feedback.explanation]) {
    expect(screen.getByText(text)).toBeInTheDocument()
  }
})

it.each([
  { action: "復習を終える", ended: true, heading: "終了" },
  { action: "再開する", ended: false, heading: "復習 2回目" },
])("「$action」で終了状態を送り、応答の復習状態を表示する", async ({ action, ended, heading }) => {
  const nextReview = ended ? { ...detailRecord.review, ended: true } : detailRecord.review
  const change = vi.fn(() => Response.json({ review: nextReview }))
  const { detail } = renderReviewEnd(
    ended ? detailRecord.review : { ...detailRecord.review, ended: true }, change,
  )

  await userEvent.setup().click(await screen.findByRole("button", { name: action }))

  expect(change).toHaveBeenCalledWith(expect.objectContaining({
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ ended }),
  }))
  const section = within(await screen.findByRole("region", { name: heading }))
  if (ended) {
    expect(section.getAllByRole("button").map((button) => button.textContent)).toEqual(["再開する"])
  } else {
    for (const result of ["できた", "一部できた", "もう一度", "判定保留"]) {
      expect(section.getByRole("button", { name: result })).toBeEnabled()
    }
  }
  expect(detail).toHaveBeenCalledTimes(1)
})

it("終了の送信中は二重送信と結果保存を止め、画面を離れると中断する", async () => {
  const change = vi.fn((_init: RequestInit) => new Promise<Response>(() => {}))
  const { unmount } = renderReviewEnd(detailRecord.review, change)
  const user = userEvent.setup()
  const button = await screen.findByRole("button", { name: "復習を終える" })

  await user.click(button)
  expect(button).toBeDisabled()
  expect(screen.getByRole("button", { name: "できた" })).toBeDisabled()
  await user.click(button)
  expect(change).toHaveBeenCalledTimes(1)

  unmount()
  expect(change.mock.calls[0][0].signal?.aborted).toBe(true)
})

it("完了かつ終了済みの記録を再開すると復習完了に戻る", async () => {
  renderReviewEnd(
    { completed: true, ended: true },
    () => Response.json({ review: { completed: true } }),
  )

  await userEvent.setup().click(await screen.findByRole("button", { name: "再開する" }))

  const review = within(await screen.findByRole("region", { name: "復習完了" }))
  expect(review.queryByRole("button")).not.toBeInTheDocument()
})

it("終了・再開の応答が401ならログイン表示に戻る", async () => {
  renderReviewEnd(detailRecord.review, () => new Response(null, { status: 401 }))

  await userEvent.setup().click(await screen.findByRole("button", { name: "復習を終える" }))

  expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
})

it.each([
  { failure: "404", respond: () => new Response(null, { status: 404 }) },
  { failure: "通信失敗", respond: () => Promise.reject(new Error("offline")) },
])("終了・再開が$failureならエラーを表示し、同じ操作を再試行できる", async ({ respond }) => {
  renderReviewEnd(detailRecord.review, respond)
  const button = await screen.findByRole("button", { name: "復習を終える" })

  await userEvent.setup().click(button)

  expect(await screen.findByRole("alert")).toHaveTextContent("復習の状態を変更できませんでした")
  const section = within(screen.getByRole("region", { name: "復習 2回目" }))
  expect(section.getByRole("heading", { name: "復習 2回目" })).toBeInTheDocument()
  expect(section.getAllByRole("button").map((button) => button.textContent)).toEqual([
    "できた",
    "一部できた",
    "もう一度",
    "判定保留",
    "再開用の依頼文をコピー",
    "復習を終える",
  ])
  expect(button).toBeEnabled()
})

it("履歴には終了した記録も残り、その行だけに終了バッジを表示する", async () => {
  installFetch(() => Response.json({
    records: [{ ...record("1"), review_ended: true }, record("2")],
    has_more: false,
  }))
  render(<App />)

  const history = within(await screen.findByRole("region", { name: "学習履歴" }))
  const ended = await history.findByRole("link", { name: "学習テーマ 1" })
  expect(within(ended.closest("li")!).getByText("終了")).toBeInTheDocument()
  const active = history.getByRole("link", { name: "学習テーマ 2" })
  expect(within(active.closest("li")!).queryByText("終了")).not.toBeInTheDocument()
})

it("一覧から詳細を開き、記録の各項目と任意の回答コードを表示し、一覧へ戻れる", async () => {
  const list = vi.fn(() => Response.json({ records: [record(detailId, "owner/repo")], has_more: false }))
  const detail = vi.fn((url: URL) => {
    expect(url.pathname).toBe(`/web${detailPath}`)
    return Response.json(detailRecord)
  })
  installFetch(list, true, detail)
  const user = userEvent.setup()
  render(<App />)

  await user.click(await screen.findByRole("link", { name: detailRecord.theme }))
  expect(window.location.pathname).toBe(detailPath)
  expect(await screen.findByRole("heading", { name: detailRecord.theme })).toBeInTheDocument()
  expect(screen.getByText("リポジトリ：owner/repo")).toBeInTheDocument()
  expect(screen.getByText(new Date(createdAt).toLocaleString())).toHaveAttribute("datetime", createdAt)
  expect(screen.queryByRole("heading", { name: "学習履歴" })).not.toBeInTheDocument()

  for (const [index, question] of detailRecord.questions.entries()) {
    const panel = screen.getByRole("region", { name: `問題 ${index + 1}` })
    const content = within(panel)
    expect(content.getByText(question.prompt)).toBeInTheDocument()
    expect(content.getByText(question.answer.text)).toBeInTheDocument()
    expect(content.getByText(question.answer.hint_used ? "あり" : "なし")).toBeInTheDocument()
    expect(content.getByText(question.feedback.understanding)).toBeInTheDocument()
    expect(content.getByText(question.feedback.explanation)).toBeInTheDocument()
    if (question.answer.code) {
      expect(panel.querySelector("pre > code")?.textContent).toBe(question.answer.code)
    } else {
      expect(panel.querySelector("code")).toBeNull()
      expect(content.queryByText("回答コード")).not.toBeInTheDocument()
    }
  }

  await user.click(screen.getByRole("link", { name: "学習履歴へ戻る" }))
  expect(window.location.pathname).toBe("/")
  expect(await screen.findByRole("link", { name: detailRecord.theme })).toBeInTheDocument()
  expect(list).toHaveBeenCalledTimes(2)
  expect(detail).toHaveBeenCalledTimes(1)

  window.history.back()
  expect(await screen.findByRole("heading", { name: detailRecord.theme })).toBeInTheDocument()
  expect(window.location.pathname).toBe(detailPath)
})

it.each([
  { name: "詳細から一覧に戻った後は以前の添付を送信しない", visitDetail: true },
  { name: "取り込みフォームで選択中の添付は送信する", visitDetail: false },
])("$name", async ({ visitDetail }) => {
  const fetchMock = installFetch(
    () => Response.json({ records: [record(detailId, "owner/repo")], has_more: false }),
    true,
    () => Response.json(detailRecord),
  )
  const user = userEvent.setup()
  render(<App />)

  const prURL = "https://github.com/owner/repo/pull/123"
  const file = new File(["# テスト用の会話"], "conversation.md", { type: "text/markdown" })
  const fileLabel = "会話の Markdown ファイル（任意）"
  await user.type(await screen.findByLabelText("公開 PR の URL"), prURL)
  await user.upload(screen.getByLabelText(fileLabel), file)

  if (visitDetail) {
    await user.click(await screen.findByRole("link", { name: detailRecord.theme }))
    await user.click(await screen.findByRole("link", { name: "学習履歴へ戻る" }))
    expect(screen.getByLabelText(fileLabel)).toHaveValue("")
  }

  await user.click(screen.getByRole("button", { name: "取り込む" }))
  await screen.findByText("PR を保存しました")

  const post = fetchMock.mock.calls.find(([input, init]) =>
    new URL(input).pathname === "/pr-snapshots" && init?.method === "POST",
  )
  const body = post?.[1]?.body
  expect(body).toBeInstanceOf(FormData)
  const form = body as FormData
  expect(form.get("url")).toBe(prURL)
  expect(form.get("file")).toBe(visitDetail ? null : file)
})

it("詳細URLを直接開き、リポジトリがない期限前の記録は復習予定を表示する", async () => {
  window.history.replaceState(null, "", detailPath)
  const list = vi.fn(emptyList)
  const dueList = vi.fn(() => Response.json({ records: [] }))
  const dueAt = "2026-12-03T00:15:00Z"
  installFetch(
    list, true, () => Response.json({
      ...detailRecord,
      repository: undefined,
      review: { completed: false, stage: 3, due_at: dueAt, due: false },
    }), dueList,
  )
  render(<App />)

  const deadline = new Date(dueAt)
  const heading = `復習 3回目（期限 ${deadline.getMonth() + 1}月${deadline.getDate()}日）`
  expect(await screen.findByRole("heading", { name: heading })).toBeInTheDocument()
  expect(screen.queryByText(/^リポジトリ/)).not.toBeInTheDocument()
  const review = within(screen.getByRole("region", { name: heading }))
  expect(review.getAllByRole("button").map((button) => button.textContent)).toEqual(["復習を終える"])
  expect(list).not.toHaveBeenCalled()
  expect(dueList).not.toHaveBeenCalled()
})

it("全段階が保存済みの詳細では復習完了を表示する", async () => {
  window.history.replaceState(null, "", detailPath)
  const dueList = vi.fn(() => Response.json({ records: [] }))
  installFetch(emptyList, true, () => Response.json({ ...detailRecord, review: { completed: true } }), dueList)
  render(<App />)

  expect(await screen.findByRole("heading", { name: "復習完了" })).toBeInTheDocument()
  expect(within(screen.getByRole("region", { name: "復習完了" })).queryByRole("button")).not.toBeInTheDocument()
  expect(dueList).not.toHaveBeenCalled()
})

it("詳細取得中は読み込みを表示し、一覧へ戻れる", async () => {
  window.history.replaceState(null, "", detailPath)
  installFetch(emptyList, true, () => new Promise<Response>(() => {}))
  render(<App />)

  expect(await screen.findByRole("status")).toHaveTextContent("学習記録を読み込んでいます")
  expect(screen.getByRole("link", { name: "学習履歴へ戻る" })).toHaveAttribute("href", "/")
})

it.each([
  { status: 404, error: "record_not_found", path: detailPath, message: "学習記録が見つかりませんでした" },
  { status: 400, error: "invalid_record_id", path: "/learning-records/not-a-uuid", message: "学習記録を取得できませんでした" },
  { status: 500, error: "internal_error", path: detailPath, message: "学習記録を取得できませんでした" },
])("詳細APIの $status で $message と表示する", async ({ status, error, path, message }) => {
  window.history.replaceState(null, "", path)
  const detail = vi.fn(() => Response.json({ error }, { status }))
  installFetch(emptyList, true, detail)
  render(<App />)

  expect(await screen.findByRole("alert")).toHaveTextContent(message)
  expect(detail).toHaveBeenCalledWith(expect.objectContaining({ pathname: `/web${path}` }))
  expect(screen.getByRole("link", { name: "学習履歴へ戻る" })).toHaveAttribute("href", "/")
})

it("詳細APIの401で既存のGitHubログインへ戻る", async () => {
  window.history.replaceState(null, "", detailPath)
  const detail = vi.fn(() => Response.json({ error: "unauthorized" }, { status: 401 }))
  installFetch(emptyList, true, detail)
  render(<App />)

  expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
  expect(screen.queryByRole("heading", { name: "学習記録の詳細" })).not.toBeInTheDocument()
  expect(detail).toHaveBeenCalledTimes(1)
})

it("未ログインで詳細URLを開いても詳細APIを呼ばない", async () => {
  window.history.replaceState(null, "", detailPath)
  const detail = vi.fn()
  installFetch(emptyList, false, detail)
  render(<App />)

  expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
  expect(screen.queryByRole("heading", { name: "学習記録の詳細" })).not.toBeInTheDocument()
  expect(detail).not.toHaveBeenCalled()
})

function renderDeleteDetail(
  deleteRecord?: (init: RequestInit) => Response | Promise<Response>,
  list: (url: URL) => Response | Promise<Response> = emptyList,
  due: () => Response | Promise<Response> = () => Response.json({ records: [] }),
) {
  window.history.replaceState(null, "", detailPath)
  const detail = vi.fn(() => Response.json(detailRecord))
  installFetch(list, true, detail, due, undefined, undefined, deleteRecord)
  return { ...render(<App />), detail }
}

async function openDeleteConfirm() {
  const user = userEvent.setup()
  await user.click(await screen.findByRole("button", { name: "この記録を削除" }))
  return user
}

it("詳細の削除ボタンから確認欄を出し、キャンセルで通常の詳細へ戻る", async () => {
  renderDeleteDetail()
  const user = await openDeleteConfirm()

  const confirm = within(screen.getByRole("region", { name: "学習記録の削除" }))
  expect(confirm.getByText(`テーマ：${detailRecord.theme}`)).toBeInTheDocument()
  expect(confirm.getByText(new Date(createdAt).toLocaleString())).toHaveAttribute("datetime", createdAt)
  expect(confirm.getByText("削除すると元に戻せません。復習結果も一緒に消えます。")).toBeInTheDocument()
  expect(confirm.getByRole("button", { name: "削除する" })).toBeEnabled()
  expect(confirm.getByRole("button", { name: "キャンセル" })).toBeEnabled()
  expect(screen.queryByRole("button", { name: "この記録を削除" })).not.toBeInTheDocument()

  await user.click(confirm.getByRole("button", { name: "キャンセル" }))
  expect(screen.getByRole("button", { name: "この記録を削除" })).toBeEnabled()
  expect(screen.queryByText("削除すると元に戻せません。復習結果も一緒に消えます。")).not.toBeInTheDocument()
  expect(screen.getByRole("heading", { name: detailRecord.theme })).toBeInTheDocument()
})

const reviewActionNames = ["できた", "一部できた", "もう一度", "判定保留", "再開用の依頼文をコピー", "復習を終える"]

it("確認欄を出しているあいだは復習操作を止め、キャンセルでまた押せる", async () => {
  renderDeleteDetail()
  for (const name of reviewActionNames) {
    expect(await screen.findByRole("button", { name })).toBeEnabled()
  }

  const user = await openDeleteConfirm()
  for (const name of reviewActionNames) {
    expect(screen.getByRole("button", { name })).toBeDisabled()
  }

  await user.click(screen.getByRole("button", { name: "キャンセル" }))
  for (const name of reviewActionNames) {
    expect(screen.getByRole("button", { name })).toBeEnabled()
  }
})

it("削除に成功すると一覧へ戻り、完了通知を出して一覧と期限一覧を再取得する", async () => {
  let deleted = false
  const list = vi.fn(() => Response.json({
    records: deleted ? [record("keep")] : [record(detailId, "owner/repo"), record("keep")],
    has_more: false,
  }))
  const due = vi.fn(() => Response.json({
    records: deleted ? [] : [{
      id: detailId, theme: detailRecord.theme, repository: "owner/repo", stage: 2, due_at: "2026-12-03T10:15:00Z",
    }],
  }))
  const remove = vi.fn(() => {
    deleted = true
    return new Response(null, { status: 204 })
  })
  window.history.replaceState(null, "", "/")
  installFetch(list, true, () => Response.json(detailRecord), due, undefined, undefined, remove)
  const user = userEvent.setup()
  render(<App />)

  const historyBefore = within(await screen.findByRole("region", { name: "学習履歴" }))
  await user.click(await historyBefore.findByRole("link", { name: detailRecord.theme }))
  await user.click(await screen.findByRole("button", { name: "この記録を削除" }))
  await user.click(screen.getByRole("button", { name: "削除する" }))

  expect(remove).toHaveBeenCalledWith(expect.objectContaining({
    method: "POST",
    credentials: "include",
  }))
  expect(window.location.pathname).toBe("/")
  expect(await screen.findByText("学習記録を削除しました")).toBeInTheDocument()
  const history = within(await screen.findByRole("region", { name: "学習履歴" }))
  expect(history.queryByRole("link", { name: detailRecord.theme })).not.toBeInTheDocument()
  expect(await history.findByRole("link", { name: "学習テーマ keep" })).toBeInTheDocument()
  const dueReviews = within(screen.getByRole("region", { name: "復習期限が来ている記録" }))
  expect(await dueReviews.findByText("復習期限が来ている記録はありません")).toBeInTheDocument()
  expect(list).toHaveBeenCalledTimes(2)
  expect(due).toHaveBeenCalledTimes(2)
})

it("削除の送信中は削除・キャンセルと復習操作を止め、画面を離れると中断する", async () => {
  const remove = vi.fn((_init: RequestInit) => new Promise<Response>(() => {}))
  const { unmount } = renderDeleteDetail(remove)
  const user = await openDeleteConfirm()

  await user.click(screen.getByRole("button", { name: "削除する" }))
  expect(screen.getByRole("button", { name: "削除する" })).toBeDisabled()
  expect(screen.getByRole("button", { name: "キャンセル" })).toBeDisabled()
  expect(screen.getByRole("button", { name: "できた" })).toBeDisabled()
  expect(screen.getByRole("button", { name: "復習を終える" })).toBeDisabled()
  await user.click(screen.getByRole("button", { name: "削除する" }))
  expect(remove).toHaveBeenCalledTimes(1)

  unmount()
  expect(remove.mock.calls[0][0].signal?.aborted).toBe(true)
})

it.each([
  { failure: "404", respond: () => Response.json({ error: "record_not_found" }, { status: 404 }), message: "学習記録が見つかりませんでした" },
  { failure: "500", respond: () => Response.json({ error: "internal_error" }, { status: 500 }), message: "学習記録を削除できませんでした" },
  { failure: "通信失敗", respond: () => Promise.reject(new Error("offline")), message: "学習記録を削除できませんでした" },
])("削除が$failureなら詳細にとどまり、確認欄の下にエラーを出す", async ({ respond, message }) => {
  renderDeleteDetail(respond)
  const user = await openDeleteConfirm()

  await user.click(screen.getByRole("button", { name: "削除する" }))

  const confirm = within(screen.getByRole("region", { name: "学習記録の削除" }))
  expect(await confirm.findByRole("alert")).toHaveTextContent(message)
  expect(screen.getByRole("heading", { name: detailRecord.theme })).toBeInTheDocument()
  expect(window.location.pathname).toBe(detailPath)
  expect(confirm.getByRole("button", { name: "削除する" })).toBeEnabled()
})

it("削除APIの401で既存のGitHubログインへ戻る", async () => {
  renderDeleteDetail(() => Response.json({ error: "unauthorized" }, { status: 401 }))
  const user = await openDeleteConfirm()

  await user.click(screen.getByRole("button", { name: "削除する" }))

  expect(await screen.findByRole("link", { name: "GitHubでログイン" })).toBeInTheDocument()
  expect(screen.queryByRole("heading", { name: "学習記録の詳細" })).not.toBeInTheDocument()
})
