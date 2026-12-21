// 試験データのSQLはここに置く。Playwrightの準備はNodeで、セッションファイルもここから書く。
// このE2Eは、人が画面を手で確認する代わりに Playwright を自動実行し、保存した動画を見て確認する仕組み。
// ここのSQLはその専用の準備なので、Goの別コマンドにはせず、HashToken やリポジトリ層に試験用の入口は増やさない。frontend のSQLに閉じる。
// users / sessions / learning_records のマイグレーションを変えるときは、同じ作業（PR）でこのファイルも直す。
import { createHash, randomBytes, randomUUID } from "node:crypto"
import { readFileSync, writeFileSync } from "node:fs"
import { dirname, join } from "node:path"
import { fileURLToPath } from "node:url"
import { Client } from "pg"

const e2eDir = dirname(fileURLToPath(import.meta.url))

export const e2eLogin = "e2e-review-end"
export const e2eDisplayName = "E2E学習者"
export const e2eTheme = "E2Eの復習終了"
export const e2ePrompt = "末尾に要素を足すと、元の配列はどうなるか"
export const e2eDeleteTheme = "E2Eの学習記録削除"
export const e2eDeletePrompt = "削除確認用の問題文"

// GitHubのユーザーIDは正の整数。負の固定値にして、実在のアカウントとぶつからないようにする。
const e2eGitHubUserID = -900000000108

export type E2EState = {
  token: string
  recordId: string
  theme: string
  prompt: string
  displayName: string
  deleteRecordId: string
  deleteTheme: string
  deleteCreatedAt: string
}

export function statePath(): string {
  return join(e2eDir, ".state.json")
}

export function databaseURL(): string {
  return process.env.DATABASE_URL ?? "postgres://clc:clc@localhost:5432/clc?sslmode=disable"
}

export function apiURL(): string {
  return (process.env.E2E_API_URL ?? "http://localhost:8080").replace(/\/$/, "")
}

export function readState(): E2EState {
  try {
    return JSON.parse(readFileSync(statePath(), "utf8")) as E2EState
  } catch {
    throw new Error("E2Eのセッションファイルがありません。global setup のあとでテストが読む想定です。")
  }
}

function sessionToken(): { token: string; hash: Buffer } {
  // backend/internal/auth/token.go の NewSessionToken / HashToken と同じ。
  // 32バイトを16進にし、その文字列の SHA-256 生バイトを sessions.token_hash に入れる。
  const token = randomBytes(32).toString("hex")
  return { token, hash: createHash("sha256").update(token).digest() }
}

export async function withDatabase<T>(run: (client: Client) => Promise<T>): Promise<T> {
  const client = new Client({ connectionString: databaseURL() })
  await client.connect()
  try {
    return await run(client)
  } finally {
    await client.end()
  }
}

export async function deleteE2EUser(): Promise<void> {
  await withDatabase(async (client) => {
    await client.query(
      "DELETE FROM users WHERE github_login = $1 OR github_user_id = $2",
      [e2eLogin, e2eGitHubUserID],
    )
  })
}

export async function seedE2EUser(): Promise<E2EState> {
  const { token, hash } = sessionToken()
  const questions = [
    {
      type: "explanation",
      prompt: e2ePrompt,
      answer: { text: "元の配列はそのまま", hint_used: false },
      feedback: { understanding: "理解した", explanation: "追加は新しい配列を返す" },
    },
  ]
  const deleteQuestions = [
    {
      type: "explanation",
      prompt: e2eDeletePrompt,
      answer: { text: "削除確認用の回答", hint_used: false },
      feedback: { understanding: "理解した", explanation: "削除確認用の解説" },
    },
  ]

  const state = await withDatabase(async (client) => {
    await client.query(
      "DELETE FROM users WHERE github_login = $1 OR github_user_id = $2",
      [e2eLogin, e2eGitHubUserID],
    )
    const user = await client.query<{ id: string }>(
      `INSERT INTO users (github_user_id, github_login, display_name)
       VALUES ($1, $2, $3)
       RETURNING id`,
      [e2eGitHubUserID, e2eLogin, e2eDisplayName],
    )
    const userId = user.rows[0]?.id
    if (!userId) {
      throw new Error("E2Eユーザーを作成できませんでした")
    }

    await client.query(
      `INSERT INTO sessions (user_id, token_hash, expires_at)
       VALUES ($1, $2, now() + interval '2 hours')`,
      [userId, hash],
    )

    // 4日前は段階1の期限（72時間）を過ぎ、段階2（336時間）より前。期限到来のまま終了・再開する。
    const record = await client.query<{ id: string }>(
      `INSERT INTO learning_records (user_id, request_id, theme, questions, created_at)
       VALUES ($1, $2, $3, $4::jsonb, now() - interval '4 days')
       RETURNING id`,
      [userId, randomUUID(), e2eTheme, JSON.stringify(questions)],
    )
    const recordId = record.rows[0]?.id
    if (!recordId) {
      throw new Error("E2Eの学習記録を作成できませんでした")
    }

    // 削除テスト専用。終了・再開の記録とは別にし、既存E2Eのデータを消さない。
    const deleteRecord = await client.query<{ id: string; created_at: Date }>(
      `INSERT INTO learning_records (user_id, request_id, theme, questions, created_at)
       VALUES ($1, $2, $3, $4::jsonb, now() - interval '1 day')
       RETURNING id, created_at`,
      [userId, randomUUID(), e2eDeleteTheme, JSON.stringify(deleteQuestions)],
    )
    const deleteRecordId = deleteRecord.rows[0]?.id
    const deleteCreatedAt = deleteRecord.rows[0]?.created_at
    if (!deleteRecordId || !deleteCreatedAt) {
      throw new Error("E2Eの削除用学習記録を作成できませんでした")
    }

    return {
      token,
      recordId,
      theme: e2eTheme,
      prompt: e2ePrompt,
      displayName: e2eDisplayName,
      deleteRecordId,
      deleteTheme: e2eDeleteTheme,
      deleteCreatedAt: deleteCreatedAt.toISOString(),
    }
  })

  writeFileSync(statePath(), `${JSON.stringify(state, null, 2)}\n`)
  return state
}
