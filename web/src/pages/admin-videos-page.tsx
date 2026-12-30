import { useEffect, useRef, useState } from "react"
import type { FormEvent } from "react"
import { Link, useNavigate } from "react-router"
import { Scissors } from "lucide-react"
import { createProject } from "@/lib/editor"
import { ArrowLeft, ArrowUpRight, Film, Pencil, Plus, RotateCcw, Trash2, Upload } from "lucide-react"
import { api } from "@/lib/api"
import { defaultFrameIntervalSeconds, mediaURL, statusLabel, uploadVideo, videoURL } from "@/lib/videos"
import type { Video, VideoPage } from "@/lib/videos"

function Status({ video }: { video: Video }) {
  return <span className={`video-status status-${video.status}`}>{statusLabel[video.status]}</span>
}

const stageLabels = {
  probe: "正在读取视频信息",
  remux: "正在准备播放文件",
  transcode: "正在转码",
  cover: "正在生成封面",
  frames: "正在生成截图",
  keyframes: "正在提取关键帧",
}

function ProcessingStatus({ progress }: { progress: Video["progress"] }) {
  const label = progress ? stageLabels[progress.stage] : "正在处理视频"
  const determinate = progress && progress.total > 0
  const detail = determinate
    ? progress.stage === "frames" ? ` · ${progress.completed} / ${progress.total} 张` : ` · ${progress.completed}%`
    : progress?.stage === "keyframes" && progress.completed > 0 ? ` · 已提取 ${progress.completed} 张` : ""

  return (
    <div className="upload-progress" role="status">
      <span>{label}{detail}</span>
      <progress max={determinate ? progress.total : undefined}
        value={determinate ? progress.completed : undefined} aria-label={label} />
    </div>
  )
}

export function UploadPage() {
  const [frameMode, setFrameMode] = useState<Video["frameMode"]>("interval")
  const [video, setVideo] = useState<Video>()
  const [progress, setProgress] = useState<number>()
  const [error, setError] = useState("")
  const [retrying, setRetrying] = useState(false)
  const videoID = video?.id
  const pending = video?.status === "queued" || video?.status === "processing"

  useEffect(() => {
    if (!videoID || !pending) return
    const controller = new AbortController()
    let timer: number
    async function poll() {
      try {
        const current = await api<Video>(`/api/admin/videos/${videoID}`, { signal: controller.signal })
        if (controller.signal.aborted) return
        setVideo(current)
        setError("")
        if (current.status === "queued" || current.status === "processing") timer = window.setTimeout(poll, 1500)
      } catch (cause) {
        if (!controller.signal.aborted) {
          setError((cause as Error).message)
          timer = window.setTimeout(poll, 4000)
        }
      }
    }
    void poll()
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [videoID, pending])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError("")
    setVideo(undefined)
    setProgress(0)
    const form = event.currentTarget
    const fields = new FormData(form)
    if (frameMode === "interval") {
      fields.set("frameIntervalSeconds", String(Number(fields.get("frameIntervalSeconds"))))
    }
    const file = fields.get("file")
    try {
      if (file instanceof File && file.size > 4 * 1024 ** 3) throw new Error("视频不能超过 4 GiB")
      setVideo(await uploadVideo(fields, setProgress))
      form.reset()
      setFrameMode("interval")
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setProgress(undefined)
    }
  }

  async function retry(current: Video) {
    setError("")
    setRetrying(true)
    try {
      await api<void>(`/api/admin/videos/${current.id}/retry`, { method: "POST" })
      setVideo({ ...current, status: "queued" })
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setRetrying(false)
    }
  }

  return (
    <main className="page-shell narrow-page">
      <Link to="/admin/videos" className="back-link"><ArrowLeft size={16} />视频管理</Link>
      <h1 className="page-title">上传视频</h1>
      <form className="panel stacked-form" onSubmit={(event) => void submit(event)}>
        <label>视频文件 <input className="file-input" name="file" type="file" accept="video/*,.mkv,.avi,.mov,.flv,.wmv,.ts" required /></label>
        <label>标题 <input name="title" maxLength={200} placeholder="留空时使用文件名" /></label>
        <label>简介 <textarea name="description" maxLength={4000} rows={4} /></label>
        <label>截图模式
          <select name="frameMode" value={frameMode} onChange={(event) => setFrameMode(event.target.value as Video["frameMode"])}>
            <option value="interval">固定间隔</option>
            <option value="keyframes">智能截图</option>
          </select>
        </label>
        <div hidden={frameMode !== "interval"}>
          <label>截图间隔（秒）
            <input name="frameIntervalSeconds" type="number" inputMode="numeric" step={1} min={1} max={2147483647}
              defaultValue={defaultFrameIntervalSeconds} disabled={frameMode !== "interval"} required />
          </label>
        </div>
        {frameMode === "keyframes" && <p className="page-subtitle">按原视频的编码关键帧截图，张数取决于视频的编码设置。</p>}
        <div>
          <label className="transcode-option">
            <input name="transcode" type="checkbox" value="true" aria-describedby="transcode-hint" />
            转码为 H.264 MP4
          </label>
          <p id="transcode-hint" className="page-subtitle">默认直接播放原文件。需要兼容更多浏览器时可以勾选，处理时间会更长。</p>
        </div>
        {progress !== undefined && (
          <div role="status" className="upload-progress">
            <span>{progress < 100 ? `正在上传 ${progress}%` : "服务器正在保存文件…"}</span>
            <progress max={100} value={progress} aria-label="上传进度" />
          </div>
        )}
        {error && <p className="form-error" role="alert">{error}</p>}
        <button className="primary-action" disabled={progress !== undefined || pending}><Upload size={16} />上传视频</button>
      </form>
      {video && (
        <section className="panel upload-result" aria-label="处理状态">
          <div className="section-heading"><h2>{video.title}</h2><Status video={video} /></div>
          {video.status === "queued" && <p role="status">视频正在队列中等待处理。</p>}
          {video.status === "processing" && <ProcessingStatus progress={video.progress} />}
          {pending && <p className="page-subtitle">关闭此页面后，服务器会继续处理。可在视频管理中查看进度。</p>}
          {video.status === "failed" && (
            <>
              <p className="form-error" role="alert">{video.processError ?? "视频处理失败"}</p>
              <button className="secondary-action" disabled={retrying} onClick={() => void retry(video)}><RotateCcw size={16} />重试处理</button>
            </>
          )}
          {video.status === "ready" && <Link className="primary-action" to={videoURL(video.id)} target="_blank" rel="noopener">
            在新标签页打开<ArrowUpRight size={16} />
          </Link>}
        </section>
      )}
    </main>
  )
}

export function AdminVideosPage() {
  const navigate = useNavigate()
  const [references, setReferences] = useState<string[]>([])
  const [result, setResult] = useState<VideoPage>()
  const [page, setPage] = useState(1)
  const [version, setVersion] = useState(0)
  const [loadError, setLoadError] = useState("")
  const [actionError, setActionError] = useState("")
  const [busy, setBusy] = useState("")
  const [selected, setSelected] = useState<{ video: Video; action: "edit" | "delete" }>()
  const dialog = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    const controller = new AbortController()
    let timer: number
    async function load() {
      try {
        const data = await api<VideoPage>(`/api/admin/videos?page=${page}`, { signal: controller.signal })
        if (controller.signal.aborted) return
        setResult(data)
        setLoadError("")
      } catch (cause) {
        if (!controller.signal.aborted) setLoadError((cause as Error).message)
      }
      if (!controller.signal.aborted) timer = window.setTimeout(load, 3000)
    }
    void load()
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [page, version])

  function open(video: Video, action: "edit" | "delete") {
    setActionError("")
    setReferences([])
    if (action === "delete") {
      setBusy(video.id)
      void api<string[]>(`/api/admin/videos/${video.id}/projects`)
        .then(setReferences)
        .catch((cause: Error) => setActionError(cause.message))
        .finally(() => setBusy(""))
    }
    setSelected({ video, action })
    dialog.current?.showModal()
  }

  async function editVideo(video: Video) {
    setBusy(video.id)
    setActionError("")
    try {
      const project = await createProject(video.id)
      void navigate(`/admin/projects/${project.id}`)
    } catch (cause) {
      setActionError((cause as Error).message)
      setBusy("")
    }
  }

  async function mutate(video: Video, method: "PATCH" | "DELETE" | "POST", body?: string) {
    setBusy(video.id)
    setActionError("")
    try {
      const suffix = method === "POST" ? "/retry" : ""
      await api(`/api/admin/videos/${video.id}${suffix}`, { method, body })
      dialog.current?.close()
      setVersion((current) => current + 1)
    } catch (cause) {
      setActionError((cause as Error).message)
    } finally {
      setBusy("")
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!selected) return
    const fields = new FormData(event.currentTarget)
    if (selected.action === "delete") {
      void mutate(selected.video, "DELETE")
    } else {
      void mutate(selected.video, "PATCH", JSON.stringify({ title: fields.get("title"), description: fields.get("description") }))
    }
  }

  return (
    <main className="page-shell">
      <div className="collection-header">
        <div><h1 className="page-title">视频管理</h1>{result && <p className="page-subtitle">{result.total} 个视频</p>}</div>
        <Link className="primary-action" to="/admin/upload"><Plus size={17} />上传视频</Link>
      </div>
      {loadError && <p className="form-error" role="alert">{loadError}</p>}
      {actionError && !selected && <p className="form-error" role="alert">{actionError}</p>}
      {!result && !loadError && <p role="status">正在加载视频…</p>}
      {result?.items.length === 0 && <div className="empty-state"><Film size={26} /><h2>还没有上传视频</h2></div>}
      {!!result?.items.length && (
        <ul className="admin-list">
          {result.items.map((video) => (
            <li key={video.id} className="admin-row">
              {video.status === "ready" ? <img src={mediaURL(video.id, "cover")} alt="" loading="lazy" />
                : <div className="admin-placeholder"><Film size={20} /></div>}
              <div className="admin-row-title">
                {video.status === "ready" ? <Link to={videoURL(video.id)} target="_blank" rel="noopener">{video.title}<ArrowUpRight size={14} /></Link>
                  : <strong>{video.title}</strong>}
                <small>{video.originalName}</small>
                {video.status === "processing" && <ProcessingStatus progress={video.progress} />}
              </div>
              <Status video={video} />
              <div className="admin-row-actions">
                {video.status === "ready" && <button className="secondary-action" disabled={!!busy}
                  onClick={() => void editVideo(video)}><Scissors size={15} />剪辑</button>}
                {video.status === "failed" && <button className="secondary-action" disabled={!!busy} onClick={() => void mutate(video, "POST")}><RotateCcw size={15} />重试</button>}
                <button className="secondary-action" disabled={!!busy} onClick={() => open(video, "edit")}><Pencil size={15} />编辑</button>
                <button className="secondary-action danger-text" disabled={!!busy} onClick={() => open(video, "delete")}><Trash2 size={15} />删除</button>
              </div>
            </li>
          ))}
        </ul>
      )}
      {result && result.pages > 1 && <nav className="pagination" aria-label="管理列表分页">
        {result.page > 1 && <button className="secondary-action" onClick={() => setPage(result.page - 1)}>上一页</button>}
        <span>第 {result.page} / {result.pages} 页</span>
        {result.page < result.pages && <button className="secondary-action" onClick={() => setPage(result.page + 1)}>下一页</button>}
      </nav>}
      <dialog className="admin-dialog" ref={dialog} aria-label={selected?.action === "delete" ? "确认删除" : "编辑视频"}
        onClose={() => { setSelected(undefined); setActionError("") }}
        onCancel={(event) => { if (busy) event.preventDefault() }}>
        {selected && (
          <form className="stacked-form" onSubmit={submit}>
            <h2>{selected.action === "delete" ? "删除视频？" : "编辑视频"}</h2>
            {selected.action === "delete" ? (
              <p>「{selected.video.title}」将从视频库下架。
                {references.length > 0 && <>以下剪辑项目仍会保留原文件供编辑和导出。{references.join("、")}</>}
              </p>
            ) : (
              <>
                <label>标题 <input name="title" defaultValue={selected.video.title} maxLength={200} required /></label>
                <label>简介 <textarea name="description" defaultValue={selected.video.description} maxLength={4000} rows={4} /></label>
              </>
            )}
            {actionError && <p className="form-error" role="alert">{actionError}</p>}
            <div className="dialog-actions">
              <button type="button" className="secondary-action" disabled={!!busy} onClick={() => dialog.current?.close()}>取消</button>
              <button className={selected.action === "delete" ? "danger-action" : "primary-action"} disabled={!!busy || (selected.action === "delete" && !!actionError)}>
                {selected.action === "delete" ? "确认删除" : "保存"}
              </button>
            </div>
          </form>
        )}
      </dialog>
    </main>
  )
}
