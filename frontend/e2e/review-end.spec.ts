import { expect, test, type Page } from "@playwright/test"
import { apiURL, readState } from "./seed"

// 成功したときの動画でも、終了と再開の画面が目で追えるように少し止める。
async function holdFrame(page: Page) {
  await page.waitForTimeout(1_000)
}

test("詳細で復習を終えると終了が再読み込み後も残り、再開すると継続中に戻る", async ({ page, context }) => {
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

  await page.goto(`/learning-records/${state.recordId}`)
  await expect(page.getByText("API health: ok")).toBeVisible()
  await expect(page.getByText(state.displayName)).toBeVisible()
  await expect(page.getByRole("link", { name: "GitHubでログイン" })).toHaveCount(0)
  await expect(page.getByRole("heading", { name: "学習記録の詳細" })).toBeVisible()
  await expect(page.getByRole("heading", { level: 3, name: state.theme })).toBeVisible()
  await expect(page.getByText(state.prompt)).toBeVisible()
  await expect(page.getByRole("button", { name: "復習を終える", exact: true })).toBeEnabled()
  await expect(page.getByRole("heading", { level: 4, name: "終了", exact: true })).toHaveCount(0)
  await holdFrame(page)

  const endResponse = page.waitForResponse(
    (response) => response.url().includes("/review-end") && response.request().method() === "POST",
  )
  await page.getByRole("button", { name: "復習を終える", exact: true }).click()
  expect((await endResponse).ok()).toBe(true)
  await expect(page.getByRole("heading", { level: 4, name: "終了", exact: true })).toBeVisible()
  await expect(page.getByRole("button", { name: "再開する", exact: true })).toBeEnabled()
  await expect(page.getByRole("button", { name: "復習を終える", exact: true })).toHaveCount(0)
  await expect(page.getByText("復習の状態を変更できませんでした")).toHaveCount(0)
  await page.screenshot({ path: test.info().outputPath("review-ended.png") })
  await holdFrame(page)

  await page.reload()
  await expect(page.getByRole("heading", { level: 4, name: "終了", exact: true })).toBeVisible()
  await expect(page.getByRole("button", { name: "再開する", exact: true })).toBeEnabled()
  await expect(page.getByText(state.prompt)).toBeVisible()
  await holdFrame(page)

  const resumeResponse = page.waitForResponse(
    (response) => response.url().includes("/review-end") && response.request().method() === "POST",
  )
  await page.getByRole("button", { name: "再開する", exact: true }).click()
  const resumed = await resumeResponse
  expect(resumed.ok()).toBe(true)
  const body = (await resumed.json()) as {
    review: { ended?: boolean; completed: boolean; stage?: number }
  }
  expect(body.review.ended).toBeFalsy()
  expect(body.review.completed).toBe(false)
  expect(body.review.stage).toBe(1)
  const activeHeading = page.getByRole("heading", { level: 4, name: /復習 1回目（期限 \d+月\d+日）/ })
  await expect(page.getByRole("heading", { level: 4, name: "終了", exact: true })).toHaveCount(0)
  await expect(activeHeading).toBeVisible()
  await expect(page.getByRole("button", { name: "復習を終える", exact: true })).toBeEnabled()
  await expect(page.getByText(state.prompt)).toBeVisible()
  await holdFrame(page)

  await page.reload()
  await expect(activeHeading).toBeVisible()
  await expect(page.getByRole("button", { name: "復習を終える", exact: true })).toBeEnabled()
  await expect(page.getByRole("heading", { level: 4, name: "終了", exact: true })).toHaveCount(0)
  await holdFrame(page)
})
