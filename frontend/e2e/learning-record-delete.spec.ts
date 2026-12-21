import { expect, test, type Locator, type Page } from "@playwright/test"
import { apiURL, readState } from "./seed"

async function holdFrame(page: Page, ms = 1_000) {
  await page.waitForTimeout(ms)
}

async function showInVideo(page: Page, target: Locator, holdMs = 1_000) {
  await target.scrollIntoViewIfNeeded()
  await holdFrame(page, holdMs)
}

test("詳細で削除を確認してキャンセルし、削除すると一覧から消えて詳細も開けない", async ({ page, context }) => {
  const state = readState()

  await context.addCookies([
    {
      name: "session",
      value: state.token,
      url: apiURL(),
      httpOnly: true,
      sameSite: "Lax",
    },
  ])

  await page.goto(`/learning-records/${state.deleteRecordId}`)
  await expect(page.getByText("API health: ok")).toBeVisible()
  await expect(page.getByText(state.displayName)).toBeVisible()
  await expect(page.getByRole("heading", { name: "学習記録の詳細" })).toBeVisible()
  await expect(page.getByRole("heading", { level: 3, name: state.deleteTheme })).toBeVisible()
  const savedAt = (await page.locator(".learning-record-detail time").first().innerText()).trim()
  const deleteButton = page.getByRole("button", { name: "この記録を削除", exact: true })
  await expect(deleteButton).toBeVisible()
  await showInVideo(page, deleteButton)

  await deleteButton.click()
  const confirm = page.getByRole("region", { name: "学習記録の削除" })
  await expect(confirm.getByText(`テーマ：${state.deleteTheme}`)).toBeVisible()
  await expect(confirm.getByText(savedAt)).toBeVisible()
  await expect(confirm.getByText("削除すると元に戻せません。復習結果も一緒に消えます。")).toBeVisible()
  await expect(confirm.getByRole("button", { name: "削除する", exact: true })).toBeVisible()
  await showInVideo(page, confirm, 1_800)

  await confirm.getByRole("button", { name: "キャンセル", exact: true }).click()
  await expect(deleteButton).toBeVisible()
  await expect(page.getByText("削除すると元に戻せません。復習結果も一緒に消えます。")).toHaveCount(0)
  await showInVideo(page, deleteButton)

  await deleteButton.click()
  await expect(confirm.getByText(`テーマ：${state.deleteTheme}`)).toBeVisible()
  await expect(confirm.getByRole("button", { name: "削除する", exact: true })).toBeVisible()
  await showInVideo(page, confirm, 1_800)
  const deleteResponse = page.waitForResponse(
    (response) => response.url().includes("/delete") && response.request().method() === "POST",
  )
  await confirm.getByRole("button", { name: "削除する", exact: true }).click()
  expect((await deleteResponse).status()).toBe(204)

  await expect(page).toHaveURL("/")
  const notice = page.getByText("学習記録を削除しました")
  await expect(notice).toBeVisible()
  const history = page.getByRole("region", { name: "学習履歴" })
  await expect(history.getByRole("link", { name: state.deleteTheme })).toHaveCount(0)
  await expect(history.getByRole("link", { name: state.theme })).toBeVisible()
  await showInVideo(page, notice)

  await page.goto(`/learning-records/${state.deleteRecordId}`)
  const missing = page.getByRole("alert")
  await expect(missing).toHaveText("学習記録が見つかりませんでした")
  await showInVideo(page, missing)
})
