import { useEffect, useMemo, useRef, useState } from "react"
import type { FormEvent } from "react"
import { ChevronDown, ChevronLeft, ChevronRight, Expand, Play } from "lucide-react"
import { mediaURL, timestamp } from "@/lib/videos"

const pageSize = 48
const baseSegmentSeconds = 5 * 60
const maxSegments = 24

type Screenshot = { second: number; asset: string; label: string }
type Segment = { start: number; end: number; firstIndex: number; count: number }

type ScreenshotExplorerProps = {
  videoID: string
  duration: number
  frameCount: number
  frameAt: (index: number) => Screenshot
  onPreview: (index: number) => void
  onPlay: (second: number) => void
}

function groupScreenshots(frameCount: number, duration: number, frameAt: ScreenshotExplorerProps["frameAt"]) {
  const span = baseSegmentSeconds * Math.max(1, Math.ceil(duration / (maxSegments * baseSegmentSeconds)))
  const lastStart = span * Math.max(0, Math.ceil(duration / span) - 1)
  const segments: Segment[] = []
  for (let index = 0; index < frameCount; index++) {
    const second = frameAt(index).second
    const start = Math.min(lastStart, Math.floor(second / span) * span)
    const current = segments.at(-1)
    if (current?.start === start) {
      current.count++
    } else {
      segments.push({ start, end: Math.min(start + span, duration), firstIndex: index, count: 1 })
    }
  }
  return segments
}

function closestScreenshot(second: number, frameCount: number, frameAt: ScreenshotExplorerProps["frameAt"]) {
  let first = 0
  let last = frameCount - 1
  while (first < last) {
    const middle = Math.floor((first + last) / 2)
    if (frameAt(middle).second < second) first = middle + 1
    else last = middle
  }
  if (first > 0 && second - frameAt(first - 1).second <= frameAt(first).second - second) return first - 1
  return first
}

function parseTime(value: string) {
  const text = value.trim()
  if (!/^\d+(?::\d{1,2}){0,2}(?:\.\d{1,3})?$/.test(text)) return null
  const parts = text.split(":").map(Number)
  if (parts.slice(1).some((part) => part >= 60)) return null
  const seconds = parts.reduce((total, part) => total * 60 + part, 0)
  return Number.isFinite(seconds) ? seconds : null
}

function timeRange(segment: Segment) {
  return `${timestamp(segment.start)}–${timestamp(segment.end)}`
}

export function ScreenshotExplorer({ videoID, duration, frameCount, frameAt, onPreview, onPlay }: ScreenshotExplorerProps) {
  const overviewTitle = useRef<HTMLHeadingElement>(null)
  const detailsTitle = useRef<HTMLHeadingElement>(null)
  const locatedThumbnail = useRef<HTMLButtonElement>(null)
  const [selection, setSelection] = useState<{ index: number; highlighted: boolean } | null>(null)
  const [timelinePosition, setTimelinePosition] = useState(0)
  const [timeInput, setTimeInput] = useState("")
  const [timeError, setTimeError] = useState("")
  const timelineDuration = Math.max(duration, frameAt(frameCount - 1).second)
  const segments = useMemo(() => groupScreenshots(frameCount, timelineDuration, frameAt), [frameCount, timelineDuration, frameAt])
  const segment = selection && segments.find(({ firstIndex, count }) =>
    selection.index >= firstIndex && selection.index < firstIndex + count)
  const page = segment && selection ? Math.floor((selection.index - segment.firstIndex) / pageSize) : 0
  const pageCount = segment ? Math.ceil(segment.count / pageSize) : 0
  const firstFrame = segment ? segment.firstIndex + page * pageSize : 0
  const framesOnPage = segment ? Math.min(pageSize, segment.firstIndex + segment.count - firstFrame) : 0

  useEffect(() => {
    if (!selection) return
    const target = selection.highlighted ? locatedThumbnail.current : detailsTitle.current
    target?.focus({ preventScroll: true })
    target?.scrollIntoView({ block: selection.highlighted ? "center" : "start" })
  }, [selection])

  function locate(second: number) {
    setTimeError("")
    setTimelinePosition(second)
    setSelection({ index: closestScreenshot(second, frameCount, frameAt), highlighted: true })
  }

  function submitTime(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const second = parseTime(timeInput)
    if (second === null) {
      setTimeError("请输入时间，如 23:40 或 1:05:30。")
      return
    }
    if (second > timelineDuration) {
      setTimeError("请输入视频时长内的时间。")
      return
    }
    locate(second)
  }

  function returnToOverview() {
    setSelection(null)
    overviewTitle.current?.focus({ preventScroll: true })
    overviewTitle.current?.scrollIntoView({ block: "start" })
  }

  return (
    <>
      <div className="screenshot-overview-heading">
        <h3 ref={overviewTitle} tabIndex={-1}>分段总览</h3>
        <span>{segments.length} 段</span>
      </div>
      <div className="screenshot-tools">
        <div className="screenshot-timeline">
          <span aria-hidden="true">{timestamp(timelinePosition)}</span>
          <input className="screenshot-timeline-input" type="range" min={0} max={timelineDuration} step={0.1}
            value={timelinePosition} aria-label="截图时间轴" aria-valuetext={timestamp(timelinePosition)}
            onChange={(event) => setTimelinePosition(event.currentTarget.valueAsNumber)}
            onPointerUp={(event) => locate(event.currentTarget.valueAsNumber)}
            onKeyDown={(event) => {
              if (event.key === "Enter") locate(event.currentTarget.valueAsNumber)
            }} />
          <span aria-hidden="true">{timestamp(timelineDuration)}</span>
        </div>
        <form className="screenshot-time-form" onSubmit={submitTime}>
          <input type="text" placeholder="例如 23:40" aria-label="定位到时间"
            value={timeInput} onChange={(event) => { setTimeInput(event.target.value); setTimeError("") }}
            aria-invalid={!!timeError} aria-describedby={timeError ? "screenshot-time-error" : undefined} />
          <button type="submit" className="secondary-action">定位</button>
        </form>
      </div>
      {timeError && <p id="screenshot-time-error" className="form-error" role="alert">{timeError}</p>}
      <ul className="screenshot-segment-grid">
        {segments.map((entry) => {
          const representative = frameAt(entry.firstIndex)
          const expanded = entry === segment
          return (
            <li key={entry.start} className="frame-card">
              <button type="button" className="screenshot-segment" aria-expanded={expanded}
                aria-controls={expanded ? "screenshot-segment-details" : undefined} onClick={() => {
                  setTimelinePosition(entry.start)
                  setTimeError("")
                  setSelection({ index: entry.firstIndex, highlighted: false })
                }}>
                <span className="screenshot-segment-image">
                  <img src={mediaURL(videoID, representative.asset)} alt="" loading="lazy" decoding="async" />
                </span>
                <span className="screenshot-segment-caption">
                  <span><strong>{timeRange(entry)}</strong><small>{entry.count} 张</small></span>
                  <ChevronDown size={16} aria-hidden="true" />
                </span>
              </button>
            </li>
          )
        })}
      </ul>
      {segment && (
        <section id="screenshot-segment-details" className="screenshot-details" aria-labelledby="screenshot-details-title">
          <div className="screenshot-details-heading">
            <h3 id="screenshot-details-title" ref={detailsTitle} tabIndex={-1}>{timeRange(segment)} · {segment.count} 张</h3>
            <button type="button" className="secondary-action" onClick={returnToOverview}>返回总览</button>
          </div>
          <ul className="frame-grid">
            {Array.from({ length: framesOnPage }, (_, offset) => {
              const index = firstFrame + offset
              const { second, asset, label } = frameAt(index)
              const highlighted = selection?.highlighted && selection.index === index
              return (
                <li className={highlighted ? "frame-card is-located" : "frame-card"} key={asset}>
                  <button type="button" className="frame-image" ref={highlighted ? locatedThumbnail : undefined}
                    aria-label={`放大 ${label} 的截图`} onClick={() => onPreview(index)}>
                    <img src={mediaURL(videoID, asset)} alt="" loading="lazy" decoding="async" />
                    <span><Expand size={15} aria-hidden="true" /></span>
                  </button>
                  <div className="frame-actions">
                    <time>{label}</time>
                    <button type="button" onClick={() => onPlay(second)} aria-label={`从 ${label} 开始播放`}>
                      <Play size={15} aria-hidden="true" />播放
                    </button>
                  </div>
                </li>
              )
            })}
          </ul>
          {pageCount > 1 && (
            <nav className="pagination" aria-label="分段截图分页">
              <button type="button" className="secondary-action" disabled={page === 0}
                onClick={() => setSelection({ index: firstFrame - pageSize, highlighted: false })}>
                <ChevronLeft size={16} aria-hidden="true" />上一页
              </button>
              <span>第 {page + 1} / {pageCount} 页</span>
              <button type="button" className="secondary-action" disabled={page === pageCount - 1}
                onClick={() => setSelection({ index: firstFrame + pageSize, highlighted: false })}>
                下一页<ChevronRight size={16} aria-hidden="true" />
              </button>
            </nav>
          )}
        </section>
      )}
    </>
  )
}
