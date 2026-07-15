import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"

import { fetchJob, type Job, uploadPackage } from "@/lib/jobs"

const TERMINAL = new Set(["ready", "failed", "expired"])

export function useUnpackJob() {
  const [job, setJob] = useState<Job | null>(null)
  const [uploadProgress, setUploadProgress] = useState(0)
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState("")
  const requestRef = useRef<XMLHttpRequest | null>(null)
  const readyNotifiedRef = useRef<string | null>(null)

  const reset = useCallback(() => {
    requestRef.current?.abort()
    requestRef.current = null
    readyNotifiedRef.current = null
    setJob(null)
    setUploadProgress(0)
    setUploading(false)
    setError("")
  }, [])

  const start = useCallback(async (file: File) => {
    setUploading(true)
    setUploadProgress(0)
    setError("")
    setJob(null)
    readyNotifiedRef.current = null
    const upload = uploadPackage(file, setUploadProgress)
    requestRef.current = upload.request
    try {
      const created = await upload.result
      setJob(created)
      setUploadProgress(100)
    } catch (reason) {
      const message = reason instanceof Error ? reason.message : "上传失败"
      setError(message)
      toast.error(message)
    } finally {
      requestRef.current = null
      setUploading(false)
    }
  }, [])

  useEffect(() => {
    if (!job || TERMINAL.has(job.status)) return
    const controller = new AbortController()
    const timer = window.setTimeout(async () => {
      try {
        setJob(await fetchJob(job.statusUrl, controller.signal))
      } catch (reason) {
        if (!controller.signal.aborted) {
          setError(reason instanceof Error ? reason.message : "状态更新失败")
        }
      }
    }, 900)
    return () => {
      controller.abort()
      window.clearTimeout(timer)
    }
  }, [job])

  useEffect(() => {
    if (job?.status !== "ready" || readyNotifiedRef.current === job.id) return
    readyNotifiedRef.current = job.id
    toast.success("解包完成，请点击“下载 ZIP”保存文件")
  }, [job])

  return { job, uploadProgress, uploading, error, start, reset }
}
