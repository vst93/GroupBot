import { useId, useState } from "react";
import { usePreferences } from "../lib/prefs";

const localService = "http://127.0.0.1:8080";
const lastServiceKey = "groupbot.last-service-origin";

function serviceOrigin(value: string): string | undefined {
  const address = value.trim();
  if (!/^https?:\/\/[^\s/@?#\\]+\/?$/i.test(address)) return;
  try {
    const url = new URL(address);
    const loopback = ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname);
    if (url.protocol === "https:" || loopback) return url.origin;
  } catch {
    // Keep the address editable until the user submits a valid origin.
  }
}

export function ServiceSwitch() {
  const { t } = usePreferences();
  const id = useId();
  const [address, setAddress] = useState(
    () => serviceOrigin(localStorage.getItem(lastServiceKey) ?? "") ?? "",
  );
  const [error, setError] = useState("");
  return (
    <details className="service-switch">
      <summary>{t("login.switchService")}</summary>
      <p>
        {t("login.currentService")} <bdi>{location.origin}</bdi>
      </p>
      {location.origin !== localService && (
        <a href={localService} rel="noreferrer">
          {t("login.openLocal")}
        </a>
      )}
      <form
        onSubmit={(event) => {
          event.preventDefault();
          const target = serviceOrigin(address);
          if (!target) {
            setError(t("login.serviceInvalid"));
            return;
          }
          if (target === location.origin) {
            setError(t("login.serviceSame"));
            return;
          }
          localStorage.setItem(lastServiceKey, target);
          window.location.assign(target);
        }}
      >
        <label htmlFor={id}>{t("login.serviceLabel")}</label>
        <input
          id={id}
          type="text"
          inputMode="url"
          autoCapitalize="none"
          spellCheck={false}
          autoComplete="off"
          placeholder="https://groupbot.example.com"
          value={address}
          onChange={(e) => {
            setAddress(e.target.value);
            setError("");
          }}
        />
        {error && (
          <p role="alert" className="field-error">
            {error}
          </p>
        )}
        <button
          type="submit"
          className="secondary-button"
          disabled={!address.trim()}
        >
          {t("login.serviceOpen")}
        </button>
      </form>
      <p>{t("login.serviceHint")}</p>
    </details>
  );
}
