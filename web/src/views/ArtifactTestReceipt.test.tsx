import { afterEach, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ArtifactTestReceipt } from "./ArtifactTestReceipt";
import { PreferencesProvider } from "../lib/prefs";

// The component reads its copy from the preference context. The default locale is
// Chinese, so the existing assertions still describe the zh UI.
function renderWithPrefs(ui: React.ReactElement) {
  return render(<PreferencesProvider>{ui}</PreferencesProvider>);
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  localStorage.clear();
});
it("imports signed receipts without changing their bytes and keeps failures distinct", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      new Response(
        JSON.stringify({ error: { code: "test_signer_unconfigured" } }),
        { status: 409 },
      ),
    )
    .mockResolvedValueOnce(new Response(null, { status: 409 }))
    .mockResolvedValueOnce(new Response(null, { status: 400 }))
    .mockResolvedValueOnce(
      new Response(JSON.stringify({ execution_id: "failed", exit_code: 1 })),
    )
    .mockResolvedValueOnce(
      new Response(JSON.stringify({ execution_id: "passed", exit_code: 0 })),
    );
  vi.stubGlobal("fetch", fetch);
  localStorage.setItem("groupbot.owner-token", "fixture-token");
  const user = userEvent.setup();
  renderWithPrefs(<ArtifactTestReceipt artifactId="artifact" />);
  const file = new File(['{"signature":"runner-signature"}'], "receipt.json", {
    type: "application/json",
  });
  const input = screen.getByLabelText(/导入 Go 测试签名回执/);
  await user.upload(
    input,
    new File([new Uint8Array(32769)], "large.json", {
      type: "application/json",
    }),
  );
  expect(screen.getByRole("status")).toHaveTextContent(/文件超过/);
  expect(fetch).not.toHaveBeenCalled();
  for (const message of [
    /尚未配置/,
    /签名或成果关联不匹配/,
    /回执格式无效/,
    /Go 测试失败，退出码 1/,
    /Go 测试通过/,
  ]) {
    await user.upload(input, file);
    expect(await screen.findByText(message)).toBeVisible();
  }
  expect(fetch).toHaveBeenCalledTimes(5);
  const [path, init] = fetch.mock.calls[0];
  expect(path).toBe("/api/v1/artifacts/artifact/test-receipts");
  expect(init.body).toBe(file);
  expect(init.headers.get("Content-Type")).toBe("application/json");
  expect(init.headers.get("Authorization")).toBe("Bearer fixture-token");
});
