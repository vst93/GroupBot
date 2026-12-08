import { afterEach, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ArtifactFileCheck } from "./ArtifactFileCheck";
import { PreferencesProvider } from "../lib/prefs";

// The component reads its copy from the preference context. The default locale is
// Chinese, so the existing assertions still describe the zh UI.
function renderWithPrefs(ui: React.ReactElement) {
  return render(<PreferencesProvider>{ui}</PreferencesProvider>);
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
it("uploads exact bytes with the owner token and distinguishes failed checks from digest mismatch", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(new Response(JSON.stringify({ passed: false })))
    .mockResolvedValueOnce(new Response(null, { status: 409 }))
    .mockResolvedValueOnce(new Response(JSON.stringify({ passed: true })));
  vi.stubGlobal("fetch", fetch);
  localStorage.setItem("groupbot.owner-token", "fixture-token");
  const user = userEvent.setup();
  renderWithPrefs(<ArtifactFileCheck artifactId="a1" />);
  const file = new File(["{}"], "manifest.json");
  const input = screen.getByLabelText(/核验成果文件/);
  for (const message of [
    /语法检查失败/,
    /文件摘要与成果记录不一致/,
    /JSON 语法通过/,
  ]) {
    await user.upload(input, file);
    expect(await screen.findByText(message)).toBeVisible();
  }
  expect(fetch).toHaveBeenCalledTimes(3);
  const [path, init] = fetch.mock.calls[0];
  expect(path).toBe("/api/v1/artifacts/a1/checks/json");
  expect(init.body).toBe(file);
  expect(init.headers.get("Content-Type")).toBe("application/octet-stream");
  expect(init.headers.get("Authorization")).toBe("Bearer fixture-token");
});
