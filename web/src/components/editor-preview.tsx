import { useEffect, useEffectEvent, useRef, useState } from "react"
import { Pause, Play } from "lucide-react"
import { clock, fileURL, length } from "@/lib/editor"
import type { Asset, Clip, Task, Timeline } from "@/lib/editor"

type PreviewProps = {
  projectId: string
  assets: Asset[]
  tasks: Task[]
  tracks: Timeline
  position: number
  total: number
  playing: boolean
  onPosition: (time: number) => void
  onPlaying: (playing: boolean) => void
  onProxy: (asset: Asset) => void
}

type MediaProps = {
  asset: Asset
  clip: Clip
  url: string
  active: boolean
  playing: boolean
  position: number
  onProxy: (asset: Asset) => void
  onTick?: (time: number) => void
  onWait?: (waiting: boolean) => void
  onError: (message: string) => void
}

function PreviewMedia({
  asset,
  clip,
  url,
  active,
  playing,
  position,
  onProxy,
  onTick,
  onWait,
  onError,
}: MediaProps) {
  const ref = useRef<HTMLMediaElement>(null)
  const isAudio = !onTick
  const target = (clip.in + (active ? position - clip.start : 0)) / 1000
  const updatePosition = useEffectEvent((time: number) => onTick?.(time))
  const sync = useEffectEvent(() => {
    const media = ref.current
    if (!media || media.readyState === 0) return
    if (
      Math.abs(media.currentTime - target) > (playing && active ? 0.15 : 0.001)
    ) {
      media.currentTime = Math.max(0, target)
    }
    if (active && playing && media.paused) {
      void media.play().catch((cause: Error) => {
        if (cause.name !== "AbortError") onError("预览启动失败，请点击播放重试")
      })
    }
  })

  useEffect(() => {
    const media = ref.current
    if (!media) return
    if (!playing || !active) media.pause()
    sync()
    return () => media.pause()
  }, [url, active, playing, clip.id])

  useEffect(() => {
    const media = ref.current
    if (!media) return
    media.volume = clip.volume
    media.muted = clip.volume === 0 || !active
  }, [clip.volume, active])

  useEffect(() => {
    if (!playing || isAudio) sync()
  }, [position, playing, isAudio, clip.in, clip.start])

  useEffect(() => {
    if (!active || !playing || isAudio) return
    let frame: number
    function tick() {
      const media = ref.current
      if (media && !media.paused && !media.seeking) {
        updatePosition(
          clip.start + Math.round(media.currentTime * 1000) - clip.in
        )
      }
      frame = requestAnimationFrame(tick)
    }
    frame = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(frame)
  }, [active, playing, clip.start, clip.in, isAudio])

  const props = {
    src: url,
    preload: "auto",
    onLoadedMetadata: () => {
      const media = ref.current
      if (!media) return
      media.currentTime = Math.max(0, target)
      if (active && playing) void media.play().catch(() => {})
    },
    onError: () => onProxy(asset),
    onWaiting: () => {
      if (active) onWait?.(true)
    },
    onPlaying: () => {
      if (active) onWait?.(false)
    },
    onEnded: () => {
      if (active) onTick?.(clip.start + length(clip))
    },
  }
  return isAudio ? (
    <audio ref={ref as React.RefObject<HTMLAudioElement>} {...props} />
  ) : (
    <video
      ref={ref as React.RefObject<HTMLVideoElement>}
      {...props}
      playsInline
      hidden={!active}
    />
  )
}

export function EditorPreview({
  projectId,
  assets,
  tasks,
  tracks,
  position,
  total,
  playing,
  onPosition,
  onPlaying,
  onProxy,
}: PreviewProps) {
  const [waiting, setWaiting] = useState(false)
  const [error, setError] = useState("")
  const videoIndex = tracks.video.findIndex(
    (clip) => position < clip.start + length(clip)
  )
  const current =
    videoIndex < 0 ? tracks.video.at(-1) : tracks.video[videoIndex]
  const next = videoIndex < 0 ? undefined : tracks.video[videoIndex + 1]
  const audio = tracks.audio.find(
    (clip) => position >= clip.start && position < clip.start + length(clip)
  )
  const source = (clip: Clip) =>
    assets.find((asset) => asset.id === clip.assetId)!
  const proxy = (clip: Clip) =>
    tasks.find(
      (task) => task.kind === "preview" && task.assetId === clip.assetId
    )
  const url = (clip: Clip) =>
    fileURL(
      projectId,
      source(clip),
      proxy(clip)?.status === "ready" ? "preview" : "source"
    )
  const pending = [current, audio].some(
    (clip) =>
      clip && ["processing", "queued"].includes(proxy(clip)?.status ?? "")
  )
  const failed = [current, audio].some(
    (clip) => clip && proxy(clip)?.status === "failed"
  )

  function tick(time: number) {
    if (!current) return
    const end = current.start + length(current)
    if (time >= end && end === total) onPlaying(false)
    onPosition(Math.max(current.start, Math.min(end, time)))
  }

  function playbackError(message: string) {
    setError(message)
    onPlaying(false)
  }

  function toggle() {
    setError("")
    setWaiting(false)
    if (position >= total) onPosition(0)
    onPlaying(!playing)
  }

  return (
    <div className="edit-preview">
      <div className="edit-monitor">
        {!current && <span>添加视频素材开始剪辑</span>}
        {[current, next].map(
          (clip) =>
            clip && (
              <PreviewMedia
                key={clip.id}
                clip={clip}
                asset={source(clip)}
                url={url(clip)}
                active={clip === current}
                playing={playing && !pending}
                position={position}
                onTick={tick}
                onProxy={onProxy}
                onWait={setWaiting}
                onError={playbackError}
              />
            )
        )}
        {audio && (
          <PreviewMedia
            key={audio.id}
            clip={audio}
            asset={source(audio)}
            url={url(audio)}
            active
            playing={playing && !waiting && !pending}
            position={position}
            onProxy={onProxy}
            onError={playbackError}
          />
        )}
        {pending && (
          <span className="edit-monitor-message">正在准备预览副本…</span>
        )}
        {failed && (
          <span className="edit-monitor-message">预览失败，请重试素材任务</span>
        )}
        {error && (
          <span className="edit-monitor-message" role="alert">
            {error}
          </span>
        )}
      </div>
      <div className="edit-transport">
        <button
          type="button"
          className="primary-action"
          disabled={!current || pending || failed}
          onClick={toggle}
        >
          {playing ? <Pause size={16} /> : <Play size={16} />}
          {playing ? "暂停" : "播放"}
        </button>
        <input
          aria-label="预览进度"
          type="range"
          min={0}
          max={total || 1}
          value={position}
          disabled={!total}
          onChange={(event) => {
            onPlaying(false)
            onPosition(event.currentTarget.valueAsNumber)
          }}
        />
        <span>
          {clock(position)} / {clock(total)}
        </span>
      </div>
    </div>
  )
}
