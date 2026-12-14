import { useEffect, useRef, useState } from "react"
import type { KeyboardEvent } from "react"
import { Link, useParams } from "react-router"
import { ArrowLeft, ChevronLeft, ChevronRight, Expand, Play, X } from "lucide-react"
import { api } from "@/lib/api"
import { defaultFrameIntervalSeconds, mediaURL, timestamp } from "@/lib/videos"
import type { Video } from "@/lib/videos"

const framePageSize = 48

export function VideoPage() {
  const { id = "" } = useParams()
  return <VideoDetails key={id} id={id} />
}

function VideoDetails({ id }: { id: string }) {
  const player = useRef<HTMLVideoElement>(null)
  const dialog = useRef<HTMLDialogElement>(null)
  const [video, setVideo] = useState<Video>()
  const [error, setError] = useState("")
  const [playbackError, setPlaybackError] = useState(false)
  const [previewIndex, setPreviewIndex] = useState<number | null>(null)
  const [keyframeTimes, setKeyframeTimes] = useState<number[]>()
  const [keyframeError, setKeyframeError] = useState("")
  const [visibleFrames, setVisibleFrames] = useState(framePageSize)
  const keyframeMode = video?.frameMode === "keyframes"
  const frameInterval = video?.frameIntervalSeconds || defaultFrameIntervalSeconds
  const frameCount = keyframeMode ? keyframeTimes?.length ?? 0 : video?.frameCount ?? 0
  const hasPreview = previewIndex !== null
  const preview = hasPreview ? frameAt(previewIndex) : null

  useEffect(() => {
    const controller = new AbortController()
    const path = `/api/videos/${encodeURIComponent(id)}`
    const options = { signal: controller.signal }
    void api<Video>(path, options)
      .then((detail) => {
        if (controller.signal.aborted) return
        setVideo(detail)
        if (detail.frameMode === "keyframes") {
          void api<number[]>(`${path}/keyframes`, options)
            .then((times) => { if (!controller.signal.aborted) setKeyframeTimes(times) })
            .catch((cause: Error) => { if (!controller.signal.aborted) setKeyframeError(cause.message) })
        }
      })
      .catch((cause: Error) => { if (!controller.signal.aborted) setError(cause.message) })
    return () => controller.abort()
  }, [id])

  useEffect(() => {
    if (hasPreview && dialog.current && !dialog.current.open) dialog.current.showModal()
  }, [hasPreview])

  function frameAt(index: number) {
    const second = keyframeTimes?.[index] ?? index * frameInterval
    const asset = keyframeMode ? `keyframes/${index}` : `frames/${second}`
    return { second, asset, label: timestamp(second, keyframeMode) }
  }

  function movePreview(offset: number) {
    setPreviewIndex((index) => index === null ? null : Math.max(0, Math.min(index + offset, frameCount - 1)))
  }

  function handlePreviewKey(event: KeyboardEvent<HTMLDialogElement>) {
    if (event.altKey || event.ctrlKey || event.metaKey || frameCount < 2) return
    switch (event.key) {
      case "ArrowLeft":
      case "ArrowUp":
        event.preventDefault()
        movePreview(-1)
        break
      case "ArrowRight":
      case "ArrowDown":
        event.preventDefault()
        movePreview(1)
        break
    }
  }

  function playFrom(second: number) {
    const element = player.current
    if (!element) return
    dialog.current?.close()
    element.currentTime = second
    element.scrollIntoView({ block: "center", behavior: "smooth" })
    element.focus({ preventScroll: true })
    void element.play().catch(() => {})
  }

  return (
    <main className="page-shell watch-page">
      <Link to="/" className="back-link"><ArrowLeft size={16} />全部视频</Link>
      {error ? <p className="form-error" role="alert">{error}</p>
        : !video ? <p role="status">正在读取视频…</p> : (
          <>
            <h1 className="page-title">{video.title}</h1>
            <p className="page-subtitle">{timestamp(video.duration)} · {new Date(video.createdAt).toLocaleDateString("zh-CN")}</p>
            <video ref={player} className="player" src={mediaURL(id, "playback")} poster={mediaURL(id, "cover")}
              preload="metadata" controls playsInline tabIndex={0}
              onError={() => setPlaybackError(true)} onLoadedMetadata={() => setPlaybackError(false)} />
            {playbackError && <p className="form-error" role="alert">视频加载失败或格式不受当前浏览器支持。仍可查看下方截图。</p>}
            {video.description && <p className="video-description">{video.description}</p>}
            <section className="frames-section">
              <div className="section-heading"><h2>视频截图</h2>
                <span>{keyframeMode ? "智能截图" : `每 ${frameInterval} 秒`} · {video.frameCount} 张</span>
              </div>
              {keyframeError ? <p className="form-error" role="alert">{keyframeError}</p>
                : keyframeMode && !keyframeTimes && <p role="status">正在读取截图时间点…</p>}
              <ul className="frame-grid">
                {Array.from({ length: Math.min(visibleFrames, frameCount) }, (_, index) => {
                  const { second, asset, label } = frameAt(index)
                  return (
                    <li className="frame-card" key={asset}>
                      <button type="button" className="frame-image" aria-label={`放大 ${label} 的截图`}
                        onClick={() => setPreviewIndex(index)}>
                        <img src={mediaURL(id, asset)} alt="" loading="lazy" decoding="async" />
                        <span><Expand size={15} /></span>
                      </button>
                      <div className="frame-actions">
                        <time>{label}</time>
                        <button type="button" onClick={() => playFrom(second)} aria-label={`从 ${label} 开始播放`}><Play size={15} />播放</button>
                      </div>
                    </li>
                  )
                })}
              </ul>
              {visibleFrames < frameCount && <button className="secondary-action more-frames"
                onClick={() => setVisibleFrames((count) => count + framePageSize)}>查看更多截图</button>}
            </section>
            <dialog ref={dialog} className="frame-dialog" aria-label="截图预览"
              onKeyDown={handlePreviewKey} onClose={() => setPreviewIndex(null)}>
              {preview && previewIndex !== null && (
                <>
                  <div className="dialog-toolbar">
                    <div className="frame-preview-caption" role="status">
                      <strong>{preview.label}</strong>
                      <span>{previewIndex + 1} / {frameCount}</span>
                    </div>
                    <button className="secondary-action" onClick={() => playFrom(preview.second)}><Play size={15} />从这里播放</button>
                    <button className="secondary-action" aria-label="关闭截图" onClick={() => dialog.current?.close()}><X size={18} /></button>
                  </div>
                  <img src={mediaURL(id, preview.asset)} alt={`视频在 ${preview.label} 的截图`} />
                  {frameCount > 1 && (
                    <div className="frame-preview-navigation" role="group" aria-label="切换截图">
                      <button type="button" className="secondary-action" aria-disabled={previewIndex === 0}
                        onClick={() => movePreview(-1)}><ChevronLeft size={16} />上一张</button>
                      <button type="button" className="secondary-action" aria-disabled={previewIndex === frameCount - 1}
                        onClick={() => movePreview(1)}>下一张<ChevronRight size={16} /></button>
                    </div>
                  )}
                </>
              )}
            </dialog>
          </>
        )}
    </main>
  )
}
