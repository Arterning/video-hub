import { useEffect, useState } from "react"
import { Link, Navigate, NavLink, Outlet, Route, Routes, useLocation, useNavigate } from "react-router"
import { Film, Moon, Sun } from "lucide-react"
import { useTheme } from "@/components/theme-provider"
import { api, sessionExpired } from "@/lib/api"
import { useAdminSession } from "@/lib/admin-session"
import { HomePage } from "@/pages/home-page"
import { LoginPage } from "@/pages/login-page"
import { SettingsPage } from "@/pages/settings-page"
import { AdminVideosPage, UploadPage } from "@/pages/admin-videos-page"
import { VideoPage } from "@/pages/video-page"
import { EditorPage, ProjectsPage } from "@/pages/editor-page"

export default function App() {
  return (
    <Routes>
      <Route element={<AppShell />}>
        <Route index element={<HomePage />} />
        <Route path="videos/:id" element={<VideoPage />} />
        <Route path="admin/login" element={<LoginPage />} />
        <Route element={<AdminOnly />}>
          <Route path="admin/videos" element={<AdminVideosPage />} />
          <Route path="admin/upload" element={<UploadPage />} />
          <Route path="admin/projects" element={<ProjectsPage />} />
          <Route path="admin/projects/:id" element={<EditorPage />} />
          <Route path="settings" element={<SettingsPage />} />
        </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  )
}

function AdminOnly() {
  const session = useAdminSession()
  const location = useLocation()
  if (session.signedIn === null) return <main className="page-shell" role="status">正在检查登录状态…</main>
  if (!session.signedIn) {
    return <Navigate to="/admin/login" replace state={{ next: location.pathname + location.search }} />
  }
  return <Outlet context={session} />
}

function AppShell() {
  const navigate = useNavigate()
  const { theme, setTheme } = useTheme()
  const dark = theme === "dark" || (theme === "system" && window.matchMedia("(prefers-color-scheme: dark)").matches)
  const [signedIn, setSignedIn] = useState<boolean | null>(null)
  const [error, setError] = useState("")

  useEffect(() => {
    const controller = new AbortController()
    const expire = () => setSignedIn(false)
    window.addEventListener(sessionExpired, expire)
    void api<{ authenticated: boolean }>("/api/admin/session", { signal: controller.signal })
      .then(({ authenticated }) => setSignedIn(authenticated))
      .catch(() => { if (!controller.signal.aborted) setSignedIn(false) })
    return () => {
      controller.abort()
      window.removeEventListener(sessionExpired, expire)
    }
  }, [])

  async function logout() {
    setError("")
    try {
      await api<void>("/api/admin/logout", { method: "POST" })
      setSignedIn(false)
      void navigate("/", { replace: true })
    } catch (cause) {
      setError((cause as Error).message)
    }
  }

  return (
    <>
      <header className="site-header">
        <div className="site-header-inner">
          <Link to="/" className="site-brand">
            <span className="site-brand-icon"><Film size={19} /></span>
            视频库
          </Link>
          <nav className="site-nav" aria-label="主导航">
            {signedIn ? (
              <>
                <NavLink to="/admin/videos">视频管理</NavLink>
                <NavLink to="/admin/projects">视频剪辑</NavLink>
                <NavLink to="/settings">系统设置</NavLink>
                <button type="button" onClick={() => void logout()}>退出</button>
              </>
            ) : <NavLink to="/admin/login">管理员登录</NavLink>}
            <button type="button" className="theme-toggle" aria-label={dark ? "使用浅色主题" : "使用深色主题"}
              onClick={() => setTheme(dark ? "light" : "dark")}>
              {dark ? <Sun size={17} /> : <Moon size={17} />}
            </button>
          </nav>
        </div>
      </header>
      {error && <p className="page-shell form-error" role="alert">{error}</p>}
      <Outlet context={{ signedIn, setSignedIn }} />
    </>
  )
}
