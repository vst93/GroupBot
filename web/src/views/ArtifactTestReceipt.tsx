import { useState } from "react";
import { api, ApiError } from "../lib/api";
import { usePreferences } from "../lib/prefs";

export function ArtifactTestReceipt({ artifactId }: { artifactId: string }) {
  const { t } = usePreferences();
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");
  return (
    <div className="artifact-test-receipt">
      <label>
        {t("artifactTest.label")}
        <input
          type="file"
          accept=".json,application/json"
          disabled={pending}
          onChange={async (event) => {
            const file = event.currentTarget.files?.[0];
            event.currentTarget.value = "";
            if (!file) return;
            if (file.size > 32768) {
              setMessage(t("artifactTest.tooLarge"));
              return;
            }
            setPending(true);
            setMessage(t("artifactTest.checking"));
            try {
              const receipt = await api.importTestReceipt(artifactId, file);
              setMessage(
                receipt.exit_code === 0
                  ? t("artifactTest.passed", { id: receipt.execution_id })
                  : t("artifactTest.failed", {
                      id: receipt.execution_id,
                      code: receipt.exit_code,
                    }),
              );
            } catch (error) {
              setMessage(
                error instanceof ApiError
                  ? error.code === "test_signer_unconfigured"
                    ? t("artifactTest.noSigner")
                    : error.status === 409
                      ? t("artifactTest.mismatch")
                      : error.status === 400
                        ? t("artifactTest.invalid")
                        : t("artifactTest.ioError")
                  : t("artifactTest.error"),
              );
            } finally {
              setPending(false);
            }
          }}
        />
      </label>
      <p className="field-hint">{t("artifactTest.hint")}</p>
      <p role="status" className="field-hint">
        {message}
      </p>
    </div>
  );
}
