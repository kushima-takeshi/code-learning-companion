import { expect, test, type Page, type Response } from "@playwright/test"
import type { LearningRecordDetail } from "../src/api/learningRecords"
import { apiURL, readState } from "./seed"

const resultButtons = ["できた", "一部できた", "もう一度", "判定保留"] as const
const copyButton = "再開用の依頼文をコピー"

// 成功したときの動画でも、終了と再開の画面が目で追えるように少し止める。
async function holdFrame(page: Page) {
  await page.waitForTimeout(1_000)
}

function reviewSection(page: Page) {
  return page.locator(".current-review")
}

async function expectDueActions(page: Page) {
  const review = reviewSection(page)
  for (const name of resultButtons) {
    await expect(review.getByRole("button", { name, exact: true })).toBeEnabled()
  }
  await expect(review.getByRole("button", { name: copyButton, exact: true })).toBeEnabled()
  await expect(review.getByRole("button", { name: "復習を終える", exact: true })).toBeEnabled()
}

async function expectEndedActions(page: Page) {
  const review = reviewSection(page)
  for (const name of [...resultButtons, copyButton, "復習を終える"]) {
    await expect(review.getByRole("button", { name, exact: true })).toHaveCount(0)
  }
  await expect(review.getByRole("button")).toHaveText(["再開する"])
}

test("期限が来た記録を終了すると再開だけになり、再開すると同じ期限に戻る", async ({ page, context }) => {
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

  const detailURL = `${apiURL()}/web/learning-records/${state.recordId}`
  const isDetailResponse = (response: Response) =>
    response.url() === detailURL && response.request().method() === "GET"
  const [detailBeforeEnd] = await Promise.all([
    page.waitForResponse(isDetailResponse),
    page.goto(`/learning-records/${state.recordId}`),
  ])
  await expect(page.getByText("API health: ok")).toBeVisible()
  await expect(page.getByText(state.displayName)).toBeVisible()
  await expect(page.getByRole("link", { name: "GitHubでログイン" })).toHaveCount(0)
  await expect(page.getByRole("heading", { name: "学習記録の詳細" })).toBeVisible()
  await expect(page.getByRole("heading", { level: 3, name: state.theme })).toBeVisible()
  await expect(page.getByText(state.prompt)).toBeVisible()

  const heading = page.locator("#current-review-heading")
  await expect(heading).toHaveText("復習 1回目")
  await expectDueActions(page)
  const headingBeforeEnd = (await heading.innerText()).trim()
  expect(detailBeforeEnd.ok()).toBe(true)
  const { review: reviewBeforeEnd } = (await detailBeforeEnd.json()) as LearningRecordDetail
  if (reviewBeforeEnd.completed) throw new Error("終了前の復習が完了済みです")
  expect(reviewBeforeEnd.stage).toBe(1)
  expect(reviewBeforeEnd.due).toBe(true)
  const scheduleBeforeEnd = {
    stage: reviewBeforeEnd.stage,
    due_at: reviewBeforeEnd.due_at,
    due: reviewBeforeEnd.due,
  }
  await expect(reviewSection(page).locator("time")).toHaveAttribute("datetime", reviewBeforeEnd.due_at)
  await holdFrame(page)

  const endResponse = page.waitForResponse(
    (response) => response.url().includes("/review-end") && response.request().method() === "POST",
  )
  await page.getByRole("button", { name: "復習を終える", exact: true }).click()
  expect((await endResponse).ok()).toBe(true)
  await expect(heading).toHaveText("終了")
  await expectEndedActions(page)
  await expect(page.getByText("復習の状態を変更できませんでした")).toHaveCount(0)
  await page.screenshot({ path: test.info().outputPath("review-ended.png") })
  await holdFrame(page)

  await page.reload()
  await expect(heading).toHaveText("終了")
  await expectEndedActions(page)
  await expect(page.getByText(state.prompt)).toBeVisible()
  await holdFrame(page)

  const resumeResponse = page.waitForResponse(
    (response) => response.url().includes("/review-end") && response.request().method() === "POST",
  )
  await page.getByRole("button", { name: "再開する", exact: true }).click()
  const resumed = await resumeResponse
  expect(resumed.ok()).toBe(true)
  const body = (await resumed.json()) as { review: LearningRecordDetail["review"] }
  expect(body.review.ended).toBeFalsy()
  expect(body.review.completed).toBe(false)
  expect(body.review).toMatchObject(scheduleBeforeEnd)
  await expect(heading).toHaveText(headingBeforeEnd)
  await expect(reviewSection(page).locator("time")).toHaveAttribute("datetime", reviewBeforeEnd.due_at)
  await expectDueActions(page)
  await expect(page.getByText(state.prompt)).toBeVisible()
  await holdFrame(page)

  const [detailAfterReload] = await Promise.all([
    page.waitForResponse(isDetailResponse),
    page.reload(),
  ])
  expect(detailAfterReload.ok()).toBe(true)
  const { review: reviewAfterReload } = (await detailAfterReload.json()) as LearningRecordDetail
  expect(reviewAfterReload).toMatchObject(scheduleBeforeEnd)
  await expect(heading).toHaveText(headingBeforeEnd)
  await expectDueActions(page)
  await holdFrame(page)
})
