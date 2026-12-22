import { apiBaseURL } from "./health"

export async function deleteAccount(
  signal: AbortSignal,
): Promise<"deleted" | "unauthorized"> {
  const response = await fetch(`${apiBaseURL()}/web/account/delete`, {
    method: "POST",
    credentials: "include",
    signal,
  })

  if (response.status === 204) return "deleted"
  if (response.status === 401) return "unauthorized"
  throw new Error(`failed to delete account: ${response.status}`)
}
