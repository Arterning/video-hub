import { useEffect, useRef, useState } from "react"
import { Film, FolderOpen, Music2, Plus, RotateCcw, Upload, X } from "lucide-react"
import { api } from "@/lib/api"
import { clock, fileURL, projectAPI, taskLabel } from "@/lib/editor"
import type { Asset, Task } from "@/lib/editor"
import { mediaURL, timestamp, uploadMedia } from "@/lib/videos"
import type { VideoPage } from "@/lib/videos"

type Props = {
  projectId: string
  assets: Asset[]
  tasks: Task[]
  onRefresh: () => void
  onAdd: (asset: Asset, track: "video" | "audio") => void
  onRetry: (task: Task) => void
  onRemove: (asset: Asset) => Promise<void>
}

export function EditorAssets({
  projectId,
  assets,
  tasks,
  onRefresh,
  onAdd,
  onRetry,
  onRemove,
}: Props) {
  const picker = useRef<HTMLDialogElement>(null)
  const [page, setPage] = useState(1)
  const [search, setSearch] = useState("")
  const [videos, setVideos] = useState<VideoPage>()
  const [busy, setBusy] = useState("")
  const [error, setError] = useState("")
  const [open, setOpen] = useState(false)
  const root = `${projectAPI}/${projectId}`

  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    const params = new URLSearchParams({ q: search, page: String(page) })
    void api<VideoPage>(`/api/videos?${params}`, { signal: controller.signal })
      .then(setVideos)
      .catch((cause: Error) => {
        if (!controller.signal.aborted) setError(cause.message)
      })
    return () => controller.abort()
  }, [open, search, page])

  async function upload(files: File[]) {
    setError("")
    try {
      for (const file of files) {
        setBusy(file.name)
        const form = new FormData()
        form.append("file", file)
        await uploadMedia<Asset>(`${root}/assets`, form, (percent) =>
          setBusy(`${file.name} · ${percent}%`)
        )
        onRefresh()
      }
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setBusy("")
    }
  }

  async function importVideo(id: string) {
    setError("")
    setBusy("正在导入…")
    try {
      await api<Asset>(`${root}/library`, {
        method: "POST",
        body: JSON.stringify({ videoId: id }),
      })
      onRefresh()
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setBusy("")
    }
  }

  async function remove(asset: Asset) {
    setError("")
    setBusy("正在移出素材…")
    try {
      await onRemove(asset)
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      setBusy("")
    }
  }

  return (
    <aside className="edit-assets">
      <h2>素材库</h2>
      <div className="edit-asset-actions">
        <label className="secondary-action">
          <Upload size={15} />
          上传素材
          <input
            className="sr-only"
            type="file"
            multiple
            disabled={!!busy}
            accept="video/*,audio/*,.mkv,.avi,.mov,.flv,.wmv,.ts"
            onChange={(event) => {
              const files = Array.from(event.target.files ?? [])
              event.target.value = ""
              void upload(files)
            }}
          />
        </label>
        <button
          className="secondary-action"
          disabled={!!busy}
          onClick={() => {
            setOpen(true)
            picker.current?.showModal()
          }}
        >
          <FolderOpen size={15} />
          从视频库添加
        </button>
      </div>
      {busy && (
        <p className="page-subtitle" role="status">
          {busy}
        </p>
      )}
      {error && !open && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      <ul className="edit-asset-list">
        {assets.map((asset) => {
          const preparation = tasks.find(
            (task) => task.assetId === asset.id && task.kind === "prepare"
          )
          const proxy = tasks.find(
            (task) => task.assetId === asset.id && task.kind === "preview"
          )
          const issue = [preparation, proxy].find(
            (task) => task && task.status !== "ready"
          )
          return (
            <li key={asset.id}>
              <div className="edit-asset-name">
                {asset.width && preparation?.status === "ready" ? (
                  <img src={fileURL(projectId, asset, "cover")} alt="" />
                ) : asset.width ? (
                  <Film size={20} />
                ) : (
                  <Music2 size={20} />
                )}
                <div>
                  <strong>{asset.name}</strong>
                  <small>{clock(asset.duration)}</small>
                </div>
                <button
                  type="button"
                  className="secondary-action"
                  disabled={!!busy}
                  aria-label={`移出素材库：${asset.name}`}
                  title="移出素材库"
                  onClick={() => void remove(asset)}
                >
                  <X size={15} />
                </button>
              </div>
              <div className="edit-asset-actions">
                {!!asset.width && (
                  <button
                    className="secondary-action"
                    disabled={!!busy}
                    onClick={() => onAdd(asset, "video")}
                  >
                    <Plus size={14} />
                    视频
                  </button>
                )}
                {asset.hasAudio && (
                  <button
                    className="secondary-action"
                    disabled={!!busy}
                    onClick={() => onAdd(asset, "audio")}
                  >
                    <Plus size={14} />
                    音频
                  </button>
                )}
              </div>
              {issue && (
                <div className="edit-task-status">
                  {issue.kind === "preview" ? "预览副本" : "素材准备"} ·{" "}
                  {taskLabel(issue)}
                  {issue.status === "failed" && (
                    <button onClick={() => onRetry(issue)}>
                      <RotateCcw size={14} />
                      重试
                    </button>
                  )}
                </div>
              )}
            </li>
          )
        })}
      </ul>
      <dialog
        className="admin-dialog"
        ref={picker}
        aria-label="从视频库添加"
        onClose={() => setOpen(false)}
      >
        <div className="stacked-form">
          <h2>从视频库添加</h2>
          <input
            type="search"
            aria-label="搜索素材"
            placeholder="搜索视频"
            value={search}
            onChange={(event) => {
              setPage(1)
              setSearch(event.target.value)
            }}
          />
          {error && (
            <p className="form-error" role="alert">
              {error}
            </p>
          )}
          {videos?.items.length === 0 && <p>没有找到视频</p>}
          <ul className="edit-asset-list">
            {videos?.items.map((video) => {
              const added = assets.some((asset) => asset.videoId === video.id)
              return (
                <li key={video.id} className="edit-picker-row">
                  <img src={mediaURL(video.id, "cover")} alt="" />
                  <div>
                    <strong>{video.title}</strong>
                    <small>{timestamp(video.duration)}</small>
                  </div>
                  <button
                    className="secondary-action"
                    disabled={added || !!busy}
                    onClick={() => void importVideo(video.id)}
                  >
                    {added ? "已添加" : "添加"}
                  </button>
                </li>
              )
            })}
          </ul>
          {videos && videos.pages > 1 && (
            <nav className="pagination">
              <button
                disabled={videos.page <= 1}
                onClick={() => setPage(videos.page - 1)}
              >
                上一页
              </button>
              <span>
                {videos.page} / {videos.pages}
              </span>
              <button
                disabled={videos.page >= videos.pages}
                onClick={() => setPage(videos.page + 1)}
              >
                下一页
              </button>
            </nav>
          )}
          <button
            className="primary-action"
            onClick={() => picker.current?.close()}
          >
            完成
          </button>
        </div>
      </dialog>
    </aside>
  )
}
