export type JobStatus =
  | "uploading"
  | "queued"
  | "unpacking"
  | "packaging"
  | "ready"
  | "failed"
  | "expired"

export type Job = {
  id: string
  status: JobStatus
  progress: number
  filesDone: number
  filesTotal: number
  bytesDone: number
  bytesTotal: number
  texturesConverted: number
  texturesPreserved: number
  error?: string
  originalName: string
  expiresAt: string
  statusUrl: string
  downloadUrl: string
}

type ErrorResponse = { error?: string }

export function uploadPackage(
  file: File,
  onProgress: (progress: number) => void
): { request: XMLHttpRequest; result: Promise<Job> } {
  const request = new XMLHttpRequest()
  const result = new Promise<Job>((resolve, reject) => {
    request.open("POST", "/api/jobs")
    request.responseType = "json"
    request.upload.addEventListener("progress", (event) => {
      if (event.lengthComputable) {
        onProgress(Math.round((event.loaded / event.total) * 100))
      }
    })
    request.addEventListener("load", () => {
      const body = request.response as Job | ErrorResponse | null
      if (request.status === 202) {
        resolve(body as Job)
        return
      }
      reject(new Error((body as ErrorResponse | null)?.error || "上传失败"))
    })
    request.addEventListener("error", () => reject(new Error("网络连接中断")))
    request.addEventListener("abort", () => reject(new Error("上传已取消")))
    const form = new FormData()
    form.append("file", file)
    request.send(form)
  })
  return { request, result }
}

export async function fetchJob(url: string, signal: AbortSignal): Promise<Job> {
  const response = await fetch(url, { signal, cache: "no-store" })
  const body = (await response.json()) as Job | ErrorResponse
  if (!response.ok) {
    throw new Error((body as ErrorResponse).error || "无法读取任务状态")
  }
  return body as Job
}

export function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return "0 B"
  const units = ["B", "KB", "MB", "GB", "TB"]
  const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1)
  const amount = value / 1024 ** index
  return `${amount >= 10 || index === 0 ? amount.toFixed(0) : amount.toFixed(1)} ${units[index]}`
}
