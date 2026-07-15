import { ArchiveRestoreIcon, MoonIcon, ShieldCheckIcon, SunIcon, ZapIcon } from "lucide-react"

import { useTheme } from "@/components/theme-provider"
import { UploadWorkspace } from "@/components/upload-workspace"
import { Button } from "@/components/ui/button"

export function App() {
  const { theme, setTheme } = useTheme()
  return (
    <div className="min-h-svh bg-background">
      <header className="border-b">
        <div className="mx-auto flex h-16 max-w-6xl items-center justify-between px-4 sm:px-6 lg:px-8">
          <div className="flex items-center gap-2.5 font-semibold tracking-tight">
            <span className="flex size-8 items-center justify-center rounded-lg bg-primary text-primary-foreground">
              <ArchiveRestoreIcon className="size-4" />
            </span>
            Wallpaper Unpack
          </div>
          <Button variant="ghost" size="icon" aria-label="切换明暗主题" onClick={() => setTheme(theme === "dark" ? "light" : "dark")}>
            {theme === "dark" ? <SunIcon /> : <MoonIcon />}
          </Button>
        </div>
      </header>
      <main className="mx-auto grid w-full max-w-6xl items-center gap-9 px-4 py-8 sm:gap-12 sm:px-6 sm:py-12 lg:min-h-[calc(100svh-8rem)] lg:grid-cols-[0.82fr_1.18fr] lg:px-8 lg:py-16">
        <section className="flex min-w-0 max-w-xl flex-col gap-7 sm:gap-8">
          <div className="flex flex-col gap-4">
            <h1 className="text-balance text-3xl leading-[1.08] font-semibold tracking-[-0.035em] sm:text-4xl lg:text-5xl">
              PKG 解包，一步完成。
            </h1>
            <p className="max-w-lg text-pretty text-base leading-7 text-muted-foreground sm:text-lg">
              上传 PKG，转换 TEX，手动下载 ZIP。
            </p>
          </div>
          <div className="grid gap-5 sm:grid-cols-2 lg:grid-cols-1 xl:grid-cols-2">
            <Feature icon={ZapIcon} title="自动转换" description="TEX 转为图片或媒体文件。" />
            <Feature icon={ShieldCheckIcon} title="安全解包" description="校验文件边界和危险路径。" />
          </div>
          <p className="text-xs leading-5 text-muted-foreground">匿名使用，不限次数与并发。</p>
        </section>
        <section className="min-w-0" aria-label="PKG 上传工作区">
          <UploadWorkspace />
        </section>
      </main>
      <footer className="border-t px-4 py-5 text-center text-xs text-muted-foreground">文件与下载产物将在任务完成 1 小时后自动删除</footer>
    </div>
  )
}

function Feature({ icon: Icon, title, description }: { icon: typeof ZapIcon; title: string; description: string }) {
  return (
    <div className="flex gap-3">
      <span className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg border bg-muted/40">
        <Icon className="size-4" />
      </span>
      <span className="flex flex-col gap-0.5">
        <span className="text-sm font-medium">{title}</span>
        <span className="text-sm leading-5 text-muted-foreground">{description}</span>
      </span>
    </div>
  )
}

export default App
