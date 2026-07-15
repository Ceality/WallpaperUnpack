import { useMemo, useRef, useState } from "react"
import {
  ArchiveIcon,
  CheckCircle2Icon,
  Clock3Icon,
  DownloadIcon,
  FileArchiveIcon,
  RotateCcwIcon,
  TriangleAlertIcon,
  UploadCloudIcon,
} from "lucide-react"

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Progress } from "@/components/ui/progress"
import { Separator } from "@/components/ui/separator"
import { Spinner } from "@/components/ui/spinner"
import { useUnpackJob } from "@/hooks/use-unpack-job"
import { formatBytes, type Job, type JobStatus } from "@/lib/jobs"
import { cn } from "@/lib/utils"

const MAX_SIZE = 2 * 1024 * 1024 * 1024

const STATUS_LABEL: Record<JobStatus, string> = {
  uploading: "上传中",
  queued: "等待处理",
  unpacking: "读取文件表",
  packaging: "生成 ZIP",
  ready: "可以下载",
  failed: "处理失败",
  expired: "任务已过期",
}

export function UploadWorkspace() {
  const [file, setFile] = useState<File | null>(null)
  const [dragging, setDragging] = useState(false)
  const [selectionError, setSelectionError] = useState("")
	const [downloadStarted, setDownloadStarted] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  const unpack = useUnpackJob()
  const busy = unpack.uploading || (!!unpack.job && !["ready", "failed", "expired"].includes(unpack.job.status))
  const displayError = selectionError || unpack.error || unpack.job?.error || ""

  function choose(next: File | undefined) {
    if (!next) return
    if (!next.name.toLowerCase().endsWith(".pkg")) {
      setSelectionError("请选择 Wallpaper Engine 的 .pkg 文件")
      return
    }
    if (next.size > MAX_SIZE) {
      setSelectionError("文件不能超过 2GB")
      return
    }
    unpack.reset()
	setDownloadStarted(false)
    setSelectionError("")
    setFile(next)
  }

  function clear() {
    unpack.reset()
	setDownloadStarted(false)
    setFile(null)
    setSelectionError("")
    if (inputRef.current) inputRef.current.value = ""
  }

  return (
    <Card className="w-full min-w-0 border-border/80 shadow-xl shadow-foreground/5">
      <CardHeader className="gap-1.5 px-4 sm:px-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <CardTitle>上传 scene.pkg</CardTitle>
          <Badge variant="secondary">最大 2GB</Badge>
        </div>
        <CardDescription>文件仅用于本次解包，任务结束 1 小时后自动清理。</CardDescription>
      </CardHeader>
      <CardContent className="flex min-w-0 flex-col gap-5 px-4 sm:px-6">
        <Field>
          <FieldLabel
            htmlFor="pkg-file"
            onDragEnter={(event) => {
              event.preventDefault()
              if (!busy) setDragging(true)
            }}
            onDragOver={(event) => event.preventDefault()}
            onDragLeave={(event) => {
              if (!event.currentTarget.contains(event.relatedTarget as Node)) setDragging(false)
            }}
            onDrop={(event) => {
              event.preventDefault()
              setDragging(false)
              if (!busy) choose(event.dataTransfer.files[0])
            }}
            className={cn(
              "flex min-h-44 w-full cursor-pointer flex-col items-center justify-center gap-4 rounded-xl border border-dashed px-4 py-7 text-center transition-colors sm:min-h-52 sm:px-6 sm:py-9",
              dragging ? "border-primary bg-primary/5" : "border-border bg-muted/35 hover:bg-muted/60",
              busy && "cursor-not-allowed opacity-60"
            )}
          >
            <span className="flex size-12 items-center justify-center rounded-xl border bg-background shadow-sm">
              {file ? <FileArchiveIcon className="size-6" /> : <UploadCloudIcon className="size-6" />}
            </span>
            <span className="flex flex-col gap-1">
              <span className="max-w-full break-all text-sm font-medium">{file ? file.name : "拖放 PKG 到这里，或点击选择"}</span>
              <span className="text-xs font-normal text-muted-foreground">
                {file ? formatBytes(file.size) : "仅支持单个 .pkg 文件"}
              </span>
            </span>
            <Input
              ref={inputRef}
              id="pkg-file"
              type="file"
              accept=".pkg,application/octet-stream"
              disabled={busy}
              className="sr-only w-px"
              onChange={(event) => choose(event.target.files?.[0])}
            />
          </FieldLabel>
          <FieldDescription>纹理 TEX 会自动转换。ZIP 仅可下载一次，下载后立即删除。</FieldDescription>
        </Field>

        {displayError ? (
          <Alert variant="destructive">
            <TriangleAlertIcon />
            <AlertTitle>无法完成任务</AlertTitle>
            <AlertDescription>{displayError}</AlertDescription>
          </Alert>
        ) : null}
        {unpack.uploading ? <UploadProgress value={unpack.uploadProgress} /> : null}
        {unpack.job ? <JobProgress job={unpack.job} /> : null}
      </CardContent>
      <CardFooter className="flex flex-col-reverse gap-3 border-t bg-muted/20 px-4 sm:flex-row sm:justify-between sm:px-6">
        <Button className="w-full sm:w-auto" variant="ghost" onClick={clear} disabled={!file && !unpack.job}>
          <RotateCcwIcon data-icon="inline-start" />
          重新选择
        </Button>
        {unpack.job?.status === "ready" ? (
			downloadStarted ? (
				<Button className="w-full sm:w-auto" size="lg" disabled>
					<DownloadIcon data-icon="inline-start" />
					下载已开始
				</Button>
			) : (
				<Button className="w-full sm:w-auto" asChild size="lg">
					<a href={unpack.job.downloadUrl} download onClick={() => setDownloadStarted(true)}>
						<DownloadIcon data-icon="inline-start" />
						下载 ZIP
					</a>
				</Button>
			)
        ) : (
          <Button className="w-full sm:w-auto" size="lg" disabled={!file || busy} onClick={() => file && unpack.start(file)}>
            {busy ? <Spinner data-icon="inline-start" /> : <ArchiveIcon data-icon="inline-start" />}
            {busy ? "正在处理" : "开始解包"}
          </Button>
        )}
      </CardFooter>
    </Card>
  )
}

function UploadProgress({ value }: { value: number }) {
  return (
    <div className="flex flex-col gap-2" aria-live="polite">
      <div className="flex items-center justify-between text-sm">
        <span className="font-medium">正在上传</span>
        <span className="font-mono text-xs text-muted-foreground">{value}%</span>
      </div>
      <Progress value={value} className="h-2" />
    </div>
  )
}

function JobProgress({ job }: { job: Job }) {
  const details = useMemo(() => {
    if (job.status === "queued") return "任务已进入队列"
    if (job.status === "unpacking") return "正在验证 PKG 结构与文件路径"
    if (job.status === "packaging") return `${job.filesDone} / ${job.filesTotal} 个文件 · ${formatBytes(job.bytesDone)} / ${formatBytes(job.bytesTotal)}`
    if (job.status === "ready") {
      const converted = job.texturesConverted ? `，已转换 ${job.texturesConverted} 个 TEX` : ""
      const preserved = job.texturesPreserved ? `，${job.texturesPreserved} 个 TEX 已保留原文件` : ""
      return `处理完成，仅可下载一次${converted}${preserved}`
    }
    return job.error || "任务未完成"
  }, [job])
  const success = job.status === "ready"
  const failed = job.status === "failed" || job.status === "expired"
  return (
    <div className="flex flex-col gap-4 rounded-xl border bg-background p-4" aria-live="polite">
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 items-start gap-2.5">
          {success ? <CheckCircle2Icon className="size-5 text-primary" /> : failed ? <TriangleAlertIcon className="size-5 text-destructive" /> : <Spinner className="size-5" />}
          <div className="flex min-w-0 flex-col">
            <span className="text-sm font-medium">{STATUS_LABEL[job.status]}</span>
            <span className="break-words text-xs text-muted-foreground">{details}</span>
          </div>
        </div>
        <span className="font-mono text-xs text-muted-foreground">{job.progress}%</span>
      </div>
      <Progress value={job.progress} className="h-2" />
      {success ? (
        <>
          <Separator />
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Clock3Icon className="size-4" />
            下载将在 {new Date(job.expiresAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })} 后失效
          </div>
        </>
      ) : null}
    </div>
  )
}
