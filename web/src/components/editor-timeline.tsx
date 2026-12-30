import { useEffect, useRef, useState } from "react"
import type { PointerEvent } from "react"
import {
  ChevronLeft,
  ChevronRight,
  Redo2,
  Scissors,
  Trash2,
  Undo2,
} from "lucide-react"
import {
  clipID,
  clock,
  duration,
  fileURL,
  length,
  replaceClip,
  tracks,
  validAudio,
} from "@/lib/editor"
import type { Asset, Clip, Task, Timeline, Track } from "@/lib/editor"

type Props = {
  projectId: string
  timeline: Timeline
  assets: Asset[]
  tasks: Task[]
  position: number
  selected: string
  onSelect: (id: string) => void
  onSeek: (position: number) => void
  onChange: (timeline: Timeline) => void
  undo: () => void
  redo: () => void
  canUndo: boolean
  canRedo: boolean
}

type Drag = {
  clip: Clip
  track: Track
  edge: "left" | "right" | "body"
  x: number
}
const clamp = (value: number, min: number, max: number) =>
  Math.max(min, Math.min(max, value))

function moveVideo(timeline: Timeline, clip: Clip, destination: number) {
  const video = timeline.video.filter((item) => item.id !== clip.id)
  const index = clamp(destination, 0, video.length)
  video.splice(index, 0, { ...clip, start: 0 })
  return { ...timeline, video }
}

function dragTimeline(
  timeline: Timeline,
  drag: Drag,
  delta: number,
  asset: Asset
) {
  const { clip, edge, track } = drag
  const update = { ...clip }
  if (edge === "left") {
    update.in = clamp(clip.in + delta, 0, clip.out - 1)
    if (track === "audio")
      update.start = Math.max(0, clip.start + update.in - clip.in)
  } else if (edge === "right") {
    update.out = clamp(clip.out + delta, clip.in + 1, asset.duration)
  } else if (track === "audio") {
    update.start = Math.max(0, clip.start + delta)
  } else {
    const center = clip.start + length(clip) / 2 + delta
    const destination = tracks(timeline).video.filter(
      (item) => item.id !== clip.id && item.start + length(item) / 2 < center
    ).length
    return moveVideo(timeline, clip, destination)
  }
  const changed = replaceClip(timeline, track, {
    ...update,
    start: track === "video" ? 0 : update.start,
  })
  return validAudio(changed) ? changed : timeline
}

export function EditorTimeline(props: Props) {
  const {
    timeline,
    selected,
    assets,
    tasks,
    projectId,
    position,
    onSeek,
    onSelect,
    onChange,
  } = props
  const [zoom, setZoom] = useState(48)
  const [draft, setDraft] = useState<Timeline>()
  const drag = useRef<Drag | null>(null)
  const timelineScroll = useRef<HTMLDivElement>(null)
  const resolved = tracks(draft ?? timeline)
  const total = duration(draft ?? timeline)
  const end = Math.max(
    total,
    ...resolved.audio.map((clip) => clip.start + length(clip))
  )
  const scale = zoom / 1000
  const width = Math.max(640, end * scale + 50)
  const tickStep =
    [1, 2, 5, 10, 30, 60, 120, 300, 600, 1800, 3600].find(
      (step) => step * zoom >= 90
    ) ?? 3600
  const rulerStep = Math.max(tickStep, Math.ceil(width / zoom / 2000))
  const track: Track = resolved.audio.some((clip) => clip.id === selected)
    ? "audio"
    : "video"
  const index = resolved[track].findIndex((clip) => clip.id === selected)
  const clip = resolved[track][index]
  const asset = assets.find((item) => item.id === clip?.assetId)
  const canSplit =
    clip && position > clip.start && position < clip.start + length(clip)

  useEffect(() => {
    const scroll = timelineScroll.current
    if (!scroll || drag.current) return
    const x = position * scale
    if (
      x < scroll.scrollLeft ||
      x > scroll.scrollLeft + scroll.clientWidth - 16
    ) {
      scroll.scrollLeft = Math.max(0, x - scroll.clientWidth / 3)
    }
  }, [position, scale])

  function begin(event: PointerEvent<HTMLDivElement>, item: Clip, kind: Track) {
    if (event.button !== 0) return
    event.stopPropagation()
    event.currentTarget.setPointerCapture(event.pointerId)
    const edge = (event.target as HTMLElement).dataset.edge
    drag.current = {
      clip: item,
      track: kind,
      edge: edge === "left" || edge === "right" ? edge : "body",
      x: event.clientX,
    }
    onSelect(item.id)
    onSeek(item.start)
  }

  function move(event: PointerEvent<HTMLDivElement>) {
    const current = drag.current
    if (!current) return
    const delta = Math.round((event.clientX - current.x) / scale)
    const source = assets.find((item) => item.id === current.clip.assetId)
    if (!source) return
    setDraft(dragTimeline(timeline, current, delta, source))
  }

  function finish(cancel: boolean) {
    if (!drag.current) return
    drag.current = null
    if (!cancel && draft && JSON.stringify(draft) !== JSON.stringify(timeline))
      onChange(draft)
    setDraft(undefined)
  }

  function split() {
    if (!canSplit) return
    const cut = clip.in + position - clip.start
    const first = { ...timeline[track][index], out: cut }
    const second = {
      ...timeline[track][index],
      id: clipID(),
      in: cut,
      start: track === "audio" ? position : 0,
    }
    const items = timeline[track].slice()
    items.splice(index, 1, first, second)
    onChange({ ...timeline, [track]: items })
    onSelect(second.id)
  }

  function update(field: "in" | "out" | "start" | "volume", value: number) {
    if (!clip || !asset || !Number.isFinite(value)) return
    const edited = { ...timeline[track][index], [field]: value }
    if (
      edited.in < 0 ||
      edited.out > asset.duration ||
      edited.in >= edited.out ||
      edited.start < 0
    )
      return
    const result = replaceClip(timeline, track, edited)
    if (validAudio(result)) onChange(result)
  }

  function seek(event: PointerEvent<HTMLElement>) {
    const bounds = event.currentTarget.getBoundingClientRect()
    onSeek(clamp(Math.round((event.clientX - bounds.left) / scale), 0, total))
  }

  return (
    <section className="edit-timeline" aria-label="剪辑时间线">
      <div className="edit-tools">
        <button
          className="secondary-action"
          disabled={!canSplit}
          onClick={split}
        >
          <Scissors size={15} />
          分割
        </button>
        <button
          className="secondary-action"
          disabled={!clip}
          onClick={() => {
            onChange({
              ...timeline,
              [track]: timeline[track].filter((item) => item.id !== selected),
            })
            onSelect("")
          }}
        >
          <Trash2 size={15} />
          删除片段
        </button>
        <button
          className="secondary-action"
          disabled={!props.canUndo}
          onClick={props.undo}
        >
          <Undo2 size={15} />
          撤销
        </button>
        <button
          className="secondary-action"
          disabled={!props.canRedo}
          onClick={props.redo}
        >
          <Redo2 size={15} />
          重做
        </button>
        <label className="edit-zoom">
          缩放
          <input
            type="range"
            min="1"
            max="240"
            value={zoom}
            onChange={(event) => setZoom(event.currentTarget.valueAsNumber)}
          />
        </label>
      </div>
      <div className="edit-tracks">
        <div className="edit-track-labels">
          <span>时间</span>
          <span>视频轨道</span>
          <span>音频轨道</span>
        </div>
        <div className="edit-scroll" ref={timelineScroll}>
          <div className="edit-canvas" style={{ width }}>
            <div
              className="edit-ruler"
              onPointerDown={seek}
              onPointerMove={(event) => {
                if (event.buttons === 1) seek(event)
              }}
            >
              {Array.from(
                { length: Math.floor(width / (rulerStep * zoom)) + 1 },
                (_, i) => (
                  <span key={i} style={{ left: i * rulerStep * zoom }}>
                    {clock(i * rulerStep * 1000).split(".")[0]}
                  </span>
                )
              )}
            </div>
            {(["video", "audio"] as const).map((kind) => (
              <div key={kind} className="edit-track" onPointerDown={seek}>
                {resolved[kind].map((item) => {
                  const source = assets.find(
                    (asset) => asset.id === item.assetId
                  )!
                  const prepared = tasks.some(
                    (task) =>
                      task.assetId === item.assetId &&
                      task.kind === "prepare" &&
                      task.status === "ready"
                  )
                  const active = selected === item.id
                  return (
                    <div
                      key={item.id}
                      role="button"
                      tabIndex={0}
                      aria-label={source.name}
                      aria-pressed={active}
                      className={`edit-clip ${kind} ${active ? "selected" : ""}`}
                      style={{
                        left: item.start * scale,
                        width: length(item) * scale,
                      }}
                      onKeyDown={(event) => {
                        if (event.key === "Enter" || event.key === " ") {
                          event.preventDefault()
                          onSelect(item.id)
                          onSeek(item.start)
                        }
                      }}
                      onPointerDown={(event) => begin(event, item, kind)}
                      onPointerMove={move}
                      onPointerUp={() => finish(false)}
                      onPointerCancel={() => finish(true)}
                    >
                      {prepared && (
                        <div
                          className="edit-strip"
                          style={{
                            backgroundImage: `url("${fileURL(projectId, source, kind === "video" ? "cover" : "wave")}")`,
                            backgroundSize:
                              kind === "video"
                                ? "auto 100%"
                                : `${source.duration * scale}px 100%`,
                            backgroundPositionX:
                              kind === "audio" ? -item.in * scale : 0,
                          }}
                        />
                      )}
                      <span className="edit-clip-name">{source.name}</span>
                      <span className="edit-edge left" data-edge="left" />
                      <span className="edit-edge right" data-edge="right" />
                    </div>
                  )
                })}
              </div>
            ))}
            <div className="edit-playhead" style={{ left: position * scale }} />
          </div>
        </div>
      </div>
      {clip && asset && (
        <div className="edit-inspector">
          <strong>{asset.name}</strong>
          {track === "video" && (
            <>
              <button
                className="secondary-action"
                aria-label="前移片段"
                disabled={index === 0}
                onClick={() => onChange(moveVideo(timeline, clip, index - 1))}
              >
                <ChevronLeft size={16} />
              </button>
              <button
                className="secondary-action"
                aria-label="后移片段"
                disabled={index === timeline.video.length - 1}
                onClick={() => onChange(moveVideo(timeline, clip, index + 1))}
              >
                <ChevronRight size={16} />
              </button>
            </>
          )}
          {(["in", "out", "start"] as const)
            .filter((key) => key !== "start" || track === "audio")
            .map((key) => (
              <label key={key}>
                {key === "in" ? "入点" : key === "out" ? "出点" : "轨道起点"}
                （秒）
                <input
                  key={clip.id + clip[key]}
                  type="number"
                  min={0}
                  step={0.001}
                  defaultValue={clip[key] / 1000}
                  onKeyDown={(event) => {
                    if (event.key === "Enter") event.currentTarget.blur()
                  }}
                  onBlur={(event) => {
                    const value = Math.round(
                      event.currentTarget.valueAsNumber * 1000
                    )
                    event.currentTarget.value = String(clip[key] / 1000)
                    update(key, value)
                  }}
                />
              </label>
            ))}
          {asset.hasAudio && (
            <>
              <label>
                音量 {Math.round(clip.volume * 100)}%
                <input
                  type="range"
                  min={0}
                  max={1}
                  step={0.01}
                  value={clip.volume}
                  onChange={(event) =>
                    update("volume", event.currentTarget.valueAsNumber)
                  }
                />
              </label>
              <button
                className="secondary-action"
                onClick={() => update("volume", clip.volume ? 0 : 1)}
              >
                {clip.volume ? "静音" : "恢复声音"}
              </button>
            </>
          )}
        </div>
      )}
    </section>
  )
}
