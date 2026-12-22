import { expect, test, type Locator, type Page } from "@playwright/test"
import { apiURL, readState, withDatabase } from "./seed"

async function holdFrame(page: Page, ms = 1_500) {
  await page.waitForTimeout(ms)
}

async function showInVideo(page: Page, target: Locator, holdMs = 1_500) {
  await target.scrollIntoViewIfNeeded()
  await holdFrame(page, holdMs)
}

test("ホーム最下部でユーザー名を確認して退会すると、未ログインのホームに完了が出て本人データが消える", async ({ page, context }) => {
  const state = readState()

  await context.addCookies([
    {
      name: "session",
      value: state.accountToken,
      url: apiURL(),
      httpOnly: true,
      sameSite: "Lax",
    },
  ])

  await page.goto("/")
  await expect(page.getByText("API health: ok")).toBeVisible()
  await expect(page.getByText(state.accountDisplayName)).toBeVisible()
  await holdFrame(page, 1_000)
  const account = page.getByRole("region", { name: "アカウント削除" })
  const openButton = account.getByRole("button", { name: "アカウントを削除する", exact: true })
  await expect(openButton).toBeVisible()
  await showInVideo(page, account)

  await openButton.click()
  await expect(account.getByText("アカウントを削除しますか？")).toBeVisible()
  await expect(account.getByText("アカウントを削除すると、学習記録・復習履歴・通知設定・連携トークン・取り込み済みPRがすべて消え、元に戻せません。")).toBeVisible()
  const confirmButton = account.getByRole("button", { name: "アカウントを削除する", exact: true })
  await expect(confirmButton).toBeDisabled()
  await showInVideo(page, account)

  const loginInput = account.getByLabel(`確認のため、ユーザー名（${state.accountLogin}）を入力してください`)
  await loginInput.pressSequentially(state.accountLogin, { delay: 60 })
  await expect(confirmButton).toBeEnabled()
  await showInVideo(page, account)

  const deleteResponse = page.waitForResponse(
    (response) => response.url().includes("/web/account/delete") && response.request().method() === "POST",
  )
  await confirmButton.click()
  expect((await deleteResponse).status()).toBe(204)

  const notice = page.getByText("アカウントを削除しました")
  await expect(notice).toBeVisible()
  const login = page.getByRole("link", { name: "GitHubでログイン" })
  await expect(login).toBeVisible()
  const noticeBox = await notice.boundingBox()
  const loginBox = await login.boundingBox()
  expect(noticeBox && loginBox && noticeBox.y + noticeBox.height <= loginBox.y).toBeTruthy()
  await expect(page.getByRole("heading", { name: "アカウント削除" })).toHaveCount(0)
  await showInVideo(page, notice)

  await page.reload()
  await expect(page.getByRole("link", { name: "GitHubでログイン" })).toBeVisible()
  await expect(page.getByText("アカウントを削除しました")).toHaveCount(0)

  await withDatabase(async (client) => {
    const users = await client.query(
      "SELECT id FROM users WHERE id = $1 OR github_login = $2",
      [state.accountUserId, state.accountLogin],
    )
    expect(users.rowCount).toBe(0)

    const sessions = await client.query(
      "SELECT id FROM sessions WHERE user_id = $1",
      [state.accountUserId],
    )
    expect(sessions.rowCount).toBe(0)

    const records = await client.query(
      "SELECT id FROM learning_records WHERE user_id = $1 OR id = $2",
      [state.accountUserId, state.accountRecordId],
    )
    expect(records.rowCount).toBe(0)

    const otherUser = await client.query(
      "SELECT id FROM users WHERE github_login = $1",
      ["e2e-review-end"],
    )
    expect(otherUser.rowCount).toBe(1)
  })
})
