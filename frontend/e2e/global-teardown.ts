import { rmSync } from "node:fs"
import { deleteE2EUser, statePath } from "./seed"

export default async function globalTeardown(): Promise<void> {
  await deleteE2EUser()
  rmSync(statePath(), { force: true })
}
