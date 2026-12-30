import { useCallback, useEffect, useRef, useState } from "react"
import type { FormEvent } from "react"
import { Link, useNavigate, useParams } from "react-router"
import { ArrowLeft, Download, Plus, Save, Trash2 } from "lucide-react"
import { api, apiURL } from "@/lib/api"
import {
  clock,
  createProject,
  duration,
  length,
  newClip,
  projectAPI,
  taskLabel,
  tracks,
} from "@/lib/editor"
import type {
  Asset,
  Project,
  Summary,
  Task,
  Timeline,
  Track,
  Workspace,
} from "@/lib/editor"
import type { Video } from "@/lib/videos"
import { EditorAssets } from "@/components/editor-assets"
import { EditorPreview } from "@/components/editor-preview"
import { EditorTimeline } from "@/components/editor-timeline"
import "./editor.css"

export function ProjectsPage() {
  const navigate = useNavigate()
  const [items, setItems] = useState<Summary[]>()
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const [version, setVersion] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    let timer: number
    async function load() {
      try {
        const list = await api<Summary[]>(projectAPI, {
          signal: controller.signal,
        })
        if (controller.signal.aborted) return
        setItems(list)
        if (
          list.some(
            (item) =>
              item.export &&
              ["queued", "processing"].includes(item.export.status)
          )
        ) {
          timer = window.setTimeout(load, 1800)
        }
      } catch (cause) {
        if (!controller.signal.aborted) setError((cause as Error).message)
      }
    }
    void load()
    return () => {
      controller.abort()
      window.clearTimeout(timer)
    }
  }, [version])

  async function create() {
    setBusy(true)
    try {
      const project = await createProject()
      void navigate(`/admin/projects/${project.id}`)
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setBusy(false)
    }
  }

  async function remove(item: Summary) {
    if (!window.confirm(`删除「${item.name}」及项目上传的素材和导出文件？`))
      return
    setBusy(true)
    setError("")
    try {
      await api(`${projectAPI}/${item.id}`, { method: "DELETE" })
      setVersion((value) => value + 1)
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="page-shell">
      <div className="collection-header">
        <h1 className="page-title">视频剪辑</h1>
        <button
          className="primary-action"
          disabled={busy}
          onClick={() => void create()}
        >
          <Plus size={16} />
          新建剪辑
        </button>
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {items?.length === 0 && <p className="empty-state">还没有剪辑项目</p>}
      <ul className="admin-list">
        {items?.map((item) => (
          <li key={item.id} className="edit-project-row">
            <Link to={`/admin/projects/${item.id}`}>
              <strong>{item.name}</strong>
              <small>
                {clock(item.duration)} ·{" "}
                {new Date(item.updatedAt).toLocaleString("zh-CN")}
              </small>
            </Link>
            {item.export && <span>导出 · {taskLabel(item.export)}</span>}
            <button
              aria-label={`删除 ${item.name}`}
              disabled={busy}
              className="secondary-action danger-text"
              onClick={() => void remove(item)}
            >
              <Trash2 size={16} />
            </button>
          </li>
        ))}
      </ul>
    </main>
  )
}

export function EditorPage() {
  const { id = "" } = useParams()
  return <WorkspaceLoader key={id} id={id} />
}

function WorkspaceLoader({ id }: { id: string }) {
  const [workspace, setWorkspace] = useState<Workspace>()
  const [error, setError] = useState("")
  const [version, setVersion] = useState(0)
  const refresh = useCallback(() => setVersion((value) => value + 1), [])

  useEffect(() => {
    const controller = new AbortController()
    let timer: number
    async function load() {
      try {
        const data = await api<Workspace>(
          `${projectAPI}/${encodeURIComponent(id)}`,
          { signal: controller.signal }
        )
        if (controller.signal.aborted) return
        setError("")
        setWorkspace(data)
        if (
          data.tasks.some(
            (task) => task.status === "queued" || task.status === "processing"
          )
        ) {
          timer = window.setTimeout(load, 1200)
        }
      } catch (cause) {
        if (!controller.signal.aborted) {
          setError((cause as Error).message)
          timer = window.setTimeout(load, 4000)
        }
      }
    }
    void load()
    return () => {
      controller.abort()
      window.clearTimeout(timer)
    }
  }, [id, version])

  return (
    <main className="edit-shell">
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {workspace ? (
        <WorkspaceEditor data={workspace} refresh={refresh} />
      ) : (
        !error && <p>正在加载项目…</p>
      )}
    </main>
  )
}

function useDraft(initial: Project) {
  const [draft, setDraft] = useState(initial)
  const [saved, setSaved] = useState(initial)
  const [error, setError] = useState("")
  const current = useRef(initial)
  const latest = useRef(initial)
  const queue = useRef<Promise<void>>(Promise.resolve())
  const save = useCallback((snapshot: Project) => {
    const request = queue.current.then(async () => {
      const previous = current.current
      if (
        previous.name === snapshot.name.trim() &&
        previous.timeline === snapshot.timeline
      )
        return previous
      const body = JSON.stringify({
        revision: previous.revision,
        name: snapshot.name,
        timeline: snapshot.timeline,
      })
      const response = await api<Project>(`${projectAPI}/${snapshot.id}`, {
        method: "PUT",
        keepalive: body.length < 20000,
        body,
      })
      const stored = { ...response, timeline: snapshot.timeline }
      current.current = stored
      setSaved(stored)
      setError("")
      return stored
    })
    queue.current = request.then(
      () => {},
      (cause: Error) => setError(cause.message)
    )
    return request
  }, [])

  useEffect(() => {
    latest.current = draft
    const timer = window.setTimeout(() => {
      void save(draft).catch(() => {})
    }, 450)
    return () => window.clearTimeout(timer)
  }, [draft, save])

  useEffect(() => {
    function flush() {
      void save(latest.current).catch(() => {})
    }
    window.addEventListener("pagehide", flush)
    return () => {
      window.removeEventListener("pagehide", flush)
      flush()
    }
  }, [save])
  const dirty =
    draft.name.trim() !== saved.name || draft.timeline !== saved.timeline
  return { draft, setDraft, saved, dirty, error, save }
}

function WorkspaceEditor({
  data,
  refresh,
}: {
  data: Workspace
  refresh: () => void
}) {
  const {
    draft,
    setDraft,
    saved,
    dirty,
    error: saveError,
    save,
  } = useDraft(data.project)
  const [history, setHistory] = useState<{
    past: Timeline[]
    future: Timeline[]
  }>({ past: [], future: [] })
  const [selected, setSelected] = useState("")
  const [position, setPosition] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const [publish, setPublish] = useState<Task>()
  const [mode, setMode] = useState("interval")
  const [published, setPublished] = useState("")
  const dialog = useRef<HTMLDialogElement>(null)
  const { assets, tasks } = data
  const root = `${projectAPI}/${draft.id}`
  const total = duration(draft.timeline)
  const resolved = tracks(draft.timeline)
  const exports = tasks.filter((task) => task.kind === "export")
  const current =
    !dirty && exports.find((task) => task.revision === saved.revision)
  const publishStatus = tasks.find((task) => task.id === publish?.id) ?? publish
  const requested = useRef(new Set<string>())

  function seek(time: number) {
    setPlaying(false)
    setPosition(Math.max(0, Math.min(total, time)))
  }

  function apply(timeline: Timeline) {
    setPlaying(false)
    setDraft({ ...draft, timeline })
    setPosition((value) => Math.min(value, duration(timeline)))
    setError("")
  }

  function change(timeline: Timeline) {
    setHistory({
      past: [...history.past.slice(-99), draft.timeline],
      future: [],
    })
    apply(timeline)
  }

  function restore(undo: boolean) {
    const previous = undo ? history.past.at(-1) : history.future.at(-1)
    if (!previous) return
    setHistory(
      undo
        ? {
            past: history.past.slice(0, -1),
            future: [...history.future, draft.timeline],
          }
        : {
            past: [...history.past, draft.timeline],
            future: history.future.slice(0, -1),
          }
    )
    apply(previous)
    setSelected("")
  }

  function add(asset: Asset, track: Track) {
    const last = draft.timeline.audio.at(-1)
    const start =
      track === "audio"
        ? Math.max(position, last ? last.start + length(last) : 0)
        : 0
    if (track === "audio" && total && start >= total) {
      setError("音频轨道已到视频末尾，请先缩短已有音频或延长视频。")
      return
    }
    const item = newClip(asset, start)
    if (track === "audio" && total) item.out = Math.min(item.out, total - start)
    change({ ...draft.timeline, [track]: [...draft.timeline[track], item] })
    setSelected(item.id)
    setPosition(track === "audio" ? start : total)
  }

  async function removeAsset(asset: Asset) {
    const usesAsset = (timeline: Timeline) =>
      [...timeline.video, ...timeline.audio].some(clip => clip.assetId === asset.id)
    if (usesAsset(draft.timeline)) {
      throw new Error("请先从视频和音频轨道删除使用该素材的片段")
    }
    if (!window.confirm(`将「${asset.name}」移出当前项目的素材库？`)) return
    await save(draft)
    await api(`${root}/assets/${asset.id}`, { method: "DELETE" })
    setHistory(previous => ({
      past: previous.past.filter(timeline => !usesAsset(timeline)),
      future: previous.future.filter(timeline => !usesAsset(timeline)),
    }))
    refresh()
  }

  function requestProxy(asset: Asset) {
    if (
      requested.current.has(asset.id) ||
      tasks.some((task) => task.assetId === asset.id && task.kind === "preview")
    )
      return
    requested.current.add(asset.id)
    void api<Task>(`${root}/assets/${asset.id}/preview`, { method: "POST" })
      .then(refresh)
      .catch((cause: Error) => {
        requested.current.delete(asset.id)
        setError(cause.message)
      })
  }

  async function retry(task: Task) {
    try {
      await api(`${root}/tasks/${task.id}/retry`, { method: "POST" })
      refresh()
    } catch (cause) {
      setError((cause as Error).message)
    }
  }

  function showPublish(task: Task) {
    setPublish(task)
    setMode("interval")
    setPublished("")
    setError("")
    dialog.current?.showModal()
  }

  async function render(toLibrary: boolean) {
    setBusy(true)
    setError("")
    try {
      const stored = await save(draft)
      const task = await api<Task>(`${root}/export`, {
        method: "POST",
        body: JSON.stringify({ revision: stored.revision }),
      })
      if (toLibrary) showPublish(task)
      refresh()
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setBusy(false)
    }
  }

  async function publishVideo(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!publishStatus) return
    const form = new FormData(event.currentTarget)
    setBusy(true)
    setError("")
    try {
      const video = await api<Video>(
        `${root}/tasks/${publishStatus.id}/publish`,
        {
          method: "POST",
          body: JSON.stringify({
            title: form.get("title"),
            description: form.get("description"),
            frameMode: mode,
            frameIntervalSeconds: Number(form.get("seconds") ?? 60),
          }),
        }
      )
      dialog.current?.close()
      setPublished(video.title)
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <div className="edit-header">
        <Link to="/admin/projects" className="back-link">
          <ArrowLeft size={16} />
          剪辑项目
        </Link>
        <input
          className="edit-title"
          aria-label="项目名称"
          maxLength={200}
          value={draft.name}
          onChange={(event) => setDraft({ ...draft, name: event.target.value })}
        />
        <span role="status" className="edit-save-status">
          {saveError || (dirty ? "正在保存…" : "已自动保存")}
        </span>
        {saveError && (
          <button
            className="secondary-action"
            onClick={() => void save(draft).catch(() => {})}
          >
            重试保存
          </button>
        )}
        <button
          className="secondary-action"
          disabled={busy || !total || !draft.name.trim()}
          onClick={() => void render(false)}
        >
          <Download size={16} />
          导出 MP4
        </button>
        <button
          className="primary-action"
          disabled={busy || !total || !draft.name.trim()}
          onClick={() => void render(true)}
        >
          <Save size={16} />
          保存到视频库
        </button>
      </div>
      {error && !publish && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      {published && (
        <p role="status" className="edit-notice">
          「{published}」已提交入库，正在生成封面和截图。
          <Link to="/admin/videos">查看视频管理</Link>
        </p>
      )}
      {exports.length > 0 && (
        <div className="edit-export-list">
          {exports.map((task) => (
            <div key={task.id} className="edit-export-row">
              <span>
                {task === current ? "当前版本" : `版本 ${task.revision}`} ·{" "}
                {taskLabel(task)}
              </span>
              {task.status === "processing" && (
                <progress
                  value={task.percent}
                  max={100}
                  aria-label="导出进度"
                />
              )}
              {task.status === "failed" && (
                <button
                  className="secondary-action"
                  onClick={() => void retry(task)}
                >
                  重试导出
                </button>
              )}
              {task.status === "ready" && (
                <>
                  <a
                    className="secondary-action"
                    href={apiURL(`${root}/tasks/${task.id}/download`)}
                    download
                  >
                    下载 MP4
                  </a>
                  <button
                    className="secondary-action"
                    onClick={() => showPublish(task)}
                  >
                    保存到视频库
                  </button>
                </>
              )}
            </div>
          ))}
        </div>
      )}
      <div className="edit-workspace">
        <EditorAssets
          onRemove={removeAsset}
          projectId={draft.id}
          assets={assets}
          tasks={tasks}
          onRefresh={refresh}
          onAdd={add}
          onRetry={retry}
        />
        <EditorPreview
          projectId={draft.id}
          assets={assets}
          tasks={tasks}
          tracks={resolved}
          position={position}
          total={total}
          playing={playing}
          onPosition={setPosition}
          onPlaying={setPlaying}
          onProxy={requestProxy}
        />
      </div>
      <EditorTimeline
        projectId={draft.id}
        timeline={draft.timeline}
        assets={assets}
        tasks={tasks}
        position={position}
        onSeek={seek}
        selected={selected}
        onSelect={setSelected}
        onChange={change}
        undo={() => restore(true)}
        redo={() => restore(false)}
        canUndo={!!history.past.length}
        canRedo={!!history.future.length}
      />
      <dialog
        ref={dialog}
        className="admin-dialog"
        aria-label="保存到视频库"
        onClose={() => setPublish(undefined)}
      >
        {publishStatus && (
          <form
            className="stacked-form"
            onSubmit={(event) => void publishVideo(event)}
          >
            <h2>保存到视频库</h2>
            <p>
              版本 {publishStatus.revision} · {taskLabel(publishStatus)}
            </p>
            <label>
              标题
              <input
                name="title"
                required
                maxLength={200}
                defaultValue={draft.name}
              />
            </label>
            <label>
              简介
              <textarea name="description" maxLength={4000} rows={3} />
            </label>
            <label>
              截图模式
              <select
                value={mode}
                onChange={(event) => setMode(event.target.value)}
              >
                <option value="interval">固定间隔</option>
                <option value="keyframes">智能截图</option>
              </select>
            </label>
            {mode === "interval" && (
              <label>
                截图间隔（秒）
                <input
                  type="number"
                  name="seconds"
                  min={1}
                  max={2147483647}
                  defaultValue={60}
                  required
                />
              </label>
            )}
            {error && (
              <p role="alert" className="form-error">
                {error}
              </p>
            )}
            <div className="dialog-actions">
              <button
                type="button"
                className="secondary-action"
                onClick={() => dialog.current?.close()}
              >
                关闭
              </button>
              {publishStatus.status === "failed" && (
                <button
                  type="button"
                  className="secondary-action"
                  onClick={() => void retry(publishStatus)}
                >
                  重试导出
                </button>
              )}
              <button
                className="primary-action"
                disabled={busy || publishStatus.status !== "ready"}
              >
                确认入库
              </button>
            </div>
          </form>
        )}
      </dialog>
    </>
  )
}
