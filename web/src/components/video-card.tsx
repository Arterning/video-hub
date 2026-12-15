import { useEffect, useRef, useState } from "react"
import type { Dispatch, PointerEvent, SetStateAction } from "react"
import { ArrowUpRight, Pause, Play } from "lucide-react"
import { Link } from "react-router"
import { mediaURL, timestamp, videoURL } from "@/lib/videos"
import type { Video } from "@/lib/videos"

const previewDelay = 300

type VideoCardProps = {
  video: Video
  active: boolean
  setActivePreview: Dispatch<SetStateAction<string | null>>
}

export function VideoCard({ video, active, setActivePreview }: VideoCardProps) {
  const player = useRef<HTMLVideoElement>(null)
  const hoverTimer = useRef<number>(undefined)
  const [position, setPosition] = useState(0)
  const [duration, setDuration] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [showVideo, setShowVideo] = useState(false)
  const [previewError, setPreviewError] = useState(false)
  const playbackURL = mediaURL(video.id, "playback")

  useEffect(() => () => window.clearTimeout(hoverTimer.current), [])

  useEffect(() => {
    const element = player.current
    if (!active || !element) return
    element.src = playbackURL
    void element.play().catch(() => {})
    return () => {
      element.pause()
      element.removeAttribute("src")
      element.load()
    }
  }, [active, playbackURL])

  function activatePreview() {
    window.clearTimeout(hoverTimer.current)
    setPosition(0)
    setDuration(0)
    setPlaying(false)
    setShowVideo(false)
    setPreviewError(false)
    setActivePreview(video.id)
  }

  function stopPreview() {
    window.clearTimeout(hoverTimer.current)
    setActivePreview((current) => current === video.id ? null : current)
  }

  function schedulePreview(event: PointerEvent<HTMLLIElement>) {
    if (active || event.pointerType !== "mouse" || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return
    hoverTimer.current = window.setTimeout(activatePreview, previewDelay)
  }

  function togglePlayback() {
    if (!active) {
      activatePreview()
      return
    }
    const element = player.current
    if (!element) return
    if (previewError) {
      setPreviewError(false)
      element.load()
    }
    if (element.paused) void element.play().catch(() => {})
    else element.pause()
  }

  function seek(seconds: number) {
    const element = player.current
    if (!element || !duration) return
    element.currentTime = seconds
    setPosition(seconds)
  }

  return (
    <li className="video-card" onPointerEnter={schedulePreview}
      onPointerLeave={(event) => { if (event.pointerType === "mouse") stopPreview() }}>
      <div className="video-card-image">
        <img src={mediaURL(video.id, "cover")} alt="" loading="lazy" decoding="async" />
        {active && (
          <video ref={player} className={showVideo && !previewError ? "card-preview-video is-visible" : "card-preview-video"}
            muted playsInline preload="metadata" aria-hidden="true"
            onLoadedData={() => setShowVideo(true)}
            onDurationChange={({ currentTarget }) => setDuration(Number.isFinite(currentTarget.duration) ? currentTarget.duration : 0)}
            onTimeUpdate={({ currentTarget }) => setPosition(currentTarget.currentTime)}
            onPlay={() => setPlaying(true)} onPause={() => setPlaying(false)} onEnded={() => setPlaying(false)}
            onError={() => { setPlaying(false); setPreviewError(true) }} />
        )}
        <div className={active ? "card-preview-controls is-active" : "card-preview-controls"}>
          <button type="button" className="card-preview-toggle" onClick={togglePlayback}
            aria-label={active && playing ? `暂停预览：${video.title}` : `播放预览：${video.title}`}>
            {active && playing ? <Pause size={15} aria-hidden="true" /> : <Play size={15} aria-hidden="true" />}
          </button>
          {active && (previewError ? (
            <span className="card-preview-status" role="status">预览不可用</span>
          ) : (
            <>
              <input className="card-preview-seek" type="range" min={0} max={duration || 1} step="any"
                value={Math.min(position, duration)} disabled={!duration}
                aria-label={`预览进度：${video.title}`} aria-valuetext={`${timestamp(position)} / ${timestamp(duration || video.duration)}`}
                onPointerDown={({ currentTarget, pointerId }) => currentTarget.setPointerCapture(pointerId)}
                onChange={(event) => seek(event.currentTarget.valueAsNumber)} />
              <span className="card-preview-status" aria-hidden="true">{timestamp(position)} / {timestamp(duration || video.duration)}</span>
            </>
          ))}
        </div>
        {!active && <span className="video-duration">{timestamp(video.duration)}</span>}
      </div>
      <Link className="video-card-text video-card-link" to={videoURL(video.id)} target="_blank" rel="noopener"
        aria-label={`${video.title}（在新标签页打开）`} onClick={stopPreview}>
        <div>
          <h2>{video.title}</h2>
          <time dateTime={video.createdAt}>{new Date(video.createdAt).toLocaleDateString("zh-CN")}</time>
        </div>
        <ArrowUpRight size={17} aria-hidden="true" />
      </Link>
    </li>
  )
}
