import { useId, useState } from "react";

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
  const id = useId();
  const [address, setAddress] = useState(
    () => serviceOrigin(localStorage.getItem(lastServiceKey) ?? "") ?? "",
  );
  const [error, setError] = useState("");
  return (
    <details className="service-switch">
      <summary>切换服务</summary>
      <p>
        当前服务 <bdi>{location.origin}</bdi>
      </p>
      {location.origin !== localService && (
        <a href={localService} rel="noreferrer">
          打开本机服务 · 127.0.0.1:8080
        </a>
      )}
      <form
        onSubmit={(event) => {
          event.preventDefault();
          const target = serviceOrigin(address);
          if (!target) {
            setError(
              "请输入服务首页地址。远端服务使用 HTTPS，本机服务也可使用 HTTP。",
            );
            return;
          }
          if (target === location.origin) {
            setError("已经连接到这个服务。");
            return;
          }
          localStorage.setItem(lastServiceKey, target);
          window.location.assign(target);
        }}
      >
        <label htmlFor={id}>其他服务地址</label>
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
          打开服务
        </button>
      </form>
      <p>首次连接时，请使用目标服务的 Owner token 登录。</p>
    </details>
  );
}
