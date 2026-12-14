import { useEffect, useState } from "react"
import type { FormEvent } from "react"
import { Link, useSearchParams } from "react-router"
import { ArrowUpRight, ChevronLeft, ChevronRight, Film, Search } from "lucide-react"
import { api } from "@/lib/api"
import { mediaURL, timestamp, videoURL } from "@/lib/videos"
import type { VideoPage } from "@/lib/videos"

export function HomePage() {
  const [params, setParams] = useSearchParams()
  const query = params.get("q") ?? ""
  const page = params.get("page") ?? "1"
  const [result, setResult] = useState<VideoPage>()
  const [error, setError] = useState("")

  useEffect(() => {
    const controller = new AbortController()
    const search = new URLSearchParams({ q: query, page })
    void api<VideoPage>(`/api/videos?${search}`, { signal: controller.signal })
      .then((data) => { setError(""); setResult(data) })
      .catch((cause: Error) => {
        if (!controller.signal.aborted) { setResult(undefined); setError(cause.message) }
      })
    return () => controller.abort()
  }, [query, page])

  function search(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const value = String(new FormData(event.currentTarget).get("q") ?? "").trim()
    setParams(value ? { q: value } : {})
  }

  function pageURL(next: number) {
    const search = new URLSearchParams({ page: String(next) })
    if (query) search.set("q", query)
    return `/?${search}`
  }

  return (
    <main className="page-shell">
      <div className="collection-header">
        <div>
          <h1 className="page-title">全部视频</h1>
          {result && <p className="page-subtitle">{query ? "搜索结果" : "视频库"} · {result.total} 个视频</p>}
        </div>
        <form className="search-box" onSubmit={search}>
          <Search size={18} aria-hidden="true" />
          <input key={query} type="search" name="q" defaultValue={query} placeholder="搜索标题或文件名" aria-label="搜索视频" />
          <button type="submit">搜索</button>
        </form>
      </div>

      {error ? <p className="form-error" role="alert">{error}</p>
        : !result ? <p role="status" className="page-subtitle">正在加载视频…</p>
        : result.items.length === 0 ? (
          <div className="empty-state">
            <Film size={26} />
            <h2>{query ? "没有找到相关视频" : "视频库还是空的"}</h2>
            {query && <Link to="/">清除搜索</Link>}
          </div>
        ) : (
          <ul className="video-grid">
            {result.items.map((video) => (
              <li key={video.id}>
                <Link className="video-card" to={videoURL(video.id)} target="_blank" rel="noopener"
                  aria-label={`${video.title}（在新标签页打开）`}>
                  <div className="video-card-image">
                    <img src={mediaURL(video.id, "cover")} alt="" loading="lazy" decoding="async" />
                    <span className="video-duration">{timestamp(video.duration)}</span>
                  </div>
                  <div className="video-card-text">
                    <div>
                      <h2>{video.title}</h2>
                      <time dateTime={video.createdAt}>{new Date(video.createdAt).toLocaleDateString("zh-CN")}</time>
                    </div>
                    <ArrowUpRight size={17} aria-hidden="true" />
                  </div>
                </Link>
              </li>
            ))}
          </ul>
        )}
      {result && result.pages > 1 && (
        <nav className="pagination" aria-label="视频列表分页">
          {result.page > 1 && <Link className="secondary-action" to={pageURL(result.page - 1)}><ChevronLeft size={16} />上一页</Link>}
          <span>第 {result.page} / {result.pages} 页</span>
          {result.page < result.pages && <Link className="secondary-action" to={pageURL(result.page + 1)}>下一页<ChevronRight size={16} /></Link>}
        </nav>
      )}
    </main>
  )
}
