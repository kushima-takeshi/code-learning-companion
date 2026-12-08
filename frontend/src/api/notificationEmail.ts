import { apiBaseURL } from "./health"

export type NotificationEmailState = {
  verified_email?: string
  verified_at?: string
  consented_at?: string
  pending_email?: string
  pending_expires_at?: string
  unsubscribed_at?: string
}

export async function getNotificationEmail(signal: AbortSignal): Promise<NotificationEmailState | null> {
  const response = await fetch(`${apiBaseURL()}/web/notification-email`, {
    credentials: "include",
    signal,
  })

  if (response.status === 401) return null
  if (response.status !== 200) throw new Error(`failed to get notification email: ${response.status}`)

  return (await response.json()) as NotificationEmailState
}

export async function registerNotificationEmail(
  email: string,
  signal: AbortSignal,
): Promise<NotificationEmailState | null> {
  const response = await fetch(`${apiBaseURL()}/web/notification-email`, {
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email }),
    signal,
  })

  if (response.status === 401) return null
  if (response.status !== 200) {
    const body = (await response.json().catch(() => null)) as { error?: string } | null
    throw new Error(body?.error ?? `failed to register notification email: ${response.status}`)
  }

  return (await response.json()) as NotificationEmailState
}

export async function setNotificationEmailUnsubscribed(
  unsubscribed: boolean,
  signal: AbortSignal,
): Promise<NotificationEmailState | null> {
  const response = await fetch(`${apiBaseURL()}/web/notification-email/unsubscribe`, {
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ unsubscribed }),
    signal,
  })

  if (response.status === 401) return null
  if (response.status !== 200) {
    const body = (await response.json().catch(() => null)) as { error?: string } | null
    throw new Error(body?.error ?? `failed to change notification email subscription: ${response.status}`)
  }

  return (await response.json()) as NotificationEmailState
}
