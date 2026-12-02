import { useState } from "react";
import { api, ApiError } from "../lib/api";

export function ArtifactFileCheck({ artifactId }: { artifactId: string }) {
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");
  return (
    <div>
      <label>
        核验成果文件（UTF-8 JSON，最大 1 MiB）
        <input
          type="file"
          disabled={pending}
          onChange={async (event) => {
            const file = event.currentTarget.files?.[0];
            event.currentTarget.value = "";
            if (!file) return;
            if (file.size > 1048576) {
              setMessage("文件超过 1 MiB，请选择提交此成果时使用的文件。");
              return;
            }
            setPending(true);
            setMessage("正在核对摘要与文件语法…");
            try {
              const receipt = await api.verifyArtifactJSON(artifactId, file);
              setMessage(
                receipt.passed
                  ? "文件摘要一致，JSON 语法通过。"
                  : "文件摘要一致，UTF-8 或 JSON 语法检查失败。",
              );
            } catch (error) {
              setMessage(
                error instanceof ApiError && error.status === 409
                  ? "文件摘要与成果记录不一致。请核对文件版本。"
                  : "核验失败，请检查连接与访问权限后重试。",
              );
            } finally {
              setPending(false);
            }
          }}
        />
      </label>
      <p role="status" className="field-hint">
        {message}
      </p>
    </div>
  );
}
