import { useEffect, useState } from "react"
import type { FormEvent } from "react"
import { Navigate, useLocation } from "react-router"
import { useAdminSession } from "@/lib/admin-session"
import { api } from "@/lib/api"

type SetupStatus = { required: boolean; allowed: boolean }

export function LoginPage() {
  const { signedIn, setSignedIn } = useAdminSession()
  const location = useLocation()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [setup, setSetup] = useState<SetupStatus>()
  const [loadAttempt, setLoadAttempt] = useState(0)
  const next = (location.state as { next?: string } | null)?.next
  const destination = next && (next === "/settings" || next.startsWith("/admin/videos") || next === "/admin/upload" || next.startsWith("/admin/projects"))
    ? next : "/admin/videos"

  useEffect(() => {
    const controller = new AbortController()
    void api<SetupStatus>("/api/admin/setup", { signal: controller.signal })
      .then((status) => { if (!controller.signal.aborted) setSetup(status) })
      .catch((cause: Error) => { if (!controller.signal.aborted) setError(cause.message) })
    return () => controller.abort()
  }, [loadAttempt])

  if (signedIn) return <Navigate to={destination} replace />

  const creating = setup?.required === true

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    const username = String(fields.get("username") ?? "")
    const password = String(fields.get("password") ?? "")
    setError("")
    if (creating && password !== fields.get("confirmPassword")) {
      setError("两次输入的密码不一致")
      return
    }
    setBusy(true)
    try {
      await api<void>(creating ? "/api/admin/setup" : "/api/admin/login", {
        method: "POST",
        body: JSON.stringify({ username, password }),
      })
      setSignedIn(true)
    } catch (cause) {
      setError((cause as Error).message)
      if (creating) {
        // Another tab may have finished setup while this form was open.
        await api<SetupStatus>("/api/admin/setup").then(setSetup).catch(() => {})
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="page-shell narrow-page">
      <h1 className="page-title">{creating ? "创建管理员账号" : "管理员登录"}</h1>
      {error && <p className="form-error" role="alert">{error}</p>}
      {!setup ? (
        error
          ? <button type="button" className="secondary-action" onClick={() => { setError(""); setLoadAttempt((attempt) => attempt + 1) }}>重新加载</button>
          : <p className="page-subtitle" role="status">正在检查管理员状态…</p>
      ) : creating && !setup.allowed ? (
        <p className="panel">请在运行视频库的电脑上，通过 localhost 或 127.0.0.1 打开此页面完成首次设置。</p>
      ) : (
        <form key={creating ? "setup" : "login"} className="panel stacked-form" onSubmit={(event) => void submit(event)}>
          <label>账号<input name="username" autoComplete="username" defaultValue={creating ? "admin" : ""}
            maxLength={creating ? 64 : undefined} required /></label>
          <label>密码<input name="password" type="password" autoComplete={creating ? "new-password" : "current-password"}
            placeholder={creating ? "至少 8 个字符" : undefined}
            minLength={creating ? 8 : undefined} maxLength={creating ? 128 : undefined} required /></label>
          {creating && <label>确认密码<input name="confirmPassword" type="password" autoComplete="new-password" required /></label>}
          <button className="primary-action" disabled={busy || signedIn === null}>
            {creating ? (busy ? "创建中…" : "创建并登录") : (busy ? "登录中…" : "登录")}
          </button>
        </form>
      )}
    </main>
  )
}
