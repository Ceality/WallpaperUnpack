import { act, renderHook, waitFor } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

const { successToast } = vi.hoisted(() => ({ successToast: vi.fn() }))

vi.mock("sonner", () => ({
  toast: { success: successToast, error: vi.fn() },
}))

vi.mock("@/lib/jobs", async () => {
  const actual = await vi.importActual<typeof import("@/lib/jobs")>("@/lib/jobs")
  return {
    ...actual,
    uploadPackage: () => ({
      request: { abort: vi.fn() },
      result: Promise.resolve({
        id: "ready-job",
        status: "ready",
        progress: 100,
        filesDone: 1,
        filesTotal: 1,
        bytesDone: 10,
        bytesTotal: 10,
        texturesConverted: 1,
        texturesPreserved: 0,
        originalName: "scene.pkg",
        expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
        statusUrl: "/api/jobs/ready-job",
        downloadUrl: "/api/jobs/ready-job/download",
      }),
    }),
  }
})

import { useUnpackJob } from "@/hooks/use-unpack-job"

describe("useUnpackJob", () => {
  afterEach(() => vi.restoreAllMocks())

  it("requires a manual click after the job becomes ready", async () => {
    const downloadClick = vi.spyOn(HTMLAnchorElement.prototype, "click")
    const { result } = renderHook(() => useUnpackJob())

    await act(async () => {
      await result.current.start(new File(["pkg"], "scene.pkg"))
    })

    await waitFor(() => expect(result.current.job?.status).toBe("ready"))
    expect(downloadClick).not.toHaveBeenCalled()
    expect(successToast).toHaveBeenCalledWith("解包完成，请点击“下载 ZIP”保存文件")
  })
})
