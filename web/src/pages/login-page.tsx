import { useState } from "react"
import type { FormEvent } from "react"
import { Navigate, useLocation } from "react-router"
import { useAdminSession } from "@/lib/admin-session"
import { api } from "@/lib/api"

export function LoginPage() {
  const { signedIn, setSignedIn } = useAdminSession()
  const location = useLocation()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const next = (location.state as { next?: string } | null)?.next
  const destination = next && (next === "/settings" || next.startsWith("/admin/videos") || next === "/admin/upload")
    ? next : "/admin/videos"

  if (signedIn) return <Navigate to={destination} replace />

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    setError("")
    setBusy(true)
    try {
      await api<void>("/api/admin/login", {
        method: "POST",
        body: JSON.stringify({ username: fields.get("username"), password: fields.get("password") }),
      })
      setSignedIn(true)
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="page-shell narrow-page">
      <h1 className="page-title">管理员登录</h1>
      <form className="panel stacked-form" onSubmit={(event) => void submit(event)}>
        <label>账号<input name="username" autoComplete="username" required /></label>
        <label>密码<input name="password" type="password" autoComplete="current-password" required /></label>
        {error && <p className="form-error" role="alert">{error}</p>}
        <button className="primary-action" disabled={busy || signedIn === null}>{busy ? "登录中…" : "登录"}</button>
      </form>
    </main>
  )
}
