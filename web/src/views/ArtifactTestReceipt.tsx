import { useState } from "react";
import { api, ApiError } from "../lib/api";

export function ArtifactTestReceipt({ artifactId }: { artifactId: string }) {
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");
  return (
    <div className="artifact-test-receipt">
      <label>
        导入 Go 测试签名回执（JSON，最大 32 KiB）
        <input
          type="file"
          accept=".json,application/json"
          disabled={pending}
          onChange={async (event) => {
            const file = event.currentTarget.files?.[0];
            event.currentTarget.value = "";
            if (!file) return;
            if (file.size > 32768) {
              setMessage(
                "文件超过 32 KiB。请选择签名回执文件，原始测试日志单独保留。",
              );
              return;
            }
            setPending(true);
            setMessage("正在核对签名与成果版本…");
            try {
              const receipt = await api.importTestReceipt(artifactId, file);
              setMessage(
                receipt.exit_code === 0
                  ? `回执 ${receipt.execution_id} 已核验：Go 测试通过。`
                  : `回执 ${receipt.execution_id} 已保存：Go 测试失败，退出码 ${receipt.exit_code}。请修正后提交新的执行回执。`,
              );
            } catch (error) {
              setMessage(
                error instanceof ApiError
                  ? error.code === "test_signer_unconfigured"
                    ? "服务尚未配置信任的测试执行者公钥。请在服务配置中设置 test_receipt_public_key 并重启后导入。"
                    : error.status === 409
                      ? "签名或成果关联不匹配。请核对执行者公钥、成果、任务、Run 和 Git 提交。"
                      : error.status === 400
                        ? "回执格式无效。请选择执行者生成的签名 JSON 回执文件。"
                        : "导入失败。请检查连接与访问权限后重新选择文件。"
                  : "导入失败。请重新选择签名回执文件。",
              );
            } finally {
              setPending(false);
            }
          }}
        />
      </label>
      <p className="field-hint">
        导入独立执行者的签名回执，项目提交须与任务版本一致。
      </p>
      <p role="status" className="field-hint">
        {message}
      </p>
    </div>
  );
}
