const apiBase = (import.meta.env.VITE_API_BASE_URL ?? "").replace(/\/$/, "")

export type AppSetting = {
  key: string
  value: string
  createdAt: string
  updatedAt: string
}

export const sessionExpired = "video-hub-session-expired"

export function apiURL(path: string) {
  return `${apiBase}${path}`
}

export async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(apiURL(path), {
    ...init,
    headers: init?.body ? { "Content-Type": "application/json", ...init.headers } : init?.headers,
  })
  if (!response.ok) {
    const body = (await response.json().catch(() => ({}))) as { error?: string }
    if (response.status === 401 && path !== "/api/admin/login") {
      window.dispatchEvent(new Event(sessionExpired))
    }
    throw new Error(body.error || `HTTP ${response.status}`)
  }
  if (response.status === 204) return undefined as T
  return (await response.json()) as T
}
