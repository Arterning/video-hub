import { apiURL, sessionExpired } from "@/lib/api"

export type Video = {
  id: string
  title: string
  description: string
  originalName: string
  size: number
  duration: number
  width: number
  height: number
  status: "queued" | "processing" | "ready" | "failed"
  frameCount: number
  frameIntervalSeconds: number
  createdAt: string
  updatedAt: string
  processError?: string
  progress?: {
    stage: "probe" | "remux" | "transcode" | "cover" | "frames"
    completed: number
    total: number
  }
}

export type VideoPage = { items: Video[]; page: number; pages: number; total: number }

export const defaultFrameIntervalSeconds = 60

export const statusLabel: Record<Video["status"], string> = {
  queued: "等待处理",
  processing: "处理中",
  ready: "可播放",
  failed: "处理失败",
}

export function videoURL(id: string) {
  return `/videos/${id}`
}

export function mediaURL(id: string, asset: string) {
  return apiURL(`/api/videos/${id}/${asset}`)
}

export function timestamp(seconds: number) {
  const hours = Math.floor(seconds / 3600)
  const minutes = Math.floor(seconds / 60) % 60
  const remaining = Math.floor(seconds % 60)
  const padded = [minutes, remaining].map((value) => String(value).padStart(2, "0")).join(":")
  return hours ? `${hours}:${padded}` : padded
}

export function uploadVideo(form: FormData, onProgress: (percent: number) => void) {
  return new Promise<Video>((resolve, reject) => {
    const request = new XMLHttpRequest()
    request.upload.addEventListener("progress", (event) => {
      if (event.lengthComputable) onProgress(Math.floor(event.loaded * 100 / event.total))
    })
    request.addEventListener("load", () => {
      if (request.status >= 200 && request.status < 300 && request.response) {
        resolve(request.response as Video)
        return
      }
      if (request.status === 401) window.dispatchEvent(new Event(sessionExpired))
      reject(new Error(request.response?.error || `上传失败（HTTP ${request.status}）`))
    })
    request.addEventListener("error", () => reject(new Error("网络连接中断，请重新上传")))
    request.open("POST", apiURL("/api/admin/videos"))
    request.responseType = "json"
    request.send(form)
  })
}
