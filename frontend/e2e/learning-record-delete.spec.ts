import { expect, test, type Page } from "@playwright/test"
import { apiURL, readState } from "./seed"

async function holdFrame(page: Page) {
  await page.waitForTimeout(1_000)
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
  await expect(page.getByRole("button", { name: "この記録を削除", exact: true })).toBeVisible()
  await holdFrame(page)

  await page.getByRole("button", { name: "この記録を削除", exact: true }).click()
  const confirm = page.getByRole("region", { name: "学習記録の削除" })
  await expect(confirm.getByText(`テーマ：${state.deleteTheme}`)).toBeVisible()
  await expect(confirm.getByText(savedAt)).toBeVisible()
  await expect(confirm.getByText("削除すると元に戻せません。復習結果も一緒に消えます。")).toBeVisible()
  await holdFrame(page)

  await confirm.getByRole("button", { name: "キャンセル", exact: true }).click()
  await expect(page.getByRole("button", { name: "この記録を削除", exact: true })).toBeVisible()
  await expect(page.getByText("削除すると元に戻せません。復習結果も一緒に消えます。")).toHaveCount(0)
  await holdFrame(page)

  await page.getByRole("button", { name: "この記録を削除", exact: true }).click()
  const deleteResponse = page.waitForResponse(
    (response) => response.url().includes("/delete") && response.request().method() === "POST",
  )
  await page.getByRole("button", { name: "削除する", exact: true }).click()
  expect((await deleteResponse).status()).toBe(204)

  await expect(page).toHaveURL("/")
  await expect(page.getByText("学習記録を削除しました")).toBeVisible()
  const history = page.getByRole("region", { name: "学習履歴" })
  await expect(history.getByRole("link", { name: state.deleteTheme })).toHaveCount(0)
  await expect(history.getByRole("link", { name: state.theme })).toBeVisible()
  await holdFrame(page)

  await page.goto(`/learning-records/${state.deleteRecordId}`)
  await expect(page.getByRole("alert")).toHaveText("学習記録が見つかりませんでした")
  await holdFrame(page)
})
