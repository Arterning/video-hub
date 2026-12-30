import { api, apiURL } from "@/lib/api"
import { timestamp } from "@/lib/videos"

export type Clip = {
  id: string
  assetId: string
  in: number
  out: number
  start: number
  volume: number
}
export type Track = "video" | "audio"
export type Timeline = Record<Track, Clip[]>
export type Project = {
  id: string
  name: string
  revision: number
  timeline: Timeline
  updatedAt: string
}
export type Asset = {
  id: string
  videoId?: string
  name: string
  duration: number
  width: number
  height: number
  hasAudio: boolean
}
export type Task = {
  id: string
  kind: "prepare" | "preview" | "export"
  assetId?: string
  revision: number
  status: "queued" | "processing" | "ready" | "failed"
  error?: string
  percent: number
}
export type Workspace = { project: Project; assets: Asset[]; tasks: Task[] }
export type Summary = {
  id: string
  name: string
  updatedAt: string
  duration: number
  export?: Task
}

export const projectAPI = "/api/admin/projects"

export function createProject(videoId?: string) {
  return api<Project>(projectAPI, {
    method: "POST",
    body: JSON.stringify({ videoId }),
  })
}

export function fileURL(
  projectId: string,
  asset: Asset,
  file: "source" | "cover" | "wave" | "preview"
) {
  return apiURL(`${projectAPI}/${projectId}/assets/${asset.id}/${file}`)
}

export function taskLabel(task: Task) {
  if (task.status === "ready") return "已完成"
  if (task.status === "queued") return "等待处理"
  if (task.status === "failed") return "处理失败"
  return task.percent ? `处理中 ${task.percent}%` : "处理中"
}

export function clock(ms: number) {
  return timestamp(ms / 1000, true)
}

export function length(clip: Clip) {
  return clip.out - clip.in
}

export function duration(timeline: Timeline) {
  return timeline.video.reduce((total, clip) => total + length(clip), 0)
}

export function tracks(timeline: Timeline) {
  let start = 0
  const video = timeline.video.map((clip) => {
    const item = { ...clip, start }
    start += length(clip)
    return item
  })
  return { video, audio: timeline.audio }
}

export function clipID() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) =>
    byte.toString(16).padStart(2, "0")
  ).join("")
}

export function newClip(asset: Asset, start = 0): Clip {
  return {
    id: clipID(),
    assetId: asset.id,
    in: 0,
    out: asset.duration,
    start,
    volume: 1,
  }
}

export function replaceClip(
  timeline: Timeline,
  track: Track,
  updated: Clip
): Timeline {
  const items = timeline[track].map((clip) =>
    clip.id === updated.id ? updated : clip
  )
  if (track === "audio") items.sort((a, b) => a.start - b.start)
  return { ...timeline, [track]: items }
}

export function validAudio(timeline: Timeline) {
  return timeline.audio.every((clip, index, items) => {
    const previous = items[index - 1]
    return (
      clip.start >= 0 &&
      (!previous || previous.start + length(previous) <= clip.start)
    )
  })
}
