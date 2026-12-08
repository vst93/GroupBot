import { useState } from "react";
import { api, ApiError } from "../lib/api";
import { usePreferences } from "../lib/prefs";

export function ArtifactFileCheck({ artifactId }: { artifactId: string }) {
  const { t } = usePreferences();
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");
  return (
    <div>
      <label>
        {t("artifactFile.label")}
        <input
          type="file"
          disabled={pending}
          onChange={async (event) => {
            const file = event.currentTarget.files?.[0];
            event.currentTarget.value = "";
            if (!file) return;
            if (file.size > 1048576) {
              setMessage(t("artifactFile.tooLarge"));
              return;
            }
            setPending(true);
            setMessage(t("artifactFile.checking"));
            try {
              const receipt = await api.verifyArtifactJSON(artifactId, file);
              setMessage(
                receipt.passed
                  ? t("artifactFile.passed")
                  : t("artifactFile.failed"),
              );
            } catch (error) {
              setMessage(
                error instanceof ApiError && error.status === 409
                  ? t("artifactFile.mismatch")
                  : t("artifactFile.error"),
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
