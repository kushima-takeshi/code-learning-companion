import { apiURL, deleteE2EUser, seedE2EUser, type E2EState } from "./seed"

async function assertAPIReady(): Promise<void> {
  const healthURL = `${apiURL()}/health`
  let health: Response
  try {
    health = await fetch(healthURL, { signal: AbortSignal.timeout(5_000) })
  } catch (err: unknown) {
    const reason = err instanceof Error ? err.message : String(err)
    throw new Error(
      `Go APIに接続できません（${healthURL}）。PostgreSQL と MinIO を起動し、backend でサーバーを起動してから npm run e2e を実行してください。原因: ${reason}`,
    )
  }
  if (!health.ok) {
    throw new Error(`Go APIの /health が ${health.status} を返しました`)
  }
}

async function assertSeededSession(state: E2EState): Promise<void> {
  const base = apiURL()
  const me = await fetch(`${base}/auth/me`, {
    headers: { cookie: `session=${state.token}` },
  })
  if (!me.ok) {
    throw new Error(`用意したセッションで /auth/me が ${me.status} になりました`)
  }

  const detail = await fetch(`${base}/web/learning-records/${state.recordId}`, {
    headers: { cookie: `session=${state.token}` },
  })
  if (!detail.ok) {
    throw new Error(`用意した学習記録の詳細が ${detail.status} になりました`)
  }

  const deleteDetail = await fetch(`${base}/web/learning-records/${state.deleteRecordId}`, {
    headers: { cookie: `session=${state.token}` },
  })
  if (!deleteDetail.ok) {
    throw new Error(`用意した削除用学習記録の詳細が ${deleteDetail.status} になりました`)
  }

  const accountMe = await fetch(`${base}/auth/me`, {
    headers: { cookie: `session=${state.accountToken}` },
  })
  if (!accountMe.ok) {
    throw new Error(`用意した退会用セッションで /auth/me が ${accountMe.status} になりました`)
  }

  const accountDetail = await fetch(`${base}/web/learning-records/${state.accountRecordId}`, {
    headers: { cookie: `session=${state.accountToken}` },
  })
  if (!accountDetail.ok) {
    throw new Error(`用意した退会用学習記録の詳細が ${accountDetail.status} になりました`)
  }
}

export default async function globalSetup(): Promise<void> {
  await assertAPIReady()
  const state = await seedE2EUser()
  try {
    await assertSeededSession(state)
  } catch (err) {
    await deleteE2EUser()
    throw err
  }
}
