import { useEffect, useRef, useState } from "react"
import { Link, useParams } from "react-router"
import { ArrowLeft, Expand, Play, X } from "lucide-react"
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
  const [preview, setPreview] = useState<number | null>(null)
  const [visibleFrames, setVisibleFrames] = useState(framePageSize)
  const frameInterval = video?.frameIntervalSeconds || defaultFrameIntervalSeconds

  useEffect(() => {
    const controller = new AbortController()
    void api<Video>(`/api/videos/${encodeURIComponent(id)}`, { signal: controller.signal })
      .then(setVideo)
      .catch((cause: Error) => { if (!controller.signal.aborted) setError(cause.message) })
    return () => controller.abort()
  }, [id])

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
              <div className="section-heading"><h2>视频截图</h2><span>每 {frameInterval} 秒 · {video.frameCount} 张</span></div>
              <ul className="frame-grid">
                {Array.from({ length: Math.min(visibleFrames, video.frameCount) }, (_, index) => {
                  const second = index * frameInterval
                  return (
                    <li className="frame-card" key={second}>
                      <button type="button" className="frame-image" aria-label={`放大 ${timestamp(second)} 的截图`}
                        onClick={() => { setPreview(second); dialog.current?.showModal() }}>
                        <img src={mediaURL(id, `frames/${second}`)} alt="" loading="lazy" decoding="async" />
                        <span><Expand size={15} /></span>
                      </button>
                      <div className="frame-actions">
                        <time>{timestamp(second)}</time>
                        <button type="button" onClick={() => playFrom(second)} aria-label={`从 ${timestamp(second)} 开始播放`}><Play size={15} />播放</button>
                      </div>
                    </li>
                  )
                })}
              </ul>
              {visibleFrames < video.frameCount && <button className="secondary-action more-frames"
                onClick={() => setVisibleFrames((count) => count + framePageSize)}>查看更多截图</button>}
            </section>
            <dialog ref={dialog} className="frame-dialog" aria-label="截图预览">
              {preview !== null && (
                <>
                  <div className="dialog-toolbar">
                    <strong>{timestamp(preview)}</strong>
                    <button className="secondary-action" onClick={() => playFrom(preview)}><Play size={15} />从这里播放</button>
                    <button className="secondary-action" aria-label="关闭截图" onClick={() => dialog.current?.close()}><X size={18} /></button>
                  </div>
                  <img src={mediaURL(id, `frames/${preview}`)} alt={`视频在 ${timestamp(preview)} 的截图`} />
                </>
              )}
            </dialog>
          </>
        )}
    </main>
  )
}
