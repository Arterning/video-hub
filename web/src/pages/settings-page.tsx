import { useEffect, useState } from "react"
import type { FormEvent } from "react"
import { Check, LoaderCircle, Plus, Save, Settings2, Trash2 } from "lucide-react"
import { api, type AppSetting } from "@/lib/api"

export function SettingsPage() {
  const [settings, setSettings] = useState<AppSetting[]>([])
  const [key, setKey] = useState("")
  const [value, setValue] = useState("")
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [deletingKey, setDeletingKey] = useState("")
  const [error, setError] = useState("")
  const [message, setMessage] = useState("")

  useEffect(() => {
    const controller = new AbortController()
    void api<AppSetting[]>("/api/settings", { signal: controller.signal })
      .then((items) => { if (!controller.signal.aborted) setSettings(items) })
      .catch((cause: Error) => { if (!controller.signal.aborted) setError(cause.message) })
      .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [])

  const save = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    setSaving(true)
    setError("")
    setMessage("")
    try {
      await api<AppSetting>("/api/settings", { method: "POST", body: JSON.stringify({ key, value }) })
      setKey("")
      setValue("")
      setMessage("设置已保存。")
      setSettings(await api<AppSetting[]>("/api/settings"))
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "保存设置失败")
    } finally {
      setSaving(false)
    }
  }

  const remove = async (settingKey: string) => {
    setDeletingKey(settingKey)
    setError("")
    setMessage("")
    try {
      await api<void>(`/api/settings/${encodeURIComponent(settingKey)}`, { method: "DELETE" })
      setSettings((current) => current.filter((item) => item.key !== settingKey))
      setMessage("设置项已删除。")
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "删除设置失败")
    } finally {
      setDeletingKey("")
    }
  }

  return (
    <main className="mx-auto max-w-6xl px-5 py-10 sm:px-8">
      <header className="mb-7">
        <h1 className="page-title">系统设置</h1>
      </header>

      {error && <p role="alert" className="mb-4 rounded-xl border border-destructive/20 bg-destructive/10 px-4 py-3 text-sm text-destructive">{error}</p>}
      {message && <p role="status" className="mb-4 flex items-center gap-2 rounded-xl border border-emerald-600/20 bg-emerald-600/10 px-4 py-3 text-sm text-emerald-700 dark:text-emerald-400"><Check size={16} />{message}</p>}

      <div className="grid items-start gap-5 lg:grid-cols-[.85fr_1.15fr]">
        <section className="rounded-2xl border border-border bg-card p-5 sm:p-6">
          <div className="flex items-center gap-2"><div className="grid size-9 place-items-center rounded-xl bg-primary/10 text-primary"><Plus size={17} /></div><div><h2 className="text-sm font-semibold">添加设置项</h2><p className="text-xs text-muted-foreground">相同的键会更新已有值</p></div></div>
          <form onSubmit={(event) => void save(event)} className="mt-5 space-y-4">
            <label className="block text-sm font-medium">配置键<input required maxLength={160} value={key} onChange={(event) => setKey(event.target.value)} placeholder="例如 app.language" className="mt-1.5 h-10 w-full rounded-xl border border-input bg-background px-3 text-sm outline-none transition placeholder:text-muted-foreground focus:border-ring" /></label>
            <label className="block text-sm font-medium">配置值<textarea value={value} onChange={(event) => setValue(event.target.value)} rows={5} placeholder="输入任意文本值" className="mt-1.5 w-full resize-y rounded-xl border border-input bg-background px-3 py-2.5 text-sm leading-6 outline-none transition placeholder:text-muted-foreground focus:border-ring" /></label>
            <button disabled={saving || !key.trim()} className="inline-flex h-10 w-full items-center justify-center gap-2 rounded-xl bg-primary px-4 text-sm font-medium text-primary-foreground transition hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50">
              {saving ? <LoaderCircle size={16} className="animate-spin" /> : <Save size={16} />}{saving ? "保存中…" : "保存设置"}
            </button>
          </form>
        </section>

        <section className="overflow-hidden rounded-2xl border border-border bg-card">
          <div className="flex items-center justify-between border-b border-border px-5 py-4"><div className="flex items-center gap-2"><Settings2 size={17} className="text-muted-foreground" /><h2 className="text-sm font-semibold">已保存的设置</h2></div><span className="rounded-full bg-muted px-2.5 py-1 text-xs text-muted-foreground">{settings.length} 项</span></div>
          {loading ? <div className="flex min-h-48 items-center justify-center gap-2 text-sm text-muted-foreground"><LoaderCircle size={16} className="animate-spin" />正在加载…</div> : settings.length ? <ul className="divide-y divide-border">{settings.map((setting) => <li key={setting.key} className="flex items-start justify-between gap-3 px-5 py-4"><div className="min-w-0"><p className="break-all font-mono text-sm font-medium">{setting.key}</p><p className="mt-1 whitespace-pre-wrap break-words text-sm text-muted-foreground">{setting.value || "（空值）"}</p><p className="mt-2 text-[11px] text-muted-foreground">更新于 {new Date(setting.updatedAt).toLocaleString()}</p></div><button type="button" disabled={deletingKey === setting.key} onClick={() => void remove(setting.key)} aria-label={`删除 ${setting.key}`} className="grid size-8 shrink-0 place-items-center rounded-lg text-muted-foreground transition hover:bg-destructive/10 hover:text-destructive disabled:opacity-50">{deletingKey === setting.key ? <LoaderCircle size={15} className="animate-spin" /> : <Trash2 size={15} />}</button></li>)}</ul> : <div className="px-5 py-14 text-center"><div className="mx-auto grid size-11 place-items-center rounded-xl bg-muted text-muted-foreground"><Settings2 size={20} /></div><p className="mt-3 text-sm font-medium">还没有设置项</p><p className="mt-1 text-xs text-muted-foreground">添加第一条配置后，会保存到本机 SQLite 数据库。</p></div>}
        </section>
      </div>
    </main>
  )
}
