import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import App from "@/App"
import { ThemeProvider } from "@/components/theme-provider"

function renderApp() {
  return render(
    <ThemeProvider>
      <App />
    </ThemeProvider>
  )
}

describe("Wallpaper Unpack", () => {
  it("renders the primary upload workflow", () => {
    renderApp()
    expect(screen.getByRole("heading", { name: "PKG 解包，一步完成。" })).toBeInTheDocument()
    expect(screen.getByLabelText("PKG 上传工作区")).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "开始解包" })).toBeDisabled()
    expect(screen.getByText(/手动下载 ZIP/)).toBeInTheDocument()
  })

  it("rejects files without the pkg extension", () => {
    renderApp()
    const input = document.querySelector<HTMLInputElement>('input[type="file"]')
    expect(input).not.toBeNull()
    fireEvent.change(input!, { target: { files: [new File(["bad"], "notes.txt", { type: "text/plain" })] } })
    expect(screen.getByText("请选择 Wallpaper Engine 的 .pkg 文件")).toBeInTheDocument()
  })
})
